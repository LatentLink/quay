package loadharness_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/loadharness"
)

type fakeSubject struct {
	calls atomic.Int64
	fail  bool
}

func (f *fakeSubject) Generate(_ context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	f.calls.Add(1)
	if f.fail {
		return engine.GenerationResult{}, engine.NewError(engine.ErrInternal, engine.CodeInternal, "generate", "boom")
	}
	return engine.GenerationResult{
		RequestID: request.RequestID, ModelHandle: request.ModelHandle,
		SessionID: request.Session.SessionID, TurnID: "turn-1",
		Output: "ok", FinishReason: engine.FinishReasonStop,
		Stats: engine.GenerationStats{
			Usage: engine.Usage{InputTokens: 1, OutputTokens: 2, TotalTokens: 3},
			Cache: engine.CacheReport{PromptCacheScope: engine.CacheScopeSession, PromptCacheEnforced: true, PromptCachePartition: "test-partition"},
			Applied: engine.AppliedGeneration{
				ModelID: "model", ModelVersion: "1", EngineVersion: "1",
				PromptCacheScope: engine.CacheScopeSession,
			},
		},
	}, nil
}

func TestHarnessDeterministicAssignmentAndFailureAccounting(t *testing.T) {
	if _, err := loadharness.Run(t.Context(), &fakeSubject{}, loadharness.Config{}); err == nil {
		t.Fatal("invalid config accepted")
	}
	subject := &fakeSubject{}
	report, err := loadharness.Run(t.Context(), subject, loadharness.Config{
		ModelHandle: "h", Sessions: 3, Requests: 6, Workers: 2,
	})
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if report.Completed != 6 || report.Failed != 0 || report.Requests != 6 || report.TotalTokens != 18 ||
		len(report.Results) != 6 || len(report.PerSession) != 3 {
		t.Fatalf("Report() = %+v", report)
	}
	for i, result := range report.Results {
		wantSession := engine.SessionID("load-session-" + string(rune('0'+i%3)))
		if result.Index != i || result.SessionID != wantSession || result.Outcome != loadharness.OutcomeCompleted {
			t.Fatalf("result[%d] = %+v, want session %q", i, result, wantSession)
		}
	}
	if report.PerSession[0].SessionID != "load-session-0" || report.PerSession[0].Requests != 2 ||
		report.PerSession[2].SessionID != "load-session-2" || report.PerSession[2].Requests != 2 {
		t.Fatalf("PerSession = %+v", report.PerSession)
	}
	failing := &fakeSubject{fail: true}
	report, err = loadharness.Run(t.Context(), failing, loadharness.Config{
		ModelHandle: "h", Sessions: 1, Requests: 2, Workers: 1,
	})
	if err != nil {
		t.Fatalf("Run(failing) = %v", err)
	}
	if report.Failed != 2 || report.Completed != 0 {
		t.Fatalf("failing report = %+v", report)
	}
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := loadharness.Run(canceledCtx, &fakeSubject{}, loadharness.Config{
		ModelHandle: "h", Sessions: 1, Requests: 1, Workers: 1,
	}); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("Run(canceled) = %v, want canceled", err)
	}
	// Factory session attribution and deterministic assignment are preserved.
	report, err = loadharness.Run(t.Context(), &fakeSubject{}, loadharness.Config{
		Sessions: 1, Requests: 2, Workers: 1,
		RequestFactory: func(index int, _ engine.SessionID) engine.GenerateRequest {
			return engine.GenerateRequest{
				RequestID: engine.RequestID("factory-" + string(rune('0'+index))), ModelHandle: "h",
				Session: engine.SessionContext{SessionID: engine.SessionID("overridden-" + string(rune('0'+index)))},
				Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}},
			}
		},
	})
	if err != nil || len(report.PerSession) != 2 || report.PerSession[0].SessionID != "overridden-0" ||
		report.PerSession[1].SessionID != "overridden-1" {
		t.Fatalf("factory report = %+v, %v", report, err)
	}
}

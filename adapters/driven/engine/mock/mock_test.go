package mock_test

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
)

var fixedTime = time.Unix(1700000000, 0).UTC()

func newMock(profile engine.AccessProfile, opts ...mock.Option) *mock.Engine {
	options := []mock.Option{
		mock.WithProfile(profile),
		mock.WithClock(func() time.Time { return fixedTime }),
		mock.WithEnvironment("test-env"),
	}
	return mock.New(append(options, opts...)...)
}

func loadMock(t *testing.T, adapter *mock.Engine) engine.ModelHandle {
	t.Helper()
	ctx := t.Context()
	descriptor := adapter.Descriptor()
	if err := adapter.Validate(ctx, descriptor); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
	loaded, err := adapter.Load(ctx, engine.LoadRequest{Model: descriptor})
	if err != nil {
		t.Fatalf("Load() = %v", err)
	}
	if err := adapter.WarmUp(ctx, loaded.Handle); err != nil {
		t.Fatalf("WarmUp() = %v", err)
	}
	return loaded.Handle
}

func TestLifecycleAndDescriptor(t *testing.T) {
	for _, profile := range []engine.AccessProfile{
		engine.ProfileOpenDeep, engine.ProfileClosedShallow, engine.ProfileMockSimulated, engine.ProfileAnalytic,
	} {
		t.Run(string(profile), func(t *testing.T) {
			adapter := newMock(profile)
			descriptor := adapter.Descriptor()
			if err := descriptor.Validate(); err != nil {
				t.Fatalf("descriptor invalid: %v", err)
			}
			if descriptor.Profile != profile {
				t.Fatalf("profile = %q, want %q", descriptor.Profile, profile)
			}
			if err := adapter.Validate(t.Context(), descriptor); err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			info, err := adapter.Info(t.Context())
			if err != nil {
				t.Fatalf("Info() = %v", err)
			}
			if err := info.Validate(); err != nil {
				t.Fatalf("info invalid: %v", err)
			}
			loaded, err := adapter.Load(t.Context(), engine.LoadRequest{Model: descriptor})
			if err != nil {
				t.Fatalf("Load() = %v", err)
			}
			if loaded.Handle == "" || loaded.Resources.ObservedAt.IsZero() {
				t.Fatalf("load result incomplete: %+v", loaded)
			}
			health, err := adapter.Health(t.Context(), loaded.Handle)
			if err != nil {
				t.Fatalf("Health() = %v", err)
			}
			if health.Status != engine.HealthNotReady || health.Reason == "" {
				t.Fatalf("unwarmed health = %+v, want not ready with reason", health)
			}
			if err := adapter.WarmUp(t.Context(), loaded.Handle); err != nil {
				t.Fatalf("WarmUp() = %v", err)
			}
			health, err = adapter.Health(t.Context(), loaded.Handle)
			if err != nil || health.Status != engine.HealthReady {
				t.Fatalf("warmed health = %+v, %v", health, err)
			}
			resources, err := adapter.Resources(t.Context(), loaded.Handle)
			if err != nil {
				t.Fatalf("Resources() = %v", err)
			}
			if err := resources.Validate(); err != nil {
				t.Fatalf("resource report invalid: %v", err)
			}
			if err := adapter.Unload(t.Context(), loaded.Handle); err != nil {
				t.Fatalf("Unload() = %v", err)
			}
			if _, err := adapter.Health(t.Context(), loaded.Handle); !engine.HasCode(err, engine.CodeNotFound) {
				t.Fatalf("health after unload = %v, want not found", err)
			}
		})
	}
}

func TestGenerateAndTokenization(t *testing.T) {
	adapter := newMock(engine.ProfileOpenDeep)
	handle := loadMock(t, adapter)
	ctx := t.Context()

	tokens, err := adapter.Tokenize(ctx, engine.TokenizeRequest{
		ModelHandle: handle,
		Input:       engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello mock world"}}},
	})
	if err != nil {
		t.Fatalf("Tokenize() = %v", err)
	}
	if len(tokens.Tokens) != 3 {
		t.Fatalf("token count = %d, want 3", len(tokens.Tokens))
	}

	template, err := adapter.ApplyChatTemplate(ctx, engine.TemplateRequest{
		ModelHandle:         handle,
		Messages:            []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hi"}}}},
		AddGenerationPrompt: true,
	})
	if err != nil {
		t.Fatalf("ApplyChatTemplate() = %v", err)
	}
	if !strings.Contains(template.Text, "user: hi") || !strings.HasSuffix(template.Text, "assistant: ") {
		t.Fatalf("template = %q", template.Text)
	}

	request := generateRequest(handle)
	result, err := adapter.Generate(ctx, request)
	if err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if result.Output == "" || len(result.Tokens) == 0 {
		t.Fatalf("empty generation result: %+v", result)
	}
	if result.SessionID != request.Session.SessionID || result.TurnID != request.Session.TurnID {
		t.Fatalf("session/turn not propagated: %+v", result)
	}
	if err := result.Validate(); err != nil {
		t.Fatalf("result invalid: %v", err)
	}
	second, err := adapter.Generate(ctx, request)
	if err != nil {
		t.Fatalf("second Generate() = %v", err)
	}
	if firstOutput, secondOutput := result.Output, second.Output; firstOutput != secondOutput {
		t.Fatalf("deterministic output mismatch: %q != %q", firstOutput, secondOutput)
	}
	if !second.Stats.Cache.PromptCacheHit || second.Stats.Cache.PromptCacheReusedTokens == 0 {
		t.Fatalf("second request prompt cache usage not reported: %+v", second.Stats.Cache)
	}
	if result.Stats.Applied.Seed == nil || *result.Stats.Applied.Seed != 7 {
		t.Fatalf("seed not reported: %+v", result.Stats.Applied)
	}
	if result.Stats.Cache.PromptCacheHit || result.Stats.Cache.PromptCacheReusedTokens != 0 {
		t.Fatalf("first request unexpectedly reported a prompt cache hit: %+v", result.Stats.Cache)
	}

	truncated := request
	truncated.RequestID = "req-truncated"
	truncated.Config.MaxTokens = 2
	truncatedResult, err := adapter.Generate(ctx, truncated)
	if err != nil {
		t.Fatalf("truncated Generate() = %v", err)
	}
	if truncatedResult.FinishReason != engine.FinishReasonLength {
		t.Fatalf("finish reason = %q, want length", truncatedResult.FinishReason)
	}
	if len(truncatedResult.Stats.Degradation) == 0 {
		t.Fatal("max token truncation did not emit degradation record")
	}
}

func TestGenerateContextTruncationAndModalities(t *testing.T) {
	adapter := newMock(engine.ProfileOpenDeep, mock.WithContextWindow(2), mock.WithModalities(engine.ModalityText, engine.ModalityImage))
	handle := loadMock(t, adapter)
	request := generateRequest(handle)
	request.RequestID = "req-context"
	request.Input = engine.Input{Parts: []engine.InputPart{
		{Modality: engine.ModalityText, Text: "one two three four"},
		{Modality: engine.ModalityImage, Name: "image-1"},
	}}
	result, err := adapter.Generate(t.Context(), request)
	if err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if len(result.Stats.Degradation) == 0 || result.Stats.Degradation[0].Reason != "context_window" {
		t.Fatalf("missing context degradation: %+v", result.Stats.Degradation)
	}

	textOnly := newMock(engine.ProfileMockSimulated)
	textHandle := loadMock(t, textOnly)
	unsupported := generateRequest(textHandle)
	unsupported.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityImage, Name: "image"}}}
	if _, err := textOnly.Generate(t.Context(), unsupported); !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("unsupported modality error = %v, want unsupported", err)
	}
}

func TestStreamAndCancel(t *testing.T) {
	adapter := newMock(engine.ProfileOpenDeep)
	handle := loadMock(t, adapter)
	request := generateRequest(handle)
	request.RequestID = "req-stream"

	stream, err := adapter.Stream(t.Context(), request)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	var deltas []string
	var terminal *engine.StreamFrame
	for {
		frame, err := stream.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Next() = %v", err)
		}
		if err := frame.Validate(); err != nil {
			t.Fatalf("frame invalid: %v", err)
		}
		if frame.Kind == engine.StreamFrameDelta {
			deltas = append(deltas, frame.TextDelta)
			continue
		}
		terminal = &frame
	}
	if terminal == nil || terminal.FinishReason != engine.FinishReasonStop {
		t.Fatalf("missing terminal frame: %+v", terminal)
	}
	generated, err := adapter.Generate(t.Context(), request)
	if err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if got := strings.Join(deltas, ""); got != generated.Output {
		t.Fatalf("streamed text = %q, want %q", got, generated.Output)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	cancelRequest := request
	cancelRequest.RequestID = "req-cancel"
	cancellable, err := adapter.Stream(t.Context(), cancelRequest)
	if err != nil {
		t.Fatalf("Stream(cancel) = %v", err)
	}
	if err := adapter.Cancel(t.Context(), engine.CancelRequest{
		RequestID:   cancelRequest.RequestID,
		ModelHandle: handle,
		SessionID:   cancelRequest.Session.SessionID,
		TurnID:      cancelRequest.Session.TurnID,
	}); err != nil {
		t.Fatalf("Cancel() = %v", err)
	}
	if _, err := cancellable.Next(); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("Next() after cancel = %v, want canceled", err)
	}
	_ = cancellable.Close()

}

func TestProbeAndDeepHookScaffold(t *testing.T) {
	open := newMock(engine.ProfileOpenDeep)
	openHandle := loadMock(t, open)
	probe, err := open.Probe(t.Context(), engine.ProbeRequest{
		ModelHandle: openHandle,
		Name:        "logits",
		Kind:        engine.CapabilityLogits,
		HookKind:    engine.DeepHookLogits,
	})
	if err != nil {
		t.Fatalf("Probe() = %v", err)
	}
	if probe.Declared != engine.AvailabilityAvailable || probe.Effective != engine.AvailabilityAvailable {
		t.Fatalf("open probe = %+v", probe)
	}
	if probe.Evidence == "" || probe.Environment != "test-env" || !probe.CheckedAt.Equal(fixedTime) {
		t.Fatalf("probe evidence incomplete: %+v", probe)
	}
	hook, err := open.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: openHandle,
		Session:     engine.SessionContext{SessionID: "session-1", TurnID: "turn-1"},
		Kind:        engine.DeepHookLogits,
	})
	if err != nil {
		t.Fatalf("DeepHook() = %v", err)
	}
	if hook.Metadata.Units != "log_probability" || hook.Metadata.DType != "float32" || hook.Metadata.Scale == "" {
		t.Fatalf("hook metadata = %+v", hook.Metadata)
	}
	if hook.Metadata.SessionID != "session-1" || hook.Metadata.TurnID != "turn-1" {
		t.Fatalf("hook session metadata = %+v", hook.Metadata)
	}

	closed := newMock(engine.ProfileClosedShallow)
	closedHandle := loadMock(t, closed)
	closedProbe, err := closed.Probe(t.Context(), engine.ProbeRequest{
		ModelHandle: closedHandle,
		Name:        "logits",
		Kind:        engine.CapabilityLogits,
		HookKind:    engine.DeepHookLogits,
	})
	if err != nil {
		t.Fatalf("closed Probe() = %v", err)
	}
	if closedProbe.Effective != engine.AvailabilityUnavailable || closedProbe.Reason == "" {
		t.Fatalf("closed probe = %+v, want unavailable", closedProbe)
	}
	if _, err := closed.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: closedHandle,
		Session:     engine.SessionContext{SessionID: "session-1"},
		Kind:        engine.DeepHookLogits,
	}); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("closed DeepHook() = %v, want deep hook unavailable", err)
	}
	if _, err := open.Probe(t.Context(), engine.ProbeRequest{
		ModelHandle: openHandle,
		Name:        "not-declared",
		Kind:        engine.CapabilityGeneration,
	}); !engine.HasCode(err, engine.CodeUndeclaredCapability) {
		t.Fatalf("undeclared probe = %v, want undeclared capability", err)
	}
}

func TestAnalyticProfileRefusesGeneration(t *testing.T) {
	adapter := newMock(engine.ProfileAnalytic)
	handle := loadMock(t, adapter)
	request := generateRequest(handle)
	if _, err := adapter.Generate(t.Context(), request); !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("analytic Generate() = %v, want unsupported", err)
	}
}

func generateRequest(handle engine.ModelHandle) engine.GenerateRequest {
	return engine.GenerateRequest{
		RequestID:   "req-1",
		ModelHandle: handle,
		Session: engine.SessionContext{
			SessionID:   "session-1",
			TurnID:      "turn-1",
			ContextRefs: []engine.ContextRef{"ctx-1"},
		},
		Context: []engine.Message{{Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "role"}}}},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello mock world"}}},
		Config: engine.GenerationConfig{
			Temperature: 0.1,
			TopP:        0.9,
			TopK:        4,
			MaxTokens:   32,
			Seed:        new(int64(7)),
		},
		Cache: engine.CacheRequest{PromptCache: engine.PromptCacheSession},
	}
}

func TestDeepHookShapeTracksPositions(t *testing.T) {
	adapter := newMock(engine.ProfileOpenDeep)
	handle := loadMock(t, adapter)
	hook, err := adapter.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle:    handle,
		Session:        engine.SessionContext{SessionID: "session-1", TurnID: "turn-1"},
		Kind:           engine.DeepHookLogits,
		TokenPositions: []int{0, 2, 4},
	})
	if err != nil {
		t.Fatalf("DeepHook() = %v", err)
	}
	if len(hook.Values) != 3 || len(hook.Metadata.Shape) != 1 || hook.Metadata.Shape[0] != 3 {
		t.Fatalf("hook shape = %+v values=%d, want shape [3] values 3", hook.Metadata.Shape, len(hook.Values))
	}
	if len(hook.Metadata.TokenIDs) != 3 || len(hook.Metadata.Positions) != 3 {
		t.Fatalf("hook positions/token ids = %+v", hook.Metadata)
	}
}

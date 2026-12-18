package diagnostics_test

import (
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/contextstore"
	"github.com/LatentLink/quay/runtime/diagnostics"
	"github.com/LatentLink/quay/runtime/measure"
	"github.com/LatentLink/quay/runtime/memory"
)

var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func TestCheckStaleConflictIncompleteTaintedUnauthorized(t *testing.T) {
	old := fixedTime.Add(-2 * time.Hour)
	conf := 0.7
	contextEntries := []contextstore.Entry{
		{
			Key: "shared", Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "alpha"}},
			Provenance: engine.Provenance{Source: "peer://a"}, Visibility: "agent", ObservedAt: old, Freshness: time.Minute,
		},
		{
			Key: "shared", Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "beta"}},
			Provenance: engine.Provenance{Source: "peer://b"}, Visibility: "agent", ObservedAt: fixedTime,
		},
		{
			Key: "tainted", Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "bad"}},
			Provenance: engine.Provenance{Source: "peer://c"}, Visibility: "agent", ObservedAt: fixedTime, Tainted: true,
		},
		{
			Key: "evaluator", Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "secret"}},
			Provenance: engine.Provenance{Source: "evaluator"}, Visibility: "evaluator", ObservedAt: fixedTime,
		},
	}
	artifacts := []memory.Artifact{
		{
			Key: "conflict", Kind: memory.KindMemory, Value: []byte("x"), Provenance: engine.Provenance{Source: "local"},
			Visibility: memory.VisibilityAgent, Confidence: &conf, ObservedAt: fixedTime, Conflict: true,
		},
		{
			Key: "shared", Kind: memory.KindSharedPlan, Value: []byte("plan"),
			Provenance: engine.Provenance{Source: "asserted"}, SourcePeer: "peer://unverified",
			Visibility: memory.VisibilityAgent, ObservedAt: fixedTime, Partial: true,
		},
	}
	report, err := diagnostics.Check("session-1", "turn-1", diagnostics.Input{Context: contextEntries, Artifacts: artifacts},
		diagnostics.Policy{RequiredKeys: []string{"missing-key"}}, measure.Timebase{ID: "test-clock"}, fixedTime)
	if err != nil {
		t.Fatalf("Check() = %v", err)
	}
	if !report.Flags.Stale || !report.Flags.Conflicting || !report.Flags.Incomplete || !report.Flags.Tainted || !report.Flags.Unauthorized || !report.Flags.Unverified {
		t.Fatalf("flags = %+v, want all true", report.Flags)
	}
	if report.SessionID != "session-1" || report.TurnID != "turn-1" || report.Timebase.ID != "test-clock" {
		t.Fatalf("report metadata = %+v", report)
	}
	kinds := map[diagnostics.SignalKind]int{}
	for _, signal := range report.Signals {
		kinds[signal.Kind]++
		if signal.Key == "shared" && signal.Source == "" && signal.Kind != diagnostics.SignalIncomplete {
			t.Fatalf("signal missing source: %+v", signal)
		}
	}
	for _, kind := range []diagnostics.SignalKind{
		diagnostics.SignalStale, diagnostics.SignalConflicting, diagnostics.SignalIncomplete,
		diagnostics.SignalTainted, diagnostics.SignalUnauthorized, diagnostics.SignalUnverified,
	} {
		if kinds[kind] == 0 {
			t.Fatalf("missing signal %q (all=%+v)", kind, report.Signals)
		}
	}
	if _, err := diagnostics.Check("", "", diagnostics.Input{}, diagnostics.Policy{}, measure.Timebase{ID: "t"}, fixedTime); err == nil {
		t.Fatal("Check(empty session) accepted")
	}
}

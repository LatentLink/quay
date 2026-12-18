package contextstore_test

import (
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/contextstore"
)

var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func entry(role, text string, tokens, priority int) contextstore.Entry {
	return contextstore.Entry{
		Role:       role,
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: text}},
		Provenance: engine.Provenance{Source: "local", Version: "1"},
		Tokens:     tokens,
		Priority:   priority,
		ObservedAt: fixedTime,
	}
}

func TestAssemblePoliciesAndEvaluatorExclusion(t *testing.T) {
	entries := []contextstore.Entry{
		entry("system", "one", 3, 1),
		entry("user", "two", 3, 3),
		entry("assistant", "three", 3, 2),
		entry("user", "four", 3, 5),
	}
	evaluator := entry("system", "ground truth", 1, 100)
	evaluator.Visibility = "evaluator"
	withEvaluator := append(append([]contextstore.Entry{}, entries...), evaluator)

	prefix, err := contextstore.Assemble(withEvaluator, contextstore.Budget{TokenLimit: 6, Policy: contextstore.PolicyPrefixKeep}, fixedTime)
	if err != nil {
		t.Fatalf("Assemble(prefix) = %v", err)
	}
	if len(prefix.Messages) != 2 || prefix.Messages[0].Role != "system" || prefix.KeptTokens != 6 || prefix.DiscardedTokens != 6 {
		t.Fatalf("prefix assembly = %+v", prefix)
	}
	if len(prefix.Degradation) != 1 || prefix.Degradation[0].Policy != contextstore.PolicyPrefixKeep || prefix.Degradation[0].KeptTokens != 6 || prefix.Degradation[0].DiscardedTokens != 6 {
		t.Fatalf("prefix degradation = %+v", prefix.Degradation)
	}
	if prefix.AttentionTokensSquared != 36 || prefix.EstimatedTokenCounts {
		t.Fatalf("prefix attention/estimate = %d/%t", prefix.AttentionTokensSquared, prefix.EstimatedTokenCounts)
	}
	if estimate := contextstore.EstimateTokens([]engine.InputPart{{Modality: engine.ModalityText, Text: "two words"}}); estimate != 2 {
		t.Fatalf("EstimateTokens() = %d, want 2", estimate)
	}

	middle, err := contextstore.Assemble(entries, contextstore.Budget{TokenLimit: 6, Policy: contextstore.PolicyMiddleDiscard}, fixedTime)
	if err != nil {
		t.Fatalf("Assemble(middle) = %v", err)
	}
	if len(middle.KeptEntries) != 2 || middle.KeptEntries[0].Parts[0].Text != "one" || middle.KeptEntries[1].Parts[0].Text != "four" {
		t.Fatalf("middle assembly kept = %+v", middle.KeptEntries)
	}

	priority, err := contextstore.Assemble(entries, contextstore.Budget{TokenLimit: 6, Policy: contextstore.PolicyPriority}, fixedTime)
	if err != nil {
		t.Fatalf("Assemble(priority) = %v", err)
	}
	if len(priority.KeptEntries) != 2 || priority.KeptEntries[0].Parts[0].Text != "two" || priority.KeptEntries[1].Parts[0].Text != "four" {
		t.Fatalf("priority assembly kept = %+v", priority.KeptEntries)
	}

	if _, err := contextstore.Assemble(entries, contextstore.Budget{Policy: "unknown"}, fixedTime); err == nil {
		t.Fatal("unknown policy accepted")
	}
}

func TestStaleTaintedAndCompaction(t *testing.T) {
	store := contextstore.NewStore()
	fresh := entry("user", "fresh", 2, 1)
	tainted := entry("user", "tainted", 2, 1)
	tainted.Tainted = true
	expired := entry("user", "expired", 2, 1)
	expired.ExpiresAt = fixedTime.Add(-time.Minute)
	for _, e := range []contextstore.Entry{fresh, tainted, expired} {
		if err := store.Append(e); err != nil {
			t.Fatalf("Append() = %v", err)
		}
	}
	assembly, err := store.Compact(contextstore.Budget{TokenLimit: 10, Policy: contextstore.PolicyPrefixKeep, DropStale: true, DropTainted: true}, fixedTime)
	if err != nil {
		t.Fatalf("Compact() = %v", err)
	}
	if len(assembly.KeptEntries) != 1 || assembly.KeptEntries[0].Parts[0].Text != "fresh" {
		t.Fatalf("Compact kept = %+v", assembly.KeptEntries)
	}
	if assembly.FilteredTokens != 4 || len(assembly.Degradation) != 1 || assembly.Degradation[0].Reason != "context_filtered_stale_or_tainted" {
		t.Fatalf("filtered accounting = filtered=%d degradation=%+v", assembly.FilteredTokens, assembly.Degradation)
	}
	if len(store.Entries()) != 1 || store.Entries()[0].Parts[0].Text != "fresh" {
		t.Fatalf("entries after Compact = %+v", store.Entries())
	}
	snapshot := store.Snapshot()
	store.Quarantine()
	if !store.Entries()[0].Tainted {
		t.Fatal("Quarantine did not taint entries")
	}
	if err := store.Restore(snapshot); err != nil {
		t.Fatalf("Restore() = %v", err)
	}
	if store.Entries()[0].Tainted {
		t.Fatal("Restore did not clear taint")
	}
	store.Clear()
	if len(store.Entries()) != 0 {
		t.Fatal("Clear left entries")
	}
}

func TestCompactPreservesEvaluatorOnlyEntries(t *testing.T) {
	store := contextstore.NewStore()
	agent := entry("user", "agent", 2, 1)
	evaluator := entry("system", "evaluator", 2, 1)
	evaluator.Visibility = "evaluator"
	if err := store.Append(agent); err != nil {
		t.Fatalf("Append(agent) = %v", err)
	}
	if err := store.Append(evaluator); err != nil {
		t.Fatalf("Append(evaluator) = %v", err)
	}
	assembly, err := store.Compact(contextstore.Budget{TokenLimit: 1, Policy: contextstore.PolicyPrefixKeep}, fixedTime)
	if err != nil {
		t.Fatalf("Compact() = %v", err)
	}
	if len(assembly.Messages) != 0 {
		t.Fatalf("agent assembly leaked evaluator entry: %+v", assembly.Messages)
	}
	entries := store.Entries()
	if len(entries) != 1 || entries[0].Visibility != "evaluator" {
		t.Fatalf("Compact dropped evaluator entry: %+v", entries)
	}
}

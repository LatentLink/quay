package contextstore_test

import (
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/contextstore"
)

func naiveAssemble(entries []contextstore.Entry, budget contextstore.Budget, now time.Time) ([]string, int, error) {
	policy := budget.Policy
	if policy == "" {
		policy = contextstore.PolicyPrefixKeep
	}
	type item struct {
		entry  contextstore.Entry
		tokens int
	}
	items := make([]item, 0, len(entries))
	total := 0
	filtered := 0
	for _, raw := range entries {
		entry := raw
		if entry.Visibility == "" {
			entry.Visibility = "agent"
		}
		if entry.Visibility != "agent" {
			continue
		}
		if err := entry.Validate(); err != nil {
			return nil, 0, err
		}
		tokens := entry.Tokens
		if tokens == 0 {
			tokens = contextstore.EstimateTokens(entry.Parts)
		}
		if (budget.DropStale && contextstore.IsStale(entry, now)) || (budget.DropTainted && entry.Tainted) {
			filtered += tokens
			continue
		}
		items = append(items, item{entry: entry, tokens: tokens})
		total += tokens
	}
	kept := items
	for budget.TokenLimit > 0 && total > budget.TokenLimit && len(kept) > 0 {
		remove := 0
		switch policy {
		case contextstore.PolicyPrefixKeep:
			remove = len(kept) - 1
		case contextstore.PolicyMiddleDiscard:
			remove = len(kept) / 2
		case contextstore.PolicyPriority:
			remove = 0
			for i := 1; i < len(kept); i++ {
				if kept[i].entry.Priority < kept[remove].entry.Priority {
					remove = i
				}
			}
		}
		total -= kept[remove].tokens
		kept = append(kept[:remove], kept[remove+1:]...)
	}
	texts := make([]string, 0, len(kept))
	for _, item := range kept {
		texts = append(texts, item.entry.Parts[0].Text)
	}
	return texts, filtered, nil
}

func TestAssemblePoliciesMatchReferenceSemantics(t *testing.T) {
	now := fixedTime
	entries := []contextstore.Entry{
		entry("system", "a", 3, 1),
		entry("user", "b", 0, 5),
		entry("user", "c", 4, 1),
		entry("user", "d", 2, 9),
		entry("user", "e", 1, 1),
		entry("user", "f", 0, 3),
		entry("user", "g", 5, 2),
	}
	entries[3].Tainted = true
	entries[4].ExpiresAt = now.Add(-time.Minute)
	for _, policy := range []string{contextstore.PolicyPrefixKeep, contextstore.PolicyMiddleDiscard, contextstore.PolicyPriority} {
		for _, limit := range []int{0, 1, 3, 5, 8, 12, 20} {
			for _, dropTainted := range []bool{false, true} {
				for _, dropStale := range []bool{false, true} {
					budget := contextstore.Budget{Policy: policy, TokenLimit: limit, DropTainted: dropTainted, DropStale: dropStale}
					want, _, err := naiveAssemble(entries, budget, now)
					if err != nil {
						t.Fatalf("naiveAssemble() = %v", err)
					}
					got, err := contextstore.Assemble(entries, budget, now)
					if err != nil {
						t.Fatalf("Assemble(%s, %d) = %v", policy, limit, err)
					}
					if len(got.KeptEntries) != len(want) {
						t.Fatalf("%s/%d/%t/%t kept %d, want %d", policy, limit, dropTainted, dropStale, len(got.KeptEntries), len(want))
					}
					for i := range want {
						if got.KeptEntries[i].Parts[0].Text != want[i] {
							t.Fatalf("%s/%d/%t/%t [%d] = %q, want %q", policy, limit, dropTainted, dropStale, i, got.KeptEntries[i].Parts[0].Text, want[i])
						}
					}
				}
			}
		}
	}
}

func BenchmarkAssembleContext(b *testing.B) {
	entries := make([]contextstore.Entry, 64)
	for i := range entries {
		entries[i] = contextstore.Entry{
			Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "entry"}},
			Provenance: engine.Provenance{Source: "local"}, Tokens: (i % 7) + 1, Priority: i % 5, ObservedAt: fixedTime,
		}
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := contextstore.Assemble(entries, contextstore.Budget{Policy: contextstore.PolicyPriority, TokenLimit: 64}, fixedTime); err != nil {
			b.Fatal(err)
		}
	}
}

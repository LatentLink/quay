// Package contextstore provides session-local ordered context entries and
// deterministic token-budget assembly/truncation/compaction. It never includes
// evaluator-only entries in agent-visible assemblies.
package contextstore

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
)

// ErrQuota reports appends exceeding the configured context byte cap.
var ErrQuota = errors.New("context: store quota exceeded")

const (
	PolicyPrefixKeep    = "prefix_keep"
	PolicyMiddleDiscard = "middle_discard"
	PolicyPriority      = "priority"
)

// Entry is one context message with provenance, freshness, visibility, and
// priority metadata.
type Entry struct {
	Key                string
	Role               string
	Parts              []engine.InputPart
	Provenance         engine.Provenance
	Confidence         *float64
	Visibility         string
	Tokens             int
	Priority           int
	ObservedAt         time.Time
	Freshness          time.Duration
	ExpiresAt          time.Time
	Tainted            bool
	QuarantineTainted  bool
	Conflict           bool
	Partial            bool
	Unauthorized       bool
	SourcePeer         string
	ProvenanceVerified bool
}

// Validate checks an entry. Visibility defaults to agent when empty.
func (e Entry) Validate() error {
	if strings.TrimSpace(e.Role) == "" {
		return fmt.Errorf("context: entry role must not be empty")
	}
	if len(e.Parts) == 0 {
		return fmt.Errorf("context: entry parts must not be empty")
	}
	for _, part := range e.Parts {
		if err := part.Validate(); err != nil {
			return err
		}
	}
	if e.Visibility != "" && e.Visibility != "agent" && e.Visibility != "evaluator" {
		return fmt.Errorf("context: invalid visibility %q", e.Visibility)
	}
	if e.Tokens < 0 {
		return fmt.Errorf("context: tokens must be non-negative")
	}
	if e.Freshness < 0 {
		return fmt.Errorf("context: freshness must be non-negative")
	}
	if e.Confidence != nil && (math.IsNaN(*e.Confidence) || math.IsInf(*e.Confidence, 0) || *e.Confidence < 0 || *e.Confidence > 1) {
		return fmt.Errorf("context: confidence must be finite and within [0,1]")
	}
	return nil
}

// Budget configures context assembly/truncation.
type Budget struct {
	TokenLimit  int
	Policy      string
	DropStale   bool
	DropTainted bool
	// KeepStale/KeepTainted are used by the atomic generate-with-context path:
	// stale/tainted hygiene is enabled by default there unless the caller
	// explicitly opts into retaining them. Assemble/Compact honor DropStale/
	// DropTainted directly.
	KeepStale   bool
	KeepTainted bool
}

// Assembly is the result of assembling context under a budget.
type Assembly struct {
	Messages               []engine.Message
	KeptEntries            []Entry
	KeptTokens             int
	DiscardedTokens        int
	Degradation            []engine.DegradationRecord
	AttentionTokensSquared uint64
	EstimatedTokenCounts   bool
	FilteredTokens         int
}

// EstimateTokens provides a deterministic local approximation for observations
// when callers do not supply token counts: whitespace-separated text tokens for
// text parts and one token per non-text part. The Assembly marks whether any
// count was estimated.
func EstimateTokens(parts []engine.InputPart) int {
	total := 0
	for _, part := range parts {
		if part.Modality == engine.ModalityText {
			words := len(strings.Fields(part.Text))
			if words == 0 && part.Text != "" {
				words = 1
			}
			total += words
			continue
		}
		total++
	}
	return total
}

// Assemble filters and truncates entries under budget. Evaluator-only entries
// are always excluded. A zero TokenLimit means no truncation.
func Assemble(entries []Entry, budget Budget, now time.Time) (Assembly, error) {
	policy := budget.Policy
	if policy == "" {
		policy = PolicyPrefixKeep
	}
	switch policy {
	case PolicyPrefixKeep, PolicyMiddleDiscard, PolicyPriority:
	default:
		return Assembly{}, fmt.Errorf("context: unknown truncation policy %q", policy)
	}
	if budget.TokenLimit < 0 {
		return Assembly{}, fmt.Errorf("context: token limit must be non-negative")
	}

	type item struct {
		entry  Entry
		tokens int
	}
	items := make([]item, 0, len(entries))
	estimated := false
	totalTokens := 0
	filteredTokens := 0
	for i, raw := range entries {
		entry := cloneEntry(raw)
		if entry.Visibility == "" {
			entry.Visibility = "agent"
		}
		if entry.Visibility != "agent" && entry.Visibility != "evaluator" {
			return Assembly{}, fmt.Errorf("context: entry %d: invalid visibility %q", i, entry.Visibility)
		}
		if entry.Visibility != "agent" {
			continue
		}
		if err := entry.Validate(); err != nil {
			return Assembly{}, fmt.Errorf("context: entry %d: %w", i, err)
		}
		tokens := entry.Tokens
		if tokens == 0 {
			tokens = EstimateTokens(entry.Parts)
			estimated = true
		}
		if (budget.DropStale && isStale(entry, now)) || (budget.DropTainted && entry.Tainted) {
			filteredTokens += tokens
			continue
		}
		items = append(items, item{entry: entry, tokens: tokens})
		totalTokens += tokens
	}

	initialTokens := totalTokens
	kept := items
	if budget.TokenLimit > 0 {
		for totalTokens > budget.TokenLimit && len(kept) > 0 {
			remove := 0
			switch policy {
			case PolicyPrefixKeep:
				remove = len(kept) - 1
			case PolicyMiddleDiscard:
				remove = len(kept) / 2
			case PolicyPriority:
				remove = 0
				for i := 1; i < len(kept); i++ {
					if kept[i].entry.Priority < kept[remove].entry.Priority {
						remove = i
					}
				}
			}
			totalTokens -= kept[remove].tokens
			kept = slices.Delete(kept, remove, remove+1)
		}
	}

	assembly := Assembly{
		Messages:             make([]engine.Message, 0, len(kept)),
		KeptEntries:          make([]Entry, 0, len(kept)),
		KeptTokens:           totalTokens,
		DiscardedTokens:      initialTokens - totalTokens,
		FilteredTokens:       filteredTokens,
		EstimatedTokenCounts: estimated,
	}
	for _, item := range kept {
		assembly.Messages = append(assembly.Messages, engine.Message{
			Role:       item.entry.Role,
			Parts:      cloneParts(item.entry.Parts),
			Provenance: item.entry.Provenance,
		})
		assembly.KeptEntries = append(assembly.KeptEntries, cloneEntry(item.entry))
	}
	if keptTokens := uint64(assembly.KeptTokens); keptTokens > 0 { //nolint:gosec // KeptTokens is validated non-negative
		maxUint64 := ^uint64(0)
		if keptTokens > maxUint64/keptTokens {
			assembly.AttentionTokensSquared = maxUint64
		} else {
			assembly.AttentionTokensSquared = keptTokens * keptTokens
		}
	}
	if assembly.DiscardedTokens > 0 {
		assembly.Degradation = append(assembly.Degradation, engine.DegradationRecord{
			Policy:          policy,
			KeptTokens:      assembly.KeptTokens,
			DiscardedTokens: assembly.DiscardedTokens,
			Clamps:          []string{"context_token_limit"},
			Reason:          "context_budget",
		})
	}
	if assembly.FilteredTokens > 0 {
		assembly.Degradation = append(assembly.Degradation, engine.DegradationRecord{
			Policy:          policy,
			KeptTokens:      assembly.KeptTokens,
			DiscardedTokens: assembly.FilteredTokens,
			Reason:          "context_filtered_stale_or_tainted",
		})
	}
	return assembly, nil
}

// IsStale reports whether an entry is stale at now.
func IsStale(entry Entry, now time.Time) bool { return isStale(entry, now) }

func isStale(entry Entry, now time.Time) bool {
	if !entry.ExpiresAt.IsZero() && !now.Before(entry.ExpiresAt) {
		return true
	}
	if entry.Freshness > 0 && !entry.ObservedAt.IsZero() && now.Sub(entry.ObservedAt) > entry.Freshness {
		return true
	}
	return false
}

// Store is a session-local ordered context store.
type Store struct {
	mu          sync.Mutex
	entries     []Entry
	quarantined bool
	maxBytes    int
}

// NewStore constructs an empty context store.
func NewStore() *Store { return &Store{} }

// SetMaxBytes sets the total text/data byte cap for this context store (zero
// means no byte cap). It is configurable local policy.
func (s *Store) SetMaxBytes(maxBytes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maxBytes = maxBytes
}

// Append adds an entry to the context history.
func (s *Store) Append(entry Entry) error {
	if entry.Visibility == "" {
		entry.Visibility = "agent"
	}
	if err := entry.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.maxBytes > 0 {
		total := entryBytes(entry)
		for _, existing := range s.entries {
			total += entryBytes(existing)
		}
		if total > s.maxBytes {
			return ErrQuota
		}
	}
	s.entries = append(s.entries, cloneEntry(entry))
	return nil
}

func entryBytes(entry Entry) int {
	total := len(entry.Key) + len(entry.Role)
	for _, part := range entry.Parts {
		total += len(part.Text) + len(part.Data) + len(part.Name) + len(part.MIMEType)
	}
	return total
}

// Entries returns a copy of all entries in order.
func (s *Store) Entries() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]Entry, len(s.entries))
	for i, entry := range s.entries {
		result[i] = cloneEntry(entry)
	}
	return result
}

// Assemble assembles the current entries under budget.
func (s *Store) Assemble(budget Budget, now time.Time) (Assembly, error) {
	s.mu.Lock()
	entries := make([]Entry, len(s.entries))
	for i, entry := range s.entries {
		entries[i] = cloneEntry(entry)
	}
	s.mu.Unlock()
	return Assemble(entries, budget, now)
}

// Compact replaces the stored entries with the kept agent-visible entries from
// the assembly, dropping evaluator/stale/tainted entries according to budget.
func (s *Store) Compact(budget Budget, now time.Time) (Assembly, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	assembly, err := Assemble(s.entries, budget, now)
	if err != nil {
		return Assembly{}, err
	}
	next := make([]Entry, 0, len(assembly.KeptEntries))
	for _, entry := range assembly.KeptEntries {
		next = append(next, cloneEntry(entry))
	}
	for _, entry := range s.entries {
		if entry.Visibility == "" || entry.Visibility == "agent" {
			continue
		}
		if (budget.DropStale && isStale(entry, now)) || (budget.DropTainted && entry.Tainted) {
			continue
		}
		next = append(next, cloneEntry(entry))
	}
	s.entries = next
	return assembly, nil
}

// Clear removes all context entries.
func (s *Store) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = nil
}

// ClearAgent removes only agent-visible entries, preserving evaluator-only
// context for audit/evaluation callers.
func (s *Store) ClearAgent() {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]Entry, 0, len(s.entries))
	for _, entry := range s.entries {
		if entry.Visibility == "evaluator" {
			kept = append(kept, cloneEntry(entry))
		}
	}
	s.entries = kept
}

// CompactAgent compacts only agent-visible entries under budget while
// preserving evaluator-only entries unchanged.
func (s *Store) CompactAgent(budget Budget, now time.Time) (Assembly, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	agentEntries := make([]Entry, 0, len(s.entries))
	evaluatorEntries := make([]Entry, 0)
	for _, entry := range s.entries {
		if entry.Visibility == "evaluator" {
			evaluatorEntries = append(evaluatorEntries, cloneEntry(entry))
			continue
		}
		agentEntries = append(agentEntries, cloneEntry(entry))
	}
	assembly, err := Assemble(agentEntries, budget, now)
	if err != nil {
		return Assembly{}, err
	}
	next := make([]Entry, 0, len(assembly.KeptEntries)+len(evaluatorEntries))
	for _, entry := range assembly.KeptEntries {
		next = append(next, cloneEntry(entry))
	}
	next = append(next, evaluatorEntries...)
	s.entries = next
	return assembly, nil
}

// Wipe clears all context entries and clears the quarantine flag.
func (s *Store) Wipe() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = nil
	s.quarantined = false
}

// Quarantine marks all stored entries tainted and records store quarantine.
// Entries already tainted externally keep that taint distinct from the
// quarantine-imposed taint so Release cannot launder pre-existing taint.
func (s *Store) Quarantine() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quarantined = true
	for i := range s.entries {
		if s.entries[i].Tainted {
			s.entries[i].QuarantineTainted = false
			continue
		}
		s.entries[i].Tainted = true
		s.entries[i].QuarantineTainted = true
	}
}

// Release clears the local data-quarantine marker while preserving entries.
// It clears taint flags that were set by quarantine so explicitly released
// context remains usable; destructive removal still requires Wipe.
func (s *Store) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quarantined = false
	for i := range s.entries {
		if s.entries[i].QuarantineTainted {
			s.entries[i].Tainted = false
			s.entries[i].QuarantineTainted = false
		}
	}
}

// IsQuarantined reports the local context quarantine state.
func (s *Store) IsQuarantined() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quarantined
}

// Snapshot captures entries for rollback.
func (s *Store) Snapshot() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]Entry, len(s.entries))
	for i, entry := range s.entries {
		result[i] = cloneEntry(entry)
	}
	return result
}

// Restore replaces entries from a snapshot.
func (s *Store) Restore(entries []Entry) error {
	normalized := make([]Entry, len(entries))
	for i, entry := range entries {
		entry = cloneEntry(entry)
		if entry.Visibility == "" {
			entry.Visibility = "agent"
		}
		if err := entry.Validate(); err != nil {
			return err
		}
		normalized[i] = entry
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = normalized
	return nil
}

func cloneEntry(entry Entry) Entry {
	entry.Parts = cloneParts(entry.Parts)
	if entry.Confidence != nil {
		entry.Confidence = new(*entry.Confidence)
	}
	return entry
}

func cloneParts(parts []engine.InputPart) []engine.InputPart {
	cloned := make([]engine.InputPart, len(parts))
	for i, part := range parts {
		part.Data = slices.Clone(part.Data)
		cloned[i] = part
	}
	return cloned
}

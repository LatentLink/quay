// Package memory provides a per-session local memory/context/artifact store
// with provenance, confidence, freshness, visibility, versioning, invalidation,
// snapshots, and rollback. It has no global/shared board: each Store belongs to
// one session scope.
package memory

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/representation"
)

var (
	// ErrNotFound reports a missing or invalidated artifact.
	ErrNotFound = errors.New("memory: artifact not found")
	// ErrQuarantined reports writes to a quarantined store.
	ErrQuarantined = errors.New("memory: store is quarantined")
	// ErrQuota reports writes exceeding the configured artifact byte cap.
	ErrQuota = errors.New("memory: artifact byte quota exceeded")
)

// Visibility marks whether an artifact is agent-visible or evaluator-only.
type Visibility string

const (
	VisibilityAgent     Visibility = "agent"
	VisibilityEvaluator Visibility = "evaluator"
)

// Valid reports whether v is a known visibility label.
func (v Visibility) Valid() bool {
	return v == VisibilityAgent || v == VisibilityEvaluator
}

// Kind identifies the local artifact class.
type Kind string

const (
	KindMemory         Kind = "memory"
	KindObservation    Kind = "observation"
	KindEvidence       Kind = "evidence"
	KindSharedPlan     Kind = "shared_plan"
	KindContext        Kind = "context"
	KindRepresentation Kind = "representation"
	KindProxyFeedback  Kind = "proxy_feedback"
	KindOtherAgent     Kind = "other_agent_model"
)

// Valid reports whether k is a known artifact kind.
func (k Kind) Valid() bool {
	switch k {
	case KindMemory, KindObservation, KindEvidence, KindSharedPlan, KindContext,
		KindRepresentation, KindProxyFeedback, KindOtherAgent:
		return true
	default:
		return false
	}
}

// Artifact is one local memory/context/observation/evidence/shared-artifact
// record. Shared-plan artifacts are always marked partial/non-authoritative.
type Artifact struct {
	Key                string
	Kind               Kind
	Value              []byte
	Version            uint64
	Provenance         engine.Provenance
	SourcePeer         string
	ProvenanceVerified bool
	ContextRef         string
	Confidence         *float64
	ObservedAt         time.Time
	Freshness          time.Duration
	ExpiresAt          time.Time
	Visibility         Visibility
	Tainted            bool
	QuarantineTainted  bool
	Unauthorized       bool
	Conflict           bool
	Partial            bool
	Validation         string
	Limitations        []string
	Representation     *representation.Metadata
	Invalidated        bool
	InvalidatedAt      time.Time
	UpdatedAt          time.Time
}

// Snapshot captures a store state for rollback/export.
type Snapshot struct {
	Artifacts   []Artifact
	Quarantined bool
}

// Store is a session-scoped artifact store. It is safe for concurrent use.
type Store struct {
	mu          sync.Mutex
	now         func() time.Time
	artifacts   map[string]Artifact
	quarantined bool
	maxBytes    int
}

// NewStore constructs a store with an explicit clock (time.Now when nil).
func NewStore(now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{
		now:       func() time.Time { return now().UTC() },
		artifacts: make(map[string]Artifact),
	}
}

// SetMaxBytes sets the total artifact value byte cap for this session store
// (zero means no byte cap). It is configurable local policy.
func (s *Store) SetMaxBytes(maxBytes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maxBytes = maxBytes
}

// ValidateArtifact checks artifact metadata without mutating it.
func ValidateArtifact(artifact Artifact) error {
	if strings.TrimSpace(artifact.Key) == "" {
		return fmt.Errorf("memory: key must not be empty")
	}
	if !artifact.Kind.Valid() {
		return fmt.Errorf("memory: invalid kind %q", artifact.Kind)
	}
	if !artifact.Visibility.Valid() {
		return fmt.Errorf("memory: invalid visibility %q", artifact.Visibility)
	}
	if strings.TrimSpace(artifact.Provenance.Source) == "" {
		return fmt.Errorf("memory: provenance source is required")
	}
	if artifact.Confidence != nil {
		if math.IsNaN(*artifact.Confidence) || math.IsInf(*artifact.Confidence, 0) || *artifact.Confidence < 0 || *artifact.Confidence > 1 {
			return fmt.Errorf("memory: confidence must be finite and within [0,1]")
		}
	}
	if artifact.Freshness < 0 {
		return fmt.Errorf("memory: freshness must be non-negative")
	}
	if artifact.Kind == KindSharedPlan {
		if strings.TrimSpace(artifact.SourcePeer) == "" {
			return fmt.Errorf("memory: shared-plan artifact requires source peer")
		}
	}
	needsRepresentation := artifact.Kind == KindRepresentation || artifact.Kind == KindProxyFeedback || artifact.Kind == KindOtherAgent
	if needsRepresentation {
		if artifact.Representation == nil {
			return fmt.Errorf("memory: %s artifact requires representation metadata", artifact.Kind)
		}
		if artifact.Confidence == nil {
			return fmt.Errorf("memory: %s artifact requires confidence metadata", artifact.Kind)
		}
		if err := artifact.Representation.Validate(); err != nil {
			return err
		}
		expectedKind := map[Kind]representation.Kind{
			KindRepresentation: representation.KindRepresentation,
			KindProxyFeedback:  representation.KindProxyFeedback,
			KindOtherAgent:     representation.KindOtherAgentModel,
		}[artifact.Kind]
		if artifact.Representation.Kind != expectedKind {
			return fmt.Errorf("memory: artifact kind %q requires representation kind %q, got %q", artifact.Kind, expectedKind, artifact.Representation.Kind)
		}
	} else if artifact.Representation != nil {
		return fmt.Errorf("memory: representation metadata is only valid for representation/proxy artifacts")
	}
	return nil
}

func normalizeArtifact(artifact Artifact) Artifact {
	artifact = cloneArtifact(artifact)
	if artifact.Visibility == "" {
		artifact.Visibility = VisibilityAgent
	}
	if artifact.Kind == KindSharedPlan {
		artifact.Partial = true
	}
	return artifact
}

// Write stores or versions an artifact, assigning a per-key version and
// marking cross-source value conflicts. Conflict markers are sticky until a
// snapshot restore or wipe.
func (s *Store) Write(artifact Artifact) (Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.quarantined {
		return Artifact{}, ErrQuarantined
	}
	artifact = normalizeArtifact(artifact)
	if err := ValidateArtifact(artifact); err != nil {
		return Artifact{}, err
	}
	existing, exists := s.artifacts[artifact.Key]
	if exists {
		artifact.Version = existing.Version + 1
		if existing.Conflict {
			artifact.Conflict = true
		}
		if existing.SourcePeer != "" && artifact.SourcePeer != "" &&
			existing.SourcePeer != artifact.SourcePeer && !bytes.Equal(existing.Value, artifact.Value) {
			artifact.Conflict = true
		}
	} else {
		artifact.Version = 1
	}
	if s.maxBytes > 0 {
		total := len(artifact.Value)
		for key, existing := range s.artifacts {
			if key != artifact.Key && !existing.Invalidated {
				total += len(existing.Value)
			}
		}
		if total > s.maxBytes {
			return Artifact{}, ErrQuota
		}
	}
	now := s.now()
	if artifact.ObservedAt.IsZero() {
		artifact.ObservedAt = now
	}
	if artifact.UpdatedAt.IsZero() {
		artifact.UpdatedAt = now
	}
	s.artifacts[artifact.Key] = cloneArtifact(artifact)
	return cloneArtifact(artifact), nil
}

// Read returns the current non-invalidated artifact.
func (s *Store) Read(key string) (Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	artifact, ok := s.artifacts[key]
	if !ok || artifact.Invalidated {
		return Artifact{}, ErrNotFound
	}
	return cloneArtifact(artifact), nil
}

// Invalidate marks an artifact invalidated while retaining it for rollback.
// Invalidating a missing key is a no-op.
func (s *Store) Invalidate(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	artifact, ok := s.artifacts[key]
	if !ok {
		return nil
	}
	now := s.now()
	artifact.Invalidated = true
	artifact.InvalidatedAt = now
	artifact.UpdatedAt = now
	s.artifacts[key] = artifact
	return nil
}

// IsStale reports whether an artifact is stale at now.
func IsStale(artifact Artifact, now time.Time) bool {
	if !artifact.ExpiresAt.IsZero() && !now.Before(artifact.ExpiresAt) {
		return true
	}
	if artifact.Freshness > 0 && !artifact.ObservedAt.IsZero() && now.Sub(artifact.ObservedAt) > artifact.Freshness {
		return true
	}
	return false
}

// ListVisible returns active artifacts with the requested visibility sorted by
// key. Agent-facing callers should use VisibilityAgent.
func (s *Store) ListVisible(visibility Visibility) []Artifact {
	all := s.List()
	result := make([]Artifact, 0, len(all))
	for _, artifact := range all {
		if artifact.Visibility == visibility {
			result = append(result, artifact)
		}
	}
	return result
}

// List returns active artifacts sorted by key.
func (s *Store) List() []Artifact {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.artifacts))
	for key, artifact := range s.artifacts {
		if !artifact.Invalidated {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	result := make([]Artifact, 0, len(keys))
	for _, key := range keys {
		result = append(result, cloneArtifact(s.artifacts[key]))
	}
	return result
}

// Quarantine marks the store quarantined, taints existing artifacts, and rejects
// subsequent writes until restored or wiped. It is local data quarantine, not
// session containment/egress enforcement.
func (s *Store) Quarantine() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quarantined = true
	for key, artifact := range s.artifacts {
		if artifact.Tainted {
			artifact.QuarantineTainted = false
			s.artifacts[key] = artifact
			continue
		}
		artifact.Tainted = true
		artifact.QuarantineTainted = true
		artifact.UpdatedAt = s.now()
		s.artifacts[key] = artifact
	}
}

// Release clears the local data-quarantine marker while preserving artifacts.
// It clears taint flags set by quarantine; destructive removal still requires
// Wipe.
func (s *Store) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quarantined = false
	for key, artifact := range s.artifacts {
		if artifact.QuarantineTainted {
			artifact.Tainted = false
			artifact.QuarantineTainted = false
			artifact.UpdatedAt = s.now()
			s.artifacts[key] = artifact
		}
	}
}

// ResolveConflict clears the sticky cross-source conflict marker on the
// current artifact after an explicit resolution/correction; it preserves the
// artifact value/version history.
func (s *Store) ResolveConflict(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	artifact, ok := s.artifacts[key]
	if !ok || artifact.Invalidated {
		return ErrNotFound
	}
	artifact.Conflict = false
	artifact.UpdatedAt = s.now()
	s.artifacts[key] = artifact
	return nil
}

// Wipe clears all artifacts and clears the quarantine flag.
func (s *Store) Wipe() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.artifacts)
	s.quarantined = false
}

// Snapshot returns a deterministic deep copy of store state.
func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.artifacts))
	for key := range s.artifacts {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	artifacts := make([]Artifact, 0, len(keys))
	for _, key := range keys {
		artifacts = append(artifacts, cloneArtifact(s.artifacts[key]))
	}
	return Snapshot{Artifacts: artifacts, Quarantined: s.quarantined}
}

// Restore replaces store state from a snapshot.
func (s *Store) Restore(snapshot Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	artifacts := make(map[string]Artifact, len(snapshot.Artifacts))
	for _, artifact := range snapshot.Artifacts {
		normalized := normalizeArtifact(artifact)
		if err := ValidateArtifact(normalized); err != nil {
			return err
		}
		if _, exists := artifacts[normalized.Key]; exists {
			return fmt.Errorf("memory: duplicate artifact key %q in snapshot", normalized.Key)
		}
		artifacts[normalized.Key] = normalized
	}
	s.artifacts = artifacts
	s.quarantined = snapshot.Quarantined
	return nil
}

// IsQuarantined reports the local data quarantine state.
func (s *Store) IsQuarantined() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quarantined
}

func cloneArtifact(artifact Artifact) Artifact {
	artifact.Value = bytes.Clone(artifact.Value)
	artifact.Limitations = slices.Clone(artifact.Limitations)
	if artifact.Confidence != nil {
		artifact.Confidence = new(*artifact.Confidence)
	}
	if artifact.Representation != nil {
		meta := *artifact.Representation
		meta.Limitations = slices.Clone(meta.Limitations)
		artifact.Representation = &meta
	}
	return artifact
}

package runtime

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
	ctxstore "github.com/LatentLink/quay/runtime/contextstore"
	"github.com/LatentLink/quay/runtime/diagnostics"
	"github.com/LatentLink/quay/runtime/kv"
	"github.com/LatentLink/quay/runtime/measure"
	"github.com/LatentLink/quay/runtime/memory"
	"github.com/LatentLink/quay/runtime/representation"
)

// Public facade aliases for session-local runtime state. External callers use
// the runtime facade without importing runtime implementation subpackages.
type (
	SessionRef        = sessionRef
	SessionSnapshot   = sessionSnapshot
	ContextEntry      = ctxstore.Entry
	ContextBudget     = ctxstore.Budget
	ContextAssembly   = ctxstore.Assembly
	MemoryArtifact    = memory.Artifact
	MemorySnapshot    = memory.Snapshot
	MemoryVisibility  = memory.Visibility
	MemoryKind        = memory.Kind
	KVCheckpoint      = kv.Checkpoint
	KVSessionSnapshot = kv.SessionSnapshot
	MeasurementReport = measure.Report
	Timebase          = measure.Timebase
	DiagnosticPolicy  = diagnostics.Policy
	DiagnosticReport  = diagnostics.Report
	DiagnosticSignal  = diagnostics.Signal
)

const (
	MemoryVisibilityAgent     = memory.VisibilityAgent
	MemoryVisibilityEvaluator = memory.VisibilityEvaluator
	MemoryKindMemory          = memory.KindMemory
	MemoryKindObservation     = memory.KindObservation
	MemoryKindEvidence        = memory.KindEvidence
	MemoryKindSharedPlan      = memory.KindSharedPlan
	MemoryKindContext         = memory.KindContext
	MemoryKindRepresentation  = memory.KindRepresentation
	MemoryKindProxyFeedback   = memory.KindProxyFeedback
	MemoryKindOtherAgent      = memory.KindOtherAgent

	ContextPolicyPrefixKeep    = ctxstore.PolicyPrefixKeep
	ContextPolicyMiddleDiscard = ctxstore.PolicyMiddleDiscard
	ContextPolicyPriority      = ctxstore.PolicyPriority

	RepresentationKindProxyFeedback   = representation.KindProxyFeedback
	RepresentationKindRepresentation  = representation.KindRepresentation
	RepresentationKindOtherAgentModel = representation.KindOtherAgentModel
)

type sessionRef struct {
	SessionID engine.SessionID
	Scope     string
}

type sessionKey struct {
	scope string
	id    engine.SessionID
}

type sessionSnapshot struct {
	Ref         SessionRef
	TakenAt     time.Time
	Context     []ContextEntry
	Memory      MemorySnapshot
	KV          KVSessionSnapshot
	Measurement MeasurementReport
}

// Session is a host-owned per-agent/per-session state container: context,
// memory artifacts, KV handles/checkpoints, measurement, and diagnostics. It
// is safe for concurrent use and never shares memory/context state with other
// sessions.
type Session struct {
	host    *Host
	ref     SessionRef
	mu      sync.Mutex
	context *ctxstore.Store
	memory  *memory.Store
	metrics *measure.Tracker
}

// OpenSession returns the existing session for ref or creates a new isolated
// session. SessionID must be non-empty; Scope optionally namespaces sessions
// owned by different adaptors/agents sharing a host.
func (h *Host) OpenSession(ctx context.Context, ref SessionRef) (*Session, error) {
	if err := engine.ContextError(ctx, "open_session"); err != nil {
		return nil, err
	}
	if ref.SessionID == "" {
		return nil, invalid("open_session", "session_id", "must not be empty")
	}
	if err := h.closedError("open_session"); err != nil {
		return nil, err
	}
	key := sessionKey{scope: ref.Scope, id: ref.SessionID}
	h.sessionsMu.Lock()
	defer h.sessionsMu.Unlock()
	if existing, ok := h.sessions[key]; ok {
		return existing, nil
	}
	session := &Session{
		host:    h,
		ref:     ref,
		context: ctxstore.NewStore(),
		memory:  memory.NewStore(h.now),
		metrics: measure.NewTracker(h.now, h.timebase),
	}
	h.sessions[key] = session
	return session, nil
}

func (s *Session) check(ctx context.Context, op string) error {
	if err := engine.ContextError(ctx, op); err != nil {
		return err
	}
	return s.host.closedError(op)
}

func (s *Session) kvKey() engine.SessionID {
	return engine.SessionID(strconv.Itoa(len(s.ref.Scope)) + ":" + s.ref.Scope + ":" + string(s.ref.SessionID))
}

// Ref returns the session reference.
func (s *Session) Ref() SessionRef { return s.ref }

// AppendContext appends one context entry to the session history.
func (s *Session) AppendContext(ctx context.Context, entry ContextEntry) error {
	if err := s.check(ctx, "append_context"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.context.Append(entry); err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "append_context", err.Error(), engine.WithCause(err))
	}
	return nil
}

// ContextEntries returns a snapshot copy of context entries.
func (s *Session) ContextEntries() []ContextEntry { return s.context.Entries() }

// AssembleContext assembles agent-visible context under budget. Zero policy or
// token limit inherits the host configuration.
func (s *Session) AssembleContext(ctx context.Context, budget ContextBudget) (ContextAssembly, error) {
	if err := s.check(ctx, "assemble_context"); err != nil {
		return ContextAssembly{}, err
	}
	budget = s.host.contextBudget(budget)
	assembly, err := s.context.Assemble(budget, s.host.now().UTC())
	if err != nil {
		return ContextAssembly{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "assemble_context", err.Error(), engine.WithCause(err))
	}
	return assembly, nil
}

// CompactContext truncates/compacts stored context under budget.
func (s *Session) CompactContext(ctx context.Context, budget ContextBudget) (ContextAssembly, error) {
	if err := s.check(ctx, "compact_context"); err != nil {
		return ContextAssembly{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	budget = s.host.contextBudget(budget)
	assembly, err := s.context.Compact(budget, s.host.now().UTC())
	if err != nil {
		return ContextAssembly{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "compact_context", err.Error(), engine.WithCause(err))
	}
	return assembly, nil
}

// ClearContext removes all session context entries.
func (s *Session) ClearContext() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.context.Clear()
}

// PutArtifact stores or versions one local memory/context/artifact record.
func (s *Session) PutArtifact(ctx context.Context, artifact MemoryArtifact) (MemoryArtifact, error) {
	if err := s.check(ctx, "put_artifact"); err != nil {
		return MemoryArtifact{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if artifact.Provenance.Source == "" {
		artifact.Provenance.Source = "runtime-local"
	}
	stored, err := s.memory.Write(artifact)
	if err != nil {
		return MemoryArtifact{}, mapMemoryError("put_artifact", err)
	}
	return stored, nil
}

// GetArtifact reads the current non-invalidated artifact without visibility
// filtering (runtime/audit/evaluator use). Agent-visible callers use
// GetAgentArtifact or ListAgentArtifacts.
func (s *Session) GetArtifact(ctx context.Context, key string) (MemoryArtifact, error) {
	if err := s.check(ctx, "get_artifact"); err != nil {
		return MemoryArtifact{}, err
	}
	artifact, err := s.memory.Read(key)
	if err != nil {
		return MemoryArtifact{}, mapMemoryError("get_artifact", err)
	}
	return artifact, nil
}

// GetAgentArtifact reads an agent-visible artifact; evaluator-only artifacts
// are reported as not found.
func (s *Session) GetAgentArtifact(ctx context.Context, key string) (MemoryArtifact, error) {
	if err := s.check(ctx, "get_agent_artifact"); err != nil {
		return MemoryArtifact{}, err
	}
	artifact, err := s.memory.Read(key)
	if err != nil {
		return MemoryArtifact{}, mapMemoryError("get_agent_artifact", err)
	}
	if artifact.Visibility != MemoryVisibilityAgent {
		return MemoryArtifact{}, mapMemoryError("get_agent_artifact", memory.ErrNotFound)
	}
	return artifact, nil
}

// InvalidateArtifact invalidates an artifact while retaining history for
// rollback.
func (s *Session) InvalidateArtifact(ctx context.Context, key string) error {
	if err := s.check(ctx, "invalidate_artifact"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.memory.Invalidate(key); err != nil {
		return mapMemoryError("invalidate_artifact", err)
	}
	return nil
}

// ListArtifacts returns all active artifacts sorted by key (including
// evaluator-only artifacts) for runtime/audit/evaluator use.
func (s *Session) ListArtifacts(ctx context.Context) ([]MemoryArtifact, error) {
	if err := s.check(ctx, "list_artifacts"); err != nil {
		return nil, err
	}
	return s.memory.List(), nil
}

// ListAgentArtifacts returns only agent-visible artifacts sorted by key.
func (s *Session) ListAgentArtifacts(ctx context.Context) ([]MemoryArtifact, error) {
	if err := s.check(ctx, "list_agent_artifacts"); err != nil {
		return nil, err
	}
	return s.memory.ListVisible(MemoryVisibilityAgent), nil
}

// Metrics returns session measurement counters and explicit timebase.
func (s *Session) Metrics(ctx context.Context) (MeasurementReport, error) {
	if err := s.check(ctx, "session_metrics"); err != nil {
		return MeasurementReport{}, err
	}
	return s.metrics.Report(s.ref.SessionID), nil
}

// RecordRestart records a restart lifecycle outcome for this session without
// adding an inference step.
func (s *Session) RecordRestart(ctx context.Context) error {
	if err := s.check(ctx, "record_restart"); err != nil {
		return err
	}
	if err := s.metrics.RecordRestart(s.ref.SessionID); err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "record_restart", err.Error(), engine.WithCause(err))
	}
	return nil
}

// Diagnostics runs deterministic local context-consistency checks. Signals
// include metadata for all visibilities and must be filtered by Visibility
// before agent-facing use.
func (s *Session) Diagnostics(ctx context.Context, policy DiagnosticPolicy) (DiagnosticReport, error) {
	if err := s.check(ctx, "session_diagnostics"); err != nil {
		return DiagnosticReport{}, err
	}
	report := s.metrics.Report(s.ref.SessionID)
	result, err := diagnostics.Check(s.ref.SessionID, report.TurnID,
		diagnostics.Input{Context: s.context.Entries(), Artifacts: s.memory.List()},
		policy, s.host.timebase, s.host.now().UTC())
	if err != nil {
		return DiagnosticReport{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "session_diagnostics", err.Error(), engine.WithCause(err))
	}
	return result, nil
}

// NewKVHandle allocates a KV handle owned by this session.
func (s *Session) NewKVHandle(ctx context.Context) (engine.KVHandle, error) {
	if err := s.check(ctx, "new_kv_handle"); err != nil {
		return "", err
	}
	handle, err := s.host.kvStore.NewHandle(s.kvKey())
	if err != nil {
		return "", mapKVError("new_kv_handle", err)
	}
	return handle, nil
}

// ValidateKVHandle checks that a non-empty handle belongs to this session.
func (s *Session) ValidateKVHandle(ctx context.Context, handle engine.KVHandle) error {
	if err := s.check(ctx, "validate_kv_handle"); err != nil {
		return err
	}
	if err := s.host.kvStore.ValidateHandle(s.kvKey(), handle); err != nil {
		return mapKVError("validate_kv_handle", err)
	}
	return nil
}

// SaveKVCheckpoint stores an opaque session-local KV checkpoint.
func (s *Session) SaveKVCheckpoint(ctx context.Context, data []byte) (KVCheckpoint, error) {
	if err := s.check(ctx, "save_kv_checkpoint"); err != nil {
		return KVCheckpoint{}, err
	}
	checkpoint, err := s.host.kvStore.SaveCheckpoint(s.kvKey(), data)
	if err != nil {
		return KVCheckpoint{}, mapKVError("save_kv_checkpoint", err)
	}
	return checkpoint, nil
}

// LoadKVCheckpoint loads one session-local KV checkpoint.
func (s *Session) LoadKVCheckpoint(ctx context.Context, id string) (KVCheckpoint, error) {
	if err := s.check(ctx, "load_kv_checkpoint"); err != nil {
		return KVCheckpoint{}, err
	}
	checkpoint, err := s.host.kvStore.LoadCheckpoint(s.kvKey(), id)
	if err != nil {
		return KVCheckpoint{}, mapKVError("load_kv_checkpoint", err)
	}
	return checkpoint, nil
}

// ListKVCheckpoints returns retained checkpoints for this session.
func (s *Session) ListKVCheckpoints(ctx context.Context) ([]KVCheckpoint, error) {
	if err := s.check(ctx, "list_kv_checkpoints"); err != nil {
		return nil, err
	}
	return s.host.kvStore.ListCheckpoints(s.kvKey()), nil
}

// QuarantineKVCheckpoints marks this session's KV checkpoints quarantined.
func (s *Session) QuarantineKVCheckpoints(ctx context.Context) error {
	if err := s.check(ctx, "quarantine_kv_checkpoints"); err != nil {
		return err
	}
	if err := s.host.kvStore.Quarantine(s.kvKey()); err != nil {
		return mapKVError("quarantine_kv_checkpoints", err)
	}
	return nil
}

// WipeKVCheckpoints removes handles and checkpoints for this session.
func (s *Session) WipeKVCheckpoints(ctx context.Context) error {
	if err := s.check(ctx, "wipe_kv_checkpoints"); err != nil {
		return err
	}
	if err := s.host.kvStore.Wipe(s.kvKey()); err != nil {
		return mapKVError("wipe_kv_checkpoints", err)
	}
	return nil
}

// Snapshot captures context, memory artifacts, KV state, and measurement for
// local export/rollback.
func (s *Session) Snapshot(ctx context.Context) (SessionSnapshot, error) {
	if err := s.check(ctx, "session_snapshot"); err != nil {
		return SessionSnapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return SessionSnapshot{
		Ref:         s.ref,
		TakenAt:     s.host.now().UTC(),
		Context:     s.context.Snapshot(),
		Memory:      s.memory.Snapshot(),
		KV:          s.host.kvStore.Snapshot(s.kvKey()),
		Measurement: s.metrics.Report(s.ref.SessionID),
	}, nil
}

// Rollback restores session context, memory, KV, and measurement from a
// snapshot created for this session ref.
func (s *Session) Rollback(ctx context.Context, snapshot SessionSnapshot) error {
	if err := s.check(ctx, "session_rollback"); err != nil {
		return err
	}
	if snapshot.Ref.SessionID != s.ref.SessionID || snapshot.Ref.Scope != s.ref.Scope {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "session_rollback",
			"snapshot session reference does not match target session")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.memory.IsQuarantined() && !snapshot.Memory.Quarantined {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "session_rollback",
			"rollback cannot clear an active memory quarantine; wipe first")
	}
	if s.host.kvStore.IsQuarantined(s.kvKey()) && !snapshot.KV.Quarantined {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "session_rollback",
			"rollback cannot clear an active KV quarantine; wipe first")
	}
	if err := s.context.Restore(snapshot.Context); err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "session_rollback", err.Error(), engine.WithCause(err))
	}
	if err := s.memory.Restore(snapshot.Memory); err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "session_rollback", err.Error(), engine.WithCause(err))
	}
	if err := s.host.kvStore.Restore(s.kvKey(), snapshot.KV); err != nil {
		return mapKVError("session_rollback", err)
	}
	s.metrics.Restore(map[engine.SessionID]MeasurementReport{
		s.ref.SessionID: snapshot.Measurement,
	})
	return nil
}

// Quarantine marks local session memory/context/KV data quarantined and tainted.
// It does not stop inference or enforce egress containment (M4).
func (s *Session) Quarantine(ctx context.Context) error {
	if err := s.check(ctx, "session_quarantine"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.context.Quarantine()
	s.memory.Quarantine()
	if err := s.host.kvStore.Quarantine(s.kvKey()); err != nil {
		return mapKVError("session_quarantine", err)
	}
	return nil
}

// Wipe clears session context, memory artifacts, KV state, and measurement.
func (s *Session) Wipe(ctx context.Context) error {
	if err := s.check(ctx, "session_wipe"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.context.Clear()
	s.memory.Wipe()
	if err := s.host.kvStore.Wipe(s.kvKey()); err != nil {
		return mapKVError("session_wipe", err)
	}
	s.metrics.Reset(s.ref.SessionID)
	return nil
}

func (h *Host) contextBudget(budget ContextBudget) ContextBudget {
	if budget.Policy == "" {
		budget.Policy = h.config.TruncationPolicy
	}
	if budget.TokenLimit == 0 && h.config.ContextWindowPerSlot > 0 {
		budget.TokenLimit = h.config.ContextWindowPerSlot
	}
	return budget
}

func mapMemoryError(op string, err error) error {
	switch {
	case errors.Is(err, memory.ErrNotFound):
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, op, err.Error(), engine.WithCause(err))
	case errors.Is(err, memory.ErrQuarantined):
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op, err.Error(), engine.WithCause(err))
	default:
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, op, err.Error(), engine.WithCause(err))
	}
}

func mapKVError(op string, err error) error {
	switch {
	case errors.Is(err, kv.ErrNotFound):
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, op, err.Error(), engine.WithCause(err))
	case errors.Is(err, kv.ErrQuarantined):
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op, err.Error(), engine.WithCause(err))
	case errors.Is(err, kv.ErrHandleMismatch):
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, op, err.Error(), engine.WithCause(err))
	default:
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, op, err.Error(), engine.WithCause(err))
	}
}

// Timebase returns the host's explicit measurement timebase.
func (h *Host) Timebase() Timebase { return h.timebase }

// Now returns the host's current UTC timestamp.
func (h *Host) Now() time.Time { return h.now().UTC() }

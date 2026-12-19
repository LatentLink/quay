package runtime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/containment"
	ctxstore "github.com/LatentLink/quay/runtime/contextstore"
	"github.com/LatentLink/quay/runtime/control"
	"github.com/LatentLink/quay/runtime/diagnostics"
	"github.com/LatentLink/quay/runtime/kv"
	"github.com/LatentLink/quay/runtime/measure"
	"github.com/LatentLink/quay/runtime/memory"
	"github.com/LatentLink/quay/runtime/representation"
)

// Public facade aliases for session-local runtime state. External callers use
// the runtime facade without importing runtime implementation subpackages.
type (
	SessionRef          = sessionRef
	SessionSnapshot     = sessionSnapshot
	ContextEntry        = ctxstore.Entry
	ContextBudget       = ctxstore.Budget
	ContextAssembly     = ctxstore.Assembly
	MemoryArtifact      = memory.Artifact
	MemorySnapshot      = memory.Snapshot
	MemoryVisibility    = memory.Visibility
	MemoryKind          = memory.Kind
	KVCheckpoint        = kv.Checkpoint
	KVSessionSnapshot   = kv.SessionSnapshot
	MeasurementReport   = measure.Report
	Timebase            = measure.Timebase
	DiagnosticPolicy    = diagnostics.Policy
	DiagnosticReport    = diagnostics.Report
	DiagnosticSignal    = diagnostics.Signal
	ControlMessage      = control.Message
	ControlResult       = control.Result
	ControlKind         = control.Kind
	ControlOutcome      = control.Outcome
	ControlRole         = control.RoleVersion
	ControlTarget       = control.TargetVersion
	ControlExpectation  = control.Expectation
	ControlInvariance   = control.Invariance
	ControlMission      = control.MissionContext
	ControlEvent        = control.Event
	ControlSnapshot     = control.Snapshot
	ContainmentState    = containment.State
	ContainmentAction   = containment.Action
	ContainmentEvent    = containment.Event
	ContainmentSnapshot = containment.Snapshot
	FailureSignal       = containment.FailureSignal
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

	ControlKindExpectation    = control.KindExpectation
	ControlKindInvariance     = control.KindInvariance
	ControlKindRoleUpdate     = control.KindRoleUpdate
	ControlKindControlTarget  = control.KindControlTarget
	ControlKindIntervention   = control.KindIntervention
	ControlKindFallback       = control.KindFallback
	ControlKindAbort          = control.KindAbort
	ControlKindMissionContext = control.KindMissionContext

	ControlOutcomeApplied     = control.OutcomeApplied
	ControlOutcomeRecorded    = control.OutcomeRecorded
	ControlOutcomeRefused     = control.OutcomeRefused
	ControlOutcomeUnsupported = control.OutcomeUnsupported

	ContainmentStateActive      = containment.StateActive
	ContainmentStateContained   = containment.StateContained
	ContainmentStateStopped     = containment.StateStopped
	ContainmentStateFallback    = containment.StateFallback
	ContainmentStateQuarantined = containment.StateQuarantined

	ContainmentActionContain       = containment.ActionContain
	ContainmentActionStop          = containment.ActionStop
	ContainmentActionCancel        = containment.ActionCancel
	ContainmentActionFallback      = containment.ActionFallback
	ContainmentActionAbort         = containment.ActionAbort
	ContainmentActionOverride      = containment.ActionOverride
	ContainmentActionQuarantine    = containment.ActionQuarantine
	ContainmentActionRelease       = containment.ActionRelease
	ContainmentActionRecover       = containment.ActionRecover
	ContainmentActionFailureSignal = containment.ActionFailureSignal
)

type sessionRef struct {
	SessionID engine.SessionID
	Scope     string
}

type sessionKey struct {
	scope string
	id    engine.SessionID
}

type scopeContainment struct {
	scope      string
	reason     string
	provenance engine.Provenance
	since      time.Time
}

type sessionSnapshot struct {
	Ref         SessionRef
	TakenAt     time.Time
	Context     []ContextEntry
	Memory      MemorySnapshot
	KV          KVSessionSnapshot
	Measurement MeasurementReport
	Control     ControlSnapshot
	Containment ContainmentSnapshot
}

// Session is a host-owned per-agent/per-session state container: context,
// memory artifacts, KV handles/checkpoints, measurement, and diagnostics. It
// is safe for concurrent use and never shares memory/context state with other
// sessions.
type Session struct {
	host         *Host
	ref          SessionRef
	mu           sync.Mutex
	context      *ctxstore.Store
	memory       *memory.Store
	metrics      *measure.Tracker
	control      *control.State
	containment  *containment.Controller
	activeMu     sync.Mutex
	active       map[uint64]activeWork
	activeModels map[engine.ModelID]int
	activeSeq    uint64
	modelMu      sync.RWMutex
	modelID      engine.ModelID
	activityMu   sync.Mutex
	lastActivity time.Time
}

type activeWork struct {
	cancel        context.CancelFunc
	cancelAdapter func(context.Context) error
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
	h.sessionOpsMu.Lock()
	defer h.sessionOpsMu.Unlock()
	if err := h.closedError("open_session"); err != nil {
		return nil, err
	}
	h.sessionsMu.Lock()
	if existing, ok := h.sessions[key]; ok {
		existing.touch()
		h.sessionsMu.Unlock()
		return existing, nil
	}
	h.sessionsMu.Unlock()
	if err := h.makeRoomForSession(ctx, ref.Scope); err != nil {
		return nil, err
	}
	h.sessionsMu.Lock()
	defer h.sessionsMu.Unlock()
	if existing, ok := h.sessions[key]; ok {
		existing.touch()
		return existing, nil
	}
	contextStore := ctxstore.NewStore()
	contextStore.SetMaxBytes(h.config.MaxContextBytes)
	memoryStore := memory.NewStore(h.now)
	memoryStore.SetMaxBytes(h.config.MaxArtifactBytes)
	session := &Session{
		host:         h,
		ref:          ref,
		context:      contextStore,
		memory:       memoryStore,
		metrics:      measure.NewTracker(h.now, h.timebase),
		control:      control.NewState(h.now),
		containment:  containment.NewController(h.now, h.config.ContainmentMaxEvents),
		active:       make(map[uint64]activeWork),
		activeModels: make(map[engine.ModelID]int),
		lastActivity: h.now().UTC(),
	}
	if latch, ok := h.scopeContainment[ref.Scope]; ok {
		_, _ = session.containment.Apply(containment.ActionContain, ref.SessionID, latch.reason, latch.provenance,
			map[string]any{"scope": ref.Scope, "scope_containment": true})
	}
	h.sessions[key] = session
	return session, nil
}

func (s *Session) check(ctx context.Context, op string) error {
	if err := engine.ContextError(ctx, op); err != nil {
		return err
	}
	if err := s.host.closedError(op); err != nil {
		return err
	}
	s.touch()
	return nil
}

func (s *Session) ensureOperational(ctx context.Context, op string) error {
	if err := s.check(ctx, op); err != nil {
		return err
	}
	if latch, contained := s.host.scopeContained(s.ref.Scope); contained {
		return engine.NewError(engine.ErrUnavailable, engine.CodeContained, op,
			fmt.Sprintf("agent scope %q is contained: %s", s.ref.Scope, latch.reason),
			engine.WithDetail("scope", s.ref.Scope))
	}
	state := s.containment.State()
	if state != containment.StateActive {
		return engine.NewError(engine.ErrUnavailable, engine.CodeContained, op,
			fmt.Sprintf("session is %s", state), engine.WithDetail("containment_state", string(state)))
	}
	if evidence, applied := s.host.TrustEvidenceForScope(s.ref.Scope); applied &&
		(evidence.Quarantined || (evidence.CredentialStatus != "" && evidence.CredentialStatus != "valid")) {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op,
			"trust evidence is quarantined or credential status is not valid",
			engine.WithDetail("credential_status", evidence.CredentialStatus))
	}
	return nil
}

func (s *Session) beginActive(ctx context.Context, modelID engine.ModelID, cancelAdapter func(context.Context) error) (context.Context, func(), error) {
	activeCtx, cancel := context.WithCancel(ctx)
	s.activeMu.Lock()
	s.touch()
	if latch, contained := s.host.scopeContained(s.ref.Scope); contained {
		s.activeMu.Unlock()
		cancel()
		return activeCtx, func() {}, engine.NewError(engine.ErrUnavailable, engine.CodeContained, "begin_active",
			fmt.Sprintf("agent scope %q is contained: %s", s.ref.Scope, latch.reason), engine.WithDetail("scope", s.ref.Scope))
	}
	if state := s.containment.State(); state != containment.StateActive {
		s.activeMu.Unlock()
		cancel()
		return activeCtx, func() {}, engine.NewError(engine.ErrUnavailable, engine.CodeContained, "begin_active",
			fmt.Sprintf("session is %s", state), engine.WithDetail("containment_state", string(state)))
	}
	s.activeSeq++
	id := s.activeSeq
	s.active[id] = activeWork{cancel: cancel, cancelAdapter: cancelAdapter}
	if modelID != "" {
		s.activeModels[modelID]++
	}
	s.activeMu.Unlock()
	finish := func() {
		s.activeMu.Lock()
		delete(s.active, id)
		if modelID != "" {
			if s.activeModels[modelID] <= 1 {
				delete(s.activeModels, modelID)
			} else {
				s.activeModels[modelID]--
			}
		}
		s.activeMu.Unlock()
		cancel()
	}
	return activeCtx, finish, nil
}

func (s *Session) bindModel(id engine.ModelID) {
	if id == "" {
		return
	}
	s.modelMu.Lock()
	s.modelID = id
	s.modelMu.Unlock()
}

func (s *Session) bindModelIfUnset(id engine.ModelID) {
	if id == "" {
		return
	}
	s.modelMu.Lock()
	if s.modelID == "" {
		s.modelID = id
	}
	s.modelMu.Unlock()
}

func (s *Session) boundModel() engine.ModelID {
	s.modelMu.RLock()
	defer s.modelMu.RUnlock()
	return s.modelID
}

func (s *Session) usesModel(modelID engine.ModelID) bool {
	if s.boundModel() == modelID {
		return true
	}
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	return s.activeModels[modelID] > 0
}

func (s *Session) checkModelBinding(op string, modelID engine.ModelID) error {
	if modelID == "" {
		return nil
	}
	if bound := s.boundModel(); bound != "" && bound != modelID {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, op,
			fmt.Sprintf("session is bound to model %q and cannot use model %q without explicit rebind", bound, modelID),
			engine.WithDetail("bound_model_id", string(bound)), engine.WithDetail("requested_model_id", string(modelID)))
	}
	return nil
}

func (s *Session) cancelActive(ctx context.Context) error {
	s.activeMu.Lock()
	works := make([]activeWork, 0, len(s.active))
	for _, work := range s.active {
		works = append(works, work)
	}
	clear(s.active)
	s.activeMu.Unlock()
	var errs []error
	for _, work := range works {
		work.cancel()
		if work.cancelAdapter == nil {
			continue
		}
		if err := s.cancelAdapter(ctx, work.cancelAdapter); err != nil && !engine.HasCode(err, engine.CodeNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Session) cancelAdapter(ctx context.Context, cancelAdapter func(context.Context) error) error {
	timeout := s.host.config.AdapterCancelTimeout
	base := context.WithoutCancel(ctx)
	if timeout <= 0 {
		return cancelAdapter(base)
	}
	callCtx, cancel := context.WithTimeout(base, timeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- cancelAdapter(callCtx) }()
	select {
	case err := <-done:
		return err
	case <-callCtx.Done():
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "cancel_adapter",
			fmt.Sprintf("adapter cancel did not complete within %s", timeout),
			engine.WithCause(callCtx.Err()))
	}
}

func (s *Session) activeCount() int {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	return len(s.active)
}

func (s *Session) kvKey() engine.SessionID {
	return engine.SessionID(strconv.Itoa(len(s.ref.Scope)) + ":" + s.ref.Scope + ":" + string(s.ref.SessionID))
}

// Ref returns the session reference.
func (s *Session) Ref() SessionRef { return s.ref }

// AppendContext appends one context entry to the session history.
func (s *Session) AppendContext(ctx context.Context, entry ContextEntry) error {
	if err := s.ensureOperational(ctx, "append_context"); err != nil {
		return err
	}
	entry = s.host.redactContextEntry(entry)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.context.Append(entry); err != nil {
		if errors.Is(err, ctxstore.ErrQuota) {
			return engine.NewError(engine.ErrCapacity, engine.CodeCapacity, "append_context", err.Error(), engine.WithCause(err))
		}
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "append_context", err.Error(), engine.WithCause(err))
	}
	return nil
}

// ContextEntries returns redacted snapshot copies of all context entries
// (including evaluator-only entries) for evaluator/audit use. Agent-facing
// callers use AgentContextEntries.
func (s *Session) ContextEntries() []ContextEntry {
	entries := s.context.Entries()
	for i := range entries {
		entries[i] = s.host.redactContextEntry(entries[i])
	}
	return entries
}

// AgentContextEntries returns redacted context entries visible to agents only.
func (s *Session) AgentContextEntries() []ContextEntry {
	entries := s.context.Entries()
	result := make([]ContextEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Visibility != "" && entry.Visibility != "agent" {
			continue
		}
		result = append(result, s.host.redactContextEntry(entry))
	}
	return result
}

// AssembleContext assembles agent-visible context under budget. Zero policy or
// token limit inherits the host configuration.
func (s *Session) AssembleContext(ctx context.Context, budget ContextBudget) (ContextAssembly, error) {
	if err := s.ensureOperational(ctx, "assemble_context"); err != nil {
		return ContextAssembly{}, err
	}
	budget = s.host.contextBudget(budget)
	assembly, err := s.context.Assemble(budget, s.host.now().UTC())
	if err != nil {
		return ContextAssembly{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "assemble_context", err.Error(), engine.WithCause(err))
	}
	assembly = s.host.redactContextAssembly(assembly)
	return assembly, nil
}

// AssembleContextWithRefs assembles agent-visible context plus agent-visible
// memory artifacts whose ContextRef matches one of refs. ContextRefs also match
// context entry keys; unmatched refs are returned explicitly rather than
// silently ignored. Evaluator-only entries/artifacts are always excluded.
func (s *Session) AssembleContextWithRefs(ctx context.Context, budget ContextBudget, refs []engine.ContextRef) (ContextAssembly, []engine.ContextRef, error) {
	if err := s.ensureOperational(ctx, "assemble_context"); err != nil {
		return ContextAssembly{}, nil, err
	}
	budget = s.host.contextBudget(budget)
	entries := s.context.Entries()
	matched := make(map[string]bool, len(refs))
	for _, ref := range refs {
		for _, entry := range entries {
			if entry.Key == string(ref) && (entry.Visibility == "" || entry.Visibility == "agent") {
				matched[string(ref)] = true
				break
			}
		}
	}
	excludedConflictOrPartial := 0
	var artifactEntries []ContextEntry
	if len(refs) > 0 {
		for _, artifact := range s.memory.ListVisible(MemoryVisibilityAgent) {
			if artifact.ContextRef == "" {
				continue
			}
			refMatched := false
			for _, ref := range refs {
				if artifact.ContextRef == string(ref) {
					refMatched = true
					matched[string(ref)] = true
				}
			}
			if !refMatched {
				continue
			}
			if len(artifact.Value) == 0 || artifact.Conflict || artifact.Partial {
				excludedConflictOrPartial++
				continue
			}
			artifactEntries = append(artifactEntries, contextEntryFromArtifact(artifact))
		}
	}
	if len(artifactEntries) > 0 {
		// Explicitly referenced artifacts prioritize ahead of ordinary history
		// so prefix_keep truncation drops older unrequested entries first.
		entries = append(artifactEntries, entries...)
	}
	var unresolved []engine.ContextRef
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if matched[string(ref)] || seen[string(ref)] {
			continue
		}
		seen[string(ref)] = true
		unresolved = append(unresolved, ref)
	}
	slices.Sort(unresolved)
	assembly, err := ctxstore.Assemble(entries, budget, s.host.now().UTC())
	if err != nil {
		return ContextAssembly{}, nil, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "assemble_context", err.Error(), engine.WithCause(err))
	}
	if excludedConflictOrPartial > 0 {
		assembly.Degradation = append(assembly.Degradation, engine.DegradationRecord{
			Policy: "context_ref_filter", KeptTokens: assembly.KeptTokens,
			Clamps: []string{"conflicting_or_partial_artifact_excluded"},
			Reason: "conflicting/partial/empty artifact excluded from automatic context",
		})
	}
	return s.host.redactContextAssembly(assembly), unresolved, nil
}

func contextEntryFromArtifact(artifact MemoryArtifact) ContextEntry {
	confidence := artifact.Confidence
	return ContextEntry{
		Key: artifact.Key, Role: "user",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: string(artifact.Value)}},
		Provenance: artifact.Provenance, Confidence: confidence,
		Visibility: "agent", ObservedAt: artifact.ObservedAt, Freshness: artifact.Freshness,
		ExpiresAt: artifact.ExpiresAt, Tainted: artifact.Tainted, Unauthorized: artifact.Unauthorized,
		Conflict: artifact.Conflict, Partial: artifact.Partial,
		SourcePeer: artifact.SourcePeer, ProvenanceVerified: artifact.ProvenanceVerified,
	}
}

// CompactContext truncates/compacts stored context under budget.
func (s *Session) CompactContext(ctx context.Context, budget ContextBudget) (ContextAssembly, error) {
	return s.compactContext(ctx, budget, false)
}

// CompactAgentContext compacts only agent-visible context, preserving
// evaluator-only entries unchanged for the agent-facing view.
func (s *Session) CompactAgentContext(ctx context.Context, budget ContextBudget) (ContextAssembly, error) {
	return s.compactContext(ctx, budget, true)
}

func (s *Session) compactContext(ctx context.Context, budget ContextBudget, agentOnly bool) (ContextAssembly, error) {
	if err := s.ensureOperational(ctx, "compact_context"); err != nil {
		return ContextAssembly{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	budget = s.host.contextBudget(budget)
	var assembly ContextAssembly
	var err error
	if agentOnly {
		assembly, err = s.context.CompactAgent(budget, s.host.now().UTC())
	} else {
		assembly, err = s.context.Compact(budget, s.host.now().UTC())
	}
	if err != nil {
		return ContextAssembly{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "compact_context", err.Error(), engine.WithCause(err))
	}
	assembly = s.host.redactContextAssembly(assembly)
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "context_compacted", Severity: "info", Visibility: TelemetryVisibilityAgent,
		Payload: map[string]any{
			"kept_tokens": assembly.KeptTokens, "discarded_tokens": assembly.DiscardedTokens,
			"filtered_tokens": assembly.FilteredTokens, "estimated": assembly.EstimatedTokenCounts,
			"degradation_count": len(assembly.Degradation),
		},
	})
	return assembly, nil
}

// ClearContext removes all session context entries.
func (s *Session) ClearContext() {
	s.mu.Lock()
	s.context.Clear()
	s.mu.Unlock()
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "context_cleared", Severity: "info", Visibility: TelemetryVisibilityAgent,
	})
}

// ClearAgentContext removes only agent-visible context entries, preserving
// evaluator-only entries for audit/evaluation callers.
func (s *Session) ClearAgentContext() {
	s.mu.Lock()
	s.context.ClearAgent()
	s.mu.Unlock()
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "context_cleared", Severity: "info", Visibility: TelemetryVisibilityAgent,
	})
}

// PutArtifact stores or versions one local memory/context/artifact record.
func (s *Session) PutArtifact(ctx context.Context, artifact MemoryArtifact) (MemoryArtifact, error) {
	if err := s.ensureOperational(ctx, "put_artifact"); err != nil {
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
	return s.host.redactMemoryArtifact(stored), nil
}

// GetArtifact reads the current non-invalidated artifact without visibility
// filtering (runtime/audit/evaluator use). Agent-visible callers use
// GetAgentArtifact or ListAgentArtifacts.
func (s *Session) GetArtifact(ctx context.Context, key string) (MemoryArtifact, error) {
	if err := s.ensureOperational(ctx, "get_artifact"); err != nil {
		return MemoryArtifact{}, err
	}
	artifact, err := s.memory.Read(key)
	if err != nil {
		return MemoryArtifact{}, mapMemoryError("get_artifact", err)
	}
	return s.host.redactMemoryArtifact(artifact), nil
}

// GetAgentArtifact reads an agent-visible artifact; evaluator-only artifacts
// are reported as not found.
func (s *Session) GetAgentArtifact(ctx context.Context, key string) (MemoryArtifact, error) {
	if err := s.ensureOperational(ctx, "get_agent_artifact"); err != nil {
		return MemoryArtifact{}, err
	}
	artifact, err := s.memory.Read(key)
	if err != nil {
		return MemoryArtifact{}, mapMemoryError("get_agent_artifact", err)
	}
	if artifact.Visibility != MemoryVisibilityAgent {
		return MemoryArtifact{}, mapMemoryError("get_agent_artifact", memory.ErrNotFound)
	}
	return s.host.redactMemoryArtifact(artifact), nil
}

// InvalidateArtifact invalidates an artifact while retaining history for
// rollback.
func (s *Session) InvalidateArtifact(ctx context.Context, key string) error {
	if err := s.ensureOperational(ctx, "invalidate_artifact"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.memory.Invalidate(key); err != nil {
		return mapMemoryError("invalidate_artifact", err)
	}
	return nil
}

// InvalidateArtifact invalidates an artifact while retaining history for
// rollback.
// (InvalidateAgentArtifact below restricts agent-facing callers to agent-visible artifacts.)

// InvalidateAgentArtifact invalidates only an agent-visible artifact; missing
// or evaluator-only keys return NotFound without an existence oracle.
func (s *Session) InvalidateAgentArtifact(ctx context.Context, key string) error {
	if err := s.ensureOperational(ctx, "invalidate_artifact"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	artifact, err := s.memory.Read(key)
	if err != nil || artifact.Visibility != MemoryVisibilityAgent {
		return mapMemoryError("invalidate_artifact", memory.ErrNotFound)
	}
	if err := s.memory.Invalidate(key); err != nil {
		return mapMemoryError("invalidate_artifact", err)
	}
	return nil
}

// ResolveArtifactConflict explicitly clears a sticky cross-source conflict
// marker after the caller has reconciled the artifact with a reason/provenance;
// it preserves value and version history and does not decide truth/fusion
// policy.
func (s *Session) ResolveArtifactConflict(ctx context.Context, key, reason string, provenance engine.Provenance) error {
	if err := s.ensureOperational(ctx, "resolve_artifact_conflict"); err != nil {
		return err
	}
	reason = strings.TrimSpace(s.host.redactString(reason))
	if reason == "" {
		return invalid("resolve_artifact_conflict", "reason", "must not be empty")
	}
	provenance = s.host.redactProvenance(provenance)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.memory.ResolveConflict(key); err != nil {
		return mapMemoryError("resolve_artifact_conflict", err)
	}
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "artifact_conflict_resolved", Severity: "info", Visibility: TelemetryVisibilityEvaluator,
		Provenance: provenance,
		Payload:    map[string]any{"key": s.host.redactString(key), "reason": reason},
	})
	return nil
}

// ResolveAgentArtifactConflict resolves a conflict only on an agent-visible
// artifact; evaluator-only/missing keys return NotFound without an oracle.
func (s *Session) ResolveAgentArtifactConflict(ctx context.Context, key, reason string, provenance engine.Provenance) error {
	if err := s.ensureOperational(ctx, "resolve_artifact_conflict"); err != nil {
		return err
	}
	s.mu.Lock()
	artifact, err := s.memory.Read(key)
	visible := err == nil && artifact.Visibility == MemoryVisibilityAgent
	s.mu.Unlock()
	if !visible {
		return mapMemoryError("resolve_artifact_conflict", memory.ErrNotFound)
	}
	return s.ResolveArtifactConflict(ctx, key, reason, provenance)
}

// ListArtifacts returns all active artifacts sorted by key (including
// evaluator-only artifacts) for runtime/audit/evaluator use.
func (s *Session) ListArtifacts(ctx context.Context) ([]MemoryArtifact, error) {
	if err := s.ensureOperational(ctx, "list_artifacts"); err != nil {
		return nil, err
	}
	artifacts := s.memory.List()
	for i := range artifacts {
		artifacts[i] = s.host.redactMemoryArtifact(artifacts[i])
	}
	return artifacts, nil
}

// ListAgentArtifacts returns only agent-visible artifacts sorted by key.
func (s *Session) ListAgentArtifacts(ctx context.Context) ([]MemoryArtifact, error) {
	if err := s.ensureOperational(ctx, "list_agent_artifacts"); err != nil {
		return nil, err
	}
	artifacts := s.memory.ListVisible(MemoryVisibilityAgent)
	for i := range artifacts {
		artifacts[i] = s.host.redactMemoryArtifact(artifacts[i])
	}
	return artifacts, nil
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
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "session_restarted", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Payload: map[string]any{"outcome": "restarted"},
	})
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
	contextEntries := s.ContextEntries()
	artifacts := s.memory.List()
	for i := range artifacts {
		artifacts[i] = s.host.redactMemoryArtifact(artifacts[i])
	}
	result, err := diagnostics.Check(s.ref.SessionID, report.TurnID,
		diagnostics.Input{Context: contextEntries, Artifacts: artifacts},
		policy, s.host.timebase, s.host.now().UTC())
	if err != nil {
		return DiagnosticReport{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "session_diagnostics", err.Error(), engine.WithCause(err))
	}
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "context_diagnostics", Severity: "info", Visibility: TelemetryVisibilityEvaluator,
		Payload: map[string]any{
			"stale": result.Flags.Stale, "conflicting": result.Flags.Conflicting,
			"incomplete": result.Flags.Incomplete, "tainted": result.Flags.Tainted,
			"unauthorized": result.Flags.Unauthorized, "unverified": result.Flags.Unverified,
			"signal_count": len(result.Signals),
		},
	})
	return result, nil
}

// NewKVHandle allocates a KV handle owned by this session.
func (s *Session) NewKVHandle(ctx context.Context) (engine.KVHandle, error) {
	if err := s.ensureOperational(ctx, "new_kv_handle"); err != nil {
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
	if err := s.ensureOperational(ctx, "validate_kv_handle"); err != nil {
		return err
	}
	if err := s.host.kvStore.ValidateHandle(s.kvKey(), handle); err != nil {
		return mapKVError("validate_kv_handle", err)
	}
	return nil
}

// SaveKVCheckpoint stores an opaque session-local KV checkpoint.
func (s *Session) SaveKVCheckpoint(ctx context.Context, data []byte) (KVCheckpoint, error) {
	if err := s.ensureOperational(ctx, "save_kv_checkpoint"); err != nil {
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
	if err := s.ensureOperational(ctx, "load_kv_checkpoint"); err != nil {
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
	if err := s.ensureOperational(ctx, "list_kv_checkpoints"); err != nil {
		return nil, err
	}
	return s.host.kvStore.ListCheckpoints(s.kvKey()), nil
}

// QuarantineKVCheckpoints marks this session's KV checkpoints quarantined.
func (s *Session) QuarantineKVCheckpoints(ctx context.Context) error {
	if err := s.ensureOperational(ctx, "quarantine_kv_checkpoints"); err != nil {
		return err
	}
	if err := s.host.kvStore.Quarantine(s.kvKey()); err != nil {
		return mapKVError("quarantine_kv_checkpoints", err)
	}
	return nil
}

// WipeKVCheckpoints removes handles and checkpoints for this session.
func (s *Session) WipeKVCheckpoints(ctx context.Context) error {
	if err := s.ensureOperational(ctx, "wipe_kv_checkpoints"); err != nil {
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
		Control:     s.control.Snapshot(),
		Containment: s.containment.Snapshot(),
	}, nil
}

// RedactedSnapshot returns a copy of Snapshot with text fields redacted for
// external export. It is not a rollback input; use Snapshot/Rollback for
// lossless local restore. KV checkpoint payloads remain opaque engine bytes and
// are not string-redacted.
func (s *Session) RedactedSnapshot(ctx context.Context) (SessionSnapshot, error) {
	snapshot, err := s.Snapshot(ctx)
	if err != nil {
		return SessionSnapshot{}, err
	}
	return s.host.redactSessionSnapshot(snapshot), nil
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
	if s.context.IsQuarantined() {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "session_rollback",
			"rollback cannot clear an active context quarantine; wipe first")
	}
	if s.memory.IsQuarantined() && !snapshot.Memory.Quarantined {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "session_rollback",
			"rollback cannot clear an active memory quarantine; wipe first")
	}
	if s.host.kvStore.IsQuarantined(s.kvKey()) && !snapshot.KV.Quarantined {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "session_rollback",
			"rollback cannot clear an active KV quarantine; wipe first")
	}
	if s.containment.State() != snapshot.Containment.State {
		return engine.NewError(engine.ErrUnavailable, engine.CodeContained, "session_rollback",
			"rollback cannot change active containment state; recover or wipe first")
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
	if err := s.control.Restore(snapshot.Control); err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "session_rollback", err.Error(), engine.WithCause(err))
	}
	if err := s.containment.Restore(snapshot.Containment); err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "session_rollback", err.Error(), engine.WithCause(err))
	}
	return nil
}

// Quarantine marks local session memory/context/KV data quarantined and tainted.
// It does not stop inference or change containment/egress state; use
// QuarantineSession for full containment/quarantine.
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
	if err := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.context.Wipe()
		s.memory.Wipe()
		if err := s.host.kvStore.Wipe(s.kvKey()); err != nil {
			return mapKVError("session_wipe", err)
		}
		s.metrics.Reset(s.ref.SessionID)
		s.host.accountant.ResetSession(s.ref.SessionID, s.ref.Scope)
		return nil
	}(); err != nil {
		return err
	}
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "session_reset", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Payload: map[string]any{"op": "wipe"},
	})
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
	case errors.Is(err, memory.ErrQuota):
		return engine.NewError(engine.ErrCapacity, engine.CodeCapacity, op, err.Error(), engine.WithCause(err))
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
	case errors.Is(err, kv.ErrCheckpointTooLarge):
		return engine.NewError(engine.ErrCapacity, engine.CodeCapacity, op, err.Error(), engine.WithCause(err))
	default:
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, op, err.Error(), engine.WithCause(err))
	}
}

// Timebase returns the host's explicit measurement timebase.
func (h *Host) Timebase() Timebase { return h.timebase }

// Now returns the host's current UTC timestamp.
func (h *Host) Now() time.Time { return h.now().UTC() }

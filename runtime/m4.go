package runtime

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/containment"
	"github.com/LatentLink/quay/runtime/control"
	"github.com/LatentLink/quay/runtime/security"
	"github.com/LatentLink/quay/runtime/telemetry"
)

// Public facade aliases for M4 control/containment/telemetry/security types.
type (
	TelemetryEvent  = telemetry.Event
	TelemetryFilter = telemetry.Filter
	TelemetryHub    = telemetry.Hub
	TrustEvidence   = security.TrustEvidence
	TrustSignal     = security.TrustSignal
	SecretBoundary  = security.SecretBoundary
	Redactor        = security.Redactor
)

const (
	TelemetryVisibilityAgent     = telemetry.VisibilityAgent
	TelemetryVisibilityEvaluator = telemetry.VisibilityEvaluator
	TelemetrySourceRuntime       = telemetry.SourceRuntime
	TelemetrySourceEndpoint      = telemetry.SourceEndpoint

	TrustSignalQuarantine       = security.TrustSignalQuarantine
	TrustSignalRevocation       = security.TrustSignalRevocation
	TrustSignalCredentialStatus = security.TrustSignalCredentialStatus
	TrustSignalIdentity         = security.TrustSignalIdentity
	TrustSignalAttestation      = security.TrustSignalAttestation
)

// ExternalProvenance records externally supplied perturbation/attack/prompt/
// control/human-influence metadata. Quay records it; it does not inject,
// detect, or own metric definitions/ground truth.
type ExternalProvenance struct {
	Kind        string
	Source      string
	Fingerprint string
	Confidence  *float64
	Notes       string
	ObservedAt  time.Time
	Visibility  string
	Provenance  engine.Provenance
}

// GuaranteeMetadata is machine-readable runtime/model capability and guarantee
// metadata for controller/coordination guarantee contracts. It records
// capabilities/limitations rather than deciding policy.
type GuaranteeMetadata struct {
	RuntimeVersion          string
	Environment             string
	Timebase                Timebase
	ParallelSlots           int
	ContextWindowPerSlot    int
	EffectiveContextTokens  int
	TruncationPolicy        string
	PromptCacheMode         engine.PromptCacheMode
	KVCheckpointPersistence string
	KVCheckpointRetention   int
	TelemetryRetention      int
	Model                   engine.ModelDescriptor
	ControlHooks            []string
	Isolation               []string
	Limitations             []string
	ResourceEnvelope        []engine.ResourceBudget
	Caches                  engine.CacheDeclaration
	Determinism             engine.DeterminismInfo
}

// SessionIsolation is local isolation evidence for one session (never includes
// secret values or artifact payloads).
type SessionIsolation struct {
	Ref                SessionRef
	ContainmentState   ContainmentState
	EgressAllowed      bool
	ActiveRequests     int
	ContextEntries     int
	AgentArtifacts     int
	EvaluatorArtifacts int
	KVCheckpoints      int
	ContextQuarantined bool
	MemoryQuarantined  bool
	KVQuarantined      bool
}

// IsolationReport is a local host operational report over open sessions.
type IsolationReport struct {
	GeneratedAt            time.Time
	Timebase               Timebase
	Sessions               []SessionIsolation
	ContainedSessions      []SessionRef
	ContainedScopes        []string
	EgressBlockedSessions  []SessionRef
	BlastRadius            int
	DroppedTelemetryEvents uint64
	EvictedTelemetryEvents uint64
	Notes                  []string
}

// Telemetry returns the host's single fan-in telemetry hub.
func (h *Host) Telemetry() *TelemetryHub { return h.telemetry }

// RegisterSecret registers a secret value in the dedicated boundary for
// context/prompt/output/telemetry/log redaction.
func (h *Host) RegisterSecret(name, value string) error {
	return h.secrets.Store(name, value)
}

// SecretNames returns configured secret names only (never values).
func (h *Host) SecretNames() []string { return h.secrets.Names() }

// RedactString redacts registered secret values from text.
func (h *Host) RedactString(value string) string { return h.redactor.RedactString(value) }

// RedactMap returns a deep-copied map with sensitive keys and registered secret
// values redacted.
func (h *Host) RedactMap(values map[string]any) map[string]any {
	return h.redactor.RedactMap(values)
}

// ApplyTrustSignal accepts an external revocation/quarantine/credential/
// identity/attestation signal and records it host-wide without deciding trust
// policy. Host-wide signals apply to every scope; shared-host callers should
// use ApplyTrustSignalForScope for per-agent isolation.
func (h *Host) ApplyTrustSignal(signal TrustSignal) error {
	return h.applyTrustSignal("", signal)
}

// ApplyTrustSignalForScope applies an external trust signal to one configured
// agent/session scope so bindings/evidence for other scopes are unaffected.
func (h *Host) ApplyTrustSignalForScope(scope string, signal TrustSignal) error {
	if strings.TrimSpace(scope) == "" {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "trust_signal", "scope must not be empty",
			engine.WithDetail("scope", scope))
	}
	return h.applyTrustSignal(scope, signal)
}

func (h *Host) applyTrustSignal(scope string, signal TrustSignal) error {
	boundary, err := h.trustBoundaryForScope(scope)
	if err != nil {
		return err
	}
	reanchored, err := boundary.ApplyExternalSignalAt(signal, h.now().UTC(), h.config.TrustMaxClockSkew)
	if err != nil {
		redacted := h.redactTrustSignal(signal)
		h.emit(TelemetryEvent{
			EventType: "trust_signal_refused", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
			Provenance: redacted.Provenance,
			Payload: map[string]any{
				"scope": scope, "kind": redacted.Kind, "value": redacted.Value, "ref": redacted.Ref,
				"reason": h.redactString(err.Error()),
			},
		})
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "trust_signal", err.Error(), engine.WithCause(err))
	}
	redacted := h.redactTrustSignal(signal)
	payload := map[string]any{
		"kind": redacted.Kind, "value": redacted.Value, "ref": redacted.Ref, "reason": redacted.Reason,
	}
	if scope != "" {
		payload["scope"] = scope
	}
	h.emit(TelemetryEvent{
		EventType: "trust_signal", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Provenance: redacted.Provenance, Payload: payload,
	})
	if reanchored {
		h.emit(TelemetryEvent{
			EventType: "trust_signal_reanchored", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
			Provenance: redacted.Provenance,
			Payload: map[string]any{
				"scope": scope, "kind": redacted.Kind, "value": redacted.Value, "ref": redacted.Ref,
				"reason": "in-window signal re-anchored a future-wedged trust ordering axis",
			},
		})
	}
	return nil
}

func (h *Host) redactTrustSignal(signal TrustSignal) TrustSignal {
	signal.Value = h.redactString(signal.Value)
	signal.Ref = h.redactString(signal.Ref)
	signal.Reason = h.redactString(signal.Reason)
	signal.Provenance = h.redactProvenance(signal.Provenance)
	return signal
}

func (h *Host) trustBoundaryForScope(scope string) (*security.TrustBoundary, error) {
	if scope == "" {
		return h.trust, nil
	}
	h.trustMu.Lock()
	defer h.trustMu.Unlock()
	if h.scopedTrust == nil {
		h.scopedTrust = make(map[string]*security.TrustBoundary)
	}
	boundary, ok := h.scopedTrust[scope]
	if !ok {
		boundary = security.NewTrustBoundary(security.TrustEvidence{})
		h.scopedTrust[scope] = boundary
	}
	return boundary, nil
}

// TrustEvidence returns host-wide external trust evidence and whether any
// host-wide signal has been applied.
func (h *Host) TrustEvidence() (TrustEvidence, bool) { return h.trust.Evidence() }

// TrustEvidenceForScope returns merged host-wide + scope-specific trust
// evidence. Scope-specific signals isolate one agent/binding on a shared host;
// host-wide signals remain explicitly global.
func (h *Host) TrustEvidenceForScope(scope string) (TrustEvidence, bool) {
	hostEvidence, hostApplied := h.trust.Evidence()
	if strings.TrimSpace(scope) == "" {
		return hostEvidence, hostApplied
	}
	h.trustMu.RLock()
	boundary := h.scopedTrust[scope]
	h.trustMu.RUnlock()
	if boundary == nil {
		return hostEvidence, hostApplied
	}
	scopedEvidence, scopedApplied := boundary.Evidence()
	if !scopedApplied {
		return hostEvidence, hostApplied
	}
	merged := hostEvidence
	if scopedEvidence.EvidenceID != "" {
		merged.EvidenceID = scopedEvidence.EvidenceID
	}
	if scopedEvidence.IdentityRef != "" {
		merged.IdentityRef = scopedEvidence.IdentityRef
	}
	hostCred := hostEvidence.CredentialStatus
	scopedCred := scopedEvidence.CredentialStatus
	hostInvalid := hostCred != "" && hostCred != "valid"
	scopedInvalid := scopedCred != "" && scopedCred != "valid"
	switch {
	case hostInvalid || scopedInvalid:
		// Fail closed: host-wide invalid/revoked evidence cannot be masked by a
		// scoped valid signal; revoked wins over other invalid states.
		switch {
		case hostCred == "revoked" || scopedCred == "revoked":
			merged.CredentialStatus = "revoked"
			if scopedCred == "revoked" && scopedEvidence.RevocationRef != nil {
				merged.RevocationRef = new(*scopedEvidence.RevocationRef)
			} else if hostEvidence.RevocationRef != nil {
				merged.RevocationRef = new(*hostEvidence.RevocationRef)
			}
		case hostInvalid:
			merged.CredentialStatus = hostCred
			if hostEvidence.RevocationRef != nil {
				merged.RevocationRef = new(*hostEvidence.RevocationRef)
			}
		default:
			merged.CredentialStatus = scopedCred
			if scopedEvidence.RevocationRef != nil {
				merged.RevocationRef = new(*scopedEvidence.RevocationRef)
			}
		}
	case scopedCred != "":
		merged.CredentialStatus = scopedCred
		merged.RevocationRef = nil
	}
	merged.Quarantined = hostEvidence.Quarantined || scopedEvidence.Quarantined
	if scopedEvidence.AttestationRef != nil {
		merged.AttestationRef = new(*scopedEvidence.AttestationRef)
	}
	if scopedEvidence.Provenance != (engine.Provenance{}) {
		merged.Provenance = scopedEvidence.Provenance
	}
	if scopedEvidence.UpdatedAt.After(merged.UpdatedAt) {
		merged.UpdatedAt = scopedEvidence.UpdatedAt
	}
	return merged, true
}

// GuaranteeMetadata publishes machine-readable runtime/model guarantee metadata.
func (h *Host) GuaranteeMetadata(modelID engine.ModelID) (GuaranteeMetadata, error) {
	entry, ok := h.lookupModel(modelID)
	if !ok {
		return GuaranteeMetadata{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "guarantee_metadata",
			fmt.Sprintf("model %q is not registered", modelID), engine.WithDetail("model_id", string(modelID)))
	}
	descriptor := cloneDescriptor(entry.descriptor)
	effective := h.effective
	return GuaranteeMetadata{
		RuntimeVersion:          effective.RuntimeVersion,
		Environment:             effective.Environment,
		Timebase:                effective.Timebase,
		ParallelSlots:           effective.ParallelSlots,
		ContextWindowPerSlot:    effective.ContextWindowPerSlot,
		EffectiveContextTokens:  effective.EffectiveContextTokens,
		TruncationPolicy:        effective.TruncationPolicy,
		PromptCacheMode:         effective.PromptCacheMode,
		KVCheckpointPersistence: effective.KVCheckpointPersistence,
		KVCheckpointRetention:   effective.KVCheckpointRetention,
		TelemetryRetention:      effective.TelemetryRetention,
		Model:                   descriptor,
		ControlHooks:            control.SupportedHooks(descriptor),
		Isolation: []string{
			"per-session context/memory/KV state keyed by (session_id, scope)",
			"model weights may be shared read-only; session caches must be session/scope-keyed",
			"no global/team-authoritative memory or shared truth store",
			"secret boundary redacts registered secrets from context/output/telemetry/logs",
		},
		Limitations: []string{
			"authority, policy, ROE, coordination/control algorithms, and simulation semantics remain external",
			"quarantine blocks new operational work and egress; it is not a route/trust policy decision",
			"capability availability is declared in the descriptor and must be probed per handle for effective availability; GuaranteeMetadata publishes declared metadata only",
			"latency/throughput/resource envelopes are declared metadata only; runtime does not measure or guarantee latency",
			"recovery blast radius is computed from currently bound/in-flight local sessions; cross-process/host recovery and route policy remain external",
			"external trust signals are host-scoped evidence only; trust/attestation/revocation policy and route exclusion remain external",
		},
		ResourceEnvelope: slices.Clone(descriptor.ResourceEnvelope),
		Caches:           descriptor.Caches,
		Determinism:      descriptor.Determinism,
	}, nil
}

// EgressAllowed reports whether outbound egress is allowed for a session.
// Only active known sessions in a non-contained scope permit egress;
// contained/stopped/fallback/quarantined sessions and unknown/empty refs fail
// closed (false). An empty SessionID with a non-empty Scope checks the scope
// latch explicitly.
func (h *Host) EgressAllowed(ref SessionRef) bool {
	if ref.SessionID == "" {
		if ref.Scope != "" {
			return h.ScopeEgressAllowed(ref.Scope)
		}
		return false
	}
	if ref.Scope != "" && !h.ScopeEgressAllowed(ref.Scope) {
		return false
	}
	if session, ok := h.existingSessionByKey(sessionKey{scope: ref.Scope, id: ref.SessionID}); ok {
		return session.EgressAllowed()
	}
	return false
}

func (h *Host) existingSessionByKey(key sessionKey) (*Session, bool) {
	h.sessionsMu.Lock()
	defer h.sessionsMu.Unlock()
	session, ok := h.sessions[key]
	return session, ok
}

// IsolationReport summarizes local per-session containment/isolation evidence
// and containment blast radius (only explicitly affected sessions are marked).
func (h *Host) IsolationReport() IsolationReport {
	report := IsolationReport{
		GeneratedAt: h.now().UTC(),
		Timebase:    h.timebase,
		Notes: []string{
			"local host operational evidence only; no global/team truth",
			"session context/memory/KV state is scoped per session; model weights may be shared read-only",
			"secret values are never included; only counts and containment state are reported",
			"scope containment covers all sessions in the agent scope and future sessions in that scope",
		},
	}
	h.sessionsMu.Lock()
	sessions := make([]*Session, 0, len(h.sessions))
	for _, session := range h.sessions {
		sessions = append(sessions, session)
	}
	h.sessionsMu.Unlock()
	slices.SortFunc(sessions, func(a, b *Session) int {
		if a.ref.Scope != b.ref.Scope {
			return strings.Compare(a.ref.Scope, b.ref.Scope)
		}
		return strings.Compare(string(a.ref.SessionID), string(b.ref.SessionID))
	})
	for _, session := range sessions {
		state, egress := session.containmentStatus()
		artifacts := session.memory.List()
		agentCount, evaluatorCount := 0, 0
		for _, artifact := range artifacts {
			if artifact.Visibility == MemoryVisibilityAgent {
				agentCount++
			} else {
				evaluatorCount++
			}
		}
		evidence := SessionIsolation{
			Ref:                session.ref,
			ContainmentState:   state,
			EgressAllowed:      egress,
			ActiveRequests:     session.activeCount(),
			ContextEntries:     len(session.context.Entries()),
			AgentArtifacts:     agentCount,
			EvaluatorArtifacts: evaluatorCount,
			KVCheckpoints:      len(h.kvStore.ListCheckpoints(session.kvKey())),
			ContextQuarantined: session.context.IsQuarantined(),
			MemoryQuarantined:  session.memory.IsQuarantined(),
			KVQuarantined:      h.kvStore.IsQuarantined(session.kvKey()),
		}
		report.Sessions = append(report.Sessions, evidence)
		if state != ContainmentStateActive {
			report.ContainedSessions = append(report.ContainedSessions, session.ref)
		}
		if !egress {
			report.EgressBlockedSessions = append(report.EgressBlockedSessions, session.ref)
		}
	}
	h.sessionsMu.Lock()
	for scope := range h.scopeContainment {
		report.ContainedScopes = append(report.ContainedScopes, scope)
	}
	h.sessionsMu.Unlock()
	slices.Sort(report.ContainedScopes)
	report.BlastRadius = len(report.ContainedSessions)
	report.DroppedTelemetryEvents = h.telemetryDropped.Load()
	report.EvictedTelemetryEvents = h.telemetry.Evicted()
	return report
}

func (h *Host) emit(event TelemetryEvent) TelemetryEvent {
	recorded, err := h.telemetry.Record(event)
	if err != nil {
		h.telemetryDropped.Add(1)
		event.Payload = h.RedactMap(event.Payload)
		event.Provenance = h.redactProvenance(event.Provenance)
		event.AdaptorID = h.redactString(event.AdaptorID)
		event.AgentID = h.redactString(event.AgentID)
		return event
	}
	return recorded
}

func baseControlCapabilities() map[string]bool {
	capabilities := make(map[string]bool)
	for _, hook := range control.SupportedHooks(engine.ModelDescriptor{}) {
		if hook != "steering" {
			capabilities[hook] = true
		}
	}
	return capabilities
}

func (h *Host) controlCapabilities(ctx context.Context, modelID engine.ModelID, requestedHook string) map[string]bool {
	capabilities := baseControlCapabilities()
	if modelID == "" || requestedHook != "steering" {
		return capabilities
	}
	entry, ok := h.lookupModel(modelID)
	if !ok {
		return capabilities
	}
	if !entry.descriptor.Profile.AllowsDeepHooks() {
		return capabilities
	}
	if entry.status != ModelStatusReady && entry.status != ModelStatusDegraded {
		return capabilities
	}
	for _, capability := range entry.descriptor.Capabilities {
		if capability.Kind != engine.CapabilitySteering || capability.HookKind != engine.DeepHookSteering ||
			capability.Declared != engine.AvailabilityAvailable {
			continue
		}
		if h.cachedSteeringAvailable(ctx, modelID, entry.handle, capability.Name) {
			capabilities["steering"] = true
		}
		break
	}
	return capabilities
}

// ControlHooks returns the effective runtime-local control hooks for a loaded
// model handle. Steering is included only when the model profile allows deep
// hooks and a live probe reports it effectively available.
func (h *Host) ControlHooks(_ context.Context, handle engine.ModelHandle) ([]string, error) {
	id, entry, ok := h.lookupHandle(handle)
	if !ok {
		return nil, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "control_hooks",
			fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
	}
	_ = id
	return control.SupportedHooks(entry.descriptor), nil
}

func (h *Host) cachedSteeringAvailable(ctx context.Context, modelID engine.ModelID, handle engine.ModelHandle, capability string) bool {
	key := fmt.Sprintf("%s|%s|%s", modelID, handle, capability)
	h.controlCapMu.RLock()
	available, ok := h.steeringCache[key]
	h.controlCapMu.RUnlock()
	if ok {
		return available
	}
	probe, err := h.Probe(ctx, engine.ProbeRequest{ModelHandle: handle, Name: capability})
	available = err == nil && probe.Effective == engine.AvailabilityAvailable
	h.controlCapMu.Lock()
	if h.steeringCache == nil {
		h.steeringCache = make(map[string]bool)
	}
	h.steeringCache[key] = available
	h.controlCapMu.Unlock()
	return available
}

func (h *Host) invalidateControlCapabilities() {
	h.controlCapMu.Lock()
	clear(h.steeringCache)
	h.controlCapMu.Unlock()
}

// BindModel binds this session to a registered model for capability gating of
// model-dependent hooks such as steering. It fails closed for unknown models.
func (s *Session) BindModel(modelID engine.ModelID) error {
	if modelID == "" {
		return invalid("bind_model", "model_id", "must not be empty")
	}
	if _, ok := s.host.lookupModel(modelID); !ok {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "bind_model",
			fmt.Sprintf("model %q is not registered", modelID), engine.WithDetail("model_id", string(modelID)))
	}
	s.bindModel(modelID)
	return nil
}

func (h *Host) redactContextEntry(entry ContextEntry) ContextEntry {
	entry = cloneContextEntry(entry)
	entry.Key = h.redactString(entry.Key)
	entry.SourcePeer = h.redactString(entry.SourcePeer)
	entry.Provenance.Source = h.redactString(entry.Provenance.Source)
	entry.Provenance.Version = h.redactString(entry.Provenance.Version)
	entry.Provenance.Digest = h.redactString(entry.Provenance.Digest)
	entry.Provenance.Notes = h.redactString(entry.Provenance.Notes)
	for i := range entry.Parts {
		entry.Parts[i] = h.redactInputPart(entry.Parts[i])
	}
	return entry
}

func (h *Host) redactInputPart(part engine.InputPart) engine.InputPart {
	part.Text = h.redactString(part.Text)
	part.Name = h.redactString(part.Name)
	part.MIMEType = h.redactString(part.MIMEType)
	if part.Modality == engine.ModalityText && part.Data != nil {
		part.Data = []byte(h.redactString(string(part.Data)))
	}
	return part
}

func (h *Host) redactInput(input engine.Input) engine.Input {
	parts := make([]engine.InputPart, len(input.Parts))
	for i, part := range input.Parts {
		parts[i] = h.redactInputPart(part)
	}
	input.Parts = parts
	return input
}

func (h *Host) redactMessage(message engine.Message) engine.Message {
	message.Role = h.redactString(message.Role)
	parts := make([]engine.InputPart, len(message.Parts))
	for i, part := range message.Parts {
		parts[i] = h.redactInputPart(part)
	}
	message.Parts = parts
	message.Provenance = h.redactProvenance(message.Provenance)
	return message
}

func (h *Host) redactGenerateRequest(request engine.GenerateRequest) (engine.GenerateRequest, []string) {
	clamps := make([]string, 0, 3)
	messages := make([]engine.Message, len(request.Context))
	for i, message := range request.Context {
		redacted := h.redactMessage(message)
		if !messageEqual(message, redacted) {
			clamps = appendUnique(clamps, "context")
		}
		messages[i] = redacted
	}
	request.Context = messages
	redactedInput := h.redactInput(request.Input)
	if !inputEqual(request.Input, redactedInput) {
		clamps = appendUnique(clamps, "input")
	}
	request.Input = redactedInput
	redactedProvenance := h.redactProvenance(request.Provenance)
	if request.Provenance != redactedProvenance {
		clamps = appendUnique(clamps, "provenance")
	}
	request.Provenance = redactedProvenance
	if messagesHaveOpaqueNonText(request.Context) || inputHasOpaqueNonText(request.Input) {
		clamps = appendUnique(clamps, "non_text_data_not_redacted")
	}
	return request, clamps
}

func inputHasOpaqueNonText(input engine.Input) bool {
	for _, part := range input.Parts {
		if part.Modality != engine.ModalityText && len(part.Data) > 0 {
			return true
		}
	}
	return false
}

func messagesHaveOpaqueNonText(messages []engine.Message) bool {
	for _, message := range messages {
		for _, part := range message.Parts {
			if part.Modality != engine.ModalityText && len(part.Data) > 0 {
				return true
			}
		}
	}
	return false
}

func (h *Host) redactTokenizeInput(input engine.Input) (engine.Input, []string) {
	redacted := h.redactInput(input)
	clamps := make([]string, 0, 2)
	if !inputEqual(input, redacted) {
		clamps = append(clamps, "input")
	}
	if inputHasOpaqueNonText(input) {
		clamps = appendUnique(clamps, "non_text_data_not_redacted")
	}
	if len(clamps) == 0 {
		return redacted, nil
	}
	return redacted, clamps
}

func (h *Host) redactTemplateMessages(messages []engine.Message) ([]engine.Message, []string) {
	redacted := make([]engine.Message, len(messages))
	changed := false
	for i, message := range messages {
		redacted[i] = h.redactMessage(message)
		if !messageEqual(message, redacted[i]) {
			changed = true
		}
	}
	clamps := make([]string, 0, 2)
	if changed {
		clamps = append(clamps, "context")
	}
	if messagesHaveOpaqueNonText(messages) {
		clamps = appendUnique(clamps, "non_text_data_not_redacted")
	}
	if len(clamps) == 0 {
		return redacted, nil
	}
	return redacted, clamps
}

func redactionDegradation(clamps []string) engine.DegradationRecord {
	policy := "secret_redaction"
	reason := "secret redaction mutated input/context before engine execution"
	textMutation := false
	for _, clamp := range clamps {
		if clamp != "non_text_data_not_redacted" {
			textMutation = true
			break
		}
	}
	if !textMutation {
		policy = "non_text_redaction_boundary"
		reason = "non-text input bytes are opaque and not string-redacted; avoid placing secrets in binary inputs"
	}
	return engine.DegradationRecord{
		Policy: policy, Clamps: slices.Clone(clamps), Reason: reason,
	}
}

func (h *Host) emitRedactionDegradation(session *Session, path string, requestID engine.RequestID, provenance engine.Provenance, clamps []string) {
	if len(clamps) == 0 {
		return
	}
	degradation := redactionDegradation(clamps)
	payload := map[string]any{
		"path": path, "policy": degradation.Policy,
		"clamps": slices.Clone(clamps), "reason": degradation.Reason,
	}
	event := TelemetryEvent{
		EventType: "redaction_degradation", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		RequestID: requestID, Provenance: provenance, Payload: payload,
	}
	if session != nil {
		session.emitSessionTelemetry(event)
		return
	}
	h.emit(event)
}

func appendUnique(values []string, value string) []string {
	if slices.Contains(values, value) {
		return values
	}
	return append(values, value)
}

func inputEqual(a, b engine.Input) bool {
	if len(a.Parts) != len(b.Parts) {
		return false
	}
	for i := range a.Parts {
		if !inputPartEqual(a.Parts[i], b.Parts[i]) {
			return false
		}
	}
	return true
}

func inputPartEqual(a, b engine.InputPart) bool {
	return a.Modality == b.Modality && a.Text == b.Text && a.Name == b.Name &&
		a.MIMEType == b.MIMEType && string(a.Data) == string(b.Data)
}

func messageEqual(a, b engine.Message) bool {
	if a.Role != b.Role || a.Provenance != b.Provenance || len(a.Parts) != len(b.Parts) {
		return false
	}
	for i := range a.Parts {
		if !inputPartEqual(a.Parts[i], b.Parts[i]) {
			return false
		}
	}
	return true
}

func cloneContextEntry(entry ContextEntry) ContextEntry {
	entry.Parts = slices.Clone(entry.Parts)
	for i := range entry.Parts {
		entry.Parts[i].Data = slices.Clone(entry.Parts[i].Data)
	}
	if entry.Confidence != nil {
		entry.Confidence = new(*entry.Confidence)
	}
	return entry
}

func (h *Host) redactContextAssembly(assembly ContextAssembly) ContextAssembly {
	for i := range assembly.Messages {
		assembly.Messages[i].Provenance = redactProvenance(h.redactor, assembly.Messages[i].Provenance)
		for j := range assembly.Messages[i].Parts {
			assembly.Messages[i].Parts[j] = h.redactInputPart(assembly.Messages[i].Parts[j])
		}
	}
	for i := range assembly.KeptEntries {
		assembly.KeptEntries[i] = h.redactContextEntry(assembly.KeptEntries[i])
	}
	for i := range assembly.Degradation {
		assembly.Degradation[i].Reason = h.redactString(assembly.Degradation[i].Reason)
	}
	return assembly
}

// RedactError redacts registered secrets from an arbitrary error text while
// preserving context cancellation identity and structured engine errors.
func (h *Host) RedactError(err error) error {
	if err == nil {
		return nil
	}
	if engineErr, ok := engine.AsError(err); ok {
		return h.redactEngineError(engineErr)
	}
	text := err.Error()
	redacted := h.redactString(text)
	if redacted == text {
		return err
	}
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return errors.New(redacted)
	}
}

func (h *Host) mapError(op string, err error) *engine.Error {
	return h.redactEngineError(engine.MapError(op, err))
}

func (h *Host) redactEngineError(err *engine.Error) *engine.Error {
	if err == nil {
		return nil
	}
	copyErr := *err
	copyErr.Message = h.redactString(copyErr.Message)
	if copyErr.Details != nil {
		details := make(map[string]string, len(copyErr.Details))
		for key, value := range copyErr.Details {
			details[key] = h.redactString(value)
		}
		copyErr.Details = details
	}
	if copyErr.Cause != nil {
		causeText := copyErr.Cause.Error()
		redacted := h.redactString(causeText)
		if redacted != causeText {
			switch {
			case errors.Is(copyErr.Cause, context.Canceled):
				copyErr.Cause = context.Canceled
			case errors.Is(copyErr.Cause, context.DeadlineExceeded):
				copyErr.Cause = context.DeadlineExceeded
			default:
				copyErr.Cause = errors.New(redacted)
			}
		}
	}
	return &copyErr
}

func (h *Host) redactMemoryArtifact(artifact MemoryArtifact) MemoryArtifact {
	artifact.Key = h.redactString(artifact.Key)
	artifact.Value = []byte(h.redactString(string(artifact.Value)))
	artifact.Provenance = h.redactProvenance(artifact.Provenance)
	artifact.SourcePeer = h.redactString(artifact.SourcePeer)
	artifact.ContextRef = h.redactString(artifact.ContextRef)
	artifact.Validation = h.redactString(artifact.Validation)
	artifact.Limitations = slices.Clone(artifact.Limitations)
	for i := range artifact.Limitations {
		artifact.Limitations[i] = h.redactString(artifact.Limitations[i])
	}
	if artifact.Representation != nil {
		meta := *artifact.Representation
		meta.Subject = h.redactString(meta.Subject)
		meta.Validation = h.redactString(meta.Validation)
		meta.Limitations = slices.Clone(meta.Limitations)
		for i := range meta.Limitations {
			meta.Limitations[i] = h.redactString(meta.Limitations[i])
		}
		artifact.Representation = &meta
	}
	return artifact
}

func (h *Host) redactRole(role ControlRole) ControlRole {
	role.Name = h.redactString(role.Name)
	role.Definition = h.redactString(role.Definition)
	role.Provenance = h.redactProvenance(role.Provenance)
	return role
}

func (h *Host) redactControlEvent(event ControlEvent) ControlEvent {
	event.Reason = h.redactString(event.Reason)
	event.Provenance = h.redactProvenance(event.Provenance)
	return event
}

func (h *Host) redactContainmentEvent(event ContainmentEvent) ContainmentEvent {
	event.Reason = h.redactString(event.Reason)
	event.Details = h.RedactMap(event.Details)
	event.Provenance = h.redactProvenance(event.Provenance)
	return event
}

func (h *Host) redactControlTarget(target ControlTarget) ControlTarget {
	target.Name = h.redactString(target.Name)
	target.Value = h.redactString(target.Value)
	target.Hook = h.redactString(target.Hook)
	target.Provenance = h.redactProvenance(target.Provenance)
	return target
}

func (h *Host) redactControlExpectation(exp ControlExpectation) ControlExpectation {
	exp.Property = h.redactString(exp.Property)
	exp.Description = h.redactString(exp.Description)
	exp.Payload = h.RedactMap(exp.Payload)
	exp.Provenance = h.redactProvenance(exp.Provenance)
	return exp
}

func (h *Host) redactControlInvariance(inv ControlInvariance) ControlInvariance {
	inv.Property = h.redactString(inv.Property)
	inv.Value = h.redactRedactedValue(inv.Value)
	inv.Provenance = h.redactProvenance(inv.Provenance)
	return inv
}

func (h *Host) redactControlMission(mission ControlMission) ControlMission {
	mission.Intent = h.redactString(mission.Intent)
	mission.Role = h.redactString(mission.Role)
	mission.Notes = h.redactString(mission.Notes)
	mission.Provenance = h.redactProvenance(mission.Provenance)
	return mission
}

func (h *Host) redactControlSnapshot(snapshot ControlSnapshot) ControlSnapshot {
	snapshot.Role = h.redactRole(snapshot.Role)
	snapshot.RoleHistory = slices.Clone(snapshot.RoleHistory)
	for i := range snapshot.RoleHistory {
		snapshot.RoleHistory[i] = h.redactRole(snapshot.RoleHistory[i])
	}
	targets := make(map[string]ControlTarget, len(snapshot.Targets))
	for name, target := range snapshot.Targets {
		targets[name] = h.redactControlTarget(target)
	}
	snapshot.Targets = targets
	targetHistory := make(map[string][]ControlTarget, len(snapshot.TargetHistory))
	for name, history := range snapshot.TargetHistory {
		cloned := make([]ControlTarget, len(history))
		for i, target := range history {
			cloned[i] = h.redactControlTarget(target)
		}
		targetHistory[name] = cloned
	}
	snapshot.TargetHistory = targetHistory
	expectations := make(map[string]ControlExpectation, len(snapshot.Expectations))
	for id, exp := range snapshot.Expectations {
		expectations[id] = h.redactControlExpectation(exp)
	}
	snapshot.Expectations = expectations
	invariances := make(map[string]ControlInvariance, len(snapshot.Invariances))
	for id, inv := range snapshot.Invariances {
		invariances[id] = h.redactControlInvariance(inv)
	}
	snapshot.Invariances = invariances
	snapshot.Mission = h.redactControlMission(snapshot.Mission)
	snapshot.Events = slices.Clone(snapshot.Events)
	for i := range snapshot.Events {
		snapshot.Events[i] = h.redactControlEvent(snapshot.Events[i])
	}
	return snapshot
}

func (h *Host) redactSessionSnapshot(snapshot SessionSnapshot) SessionSnapshot {
	for i := range snapshot.Context {
		snapshot.Context[i] = h.redactContextEntry(snapshot.Context[i])
	}
	for i := range snapshot.Memory.Artifacts {
		snapshot.Memory.Artifacts[i] = h.redactMemoryArtifact(snapshot.Memory.Artifacts[i])
	}
	snapshot.Control = h.redactControlSnapshot(snapshot.Control)
	for i := range snapshot.Containment.Events {
		snapshot.Containment.Events[i] = h.redactContainmentEvent(snapshot.Containment.Events[i])
	}
	snapshot.Containment.IncidentID = h.redactString(snapshot.Containment.IncidentID)
	return snapshot
}

// ControlHooks returns the runtime-local control hooks supported for a model
// descriptor. It is the single source of truth for manifests/metadata.
func ControlHooks(descriptor engine.ModelDescriptor) []string {
	return control.SupportedHooks(descriptor)
}

func (h *Host) redactString(value string) string {
	if h.redactor == nil {
		return value
	}
	return h.redactor.RedactString(value)
}

func redactProvenance(redactor *security.Redactor, provenance engine.Provenance) engine.Provenance {
	if redactor == nil {
		return provenance
	}
	provenance.Source = redactor.RedactString(provenance.Source)
	provenance.Version = redactor.RedactString(provenance.Version)
	provenance.Digest = redactor.RedactString(provenance.Digest)
	provenance.Notes = redactor.RedactString(provenance.Notes)
	return provenance
}

func (h *Host) redactProvenance(provenance engine.Provenance) engine.Provenance {
	return redactProvenance(h.redactor, provenance)
}

// ApplyControl applies one runtime-local control message to this session using
// the session's bound model for model-dependent capability gating.
func (s *Session) ApplyControl(ctx context.Context, message ControlMessage) (ControlResult, error) {
	return s.applyControl(ctx, message, s.boundModel())
}

// ApplyControlForModel applies a control message using an explicit model for
// capability gating without mutating the session binding. It fails closed for
// unregistered models and is safe against concurrent model rebinding.
func (s *Session) ApplyControlForModel(ctx context.Context, message ControlMessage, modelID engine.ModelID) (ControlResult, error) {
	if modelID == "" {
		return ControlResult{Outcome: ControlOutcomeRefused, Reason: "model_id must not be empty"},
			invalid("apply_control", "model_id", "must not be empty")
	}
	if _, ok := s.host.lookupModel(modelID); !ok {
		return ControlResult{Outcome: ControlOutcomeRefused, Reason: fmt.Sprintf("model %q is not registered", modelID)},
			engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "apply_control",
				fmt.Sprintf("model %q is not registered", modelID), engine.WithDetail("model_id", string(modelID)))
	}
	return s.applyControl(ctx, message, modelID)
}

func (s *Session) applyControl(ctx context.Context, message ControlMessage, modelID engine.ModelID) (ControlResult, error) {
	if err := message.Validate(); err != nil {
		return ControlResult{Outcome: ControlOutcomeRefused, Reason: err.Error()}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "apply_control", err.Error(), engine.WithCause(err))
	}
	message.Payload = s.host.RedactMap(message.Payload)
	message.Provenance = s.host.redactProvenance(message.Provenance)
	reason, _ := message.Payload["reason"].(string)
	switch message.Kind {
	case ControlKindFallback, ControlKindAbort:
		hook := "fallback"
		if message.Kind == ControlKindAbort {
			hook = "abort"
		}
		if reason == "" {
			reason = hook + " control request"
		}
		var actionErr error
		if message.Kind == ControlKindFallback {
			actionErr = s.Fallback(ctx, reason, message.Provenance)
		} else {
			actionErr = s.Abort(ctx, reason, message.Provenance)
		}
		applied := false
		if message.Kind == ControlKindFallback {
			applied = s.containment.State() == containment.StateFallback
		} else {
			applied = s.containment.State() == containment.StateStopped
		}
		if actionErr != nil && !applied {
			return ControlResult{Outcome: ControlOutcomeRefused, Hook: hook, Reason: actionErr.Error()}, actionErr
		}
		result := ControlResult{Outcome: ControlOutcomeApplied, Hook: hook}
		if actionErr != nil {
			result.Reason = s.host.redactString(actionErr.Error())
		}
		event := s.control.RecordExternalAction(message.Kind, hook, reason, message.Provenance, result.Outcome)
		s.emitSessionTelemetry(TelemetryEvent{
			EventType: "control_event", Severity: "info", Visibility: TelemetryVisibilityEvaluator,
			Provenance: event.Provenance,
			Payload: map[string]any{
				"kind": string(event.Kind), "outcome": string(event.Outcome), "hook": event.Hook,
				"reason": event.Reason, "sequence": event.Sequence,
			},
		})
		return result, actionErr
	}
	if err := s.ensureOperational(ctx, "apply_control"); err != nil {
		return ControlResult{Outcome: ControlOutcomeRefused, Reason: err.Error()}, err
	}
	hook, _ := message.Payload["hook"].(string)
	result, event, err := s.control.Apply(message, s.host.controlCapabilities(ctx, modelID, hook))
	if err != nil {
		return ControlResult{Outcome: ControlOutcomeRefused, Reason: err.Error()}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "apply_control", err.Error(), engine.WithCause(err))
	}
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "control_event", Severity: "info", Visibility: TelemetryVisibilityEvaluator,
		Provenance: event.Provenance,
		Payload: map[string]any{
			"kind": string(event.Kind), "outcome": string(event.Outcome), "hook": event.Hook,
			"reason": event.Reason, "sequence": event.Sequence,
		},
	})
	return result, nil
}

// ControlEvents returns control audit events with secrets redacted.
func (s *Session) ControlEvents() []ControlEvent {
	events := s.control.Events()
	for i := range events {
		events[i] = s.host.redactControlEvent(events[i])
	}
	return events
}

// Role returns the current versioned role definition with secrets redacted.
func (s *Session) Role() ControlRole { return s.host.redactRole(s.control.Role()) }

// RoleHistory returns prior role versions with secrets redacted.
func (s *Session) RoleHistory() []ControlRole {
	history := s.control.RoleHistory()
	for i := range history {
		history[i] = s.host.redactRole(history[i])
	}
	return history
}

// RollbackRole restores a prior role version as a new revision.
func (s *Session) RollbackRole(version uint64, provenance engine.Provenance) (ControlResult, error) {
	result, err := s.control.RollbackRole(version, s.host.redactProvenance(provenance))
	if err != nil {
		return result, err
	}
	s.emitControlEvent("role.rollback", result)
	return result, nil
}

// Target returns one control target with secrets redacted.
func (s *Session) Target(name string) (ControlTarget, bool) {
	target, ok := s.control.Target(name)
	if ok {
		target = s.host.redactControlTarget(target)
	}
	return target, ok
}

// TargetHistory returns prior versions of a control target with secrets redacted.
func (s *Session) TargetHistory(name string) []ControlTarget {
	history := s.control.TargetHistory(name)
	for i := range history {
		history[i] = s.host.redactControlTarget(history[i])
	}
	return history
}

// RollbackTarget restores a prior control-target version as a new revision.
func (s *Session) RollbackTarget(name string, version uint64, provenance engine.Provenance) (ControlResult, error) {
	result, err := s.control.RollbackTarget(name, version, s.host.redactProvenance(provenance))
	if err != nil {
		return result, err
	}
	s.emitControlEvent("control_target.rollback", result)
	return result, nil
}

// Expectation returns one stored expectation with secrets redacted.
func (s *Session) Expectation(id string) (ControlExpectation, bool) {
	value, ok := s.control.Expectation(id)
	if ok {
		value = s.host.redactControlExpectation(value)
	}
	return value, ok
}

// Invariance returns one stored invariance with secrets redacted.
func (s *Session) Invariance(id string) (ControlInvariance, bool) {
	value, ok := s.control.Invariance(id)
	if ok {
		value = s.host.redactControlInvariance(value)
	}
	return value, ok
}

// Mission returns the current human mission context with secrets redacted.
func (s *Session) Mission() ControlMission {
	return s.host.redactControlMission(s.control.Mission())
}

func (s *Session) emitControlEvent(hook string, result ControlResult) {
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "control_event", Severity: "info", Visibility: TelemetryVisibilityEvaluator,
		Payload: map[string]any{"outcome": string(result.Outcome), "hook": hook, "reason": result.Reason},
	})
}

func (s *Session) emitSessionTelemetry(event TelemetryEvent) {
	event.SessionID = s.ref.SessionID
	if event.TurnID == "" {
		event.TurnID = s.metrics.Report(s.ref.SessionID).TurnID
	}
	s.host.emit(event)
}

// Contain stops active work and rejects new operational work for this session.
func (s *Session) Contain(ctx context.Context, reason string, provenance engine.Provenance) error {
	return s.applyContainment(ctx, ContainmentActionContain, reason, provenance, nil)
}

// Stop stops active work and rejects new operational work for this session.
func (s *Session) Stop(ctx context.Context, reason string, provenance engine.Provenance) error {
	return s.applyContainment(ctx, ContainmentActionStop, reason, provenance, nil)
}

// Fallback engages explicit safe-mode/fallback state and stops active work.
func (s *Session) Fallback(ctx context.Context, reason string, provenance engine.Provenance) error {
	return s.applyContainment(ctx, ContainmentActionFallback, reason, provenance, nil)
}

// Abort engages the explicit human/authority abort hook (fail-closed).
func (s *Session) Abort(ctx context.Context, reason string, provenance engine.Provenance) error {
	return s.applyContainment(ctx, ContainmentActionAbort, reason, provenance, nil)
}

// Override engages the explicit human/authority override hook (fail-closed).
func (s *Session) Override(ctx context.Context, reason string, provenance engine.Provenance) error {
	return s.applyContainment(ctx, ContainmentActionOverride, reason, provenance, nil)
}

// QuarantineSession stops active work, quarantines local data, rejects new
// operational work, and blocks egress until explicit recovery/wipe. If a
// partial data-quarantine failure occurs, containment stays in effect and the
// partial failure is recorded in the incident timeline/telemetry.
func (s *Session) QuarantineSession(ctx context.Context, reason string, provenance engine.Provenance) error {
	if err := s.applyContainment(ctx, ContainmentActionQuarantine, reason, provenance, nil); err != nil {
		return err
	}
	s.mu.Lock()
	s.context.Quarantine()
	s.memory.Quarantine()
	kvErr := s.host.kvStore.Quarantine(s.kvKey())
	s.mu.Unlock()
	if kvErr != nil {
		details := map[string]any{
			"partial": true, "context_quarantined": true, "memory_quarantined": true, "kv_quarantined": false,
		}
		_, _ = s.containment.Apply(ContainmentActionFailureSignal, s.ref.SessionID,
			"quarantine partial: local KV quarantine failed", s.host.redactProvenance(provenance), details)
		s.emitSessionTelemetry(TelemetryEvent{
			EventType: "containment_event", Severity: "error", Visibility: TelemetryVisibilityEvaluator,
			Provenance: s.host.redactProvenance(provenance),
			Payload: map[string]any{
				"action": "quarantine", "partial": true, "error": s.host.redactString(kvErr.Error()),
			},
		})
		return mapKVError("quarantine_session", kvErr)
	}
	return nil
}

// Recover explicitly returns a contained/stopped/fallback/quarantined session
// to active state. External policy decides when recovery is requested; the
// runtime fails closed while its scope is latched, local data quarantine or
// external trust quarantine/revocation evidence remains active.
func (s *Session) Recover(ctx context.Context, reason string, provenance engine.Provenance) error {
	return s.recover(ctx, reason, provenance, false)
}

func (s *Session) recover(ctx context.Context, reason string, provenance engine.Provenance, forScope bool) error {
	if err := s.check(ctx, "containment_recover"); err != nil {
		return err
	}
	if !forScope {
		if _, contained := s.host.scopeContained(s.ref.Scope); contained {
			return engine.NewError(engine.ErrUnavailable, engine.CodeContained, "containment_recover",
				"cannot recover a session while its agent scope is contained; release the scope first")
		}
	}
	if s.context.IsQuarantined() || s.memory.IsQuarantined() || s.host.kvStore.IsQuarantined(s.kvKey()) {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "containment_recover",
			"cannot recover while local data quarantine is active; wipe first")
	}
	if err := s.host.trustReleaseBlocked("containment_recover", s.ref.Scope); err != nil {
		return err
	}
	return s.applyContainment(ctx, ContainmentActionRecover, reason, provenance, nil)
}

// Release clears reversible containment/stop/fallback state while preserving
// context/memory/KV state. It fails closed while its agent scope latch, local
// data quarantine, or external trust quarantine/revocation is active.
func (s *Session) Release(ctx context.Context, reason string, provenance engine.Provenance) error {
	return s.release(ctx, reason, provenance, false)
}

func (s *Session) release(ctx context.Context, reason string, provenance engine.Provenance, forScope bool) error {
	if err := s.check(ctx, "containment_release"); err != nil {
		return err
	}
	if forScope {
		state := s.containment.State()
		if state == containment.StateActive || state == containment.StateStopped || state == containment.StateFallback {
			return nil
		}
	}
	if !forScope {
		if _, contained := s.host.scopeContained(s.ref.Scope); contained {
			return engine.NewError(engine.ErrUnavailable, engine.CodeContained, "containment_release",
				"cannot release a session while its agent scope is contained; release the scope first")
		}
	}
	if s.context.IsQuarantined() || s.memory.IsQuarantined() || s.host.kvStore.IsQuarantined(s.kvKey()) {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "containment_release",
			"cannot release while local data quarantine is active; use ReleaseQuarantine to preserve data or Wipe to discard")
	}
	if err := s.host.trustReleaseBlocked("containment_release", s.ref.Scope); err != nil {
		return err
	}
	return s.applyContainment(ctx, ContainmentActionRelease, reason, provenance, map[string]any{"data_quarantine_released": false})
}

// ReleaseQuarantine explicitly clears local data quarantine markers for this
// session while preserving context/memory/KV entries (and preserving pre-
// existing external taint), then releases reversible containment. External
// trust guards remain fail-closed; this is distinct from destructive Wipe.
func (s *Session) ReleaseQuarantine(ctx context.Context, reason string, provenance engine.Provenance) error {
	return s.releaseQuarantine(ctx, reason, provenance, false)
}

func (s *Session) releaseQuarantine(ctx context.Context, reason string, provenance engine.Provenance, forScope bool) error {
	if err := s.check(ctx, "containment_release_quarantine"); err != nil {
		return err
	}
	if forScope {
		state := s.containment.State()
		if state == containment.StateStopped || state == containment.StateFallback {
			return nil
		}
		if state == containment.StateActive && !s.dataQuarantined() {
			return nil
		}
	}
	if !forScope {
		if _, contained := s.host.scopeContained(s.ref.Scope); contained {
			return engine.NewError(engine.ErrUnavailable, engine.CodeContained, "containment_release_quarantine",
				"cannot release session quarantine while its agent scope is contained; release the scope first")
		}
	}
	reason = strings.TrimSpace(s.host.redactString(reason))
	if reason == "" {
		return invalid("containment_release_quarantine", "reason", "must not be empty")
	}
	provenance = s.host.redactProvenance(provenance)
	if err := s.host.trustReleaseBlocked("containment_release_quarantine", s.ref.Scope); err != nil {
		return err
	}
	// Record containment release intent/audit before clearing data quarantine so
	// an invalid/refused transition cannot silently clear data first.
	event, err := s.containment.Apply(ContainmentActionRelease, s.ref.SessionID, reason, provenance,
		s.host.RedactMap(map[string]any{"data_quarantine_released": true}))
	if err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "containment_release_quarantine", err.Error(), engine.WithCause(err))
	}
	s.mu.Lock()
	s.context.Release()
	s.memory.Release()
	kvErr := s.host.kvStore.Release(s.kvKey())
	s.mu.Unlock()
	if kvErr != nil {
		return mapKVError("containment_release_quarantine", kvErr)
	}
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "containment_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Provenance: provenance,
		Payload: map[string]any{
			"action": string(ContainmentActionRelease), "state": string(event.State), "incident_id": event.IncidentID,
			"reason": event.Reason, "data_quarantine_released": true,
		},
	})
	return nil
}

// CancelActive cancels in-flight generation/stream work without changing
// containment state.
func (s *Session) CancelActive(ctx context.Context, reason string, provenance engine.Provenance) error {
	return s.applyContainment(ctx, ContainmentActionCancel, reason, provenance, nil)
}

func (s *Session) applyContainment(ctx context.Context, action ContainmentAction, reason string, provenance engine.Provenance, details map[string]any) error {
	if err := s.check(ctx, "containment_"+string(action)); err != nil {
		return err
	}
	if reason == "" && action != ContainmentActionFailureSignal && action != ContainmentActionCancel {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "containment_"+string(action), "reason must not be empty")
	}
	reason = s.host.redactString(reason)
	provenance = s.host.redactProvenance(provenance)
	details = s.host.RedactMap(details)
	event, err := s.containment.Apply(action, s.ref.SessionID, reason, provenance, details)
	if err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "containment_"+string(action), err.Error(), engine.WithCause(err))
	}
	var errs []error
	if action != ContainmentActionRecover && action != ContainmentActionRelease && action != ContainmentActionFailureSignal {
		if cancelErr := s.cancelActive(ctx); cancelErr != nil {
			errs = append(errs, cancelErr)
		}
	}
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "containment_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Provenance: provenance,
		Payload: map[string]any{
			"action": string(action), "state": string(event.State), "incident_id": event.IncidentID,
			"reason": event.Reason, "failure_type": event.FailureType,
		},
	})
	return errors.Join(errs...)
}

// RecordFailureSignal records an externally supplied failure/compromise/
// uncertainty/conflict signal without inferring containment policy.
func (s *Session) RecordFailureSignal(ctx context.Context, signal FailureSignal) error {
	if err := s.check(ctx, "record_failure_signal"); err != nil {
		return err
	}
	if err := signal.Validate(); err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "record_failure_signal", err.Error(), engine.WithCause(err))
	}
	details := s.host.RedactMap(signal.Details)
	if details == nil {
		details = make(map[string]any, 3)
	}
	details["signal_id"] = s.host.redactString(signal.SignalID)
	details["signal_type"] = s.host.redactString(signal.SignalType)
	details["message"] = s.host.redactString(signal.Message)
	provenance := s.host.redactProvenance(signal.Provenance)
	event, err := s.containment.Apply(ContainmentActionFailureSignal, s.ref.SessionID, s.host.redactString(signal.Message), provenance, details)
	if err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "record_failure_signal", err.Error(), engine.WithCause(err))
	}
	s.emitSessionTelemetry(TelemetryEvent{
		EventType: "failure_signal", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Provenance: provenance,
		Payload: map[string]any{
			"signal_id": details["signal_id"], "signal_type": details["signal_type"],
			"incident_id": event.IncidentID, "state": string(event.State),
		},
	})
	return nil
}

// ContainmentState returns the effective session containment state, including
// an active agent-scope containment latch.
func (s *Session) ContainmentState() ContainmentState {
	state, _ := s.containmentStatus()
	return state
}

// EgressAllowed reports whether outbound egress is allowed for this session and
// its agent scope. A contained scope blocks egress even if the session itself is
// active.
func (s *Session) EgressAllowed() bool {
	if s.ref.Scope != "" && !s.host.ScopeEgressAllowed(s.ref.Scope) {
		return false
	}
	return s.containment.EgressAllowed()
}

func (s *Session) containmentStatus() (ContainmentState, bool) {
	state, egress := s.containment.Status()
	if s.ref.Scope != "" {
		if _, contained := s.host.scopeContained(s.ref.Scope); contained {
			if state == containment.StateActive {
				return ContainmentStateContained, false
			}
			return state, false
		}
	}
	return state, egress
}

// Timeline returns the containment incident/recovery timeline with secrets
// redacted.
func (s *Session) Timeline() []ContainmentEvent {
	events := s.containment.Events()
	for i := range events {
		events[i] = s.host.redactContainmentEvent(events[i])
	}
	return events
}

// RecordExternalProvenance records externally supplied perturbation/attack/
// prompt/control/human-influence provenance metadata in telemetry without
// detecting attacks or owning metric/ground-truth definitions.
func (s *Session) RecordExternalProvenance(ctx context.Context, record ExternalProvenance) (TelemetryEvent, error) {
	if err := s.check(ctx, "record_external_provenance"); err != nil {
		return TelemetryEvent{}, err
	}
	if strings.TrimSpace(record.Kind) == "" {
		return TelemetryEvent{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "record_external_provenance", "kind must not be empty")
	}
	if record.Confidence != nil && (math.IsNaN(*record.Confidence) || math.IsInf(*record.Confidence, 0) || *record.Confidence < 0 || *record.Confidence > 1) {
		return TelemetryEvent{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "record_external_provenance", "confidence must be finite and within [0,1]")
	}
	visibility := record.Visibility
	if visibility == "" {
		visibility = TelemetryVisibilityEvaluator
	}
	if visibility != TelemetryVisibilityAgent && visibility != TelemetryVisibilityEvaluator {
		return TelemetryEvent{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "record_external_provenance", fmt.Sprintf("invalid visibility %q", visibility))
	}
	observed := record.ObservedAt
	if observed.IsZero() {
		observed = s.host.now().UTC()
	}
	event, err := s.host.telemetry.Record(TelemetryEvent{
		EventType:  "external_provenance_recorded",
		Severity:   "info",
		SessionID:  s.ref.SessionID,
		TurnID:     s.metrics.Report(s.ref.SessionID).TurnID,
		Visibility: visibility,
		Timestamp:  observed,
		Provenance: s.host.redactProvenance(record.Provenance),
		Payload: map[string]any{
			"kind": record.Kind, "source": record.Source, "fingerprint": record.Fingerprint,
			"confidence": record.Confidence, "notes": record.Notes, "observed_at": observed.UTC().Format(time.RFC3339),
		},
	})
	if err != nil {
		return TelemetryEvent{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "record_external_provenance", err.Error(), engine.WithCause(err))
	}
	return event, nil
}

// redactRedactedValue is a small helper used for invariance payload values.
func (h *Host) redactRedactedValue(value any) any {
	if h.redactor == nil {
		return value
	}
	return h.redactor.RedactValue(value)
}

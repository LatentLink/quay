package runtime

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/control"
)

// Telemetry returns the host's single fan-in telemetry hub.
func (h *Host) Telemetry() *TelemetryHub { return h.telemetry }

// TelemetryStats returns read-only telemetry retention/drop counters for
// polling paths that only need aggregate health rather than mutable hub access.
func (h *Host) TelemetryStats() TelemetryStats {
	stats := h.telemetry.Stats()
	return TelemetryStats{
		Retained:         stats.Retained,
		Retention:        stats.Retention,
		Evicted:          stats.Evicted,
		ProtectedEvicted: stats.ProtectedEvicted,
		Dropped:          h.telemetryDropped.Load(),
		Sequence:         stats.Sequence,
	}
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
			"quarantine clear/credential-valid signals require a configured TrustSignalVerifier and expired evidence fails closed as stale; trust signals, control records, and actuation hooks are unsigned local evidence unless an external authority/signature verifier is wired",
			"control intervention has no built-in actuator and returns unsupported/refused; control records and containment state are local evidence, not externally authenticated actuation",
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

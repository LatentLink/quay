package runtime

import (
	"context"
	"errors"
	"strings"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/containment"
)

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

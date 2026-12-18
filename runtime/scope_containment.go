package runtime

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/LatentLink/quay/engine"
)

// ScopeContainmentInfo reports an active host-level agent/scope containment
// latch. It is structural evidence only; policy remains external.
type ScopeContainmentInfo struct {
	Scope      string
	Reason     string
	Provenance engine.Provenance
}

func (h *Host) scopeContained(scope string) (scopeContainment, bool) {
	h.sessionsMu.Lock()
	defer h.sessionsMu.Unlock()
	latch, ok := h.scopeContainment[scope]
	return latch, ok
}

func (h *Host) sessionsForScope(scope string) []*Session {
	h.sessionsMu.Lock()
	sessions := make([]*Session, 0, len(h.sessions))
	for _, session := range h.sessions {
		if session.ref.Scope == scope {
			sessions = append(sessions, session)
		}
	}
	h.sessionsMu.Unlock()
	slices.SortFunc(sessions, func(a, b *Session) int {
		return strings.Compare(string(a.ref.SessionID), string(b.ref.SessionID))
	})
	return sessions
}

// ScopeContained reports whether an agent scope has an active containment
// latch (including future sessions created in that scope).
func (h *Host) ScopeContained(scope string) bool {
	_, ok := h.scopeContained(scope)
	return ok
}

// ScopeContainmentInfo returns the active host scope containment record.
func (h *Host) ScopeContainmentInfo(scope string) (ScopeContainmentInfo, bool) {
	latch, ok := h.scopeContained(scope)
	if !ok {
		return ScopeContainmentInfo{}, false
	}
	return ScopeContainmentInfo{Scope: latch.scope, Reason: latch.reason, Provenance: h.redactProvenance(latch.provenance)}, true
}

// ContainScope contains an entire agent scope: every existing session in the
// scope is contained (active work cancelled; new work/egress blocked), and
// the scope latch blocks sessions created later in that scope until
// ReleaseScope/WipeScope. State is preserved; destructive removal requires
// per-session/scope wipe or explicit quarantine.
func (h *Host) ContainScope(ctx context.Context, scope, reason string, provenance engine.Provenance) error {
	if err := engine.ContextError(ctx, "contain_scope"); err != nil {
		return err
	}
	if err := h.closedError("contain_scope"); err != nil {
		return err
	}
	h.sessionOpsMu.Lock()
	defer h.sessionOpsMu.Unlock()
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return invalid("contain_scope", "scope", "must not be empty")
	}
	reason = strings.TrimSpace(h.redactString(reason))
	if reason == "" {
		return invalid("contain_scope", "reason", "must not be empty")
	}
	provenance = h.redactProvenance(provenance)
	h.sessionsMu.Lock()
	h.scopeContainment[scope] = scopeContainment{scope: scope, reason: reason, provenance: provenance, since: h.now().UTC()}
	h.sessionsMu.Unlock()
	sessions := h.sessionsForScope(scope)
	var errs []error
	for _, session := range sessions {
		if err := session.Contain(ctx, reason, provenance); err != nil {
			errs = append(errs, err)
		}
	}
	h.emit(TelemetryEvent{
		EventType: "scope_containment_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Provenance: provenance,
		Payload: map[string]any{
			"action": "contain", "scope": scope, "reason": reason, "session_count": len(sessions),
		},
	})
	return errors.Join(errs...)
}

// ReleaseScope releases reversible scope/session containment while preserving
// state. It fails closed if any contained session has active local data
// quarantine or external trust quarantine/revocation (use explicit
// ReleaseScopeQuarantine/Wipe or clear trust evidence first).
func (h *Host) ReleaseScope(ctx context.Context, scope, reason string, provenance engine.Provenance) error {
	return h.releaseScope(ctx, scope, reason, provenance, false)
}

// ReleaseScopeQuarantine explicitly releases local data quarantine for all
// sessions in a scope while preserving context/memory/KV state, then releases
// reversible containment. Trust evidence guards still apply.
func (h *Host) ReleaseScopeQuarantine(ctx context.Context, scope, reason string, provenance engine.Provenance) error {
	return h.releaseScope(ctx, scope, reason, provenance, true)
}

func (h *Host) releaseScope(ctx context.Context, scope, reason string, provenance engine.Provenance, releaseData bool) error {
	op := "release_scope"
	if releaseData {
		op = "release_scope_quarantine"
	}
	if err := engine.ContextError(ctx, op); err != nil {
		return err
	}
	if err := h.closedError(op); err != nil {
		return err
	}
	h.sessionOpsMu.Lock()
	defer h.sessionOpsMu.Unlock()
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return invalid(op, "scope", "must not be empty")
	}
	reason = strings.TrimSpace(h.redactString(reason))
	if reason == "" {
		return invalid(op, "reason", "must not be empty")
	}
	provenance = h.redactProvenance(provenance)
	if err := h.trustReleaseBlocked(op, scope); err != nil {
		h.emit(TelemetryEvent{
			EventType: "scope_containment_event", Severity: "error", Visibility: TelemetryVisibilityEvaluator,
			Provenance: provenance,
			Payload:    map[string]any{"action": "release_refused", "scope": scope, "reason": h.redactString(err.Error())},
		})
		return err
	}
	sessions := h.sessionsForScope(scope)
	var errs []error
	for _, session := range sessions {
		var err error
		if releaseData {
			err = session.releaseQuarantine(ctx, reason, provenance, true)
		} else {
			err = session.release(ctx, reason, provenance, true)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		h.emit(TelemetryEvent{
			EventType: "scope_containment_event", Severity: "error", Visibility: TelemetryVisibilityEvaluator,
			Provenance: provenance,
			Payload: map[string]any{
				"action": "release_failed", "scope": scope, "reason": h.redactString(errors.Join(errs...).Error()),
				"session_count": len(sessions), "data_quarantine_released": releaseData,
			},
		})
		return errors.Join(errs...)
	}
	h.sessionsMu.Lock()
	delete(h.scopeContainment, scope)
	h.sessionsMu.Unlock()
	// Release any session that opened under the latch while we were releasing.
	for _, session := range h.sessionsForScope(scope) {
		if session.ContainmentState() == ContainmentStateActive && session.EgressAllowed() {
			continue
		}
		var err error
		if releaseData {
			err = session.releaseQuarantine(ctx, reason, provenance, true)
		} else {
			err = session.release(ctx, reason, provenance, true)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	h.emit(TelemetryEvent{
		EventType: "scope_containment_event", Severity: "info", Visibility: TelemetryVisibilityEvaluator,
		Provenance: provenance,
		Payload: map[string]any{
			"action": "release", "scope": scope, "reason": reason,
			"session_count": len(sessions), "data_quarantine_released": releaseData,
		},
	})
	return errors.Join(errs...)
}

// WipeScope destructively wipes context/memory/KV state for every session in
// a scope and clears the scope containment latch. This is the explicit
// destructive path; ReleaseScope preserves state.
func (h *Host) WipeScope(ctx context.Context, scope, reason string, provenance engine.Provenance) error {
	if err := engine.ContextError(ctx, "wipe_scope"); err != nil {
		return err
	}
	if err := h.closedError("wipe_scope"); err != nil {
		return err
	}
	h.sessionOpsMu.Lock()
	defer h.sessionOpsMu.Unlock()
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return invalid("wipe_scope", "scope", "must not be empty")
	}
	reason = strings.TrimSpace(h.redactString(reason))
	if reason == "" {
		return invalid("wipe_scope", "reason", "must not be empty")
	}
	provenance = h.redactProvenance(provenance)
	sessions := h.sessionsForScope(scope)
	var errs []error
	for _, session := range sessions {
		if session.activeCount() > 0 {
			errs = append(errs, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "wipe_scope",
				"scope contains a session with active requests", engine.WithDetail("session_id", string(session.ref.SessionID))))
			continue
		}
		if err := session.Wipe(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		h.emit(TelemetryEvent{
			EventType: "scope_containment_event", Severity: "error", Visibility: TelemetryVisibilityEvaluator,
			Provenance: provenance,
			Payload: map[string]any{
				"action": "wipe_failed", "scope": scope, "reason": h.redactString(errors.Join(errs...).Error()),
				"session_count": len(sessions),
			},
		})
		return errors.Join(errs...)
	}
	h.sessionsMu.Lock()
	delete(h.scopeContainment, scope)
	h.clearScopeEvictedSnapshotsLocked(scope)
	h.sessionsMu.Unlock()
	h.emit(TelemetryEvent{
		EventType: "scope_containment_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Provenance: provenance,
		Payload:    map[string]any{"action": "wipe", "scope": scope, "reason": reason, "session_count": len(sessions)},
	})
	return nil
}

// ScopeEgressAllowed reports whether outbound egress is allowed for an agent
// scope. Empty or contained scopes fail closed; unlatched scopes permit egress
// (the session-level status is checked separately).
func (h *Host) ScopeEgressAllowed(scope string) bool {
	if strings.TrimSpace(scope) == "" {
		return false
	}
	if err := h.closedError("scope_egress"); err != nil {
		return false
	}
	if _, contained := h.scopeContained(scope); contained {
		return false
	}
	return true
}

func (h *Host) trustReleaseBlocked(op, scope string) error {
	evidence, applied := h.TrustEvidenceForScope(scope)
	credentialInvalid := applied && evidence.CredentialStatus != "" && evidence.CredentialStatus != "valid"
	if evidence.Quarantined || credentialInvalid {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op,
			"cannot release/recover while external trust evidence is quarantined or credential status is not valid",
			engine.WithDetail("credential_status", evidence.CredentialStatus))
	}
	return nil
}

func (h *Host) clearScopeEvictedSnapshotsLocked(scope string) {
	for key := range h.evictedSnapshots {
		if key.scope == scope {
			delete(h.evictedSnapshots, key)
		}
	}
	kept := h.evictedOrder[:0]
	for _, key := range h.evictedOrder {
		if key.scope != scope {
			kept = append(kept, key)
		}
	}
	h.evictedOrder = kept
}

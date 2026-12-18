package runtime

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/recovery"
)

// Public facade aliases for recovery types.
type (
	RecoveryPolicy      = recovery.Policy
	RecoveryBlastRadius = recovery.BlastRadius
	RecoveryAction      = recovery.Action
	AffectedSession     = recovery.AffectedSession
	RecoveryReport      = recovery.Report
)

const (
	RecoveryBlastRadiusSession = recovery.BlastRadiusSession
	RecoveryBlastRadiusModel   = recovery.BlastRadiusModel
	RecoveryBlastRadiusHost    = recovery.BlastRadiusHost

	RecoveryActionRestartModel    = recovery.ActionRestartModel
	RecoveryActionFallbackSession = recovery.ActionFallbackSession
)

// RecoveryRequest asks the host to perform one explicit recovery action.
type RecoveryRequest struct {
	Action  RecoveryAction
	ModelID engine.ModelID
	Handle  engine.ModelHandle
	Session SessionRef
	Reason  string
}

func (h *Host) sessionsForModel(modelID engine.ModelID) []AffectedSession {
	h.sessionsMu.Lock()
	sessions := make([]*Session, 0, len(h.sessions))
	for _, session := range h.sessions {
		sessions = append(sessions, session)
	}
	h.sessionsMu.Unlock()
	affected := make([]AffectedSession, 0, len(sessions))
	now := h.now().UTC()
	window := h.config.Recovery.RecentWindow
	for _, session := range sessions {
		if !session.usesModel(modelID) || !session.recentlyActive(window, now) {
			continue
		}
		state, _ := session.containmentStatus()
		affected = append(affected, AffectedSession{
			SessionID:        session.ref.SessionID,
			Scope:            session.ref.Scope,
			ActiveRequests:   session.activeCount(),
			ContainmentState: string(state),
		})
	}
	slices.SortFunc(affected, func(a, b AffectedSession) int {
		if a.Scope != b.Scope {
			return strings.Compare(a.Scope, b.Scope)
		}
		return strings.Compare(string(a.SessionID), string(b.SessionID))
	})
	return affected
}

func (h *Host) allSessionsForModel(modelID engine.ModelID) []AffectedSession {
	h.sessionsMu.Lock()
	sessions := make([]*Session, 0, len(h.sessions))
	for _, session := range h.sessions {
		sessions = append(sessions, session)
	}
	h.sessionsMu.Unlock()
	affected := make([]AffectedSession, 0, len(sessions))
	for _, session := range sessions {
		if !session.usesModel(modelID) {
			continue
		}
		state, _ := session.containmentStatus()
		affected = append(affected, AffectedSession{
			SessionID: session.ref.SessionID, Scope: session.ref.Scope,
			ActiveRequests: session.activeCount(), ContainmentState: string(state),
		})
	}
	slices.SortFunc(affected, func(a, b AffectedSession) int {
		if a.Scope != b.Scope {
			return strings.Compare(a.Scope, b.Scope)
		}
		return strings.Compare(string(a.SessionID), string(b.SessionID))
	})
	return affected
}

// Recover performs one policy-checked local recovery action with per-agent
// blast-radius accounting. RestartModel is denied when the configured
// blast-radius policy does not permit the affected session set.
func (h *Host) Recover(ctx context.Context, request RecoveryRequest) (RecoveryReport, error) {
	if err := engine.ContextError(ctx, "recover"); err != nil {
		return RecoveryReport{}, err
	}
	reason := strings.TrimSpace(h.redactString(request.Reason))
	if reason == "" {
		return RecoveryReport{}, invalid("recover", "reason", "must not be empty")
	}
	report := RecoveryReport{
		Timestamp:         h.now().UTC(),
		Action:            request.Action,
		ModelID:           request.ModelID,
		Handle:            request.Handle,
		TargetSessionID:   request.Session.SessionID,
		TargetScope:       request.Session.Scope,
		PolicyBlastRadius: h.config.Recovery.BlastRadius,
		Allowed:           false,
		Reason:            reason,
		Affected:          []AffectedSession{},
	}
	switch request.Action {
	case recovery.ActionRestartModel:
		id := request.ModelID
		handle := request.Handle
		switch {
		case handle != "":
			handleID, _, ok := h.lookupHandle(handle)
			if !ok {
				return report, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "recover",
					fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
			}
			if id != "" && id != handleID {
				return report, invalid("recover", "model_id", "does not match handle model")
			}
			id = handleID
		case id != "":
			entry, ok := h.lookupModel(id)
			if !ok {
				return report, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "recover",
					fmt.Sprintf("model %q is not registered", id), engine.WithDetail("model_id", string(id)))
			}
			if entry.handle == "" {
				return report, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "recover",
					fmt.Sprintf("model %q is not loaded", id), engine.WithDetail("model_id", string(id)))
			}
			handle = entry.handle
		default:
			return report, invalid("recover", "model_id/handle", "must identify a model")
		}
		report.ModelID = id
		report.Handle = handle
		affected := h.sessionsForModel(id)
		decision := recovery.Evaluate(h.config.Recovery, recovery.ActionRestartModel, request.Session.SessionID, request.Session.Scope, affected)
		report.RequiredBlastRadius = decision.RequiredBlastRadius
		report.Allowed = decision.Allowed
		report.Affected = decision.Affected
		if !decision.Allowed {
			if decision.Reason != "" {
				report.Reason = h.redactString(decision.Reason)
			}
			h.emitRecoveryEvent(report)
			return report, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "recover",
				"recovery denied by blast-radius policy: "+report.Reason,
				engine.WithDetail("policy_blast_radius", string(report.PolicyBlastRadius)),
				engine.WithDetail("required_blast_radius", string(report.RequiredBlastRadius)))
		}
		// Deterministically drain/cancel in-flight affected work and notify all
		// sessions bound to the model (including idle bound sessions whose
		// binding handle becomes stale) before restart.
		affectedSet := make(map[string]bool, len(decision.Affected))
		for _, affected := range decision.Affected {
			affectedSet[affected.Scope+"/"+string(affected.SessionID)] = true
		}
		for _, affected := range h.allSessionsForModel(id) {
			key := affected.Scope + "/" + string(affected.SessionID)
			drained := false
			if affectedSet[key] {
				session, ok := h.existingSessionByKey(sessionKey{scope: affected.Scope, id: affected.SessionID})
				if ok && session.activeCount() > 0 {
					_ = session.cancelActive(ctx)
					drained = true
					report.Drained = append(report.Drained, affected)
				}
			}
			report.Notified = append(report.Notified, affected)
			h.emit(TelemetryEvent{
				EventType: "availability_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
				SessionID: affected.SessionID,
				Payload: map[string]any{
					"action": "recovery_affected", "model_id": string(id), "handle": string(handle),
					"scope": affected.Scope, "active_requests": affected.ActiveRequests,
					"containment_state": affected.ContainmentState, "drained": drained,
					"stale_handle": !affectedSet[key],
				},
			})
		}
		if _, err := h.RestartModel(ctx, handle); err != nil {
			h.emitRecoveryEvent(report)
			return report, err
		}
		report.Completed = true
		h.emitRecoveryEvent(report)
		return report, nil
	case recovery.ActionFallbackSession:
		if request.Session.SessionID == "" {
			return report, invalid("recover", "session_id", "must not be empty for fallback_session")
		}
		session, err := h.OpenSession(ctx, request.Session)
		if err != nil {
			return report, err
		}
		current := session.boundModel()
		if request.ModelID != "" {
			current = request.ModelID
		}
		if current == "" {
			return report, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "recover",
				"session has no bound model to fall back from")
		}
		state, _ := session.containmentStatus()
		affected := []AffectedSession{{
			SessionID: session.ref.SessionID, Scope: session.ref.Scope,
			ActiveRequests: session.activeCount(), ContainmentState: string(state),
		}}
		decision := recovery.Evaluate(h.config.Recovery, recovery.ActionFallbackSession, request.Session.SessionID, request.Session.Scope, affected)
		report.RequiredBlastRadius = decision.RequiredBlastRadius
		report.Allowed = decision.Allowed
		report.Affected = decision.Affected
		if !decision.Allowed {
			report.Reason = h.redactString(decision.Reason)
			h.emitRecoveryEvent(report)
			return report, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "recover",
				"recovery denied: "+report.Reason)
		}
		selection, err := h.resolveModel(current, false)
		if err != nil {
			report.Reason = h.redactString(err.Error())
			h.emitRecoveryEvent(report)
			return report, err
		}
		if err := session.BindModel(selection.Selected); err != nil {
			return report, err
		}
		report.ModelID = current
		report.Handle = selection.Handle
		report.Allowed = true
		report.Completed = true
		report.Reason = reason
		selection.Requested = current
		h.emitModelSelection("fallback_session", selection)
		h.emitRecoveryEvent(report)
		return report, nil
	default:
		return report, invalid("recover", "action", fmt.Sprintf("unknown recovery action %q", request.Action))
	}
}

func (h *Host) emitRecoveryEvent(report RecoveryReport) {
	refs := make([]string, len(report.Affected))
	for i, affected := range report.Affected {
		refs[i] = fmt.Sprintf("%s/%s", affected.Scope, affected.SessionID)
	}
	h.emit(TelemetryEvent{
		EventType: "recovery_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Payload: map[string]any{
			"action": string(report.Action), "model_id": string(report.ModelID), "handle": string(report.Handle),
			"target_session": report.TargetSessionID, "target_scope": report.TargetScope,
			"policy_blast_radius":   string(report.PolicyBlastRadius),
			"required_blast_radius": string(report.RequiredBlastRadius),
			"allowed":               report.Allowed, "completed": report.Completed,
			"reason": report.Reason, "affected": refs, "affected_count": len(report.Affected),
			"drained_count": len(report.Drained),
		},
	})
}

func (h *Host) handleEngineFailure(ctx context.Context, modelID engine.ModelID, handle engine.ModelHandle, ref SessionRef, err *engine.Error) {
	if err == nil || (err.Kind != engine.ErrOOM && err.Kind != engine.ErrDeviceLost) {
		return
	}
	id := modelID
	if lookedUp, _, ok := h.lookupHandle(handle); ok {
		id = lookedUp
	}
	current := false
	h.mu.Lock()
	if entry, ok := h.models[id]; ok && entry.handle == handle {
		entry.status = ModelStatusDegraded
		current = true
	}
	h.mu.Unlock()
	h.emit(TelemetryEvent{
		EventType: "availability_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		SessionID: ref.SessionID, Payload: map[string]any{
			"action": "degraded", "model_id": string(id), "handle": string(handle),
			"error_code": err.Code, "stale_handle": !current,
		},
	})
	if !h.config.Recovery.AutoRecoverOnFailure {
		return
	}
	cooldown := h.config.Recovery.AutoRecoverCooldown
	now := h.now().UTC()
	h.autoRecoveryMu.Lock()
	if last, ok := h.autoRecoveryLast[id]; ok && cooldown > 0 && now.Sub(last) < cooldown {
		h.autoRecoveryMu.Unlock()
		h.emit(TelemetryEvent{
			EventType: "availability_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
			SessionID: ref.SessionID, Payload: map[string]any{
				"action": "auto_recovery_skipped", "model_id": string(id), "handle": string(handle),
				"reason": "auto-recovery cooldown active",
			},
		})
		return
	}
	h.autoRecoveryLast[id] = now
	h.autoRecoveryMu.Unlock()
	if !current {
		h.emit(TelemetryEvent{
			EventType: "availability_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
			SessionID: ref.SessionID, Payload: map[string]any{
				"action": "auto_recovery_skipped", "model_id": string(id), "handle": string(handle),
				"reason": "stale model handle after restart",
			},
		})
		return
	}
	report, recErr := h.Recover(context.WithoutCancel(ctx), RecoveryRequest{
		Action: RecoveryActionRestartModel, ModelID: id, Handle: handle, Session: ref,
		Reason: "automatic recovery after " + err.Code,
	})
	if recErr != nil {
		h.emit(TelemetryEvent{
			EventType: "availability_event", Severity: "error", Visibility: TelemetryVisibilityEvaluator,
			SessionID: ref.SessionID, Payload: map[string]any{
				"action": "auto_recovery_failed", "model_id": string(id), "handle": string(handle),
				"allowed": report.Allowed, "reason": h.redactString(recErr.Error()),
			},
		})
	}
}

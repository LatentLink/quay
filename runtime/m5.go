package runtime

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/recovery"
	"github.com/LatentLink/quay/runtime/resources"
	"github.com/LatentLink/quay/runtime/scheduler"
)

// DefaultMaxQueuedRequests is a configurable host-local default, not a DICE
// notional threshold.
const DefaultMaxQueuedRequests = 64

// Public facade aliases for M5 resource/scheduling/recovery types.
type (
	RecoveryPolicy      = recovery.Policy
	RecoveryBlastRadius = recovery.BlastRadius
	RecoveryAction      = recovery.Action
	AffectedSession     = recovery.AffectedSession
	RecoveryReport      = recovery.Report
	SessionCapacity     = resources.SessionUsage
)

const (
	RecoveryBlastRadiusSession = recovery.BlastRadiusSession
	RecoveryBlastRadiusModel   = recovery.BlastRadiusModel
	RecoveryBlastRadiusHost    = recovery.BlastRadiusHost

	RecoveryActionRestartModel    = recovery.ActionRestartModel
	RecoveryActionFallbackSession = recovery.ActionFallbackSession
)

// CapacityReport is host-local capacity/throughput/latency diagnostics. It is
// operational diagnostics, not TA3 metric definitions or notional thresholds.
type CapacityReport struct {
	GeneratedAt             time.Time
	Timebase                Timebase
	ParallelSlots           int
	ContextWindowPerSlot    int
	EffectiveContextTokens  int
	MaxConcurrentRequests   int
	MaxQueuedRequests       int
	PerSessionMaxConcurrent int
	PerSessionMaxQueued     int
	ActiveRequests          int
	QueuedRequests          int
	Admitted                uint64
	Released                uint64
	RejectedQueueFull       uint64
	RejectedQuota           uint64
	Canceled                uint64
	Sessions                []SessionCapacity
	Overloaded              bool
	Degraded                bool
	Reason                  string
	Notes                   []string
}

// RecoveryRequest asks the host to perform one explicit recovery action.
type RecoveryRequest struct {
	Action  RecoveryAction
	ModelID engine.ModelID
	Handle  engine.ModelHandle
	Session SessionRef
	Reason  string
}

// BoundModel returns the session's explicitly/session-bound model identifier.
func (s *Session) BoundModel() engine.ModelID { return s.boundModel() }

// ModelSelection reports configured model selection/fallback resolution and
// explicit degraded signaling.
type ModelSelection struct {
	Requested engine.ModelID
	Selected  engine.ModelID
	Handle    engine.ModelHandle
	Status    ModelStatus
	Fallback  bool
	Degraded  bool
	Reason    string
}

func (h *Host) acquireAdmission(ctx context.Context, op string, request engine.GenerateRequest) (*scheduler.Lease, error) {
	lease, err := h.scheduler.Acquire(ctx, scheduler.Request{
		ID:        request.RequestID,
		SessionID: request.Session.SessionID,
		Scope:     request.Session.MemoryScope,
		Priority:  request.Priority,
		Deadline:  request.Deadline,
	})
	h.emitSchedulerEvent(op, request, lease, err)
	return lease, err
}

func (h *Host) emitSchedulerEvent(op string, request engine.GenerateRequest, lease *scheduler.Lease, err error) {
	stats := h.scheduler.Snapshot()
	payload := map[string]any{
		"op": op, "request_id": request.RequestID, "session_id": request.Session.SessionID,
		"scope": request.Session.MemoryScope, "priority": request.Priority,
		"active": stats.Active, "queued": stats.Queued,
		"max_concurrent": stats.MaxConcurrent, "max_queued": stats.MaxQueued,
	}
	severity := "info"
	if err == nil && lease != nil {
		payload["outcome"] = "admitted"
		payload["queue_wait_ms"] = lease.Wait().Milliseconds()
	} else {
		severity = "warning"
		payload["outcome"] = "rejected"
		if structured, ok := engine.AsError(err); ok {
			payload["error_code"] = structured.Code
		}
	}
	h.emit(TelemetryEvent{
		EventType: "scheduler_admission", Severity: severity, Visibility: TelemetryVisibilityEvaluator,
		SessionID: request.Session.SessionID, RequestID: request.RequestID, Payload: payload,
	})
}

// CapacityReport returns host-local admission/accounting/resource diagnostics.
func (h *Host) CapacityReport() CapacityReport {
	sched := h.scheduler.Snapshot()
	accounted := h.accountant.Snapshot()
	type key struct {
		scope string
		id    engine.SessionID
	}
	bySession := make(map[key]SessionCapacity, len(accounted)+len(sched.Sessions))
	for _, usage := range accounted {
		bySession[key{scope: usage.Scope, id: usage.SessionID}] = usage
	}
	for _, stats := range sched.Sessions {
		k := key{scope: stats.Scope, id: stats.SessionID}
		usage := bySession[k]
		if usage.SessionID == "" {
			usage.SessionID = stats.SessionID
			usage.Scope = stats.Scope
		}
		usage.Active = stats.Active
		usage.Queued = stats.Queued
		bySession[k] = usage
	}
	sessions := make([]SessionCapacity, 0, len(bySession))
	for _, usage := range bySession {
		sessions = append(sessions, usage)
	}
	slices.SortFunc(sessions, func(a, b SessionCapacity) int {
		if a.Scope != b.Scope {
			return strings.Compare(a.Scope, b.Scope)
		}
		return strings.Compare(string(a.SessionID), string(b.SessionID))
	})
	effective := h.effective
	overloaded := false
	switch {
	case sched.MaxQueued > 0 && sched.Queued >= sched.MaxQueued:
		overloaded = true
	case sched.MaxConcurrent > 0 && sched.Active >= sched.MaxConcurrent && sched.Queued > 0:
		overloaded = true
	}
	degraded, reason := h.hostDegradedReason()
	report := CapacityReport{
		GeneratedAt:             h.now().UTC(),
		Timebase:                h.timebase,
		ParallelSlots:           effective.ParallelSlots,
		ContextWindowPerSlot:    effective.ContextWindowPerSlot,
		EffectiveContextTokens:  effective.EffectiveContextTokens,
		MaxConcurrentRequests:   effective.MaxConcurrentRequests,
		MaxQueuedRequests:       effective.MaxQueuedRequests,
		PerSessionMaxConcurrent: effective.PerSessionMaxConcurrent,
		PerSessionMaxQueued:     effective.PerSessionMaxQueued,
		ActiveRequests:          sched.Active,
		QueuedRequests:          sched.Queued,
		Admitted:                sched.Admitted,
		Released:                sched.Released,
		RejectedQueueFull:       sched.RejectedQueueFull,
		RejectedQuota:           sched.RejectedQuota,
		Canceled:                sched.Canceled,
		Sessions:                sessions,
		Overloaded:              overloaded,
		Degraded:                degraded,
		Reason:                  reason,
		Notes: []string{
			"host-local operational diagnostics only; no central scheduler, global truth, or DICE notional thresholds",
			"queue/concurrency/session limits are configurable policy; scale counts and metric definitions remain TA3/external",
		},
	}
	return report
}

func (h *Host) hostDegradedReason() (bool, string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ids := make([]engine.ModelID, 0, len(h.models))
	for id, entry := range h.models {
		if entry.status == ModelStatusDegraded {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if len(ids) == 0 {
		return false, ""
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = string(id)
	}
	return true, "degraded models: " + strings.Join(parts, ",")
}

// SelectModel resolves a requested model through configured fallbacks with
// explicit fallback/degraded signaling. It never silently masks unavailability.
func (h *Host) SelectModel(ctx context.Context, requested engine.ModelID) (ModelSelection, error) {
	if err := engine.ContextError(ctx, "select_model"); err != nil {
		return ModelSelection{}, err
	}
	if requested == "" {
		return ModelSelection{}, invalid("select_model", "model_id", "must not be empty")
	}
	selection, err := h.resolveModel(requested, true)
	if err != nil {
		return ModelSelection{}, err
	}
	h.emitModelSelection("select_model", selection)
	return selection, nil
}

func (h *Host) resolveModel(requested engine.ModelID, allowRequested bool) (ModelSelection, error) {
	seen := make(map[engine.ModelID]bool)
	current := requested
	first := true
	for {
		if seen[current] {
			return ModelSelection{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "select_model",
				fmt.Sprintf("fallback cycle includes model %q", current), engine.WithDetail("model_id", string(current)))
		}
		seen[current] = true
		check := allowRequested || !first
		if check {
			if entry, ok := h.lookupModel(current); ok && entry.handle != "" &&
				(entry.status == ModelStatusReady || entry.status == ModelStatusDegraded) {
				selection := ModelSelection{
					Requested: requested,
					Selected:  current,
					Handle:    entry.handle,
					Status:    entry.status,
					Fallback:  current != requested,
					Degraded:  current != requested || entry.status == ModelStatusDegraded,
				}
				if selection.Fallback {
					selection.Reason = fmt.Sprintf("model %q unavailable; selected configured fallback %q", requested, current)
				} else if entry.status == ModelStatusDegraded {
					selection.Reason = fmt.Sprintf("model %q is degraded", current)
				}
				return selection, nil
			}
		}
		first = false
		next, ok := h.config.FallbackModels[current]
		if !ok {
			return ModelSelection{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "select_model",
				fmt.Sprintf("model %q is not ready and no usable fallback is configured", requested),
				engine.WithDetail("model_id", string(requested)))
		}
		current = next
	}
}

func (h *Host) emitModelSelection(action string, selection ModelSelection) {
	if !selection.Fallback && !selection.Degraded {
		return
	}
	h.emit(TelemetryEvent{
		EventType: "availability_event", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Payload: map[string]any{
			"action": action, "requested_model_id": string(selection.Requested),
			"selected_model_id": string(selection.Selected), "handle": string(selection.Handle),
			"status": string(selection.Status), "fallback": selection.Fallback, "degraded": selection.Degraded,
			"reason": h.redactString(selection.Reason),
		},
	})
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

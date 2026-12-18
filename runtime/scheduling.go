package runtime

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/resources"
	"github.com/LatentLink/quay/runtime/scheduler"
)

// DefaultMaxQueuedRequests is a configurable host-local default, not a DICE
// notional threshold.
const DefaultMaxQueuedRequests = 64

// SessionCapacity is local session resource-usage diagnostics.
type SessionCapacity = resources.SessionUsage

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

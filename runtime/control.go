package runtime

import (
	"context"
	"fmt"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/containment"
	"github.com/LatentLink/quay/runtime/control"
)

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

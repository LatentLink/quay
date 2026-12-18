package runtime

import (
	"context"
	"fmt"

	"github.com/LatentLink/quay/engine"
)

// Probe returns live capability evidence while enforcing declared-vs-effective
// distinction and closed/shallow deep-hook refusal.
func (h *Host) Probe(ctx context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
	if err := engine.ContextError(ctx, "probe"); err != nil {
		return engine.ProbeResult{}, err
	}
	if request.ModelHandle == "" {
		return engine.ProbeResult{}, invalid("probe", "model_handle", "must not be empty")
	}
	if request.Name == "" {
		return engine.ProbeResult{}, invalid("probe", "name", "must not be empty")
	}
	_, entry, ok := h.lookupHandle(request.ModelHandle)
	if !ok {
		return engine.ProbeResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "probe",
			fmt.Sprintf("model handle %q is not loaded", request.ModelHandle), engine.WithDetail("handle", string(request.ModelHandle)))
	}
	capability, ok := findCapability(entry.descriptor.Capabilities, request.Name)
	if !ok {
		return engine.ProbeResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUndeclaredCapability, "probe",
			fmt.Sprintf("capability %q is not declared", request.Name), engine.WithDetail("capability", request.Name))
	}
	if request.Kind == "" {
		request.Kind = capability.Kind
	}
	if request.HookKind == "" {
		request.HookKind = capability.HookKind
	}
	if err := request.Validate(); err != nil {
		return engine.ProbeResult{}, err
	}
	if request.Kind != capability.Kind || request.HookKind != capability.HookKind {
		return engine.ProbeResult{}, invalid("probe", "kind",
			fmt.Sprintf("capability %q is declared as kind %q hook %q, not %q/%q",
				request.Name, capability.Kind, capability.HookKind, request.Kind, request.HookKind))
	}
	if !entry.descriptor.Profile.AllowsDeepHooks() &&
		(request.Kind.IsDeep() || request.HookKind != "" || capability.Kind.IsDeep() || capability.HookKind != "") {
		result := engine.ProbeResult{
			Name:        capability.Name,
			Kind:        capability.Kind,
			HookKind:    capability.HookKind,
			Declared:    capability.Declared,
			Effective:   engine.AvailabilityUnavailable,
			Inferred:    false,
			Evidence:    "runtime profile guard",
			Reason:      fmt.Sprintf("profile %q does not expose deep hooks", entry.descriptor.Profile),
			CheckedAt:   h.now().UTC(),
			Environment: h.config.Environment,
		}
		result.Reason = h.redactString(result.Reason)
		result.Evidence = h.redactString(result.Evidence)
		if err := result.Validate(); err != nil {
			return engine.ProbeResult{}, malformed("probe", "invalid profile-guarded probe result", err)
		}
		h.emit(TelemetryEvent{
			EventType: "probe", Severity: "info", Visibility: TelemetryVisibilityAgent,
			Payload: map[string]any{
				"capability": capability.Name, "declared": string(result.Declared),
				"effective": string(result.Effective), "inferred": result.Inferred, "reason": result.Reason,
			},
		})
		return result, nil
	}
	result, err := entry.adapter.Probe(ctx, request)
	if err != nil {
		return engine.ProbeResult{}, h.mapError("probe", err)
	}
	if err := result.Validate(); err != nil {
		return engine.ProbeResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeInvalidProbeResult, "probe",
			"invalid probe result", engine.WithCause(err))
	}
	if result.Name != request.Name {
		return engine.ProbeResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeInvalidProbeResult, "probe",
			fmt.Sprintf("probe result name %q does not match request %q", result.Name, request.Name))
	}
	result.Name = capability.Name
	result.Kind = capability.Kind
	result.HookKind = capability.HookKind
	result.Declared = capability.Declared

	if result.Inferred && result.Effective == engine.AvailabilityAvailable {
		result.Effective = engine.AvailabilityDegraded
		if result.Reason == "" {
			result.Reason = "inferred capability requires live confirmation"
		}
	}
	if capability.Declared == engine.AvailabilityUnavailable && result.Effective == engine.AvailabilityAvailable {
		result.Effective = engine.AvailabilityUnavailable
		if result.Reason == "" {
			result.Reason = capability.Reason
		}
		if result.Reason == "" {
			result.Reason = "capability declared unavailable"
		}
	}
	result.Reason = h.redactString(result.Reason)
	result.Evidence = h.redactString(result.Evidence)
	if err := result.Validate(); err != nil {
		return engine.ProbeResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeInvalidProbeResult, "probe",
			"invalid probe result after runtime normalization", engine.WithCause(err))
	}
	h.emit(TelemetryEvent{
		EventType: "probe", Severity: "info", Visibility: TelemetryVisibilityAgent,
		Payload: map[string]any{
			"capability": capability.Name, "declared": string(result.Declared),
			"effective": string(result.Effective), "inferred": result.Inferred, "reason": result.Reason,
		},
	})
	return result, nil
}

// DeepHook invokes an optional open/deep hook after checking profile and
// declared capability honesty.
func (h *Host) DeepHook(ctx context.Context, request engine.DeepHookRequest) (engine.DeepHookResult, error) {
	if err := engine.ContextError(ctx, "deep_hook"); err != nil {
		return engine.DeepHookResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.DeepHookResult{}, err
	}
	_, entry, ok := h.lookupHandle(request.ModelHandle)
	if !ok {
		return engine.DeepHookResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "deep_hook",
			fmt.Sprintf("model handle %q is not loaded", request.ModelHandle), engine.WithDetail("handle", string(request.ModelHandle)))
	}
	session, err := h.OpenSession(ctx, SessionRef{SessionID: request.Session.SessionID, Scope: request.Session.MemoryScope})
	if err != nil {
		return engine.DeepHookResult{}, err
	}
	if err := session.ensureOperational(ctx, "deep_hook"); err != nil {
		return engine.DeepHookResult{}, err
	}
	if err := session.ValidateKVHandle(ctx, request.Session.KVHandle); err != nil {
		return engine.DeepHookResult{}, err
	}
	if err := session.checkModelBinding("deep_hook", entry.descriptor.ID); err != nil {
		return engine.DeepHookResult{}, err
	}
	if !entry.descriptor.Profile.AllowsDeepHooks() {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("profile %q does not expose deep hooks", entry.descriptor.Profile))
	}
	if entry.status != ModelStatusReady && entry.status != ModelStatusDegraded {
		return engine.DeepHookResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "deep_hook",
			"model is not ready", engine.WithDetail("handle", string(request.ModelHandle)))
	}
	if entry.descriptor.ContextWindow > 0 {
		for i, position := range request.TokenPositions {
			if position >= entry.descriptor.ContextWindow {
				return engine.DeepHookResult{}, invalid("deep_hook", fmt.Sprintf("token_positions[%d]", i),
					fmt.Sprintf("must be smaller than context window %d", entry.descriptor.ContextWindow))
			}
		}
	}
	capability, ok := availableHookCapability(entry.descriptor.Capabilities, request.Kind)
	if !ok {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("deep hook %q is not declared available", request.Kind))
	}
	probe, err := h.Probe(ctx, engine.ProbeRequest{ModelHandle: request.ModelHandle, Name: capability.Name})
	if err != nil {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("deep hook %q live probe failed", request.Kind))
	}
	if probe.Effective != engine.AvailabilityAvailable {
		reason := probe.Reason
		if reason == "" {
			reason = "capability is not effectively available"
		}
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("deep hook %q is not effectively available: %s", request.Kind, reason))
	}
	provider, ok := entry.adapter.(engine.DeepHookProvider)
	if !ok {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			"adapter does not implement deep hooks")
	}
	session.bindModelIfUnset(entry.descriptor.ID)
	activeCtx, finishActive, err := session.beginActive(ctx, entry.descriptor.ID, func(c context.Context) error {
		return entry.adapter.Cancel(c, engine.CancelRequest{
			RequestID:   engine.RequestID("deephook:" + string(request.Kind)),
			ModelHandle: request.ModelHandle,
			SessionID:   request.Session.SessionID,
			TurnID:      request.Session.TurnID,
			Reason:      "containment",
		})
	})
	if err != nil {
		return engine.DeepHookResult{}, err
	}
	defer finishActive()
	result, err := provider.DeepHook(activeCtx, request)
	if err != nil {
		return engine.DeepHookResult{}, h.redactEngineError(h.mapError("deep_hook", err))
	}
	if err := result.Validate(); err != nil {
		return engine.DeepHookResult{}, malformed("deep_hook", "invalid deep hook result", err)
	}
	if result.Kind != request.Kind {
		return engine.DeepHookResult{}, malformed("deep_hook",
			fmt.Sprintf("result kind %q does not match request %q", result.Kind, request.Kind), nil)
	}
	if result.Metadata.SessionID != request.Session.SessionID {
		return engine.DeepHookResult{}, malformed("deep_hook", "deep hook metadata session does not match request session", nil)
	}
	if request.Session.TurnID != "" && result.Metadata.TurnID != request.Session.TurnID {
		return engine.DeepHookResult{}, malformed("deep_hook", "deep hook metadata turn does not match request turn", nil)
	}
	h.emit(TelemetryEvent{
		EventType: "deep_hook", Severity: "info", Visibility: TelemetryVisibilityAgent,
		SessionID: request.Session.SessionID, TurnID: request.Session.TurnID,
		Payload: map[string]any{
			"kind": string(request.Kind), "operation": string(request.Operation.Normalized()),
			"shape": result.Metadata.Shape, "dtype": result.Metadata.DType,
			"units": result.Metadata.Units, "scale": result.Metadata.Scale,
		},
	})
	return result, nil
}

func findCapability(capabilities []engine.Capability, name string) (engine.Capability, bool) {
	for _, capability := range capabilities {
		if capability.Name == name {
			return capability, true
		}
	}
	return engine.Capability{}, false
}

func availableHookCapability(capabilities []engine.Capability, kind engine.DeepHookKind) (engine.Capability, bool) {
	capabilityKind := kind.CapabilityKind()
	for _, capability := range capabilities {
		if capability.Kind == capabilityKind && capability.HookKind == kind && capability.Declared == engine.AvailabilityAvailable {
			return capability, true
		}
	}
	return engine.Capability{}, false
}

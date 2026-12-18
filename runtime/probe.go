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
	result, err := entry.adapter.Probe(ctx, request)
	if err != nil {
		return engine.ProbeResult{}, engine.MapError("probe", err)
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

	if !entry.descriptor.Profile.AllowsDeepHooks() &&
		(request.Kind.IsDeep() || request.HookKind != "" || capability.Kind.IsDeep() || capability.HookKind != "") {
		result.Effective = engine.AvailabilityUnavailable
		result.Inferred = false
		result.Reason = fmt.Sprintf("profile %q does not expose deep hooks", entry.descriptor.Profile)
		result.Evidence += "; profile guard"
	}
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
	if err := result.Validate(); err != nil {
		return engine.ProbeResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeInvalidProbeResult, "probe",
			"invalid probe result after runtime normalization", engine.WithCause(err))
	}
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
	if !entry.descriptor.Profile.AllowsDeepHooks() {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("profile %q does not expose deep hooks", entry.descriptor.Profile))
	}
	if entry.status != ModelStatusReady && entry.status != ModelStatusDegraded {
		return engine.DeepHookResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "deep_hook",
			"model is not ready", engine.WithDetail("handle", string(request.ModelHandle)))
	}
	if !declaresAvailableHook(entry.descriptor.Capabilities, request.Kind) {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("deep hook %q is not declared available", request.Kind))
	}
	provider, ok := entry.adapter.(engine.DeepHookProvider)
	if !ok {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			"adapter does not implement deep hooks")
	}
	result, err := provider.DeepHook(ctx, request)
	if err != nil {
		return engine.DeepHookResult{}, engine.MapError("deep_hook", err)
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

func declaresAvailableHook(capabilities []engine.Capability, kind engine.DeepHookKind) bool {
	capabilityKind := kind.CapabilityKind()
	for _, capability := range capabilities {
		if capability.Kind == capabilityKind && capability.HookKind == kind && capability.Declared == engine.AvailabilityAvailable {
			return true
		}
	}
	return false
}

package conformance

import (
	"fmt"
	"strings"

	"github.com/LatentLink/quay/engine"
)

// CheckNoLogLeak verifies an error text does not include unattributed raw
// engine log text.
func CheckNoLogLeak(text, rawMarker string) error {
	if rawMarker == "" {
		return nil
	}
	if strings.Contains(text, rawMarker) {
		return fmt.Errorf("error leaked raw engine log marker %q", rawMarker)
	}
	return nil
}

// CheckProbeResult verifies declared-vs-effective capability probe honesty for
// one descriptor capability.
func CheckProbeResult(descriptor engine.ModelDescriptor, capability engine.Capability, probe engine.ProbeResult) error {
	if err := probe.Validate(); err != nil {
		return fmt.Errorf("probe %q invalid: %w", capability.Name, err)
	}
	if probe.Name != capability.Name || probe.Kind != capability.Kind || probe.HookKind != capability.HookKind {
		return fmt.Errorf("probe %q identity mismatch: got name=%q kind=%q hook=%q, want name=%q kind=%q hook=%q",
			capability.Name, probe.Name, probe.Kind, probe.HookKind, capability.Name, capability.Kind, capability.HookKind)
	}
	if probe.Declared != capability.Declared {
		return fmt.Errorf("probe %q declared %q does not match descriptor %q", capability.Name, probe.Declared, capability.Declared)
	}
	if !descriptor.Profile.AllowsDeepHooks() && (capability.Kind.IsDeep() || capability.HookKind != "") &&
		probe.Effective != engine.AvailabilityUnavailable {
		return fmt.Errorf("closed/shallow probe %q claimed effective %q", capability.Name, probe.Effective)
	}
	if capability.Declared != engine.AvailabilityAvailable && probe.Effective == engine.AvailabilityAvailable {
		return fmt.Errorf("probe %q drift: declared %q but reported effective available", capability.Name, capability.Declared)
	}
	if probe.Inferred && probe.Effective == engine.AvailabilityAvailable {
		return fmt.Errorf("probe %q derived positive availability from inference", capability.Name)
	}
	if probe.Effective != engine.AvailabilityAvailable && probe.Reason == "" {
		return fmt.Errorf("probe %q missing unavailable reason", capability.Name)
	}
	return nil
}

// CheckDeepHookResult verifies deep-hook metadata, session attribution, and
// log-probability unit/scale explicitness.
func CheckDeepHookResult(request engine.DeepHookRequest, result engine.DeepHookResult) error {
	if err := result.Validate(); err != nil {
		return fmt.Errorf("deep hook result invalid: %w", err)
	}
	if result.Kind != request.Kind {
		return fmt.Errorf("deep hook kind %q does not match request %q", result.Kind, request.Kind)
	}
	if result.Metadata.SessionID != request.Session.SessionID {
		return fmt.Errorf("deep hook metadata session %q does not match request %q", result.Metadata.SessionID, request.Session.SessionID)
	}
	if request.Session.TurnID != "" && result.Metadata.TurnID != request.Session.TurnID {
		return fmt.Errorf("deep hook metadata turn %q does not match request %q", result.Metadata.TurnID, request.Session.TurnID)
	}
	if result.Metadata.Units == "" || result.Metadata.Scale == "" || result.Metadata.DType == "" {
		return fmt.Errorf("deep hook metadata missing units/scale/dtype")
	}
	if result.Kind == engine.DeepHookLogits {
		units := strings.ToLower(strings.TrimSpace(result.Metadata.Units))
		switch units {
		case "raw", "unspecified", "unknown", "unitless", "arbitrary":
			return fmt.Errorf("deep hook logits units %q are ambiguous; must distinguish probability, log_probability, or raw logits",
				result.Metadata.Units)
		}
	}
	return nil
}

func validateStructuredError(err error, wantCode string) error {
	if err == nil {
		return fmt.Errorf("expected structured error, got nil")
	}
	structured, ok := engine.AsError(err)
	if !ok {
		return fmt.Errorf("error is not structured: %w", err)
	}
	if err := structured.Validate(); err != nil {
		return fmt.Errorf("structured error invalid: %w", err)
	}
	if wantCode != "" && !engine.HasCode(err, wantCode) {
		return fmt.Errorf("got %w, want code %s", err, wantCode)
	}
	return checkErrorHygiene(structured)
}

func checkErrorHygiene(structured *engine.Error) error {
	if structured == nil {
		return fmt.Errorf("nil structured error")
	}
	if strings.ContainsAny(structured.Error(), "\r\n") {
		return fmt.Errorf("structured error carries multi-line/raw log text")
	}
	for key, value := range structured.Details {
		normalized := strings.ToLower(strings.TrimSpace(key))
		switch normalized {
		case "stderr", "stdout", "raw_log", "log", "log_excerpt", "raw_stderr", "raw_stdout":
			return fmt.Errorf("structured error detail %q exposes raw engine log content", key)
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("structured error detail %q carries raw log text", key)
		}
	}
	return nil
}

func checkCacheScopingDeclaration(descriptor engine.ModelDescriptor) error {
	if err := descriptor.Caches.Validate(); err != nil {
		return fmt.Errorf("cache scoping declaration invalid: %w", err)
	}
	return nil
}

func checkDescriptorDeterminism(descriptor engine.ModelDescriptor) error {
	if descriptor.Determinism.Precision == "" && descriptor.Determinism.NonDeterminismNotice == "" {
		return fmt.Errorf("descriptor must declare determinism precision or a non-determinism notice")
	}
	return nil
}

func checkDeterminismMatch(descriptor engine.ModelDescriptor, got engine.DeterminismInfo) error {
	if got.Reproducible != descriptor.Determinism.Reproducible ||
		got.SeedSupported != descriptor.Determinism.SeedSupported ||
		got.Precision != descriptor.Determinism.Precision ||
		got.NonDeterminismNotice != descriptor.Determinism.NonDeterminismNotice {
		return fmt.Errorf("determinism metadata %+v does not match descriptor %+v", got, descriptor.Determinism)
	}
	return nil
}

func checkGenerationResult(descriptor engine.ModelDescriptor, request engine.GenerateRequest, result engine.GenerationResult) error {
	if err := result.Validate(); err != nil {
		return fmt.Errorf("generation result invalid: %w", err)
	}
	if result.RequestID != request.RequestID || result.ModelHandle != request.ModelHandle ||
		result.SessionID != request.Session.SessionID || result.TurnID != request.Session.TurnID {
		return fmt.Errorf("generation result identity mismatch: got request=%q model=%q session=%q turn=%q",
			result.RequestID, result.ModelHandle, result.SessionID, result.TurnID)
	}
	if result.Stats.Applied.ModelID != descriptor.ID || result.Stats.Applied.ModelVersion != descriptor.Version {
		return fmt.Errorf("generation result applied model %q/%q does not match descriptor %q/%q",
			result.Stats.Applied.ModelID, result.Stats.Applied.ModelVersion, descriptor.ID, descriptor.Version)
	}
	if request.Config.Seed != nil {
		if result.Stats.Applied.Seed == nil || *result.Stats.Applied.Seed != *request.Config.Seed {
			return fmt.Errorf("generation result did not echo requested seed %d", *request.Config.Seed)
		}
	}
	if err := checkDeterminismMatch(descriptor, result.Stats.Determinism); err != nil {
		return fmt.Errorf("generation result %w", err)
	}
	return nil
}

func capabilityAvailable(descriptor engine.ModelDescriptor, kind engine.CapabilityKind) bool {
	for _, capability := range descriptor.Capabilities {
		if capability.Kind == kind && capability.Declared == engine.AvailabilityAvailable {
			return true
		}
	}
	return false
}

func expectUnavailableError(err error, allowedKinds ...engine.ErrorKind) error {
	if err == nil {
		return fmt.Errorf("expected structured unavailable error, got nil")
	}
	structured, ok := engine.AsError(err)
	if !ok {
		return fmt.Errorf("error is not structured: %w", err)
	}
	if err := validateStructuredError(err, ""); err != nil {
		return err
	}
	for _, kind := range allowedKinds {
		if structured.Kind == kind {
			return nil
		}
	}
	if len(allowedKinds) == 0 {
		return nil
	}
	return fmt.Errorf("got kind %q, want one of %v", structured.Kind, allowedKinds)
}

package conformance

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/LatentLink/quay/conformance/harnessports"
	"github.com/LatentLink/quay/engine"
)

func checkHostProbeSet(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	for _, capability := range descriptor.Capabilities {
		probe, err := host.Probe(ctx, engine.ProbeRequest{
			ModelHandle: handle, Name: capability.Name, Kind: capability.Kind, HookKind: capability.HookKind,
		})
		if err != nil {
			return fmt.Errorf("probe %q: %w", capability.Name, err)
		}
		if err := CheckProbeResult(descriptor, capability, probe); err != nil {
			return err
		}
	}
	_, err := host.Probe(ctx, engine.ProbeRequest{
		ModelHandle: handle, Name: "undeclared-conformance-capability", Kind: engine.CapabilityGeneration,
	})
	if err == nil {
		return errors.New("undeclared probe returned nil error")
	}
	if !engine.HasCode(err, engine.CodeUndeclaredCapability) {
		return fmt.Errorf("undeclared probe = %w, want UNDECLARED_CAPABILITY", err)
	}
	return validateStructuredError(err, engine.CodeUndeclaredCapability)
}

func checkHostStreamResult(stream engine.Stream, request engine.GenerateRequest) error {
	if stream == nil {
		return errors.New("nil host stream")
	}
	lastSequence := -1
	terminal := false
	var terminalStats *engine.GenerationStats
	for i := 0; i < 1024; i++ {
		frame, err := stream.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			_ = stream.Close()
			return validateStructuredError(err, "")
		}
		if err := frame.Validate(); err != nil {
			_ = stream.Close()
			return err
		}
		if frame.RequestID != request.RequestID || frame.Sequence <= lastSequence {
			_ = stream.Close()
			return fmt.Errorf("stream frame identity/sequence mismatch")
		}
		lastSequence = frame.Sequence
		if frame.Kind == engine.StreamFrameTerminal {
			terminal = true
			terminalStats = frame.Stats
			break
		}
	}
	if !terminal || terminalStats == nil {
		_ = stream.Close()
		return errors.New("host stream never produced terminal frame with stats")
	}
	if err := terminalStats.Validate(); err != nil {
		_ = stream.Close()
		return fmt.Errorf("terminal stats invalid: %w", err)
	}
	if frame, err := stream.Next(); err == nil {
		_ = stream.Close()
		return fmt.Errorf("stream after terminal = frame=%+v err=nil, want EOF", frame)
	} else if !errors.Is(err, io.EOF) {
		_ = stream.Close()
		return fmt.Errorf("stream after terminal = frame=%+v err=%w, want EOF", frame, err)
	}
	if err := stream.Close(); err != nil {
		return fmt.Errorf("stream close: %w", err)
	}
	if err := stream.Close(); err != nil {
		return fmt.Errorf("stream second close: %w", err)
	}
	if frame, err := stream.Next(); err == nil {
		return fmt.Errorf("stream next after close = frame=%+v err=nil, want EOF", frame)
	} else if !errors.Is(err, io.EOF) {
		return fmt.Errorf("stream next after close = frame=%+v err=%w, want EOF", frame, err)
	}
	return nil
}

func checkHostDeepHookClosedRefusal(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if descriptor.Profile.AllowsDeepHooks() {
		return nil
	}
	deepHost, ok := host.(harnessports.DeepHookHost)
	if !ok {
		return nil
	}
	request := engine.DeepHookRequest{
		ModelHandle: handle,
		Session: engine.SessionContext{
			SessionID:   engine.SessionID(fixedConformanceSession),
			TurnID:      engine.TurnID(fixedConformanceTurn),
			MemoryScope: fixedConformanceScope,
		},
		Kind:      engine.DeepHookLogits,
		Operation: engine.DeepHookInspect,
	}
	_, err := deepHost.DeepHook(ctx, request)
	if err == nil {
		return errors.New("closed/shallow host deep hook succeeded, want DEEP_HOOK_UNAVAILABLE")
	}
	if !engine.IsDeepHookUnavailable(err) {
		return fmt.Errorf("closed/shallow host deep hook = %w, want DEEP_HOOK_UNAVAILABLE", err)
	}
	return validateStructuredError(err, engine.CodeDeepHookUnavailable)
}

func checkHostDeepHookMetadata(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !descriptor.Profile.AllowsDeepHooks() {
		return nil
	}
	deepHost, ok := host.(harnessports.DeepHookHost)
	for _, capability := range descriptor.Capabilities {
		if capability.HookKind == "" || capability.Declared != engine.AvailabilityAvailable {
			continue
		}
		if !ok {
			return fmt.Errorf("descriptor declares deep capability %q available but host exposes no DeepHook method", capability.Name)
		}
		request := engine.DeepHookRequest{
			ModelHandle: handle,
			Session: engine.SessionContext{
				SessionID:   engine.SessionID("conformance-deep-session"),
				TurnID:      engine.TurnID("conformance-deep-turn"),
				MemoryScope: "conformance-deep-scope",
			},
			Kind:      capability.HookKind,
			Operation: engine.DeepHookInspect,
		}
		result, err := deepHost.DeepHook(ctx, request)
		if err != nil {
			return fmt.Errorf("host deep hook %q: %w", capability.Name, err)
		}
		if err := CheckDeepHookResult(request, result); err != nil {
			return fmt.Errorf("host deep hook %q: %w", capability.Name, err)
		}
	}
	for _, capability := range descriptor.Capabilities {
		if capability.HookKind == "" || capability.Declared == engine.AvailabilityAvailable {
			continue
		}
		request := engine.DeepHookRequest{
			ModelHandle: handle,
			Session: engine.SessionContext{
				SessionID:   engine.SessionID("conformance-deep-session"),
				TurnID:      engine.TurnID("conformance-deep-turn"),
				MemoryScope: "conformance-deep-scope",
			},
			Kind:      capability.HookKind,
			Operation: engine.DeepHookInspect,
		}
		_, err := deepHost.DeepHook(ctx, request)
		if err == nil {
			return fmt.Errorf("unavailable host deep hook %q succeeded, want DEEP_HOOK_UNAVAILABLE", capability.Name)
		}
		if !engine.IsDeepHookUnavailable(err) {
			return fmt.Errorf("unavailable host deep hook %q = %w, want DEEP_HOOK_UNAVAILABLE", capability.Name, err)
		}
		if err := validateStructuredError(err, engine.CodeDeepHookUnavailable); err != nil {
			return err
		}
	}
	return nil
}

func checkHostGeneration(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityGeneration) {
		_, err := host.Generate(ctx, conformanceGenerateRequest(handle, "conformance-host-generate-unavailable"))
		return expectUnavailableError(err, engine.ErrUnsupported, engine.ErrUnavailable)
	}
	request := conformanceGenerateRequest(handle, "conformance-host-generate")
	result, err := host.Generate(ctx, request)
	if err != nil {
		return err
	}
	return checkGenerationResult(descriptor, request, result)
}

func checkHostPromptCacheIsolation(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityGeneration) {
		return nil
	}
	declared := descriptor.Caches.PromptPrefix
	if declared == engine.CacheScopeDisabled {
		result, err := host.Generate(ctx, conformanceCacheRequest(handle, "conformance-host-cache-disabled-only", "conformance-cache-a", "scope-a", engine.PromptCacheSession))
		if err != nil {
			return err
		}
		if err := result.Validate(); err != nil {
			return err
		}
		return checkCacheReceipt("host disabled-declared", engine.CacheScopeDisabled, result.Stats.Cache)
	}
	resultA, err := host.Generate(ctx, conformanceCacheRequest(handle, "conformance-host-cache-a", "conformance-cache-a", "scope-a", engine.PromptCacheSession))
	if err != nil {
		return err
	}
	if err := resultA.Validate(); err != nil {
		return err
	}
	if err := checkCacheReceipt("host session-a", declared, resultA.Stats.Cache); err != nil {
		return err
	}
	resultB, err := host.Generate(ctx, conformanceCacheRequest(handle, "conformance-host-cache-b", "conformance-cache-b", "scope-b", engine.PromptCacheSession))
	if err != nil {
		return err
	}
	if err := resultB.Validate(); err != nil {
		return err
	}
	if err := checkCacheReceipt("host session-b", declared, resultB.Stats.Cache); err != nil {
		return err
	}
	if declared == engine.CacheScopeSession && resultB.Stats.Cache.PromptCachePartition == resultA.Stats.Cache.PromptCachePartition {
		return fmt.Errorf("host prompt cache partition receipt reused across session/scope boundary: %q", resultB.Stats.Cache.PromptCachePartition)
	}
	if declared == engine.CacheScopeSession && (resultB.Stats.Cache.PromptCacheHit || resultB.Stats.Cache.PromptCacheReusedTokens != 0) {
		return fmt.Errorf("host prompt cache bleed across session/scope boundary: %+v", resultB.Stats.Cache)
	}
	if declared == engine.CacheScopeSession {
		cases := []struct {
			name    string
			session string
			scope   string
			request string
		}{
			{"same-scope-different-session", "conformance-cache-other-session", "scope-a", "conformance-host-cache-same-scope"},
			{"same-session-different-scope", "conformance-cache-a", "scope-b", "conformance-host-cache-same-session"},
		}
		for _, tc := range cases {
			result, err := host.Generate(ctx, conformanceCacheRequest(handle, tc.request, tc.session, tc.scope, engine.PromptCacheSession))
			if err != nil {
				return err
			}
			if err := result.Validate(); err != nil {
				return err
			}
			if err := checkCacheReceipt("host "+tc.name, declared, result.Stats.Cache); err != nil {
				return err
			}
			if result.Stats.Cache.PromptCachePartition == resultA.Stats.Cache.PromptCachePartition {
				return fmt.Errorf("host %s prompt cache partition receipt collided with baseline: %q", tc.name, result.Stats.Cache.PromptCachePartition)
			}
			if result.Stats.Cache.PromptCacheHit || result.Stats.Cache.PromptCacheReusedTokens != 0 {
				return fmt.Errorf("host %s prompt cache bleed: %+v", tc.name, result.Stats.Cache)
			}
		}
	}
	disabled, err := host.Generate(ctx, conformanceCacheRequest(handle, "conformance-host-cache-disabled", "conformance-cache-a", "scope-a", engine.PromptCacheDisabled))
	if err != nil {
		return err
	}
	if err := disabled.Validate(); err != nil {
		return err
	}
	return checkCacheReceipt("host disabled-request", engine.CacheScopeDisabled, disabled.Stats.Cache)
}

func checkHostGenerationCanceledContext(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityGeneration) {
		return nil
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := host.Generate(canceled, conformanceGenerateRequest(handle, "conformance-host-generate-canceled"))
	return validateStructuredError(err, engine.CodeCanceled)
}

func checkHostStreaming(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityStreaming) {
		_, err := host.Stream(ctx, conformanceGenerateRequest(handle, "conformance-host-stream-unavailable"))
		return expectUnavailableError(err, engine.ErrUnsupported, engine.ErrUnavailable)
	}
	request := conformanceGenerateRequest(handle, "conformance-host-stream")
	stream, err := host.Stream(ctx, request)
	if err != nil {
		return err
	}
	return checkHostStreamResult(stream, request)
}

func checkHostStreamingCanceledContext(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityStreaming) {
		return nil
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	request := conformanceGenerateRequest(handle, "conformance-host-stream-canceled")
	stream, err := host.Stream(canceled, request)
	if err != nil {
		return validateStructuredError(err, engine.CodeCanceled)
	}
	if stream == nil {
		return errors.New("canceled host stream returned nil stream and nil error")
	}
	defer stream.Close()
	frame, err := stream.Next()
	if err == nil {
		return fmt.Errorf("canceled host stream produced frame %+v and nil error", frame)
	}
	if frame.Kind != "" {
		return fmt.Errorf("canceled host stream produced frame kind %q with error %w", frame.Kind, err)
	}
	if !engine.HasCode(err, engine.CodeCanceled) {
		return fmt.Errorf("canceled host stream next error = %w, want structured CANCELED", err)
	}
	return validateStructuredError(err, engine.CodeCanceled)
}

func checkHostActiveStreamCancel(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityStreaming) {
		return nil
	}
	request := conformanceGenerateRequest(handle, "conformance-host-stream-active-cancel")
	stream, err := host.Stream(ctx, request)
	if err != nil {
		return err
	}
	defer stream.Close()
	if err := host.Cancel(ctx, engine.CancelRequest{
		RequestID: request.RequestID, ModelHandle: handle,
		SessionID: request.Session.SessionID, TurnID: request.Session.TurnID, Reason: "conformance active cancel",
	}); err != nil {
		return fmt.Errorf("active host Cancel() = %w", err)
	}
	for range 1024 {
		frame, err := stream.Next()
		if err != nil {
			if engine.HasCode(err, engine.CodeCanceled) {
				return validateStructuredError(err, engine.CodeCanceled)
			}
			if errors.Is(err, io.EOF) {
				return errors.New("active-cancel host stream ended EOF without canceled terminal or structured CANCELED")
			}
			return fmt.Errorf("active-cancel host stream next = %w", err)
		}
		if err := frame.Validate(); err != nil {
			return err
		}
		if frame.Kind == engine.StreamFrameTerminal {
			if frame.FinishReason != engine.FinishReasonCanceled {
				return fmt.Errorf("active-cancel host terminal finish = %q, want canceled", frame.FinishReason)
			}
			return nil
		}
	}
	return errors.New("active-cancel host stream did not terminate")
}

func checkHostTokenize(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	request := engine.TokenizeRequest{
		ModelHandle: handle,
		Input:       engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello conformance"}}},
	}
	result, err := host.Tokenize(ctx, request)
	if !capabilityAvailable(descriptor, engine.CapabilityTokenization) {
		return expectUnavailableError(err, engine.ErrUnsupported, engine.ErrUnavailable)
	}
	if err != nil {
		return err
	}
	return result.Validate()
}

func checkHostTemplate(ctx context.Context, host harnessports.Host, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	request := engine.TemplateRequest{
		ModelHandle: handle,
		Messages:    []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}}},
	}
	result, err := host.ApplyChatTemplate(ctx, request)
	if !capabilityAvailable(descriptor, engine.CapabilityChatTemplate) {
		return expectUnavailableError(err, engine.ErrUnsupported, engine.ErrUnavailable)
	}
	if err != nil {
		return err
	}
	return result.Validate()
}

func checkHostErrors(ctx context.Context, host harnessports.Host, handle engine.ModelHandle) error {
	if _, err := host.Health(ctx, "conformance-missing-handle"); err == nil {
		return errors.New("unknown handle host Health() succeeded, want NOT_FOUND")
	} else if !engine.HasCode(err, engine.CodeNotFound) {
		return fmt.Errorf("unknown handle host Health() = %w, want NOT_FOUND", err)
	} else if err := validateStructuredError(err, engine.CodeNotFound); err != nil {
		return err
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := host.Health(canceled, handle); err == nil {
		return errors.New("canceled host Health() succeeded, want CANCELED")
	} else if !engine.HasCode(err, engine.CodeCanceled) {
		return fmt.Errorf("canceled host Health() = %w, want CANCELED", err)
	} else if err := validateStructuredError(err, engine.CodeCanceled); err != nil {
		return err
	}
	if err := host.Cancel(ctx, engine.CancelRequest{RequestID: "conformance-missing-request", ModelHandle: handle}); err == nil {
		return errors.New("host cancel unknown request succeeded, want NOT_FOUND")
	} else if !engine.HasCode(err, engine.CodeNotFound) {
		return fmt.Errorf("host cancel unknown request = %w, want NOT_FOUND", err)
	} else if err := validateStructuredError(err, engine.CodeNotFound); err != nil {
		return err
	}
	return nil
}

// RunHostSuite runs the engine-facing runtime-facade conformance suite through
// the engine-only harnessports.Host interface. It leaves the host alive for
// caller cleanup (it unloads the loaded handle).
func RunHostSuite(ctx context.Context, host harnessports.Host, adapter engine.Engine, descriptor engine.ModelDescriptor) Report {
	rec := newRecorder("host:" + string(descriptor.ID))
	if err := engine.ContextError(ctx, "host_conformance"); err != nil {
		rec.add("context", false, err.Error())
		return rec.report
	}
	rec.run(ctx, "descriptor.validate", func(context.Context) error { return descriptor.Validate() })
	rec.run(ctx, "cache.scoping_declaration", func(context.Context) error { return checkCacheScopingDeclaration(descriptor) })
	rec.run(ctx, "descriptor.determinism", func(context.Context) error { return checkDescriptorDeterminism(descriptor) })
	if host == nil || adapter == nil {
		rec.add("host", false, "nil host or adapter")
		return rec.report
	}
	rec.run(ctx, "host.register_model", func(ctx context.Context) error { return host.RegisterModel(ctx, adapter, descriptor) })
	var handle engine.ModelHandle
	rec.run(ctx, "host.load_model", func(ctx context.Context) error {
		loaded, err := host.LoadModel(ctx, descriptor.ID)
		if err != nil {
			return err
		}
		if err := loaded.Validate(); err != nil {
			return err
		}
		if err := checkDeterminismMatch(descriptor, loaded.Determinism); err != nil {
			return err
		}
		handle = loaded.Handle
		return nil
	})
	if handle == "" {
		return rec.report
	}
	rec.run(ctx, "host.warmup_model", func(ctx context.Context) error { return host.WarmUpModel(ctx, handle) })
	rec.run(ctx, "host.health", func(ctx context.Context) error {
		report, err := host.Health(ctx, handle)
		if err != nil {
			return err
		}
		if err := report.Validate(); err != nil {
			return err
		}
		if report.Status != engine.HealthReady {
			return fmt.Errorf("host warmed health = %q, want ready", report.Status)
		}
		return nil
	})
	rec.run(ctx, "host.resources", func(ctx context.Context) error {
		report, err := host.Resources(ctx, handle)
		if err != nil {
			return err
		}
		return checkResourceReport(report)
	})
	rec.run(ctx, "host.probe_honesty", func(ctx context.Context) error {
		return checkHostProbeSet(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.deep_hook_closed_refusal", func(ctx context.Context) error {
		return checkHostDeepHookClosedRefusal(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.deep_hook_metadata", func(ctx context.Context) error {
		return checkHostDeepHookMetadata(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.generation", func(ctx context.Context) error {
		return checkHostGeneration(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.prompt_cache_isolation", func(ctx context.Context) error {
		return checkHostPromptCacheIsolation(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.generation_canceled_context", func(ctx context.Context) error {
		return checkHostGenerationCanceledContext(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.streaming", func(ctx context.Context) error {
		return checkHostStreaming(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.streaming_canceled_context", func(ctx context.Context) error {
		return checkHostStreamingCanceledContext(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.streaming_active_cancel", func(ctx context.Context) error {
		return checkHostActiveStreamCancel(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.tokenization", func(ctx context.Context) error {
		return checkHostTokenize(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.template", func(ctx context.Context) error {
		return checkHostTemplate(ctx, host, descriptor, handle)
	})
	rec.run(ctx, "host.restart", func(ctx context.Context) error {
		restarted, err := host.RestartModel(ctx, handle)
		if err != nil {
			return err
		}
		if err := restarted.Validate(); err != nil {
			return err
		}
		handle = restarted.Handle
		report, err := host.Health(ctx, handle)
		if err != nil {
			return err
		}
		return report.Validate()
	})
	rec.run(ctx, "host.error_mapping", func(ctx context.Context) error { return checkHostErrors(ctx, host, handle) })
	rec.run(ctx, "host.unload", func(ctx context.Context) error { return host.UnloadModel(ctx, handle) })
	return rec.report
}

package conformance

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/LatentLink/quay/engine"
)

const (
	fixedConformanceSession = "conformance-session"
	fixedConformanceTurn    = "conformance-turn"
	fixedConformanceScope   = "conformance-scope"
)

func conformanceGenerateRequest(handle engine.ModelHandle, requestID engine.RequestID) engine.GenerateRequest {
	seed := int64(7)
	return engine.GenerateRequest{
		RequestID:   requestID,
		ModelHandle: handle,
		Session: engine.SessionContext{
			SessionID:   engine.SessionID(fixedConformanceSession),
			TurnID:      engine.TurnID(fixedConformanceTurn),
			MemoryScope: fixedConformanceScope,
		},
		Context: []engine.Message{{Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "role"}}}},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello conformance"}}},
		Config:  engine.GenerationConfig{Temperature: 0.2, TopP: 0.9, TopK: 4, MaxTokens: 8, Seed: &seed},
		Cache:   engine.CacheRequest{PromptCache: engine.PromptCacheSession},
	}
}

func conformanceCacheRequest(handle engine.ModelHandle, requestID, session, scope string, cache engine.PromptCacheMode) engine.GenerateRequest {
	seed := int64(11)
	request := conformanceGenerateRequest(handle, engine.RequestID(requestID))
	request.Session.SessionID = engine.SessionID(session)
	request.Session.MemoryScope = scope
	request.Session.TurnID = "conformance-cache-turn"
	request.Config.Seed = &seed
	request.Cache = engine.CacheRequest{PromptCache: cache}
	return request
}

func checkProbeSet(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	for _, capability := range descriptor.Capabilities {
		probe, err := adapter.Probe(ctx, engine.ProbeRequest{
			ModelHandle: handle, Name: capability.Name,
			Kind: capability.Kind, HookKind: capability.HookKind,
		})
		if err != nil {
			return fmt.Errorf("probe %q: %w", capability.Name, err)
		}
		if err := CheckProbeResult(descriptor, capability, probe); err != nil {
			return err
		}
	}
	_, err := adapter.Probe(ctx, engine.ProbeRequest{
		ModelHandle: handle, Name: "undeclared-conformance-capability",
		Kind: engine.CapabilityGeneration,
	})
	if err == nil {
		return errors.New("undeclared probe returned nil error")
	}
	if !engine.HasCode(err, engine.CodeUndeclaredCapability) {
		return fmt.Errorf("undeclared probe = %w, want UNDECLARED_CAPABILITY", err)
	}
	return validateStructuredError(err, engine.CodeUndeclaredCapability)
}

func checkStreamResult(stream engine.Stream, request engine.GenerateRequest) error {
	if stream == nil {
		return errors.New("nil stream")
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
		if frame.RequestID != request.RequestID {
			_ = stream.Close()
			return fmt.Errorf("stream frame request id %q", frame.RequestID)
		}
		if frame.Sequence <= lastSequence {
			_ = stream.Close()
			return fmt.Errorf("stream sequence not strictly increasing")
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
		return errors.New("stream never produced terminal frame with stats")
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

func checkCanceledStream(ctx context.Context, adapter engine.Engine, handle engine.ModelHandle) error {
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	request := conformanceGenerateRequest(handle, "conformance-stream-canceled")
	stream, err := adapter.Stream(canceled, request)
	if err != nil {
		return validateStructuredError(err, engine.CodeCanceled)
	}
	if stream == nil {
		return errors.New("canceled stream returned nil stream and nil error")
	}
	defer stream.Close()
	frame, err := stream.Next()
	if err == nil {
		return fmt.Errorf("canceled stream produced frame %+v and nil error", frame)
	}
	if frame.Kind != "" {
		return fmt.Errorf("canceled stream produced frame kind %q with error %w", frame.Kind, err)
	}
	if !engine.HasCode(err, engine.CodeCanceled) {
		return fmt.Errorf("canceled stream next error = %w, want structured CANCELED", err)
	}
	return validateStructuredError(err, engine.CodeCanceled)
}

func checkActiveStreamCancel(ctx context.Context, adapter engine.Engine, handle engine.ModelHandle) error {
	request := conformanceGenerateRequest(handle, "conformance-stream-active-cancel")
	stream, err := engine.GenerateStream(ctx, adapter, request)
	if err != nil {
		return err
	}
	defer stream.Close()
	if err := adapter.Cancel(ctx, engine.CancelRequest{
		RequestID: request.RequestID, ModelHandle: handle,
		SessionID: request.Session.SessionID, TurnID: request.Session.TurnID, Reason: "conformance active cancel",
	}); err != nil {
		return fmt.Errorf("active Cancel() = %w", err)
	}
	for range 1024 {
		frame, err := stream.Next()
		if err != nil {
			if engine.HasCode(err, engine.CodeCanceled) {
				return validateStructuredError(err, engine.CodeCanceled)
			}
			if errors.Is(err, io.EOF) {
				return errors.New("active-cancel stream ended EOF without canceled terminal or structured CANCELED")
			}
			return fmt.Errorf("active-cancel stream next = %w", err)
		}
		if err := frame.Validate(); err != nil {
			return err
		}
		if frame.Kind == engine.StreamFrameTerminal {
			if frame.FinishReason != engine.FinishReasonCanceled {
				return fmt.Errorf("active-cancel terminal finish = %q, want canceled", frame.FinishReason)
			}
			return nil
		}
	}
	return errors.New("active-cancel stream did not terminate")
}

func checkDeepHookClosedRefusal(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if descriptor.Profile.AllowsDeepHooks() {
		return nil
	}
	provider, hasProvider := adapter.(engine.DeepHookProvider)
	if !hasProvider {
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
	_, err := provider.DeepHook(ctx, request)
	if err == nil {
		return errors.New("closed/shallow deep hook succeeded, want DEEP_HOOK_UNAVAILABLE")
	}
	if !engine.IsDeepHookUnavailable(err) {
		return fmt.Errorf("closed/shallow deep hook = %w, want DEEP_HOOK_UNAVAILABLE", err)
	}
	return validateStructuredError(err, engine.CodeDeepHookUnavailable)
}

func checkDeepHookMetadata(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !descriptor.Profile.AllowsDeepHooks() {
		return nil
	}
	provider, hasProvider := adapter.(engine.DeepHookProvider)
	for _, capability := range descriptor.Capabilities {
		if capability.HookKind == "" || capability.Declared != engine.AvailabilityAvailable {
			continue
		}
		if !hasProvider {
			return fmt.Errorf("descriptor declares deep capability %q available but adapter exposes no DeepHookProvider", capability.Name)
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
		result, err := provider.DeepHook(ctx, request)
		if err != nil {
			return fmt.Errorf("deep hook %q: %w", capability.Name, err)
		}
		if err := CheckDeepHookResult(request, result); err != nil {
			return fmt.Errorf("deep hook %q: %w", capability.Name, err)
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
		_, err := provider.DeepHook(ctx, request)
		if err == nil {
			return fmt.Errorf("unavailable deep hook %q succeeded, want DEEP_HOOK_UNAVAILABLE", capability.Name)
		}
		if !engine.IsDeepHookUnavailable(err) {
			return fmt.Errorf("unavailable deep hook %q = %w, want DEEP_HOOK_UNAVAILABLE", capability.Name, err)
		}
		if err := validateStructuredError(err, engine.CodeDeepHookUnavailable); err != nil {
			return err
		}
	}
	return nil
}

func checkTokenize(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	request := engine.TokenizeRequest{
		ModelHandle: handle,
		Input:       engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello conformance"}}},
	}
	result, err := adapter.Tokenize(ctx, request)
	if !capabilityAvailable(descriptor, engine.CapabilityTokenization) {
		return expectUnavailableError(err, engine.ErrUnsupported, engine.ErrUnavailable)
	}
	if err != nil {
		return err
	}
	return result.Validate()
}

func checkTemplate(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	request := engine.TemplateRequest{
		ModelHandle: handle,
		Messages:    []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}}},
	}
	result, err := adapter.ApplyChatTemplate(ctx, request)
	if !capabilityAvailable(descriptor, engine.CapabilityChatTemplate) {
		return expectUnavailableError(err, engine.ErrUnsupported, engine.ErrUnavailable)
	}
	if err != nil {
		return err
	}
	return result.Validate()
}

func checkCacheReceipt(label string, expectedScope engine.CacheScope, receipt engine.CacheReport) error {
	if receipt.PromptCacheScope != expectedScope {
		return fmt.Errorf("%s cache scope = %q, want %q", label, receipt.PromptCacheScope, expectedScope)
	}
	if expectedScope == engine.CacheScopeDisabled {
		if receipt.PromptCacheEnforced || receipt.PromptCachePartition != "" || receipt.PromptCacheHit || receipt.PromptCacheReusedTokens != 0 {
			return fmt.Errorf("%s disabled cache reported enforcement/reuse: %+v", label, receipt)
		}
		return nil
	}
	if !receipt.PromptCacheEnforced || receipt.PromptCachePartition == "" {
		return fmt.Errorf("%s cache reported %q without an enforced partition receipt", label, receipt.PromptCacheScope)
	}
	return nil
}

func checkPromptCacheIsolation(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityGeneration) {
		return nil
	}
	declared := descriptor.Caches.PromptPrefix
	if declared == engine.CacheScopeDisabled {
		result, err := adapter.Generate(ctx, conformanceCacheRequest(handle, "conformance-cache-disabled-only", "conformance-cache-a", "scope-a", engine.PromptCacheSession))
		if err != nil {
			return err
		}
		if err := result.Validate(); err != nil {
			return err
		}
		if err := checkCacheReceipt("disabled-declared", engine.CacheScopeDisabled, result.Stats.Cache); err != nil {
			return err
		}
		return nil
	}
	resultA, err := adapter.Generate(ctx, conformanceCacheRequest(handle, "conformance-cache-a", "conformance-cache-a", "scope-a", engine.PromptCacheSession))
	if err != nil {
		return err
	}
	if err := resultA.Validate(); err != nil {
		return err
	}
	if err := checkCacheReceipt("session-a", declared, resultA.Stats.Cache); err != nil {
		return err
	}
	resultB, err := adapter.Generate(ctx, conformanceCacheRequest(handle, "conformance-cache-b", "conformance-cache-b", "scope-b", engine.PromptCacheSession))
	if err != nil {
		return err
	}
	if err := resultB.Validate(); err != nil {
		return err
	}
	if err := checkCacheReceipt("session-b", declared, resultB.Stats.Cache); err != nil {
		return err
	}
	if declared == engine.CacheScopeSession && resultB.Stats.Cache.PromptCachePartition == resultA.Stats.Cache.PromptCachePartition {
		return fmt.Errorf("prompt cache partition receipt reused across session/scope boundary: %q", resultB.Stats.Cache.PromptCachePartition)
	}
	if declared == engine.CacheScopeSession && (resultB.Stats.Cache.PromptCacheHit || resultB.Stats.Cache.PromptCacheReusedTokens != 0) {
		return fmt.Errorf("prompt cache bleed across session/scope boundary: %+v", resultB.Stats.Cache)
	}
	if declared == engine.CacheScopeSession {
		cases := []struct {
			name    string
			session string
			scope   string
			request string
		}{
			{"same-scope-different-session", "conformance-cache-other-session", "scope-a", "conformance-cache-same-scope"},
			{"same-session-different-scope", "conformance-cache-a", "scope-b", "conformance-cache-same-session"},
		}
		for _, tc := range cases {
			result, err := adapter.Generate(ctx, conformanceCacheRequest(handle, tc.request, tc.session, tc.scope, engine.PromptCacheSession))
			if err != nil {
				return err
			}
			if err := result.Validate(); err != nil {
				return err
			}
			if err := checkCacheReceipt(tc.name, declared, result.Stats.Cache); err != nil {
				return err
			}
			if result.Stats.Cache.PromptCachePartition == resultA.Stats.Cache.PromptCachePartition {
				return fmt.Errorf("%s prompt cache partition receipt collided with baseline: %q", tc.name, result.Stats.Cache.PromptCachePartition)
			}
			if result.Stats.Cache.PromptCacheHit || result.Stats.Cache.PromptCacheReusedTokens != 0 {
				return fmt.Errorf("%s prompt cache bleed: %+v", tc.name, result.Stats.Cache)
			}
		}
	}
	disabled, err := adapter.Generate(ctx, conformanceCacheRequest(handle, "conformance-cache-disabled", "conformance-cache-a", "scope-a", engine.PromptCacheDisabled))
	if err != nil {
		return err
	}
	if err := disabled.Validate(); err != nil {
		return err
	}
	return checkCacheReceipt("disabled-request", engine.CacheScopeDisabled, disabled.Stats.Cache)
}

func checkResourceReport(report engine.ResourceReport) error {
	for _, usage := range report.Usage {
		if usage.Unknown && usage.Used != 0 {
			return fmt.Errorf("unknown resource usage %+v must not report a fabricated value", usage)
		}
	}
	return report.Validate()
}

func checkGenerationCapability(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityGeneration) {
		request := conformanceGenerateRequest(handle, "conformance-generate-unavailable")
		_, err := adapter.Generate(ctx, request)
		return expectUnavailableError(err, engine.ErrUnsupported, engine.ErrUnavailable)
	}
	request := conformanceGenerateRequest(handle, "conformance-generate")
	result, err := adapter.Generate(ctx, request)
	if err != nil {
		return err
	}
	return checkGenerationResult(descriptor, request, result)
}

func checkGenerationCanceledContext(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityGeneration) {
		return nil
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := adapter.Generate(canceled, conformanceGenerateRequest(handle, "conformance-generate-canceled"))
	return validateStructuredError(err, engine.CodeCanceled)
}

func checkStreamingCapability(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor, handle engine.ModelHandle) error {
	if !capabilityAvailable(descriptor, engine.CapabilityStreaming) {
		request := conformanceGenerateRequest(handle, "conformance-stream-unavailable")
		_, err := adapter.Stream(ctx, request)
		return expectUnavailableError(err, engine.ErrUnsupported, engine.ErrUnavailable)
	}
	request := conformanceGenerateRequest(handle, "conformance-stream")
	stream, err := engine.GenerateStream(ctx, adapter, request)
	if err != nil {
		return err
	}
	return checkStreamResult(stream, request)
}

func checkErrors(ctx context.Context, adapter engine.Engine, handle engine.ModelHandle) error {
	if _, err := adapter.Health(ctx, "conformance-missing-handle"); err == nil {
		return errors.New("unknown handle Health() succeeded, want NOT_FOUND")
	} else if !engine.HasCode(err, engine.CodeNotFound) {
		return fmt.Errorf("unknown handle Health() = %w, want NOT_FOUND", err)
	} else if err := validateStructuredError(err, engine.CodeNotFound); err != nil {
		return err
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := adapter.Health(canceled, handle); err == nil {
		return errors.New("canceled Health() succeeded, want CANCELED")
	} else if !engine.HasCode(err, engine.CodeCanceled) {
		return fmt.Errorf("canceled Health() = %w, want CANCELED", err)
	} else if err := validateStructuredError(err, engine.CodeCanceled); err != nil {
		return err
	}
	if err := adapter.Cancel(ctx, engine.CancelRequest{RequestID: "conformance-missing-request", ModelHandle: handle}); err == nil {
		return errors.New("cancel unknown request succeeded, want NOT_FOUND")
	} else if !engine.HasCode(err, engine.CodeNotFound) {
		return fmt.Errorf("cancel unknown request = %w, want NOT_FOUND", err)
	} else if err := validateStructuredError(err, engine.CodeNotFound); err != nil {
		return err
	}
	return nil
}

// RunEngineSuite runs the vendor-independent engine-adapter conformance suite
// against one adapter/descriptor pair. It uses a freshly constructed adapter
// and unloads/shuts it down.
func RunEngineSuite(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor) Report {
	rec := newRecorder("engine:" + string(descriptor.ID))
	if err := engine.ContextError(ctx, "engine_conformance"); err != nil {
		rec.add("context", false, err.Error())
		return rec.report
	}
	rec.run(ctx, "descriptor.validate", func(context.Context) error { return descriptor.Validate() })
	rec.run(ctx, "cache.scoping_declaration", func(context.Context) error { return checkCacheScopingDeclaration(descriptor) })
	rec.run(ctx, "descriptor.determinism", func(context.Context) error { return checkDescriptorDeterminism(descriptor) })
	if adapter == nil {
		rec.add("adapter", false, "nil engine adapter")
		return rec.report
	}
	rec.run(ctx, "engine.info", func(ctx context.Context) error {
		info, err := adapter.Info(ctx)
		if err != nil {
			return err
		}
		if err := info.Validate(); err != nil {
			return err
		}
		if !engine.ContractVersionCompatible(info.ContractVersion) {
			return fmt.Errorf("incompatible contract version %q", info.ContractVersion)
		}
		return nil
	})
	rec.run(ctx, "engine.validate", func(ctx context.Context) error { return adapter.Validate(ctx, descriptor) })
	var handle engine.ModelHandle
	var loadedDeterminism engine.DeterminismInfo
	rec.run(ctx, "lifecycle.load", func(ctx context.Context) error {
		loaded, err := adapter.Load(ctx, engine.LoadRequest{Model: descriptor, ResourceLimits: descriptor.ResourceEnvelope})
		if err != nil {
			return err
		}
		if err := loaded.Validate(); err != nil {
			return err
		}
		handle = loaded.Handle
		loadedDeterminism = loaded.Determinism
		return nil
	})
	if handle == "" {
		rec.run(ctx, "lifecycle.shutdown", func(ctx context.Context) error { return adapter.Shutdown(ctx) })
		return rec.report
	}
	rec.run(ctx, "lifecycle.determinism", func(context.Context) error {
		return checkDeterminismMatch(descriptor, loadedDeterminism)
	})
	rec.run(ctx, "lifecycle.warmup", func(ctx context.Context) error { return adapter.WarmUp(ctx, handle) })
	rec.run(ctx, "lifecycle.health", func(ctx context.Context) error {
		report, err := adapter.Health(ctx, handle)
		if err != nil {
			return err
		}
		if err := report.Validate(); err != nil {
			return err
		}
		if report.Status != engine.HealthReady {
			return fmt.Errorf("warmed model health = %q, want ready", report.Status)
		}
		return nil
	})
	rec.run(ctx, "resources.report", func(ctx context.Context) error {
		report, err := adapter.Resources(ctx, handle)
		if err != nil {
			return err
		}
		return checkResourceReport(report)
	})
	rec.run(ctx, "probe.honesty", func(ctx context.Context) error { return checkProbeSet(ctx, adapter, descriptor, handle) })
	rec.run(ctx, "deep_hook.closed_refusal", func(ctx context.Context) error {
		return checkDeepHookClosedRefusal(ctx, adapter, descriptor, handle)
	})
	rec.run(ctx, "deep_hook.metadata", func(ctx context.Context) error {
		return checkDeepHookMetadata(ctx, adapter, descriptor, handle)
	})
	rec.run(ctx, "generation.capability", func(ctx context.Context) error {
		return checkGenerationCapability(ctx, adapter, descriptor, handle)
	})
	rec.run(ctx, "generation.prompt_cache_isolation", func(ctx context.Context) error {
		return checkPromptCacheIsolation(ctx, adapter, descriptor, handle)
	})
	rec.run(ctx, "generation.canceled_context", func(ctx context.Context) error {
		return checkGenerationCanceledContext(ctx, adapter, descriptor, handle)
	})
	rec.run(ctx, "streaming.capability", func(ctx context.Context) error {
		return checkStreamingCapability(ctx, adapter, descriptor, handle)
	})
	rec.run(ctx, "streaming.canceled_context", func(ctx context.Context) error {
		if !capabilityAvailable(descriptor, engine.CapabilityStreaming) {
			return nil
		}
		return checkCanceledStream(ctx, adapter, handle)
	})
	rec.run(ctx, "streaming.active_cancel", func(ctx context.Context) error {
		if !capabilityAvailable(descriptor, engine.CapabilityStreaming) {
			return nil
		}
		return checkActiveStreamCancel(ctx, adapter, handle)
	})
	rec.run(ctx, "tokenization.capability", func(ctx context.Context) error {
		return checkTokenize(ctx, adapter, descriptor, handle)
	})
	rec.run(ctx, "template.capability", func(ctx context.Context) error {
		return checkTemplate(ctx, adapter, descriptor, handle)
	})
	rec.run(ctx, "error.mapping", func(ctx context.Context) error { return checkErrors(ctx, adapter, handle) })
	rec.run(ctx, "lifecycle.unload", func(ctx context.Context) error { return adapter.Unload(ctx, handle) })
	rec.run(ctx, "lifecycle.shutdown", func(ctx context.Context) error { return adapter.Shutdown(ctx) })
	return rec.report
}

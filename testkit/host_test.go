package testkit_test

import (
	"context"
	"testing"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/testkit"
)

func hostDescriptor() engine.ModelDescriptor {
	return engine.ModelDescriptor{
		ID: "host-test-model", Version: "1.0.0", Hash: "sha256:host-test", Format: "mock",
		Tokenizer:    engine.TokenizerInfo{Name: "tokenizer", Version: "1", VocabSize: 8},
		ChatTemplate: engine.ChatTemplateInfo{Name: "template", Version: "1", Format: "mock"},
		EngineBuild:  "testkit", Profile: engine.ProfileMockSimulated,
		ContextWindow: 128, MaxInputTokens: 128, Modalities: []engine.Modality{engine.ModalityText},
		Capabilities: []engine.Capability{{
			Name: "generation", Kind: engine.CapabilityGeneration, Declared: engine.AvailabilityAvailable,
		}},
		Caches: engine.CacheDeclaration{
			PromptPrefix: engine.CacheScopeDisabled, KVCache: engine.CacheScopeDisabled,
			OnDiskKVCheckpoints: engine.CacheScopeDisabled, GrammarSchema: engine.CacheScopeDisabled,
			Disposable: true, Quarantinable: true,
		},
		ResourceEnvelope: []engine.ResourceBudget{{Kind: engine.ResourceMemory, Unit: "bytes", Limit: 1024, Priority: 1}},
		License:          engine.LicenseInfo{SPDX: "MIT"},
		Provenance:       engine.Provenance{Source: "testkit"},
		Determinism:      engine.DeterminismInfo{Precision: "deterministic-testkit"},
	}
}

func TestHarnessHostLifecycleAndBranchCoverage(t *testing.T) {
	ctx := t.Context()
	adapter := &testkit.Engine{}
	host := testkit.NewHost(nil, engine.ModelDescriptor{})
	descriptor := hostDescriptor()

	if _, err := host.LoadModel(ctx, descriptor.ID); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("LoadModel(unregistered) = %v, want NOT_FOUND", err)
	}
	if err := host.RegisterModel(ctx, nil, descriptor); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("RegisterModel(nil adapter) = %v, want INVALID_REQUEST", err)
	}
	if err := host.RegisterModel(ctx, adapter, engine.ModelDescriptor{}); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("RegisterModel(invalid descriptor) = %v, want INVALID_REQUEST", err)
	}
	if err := host.RegisterModel(ctx, adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	if err := host.RegisterModel(ctx, adapter, descriptor); !engine.HasCode(err, engine.CodeAlreadyExists) {
		t.Fatalf("duplicate RegisterModel() = %v, want ALREADY_EXISTS", err)
	}
	loaded, err := host.LoadModel(ctx, descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if _, err := host.LoadModel(ctx, descriptor.ID); !engine.HasCode(err, engine.CodeAlreadyExists) {
		t.Fatalf("duplicate LoadModel() = %v, want ALREADY_EXISTS", err)
	}
	if err := host.WarmUpModel(ctx, loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	if health, err := host.Health(ctx, loaded.Handle); err != nil || health.Status != engine.HealthReady {
		t.Fatalf("Health() = %+v, %v", health, err)
	}
	if report, err := host.Resources(ctx, loaded.Handle); err != nil || report.ObservedAt.IsZero() {
		t.Fatalf("Resources() = %+v, %v", report, err)
	}
	if _, err := host.Probe(ctx, engine.ProbeRequest{ModelHandle: loaded.Handle, Name: "generation", Kind: engine.CapabilityGeneration}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Probe(default) = %v, want unavailable", err)
	}
	if _, err := host.Generate(ctx, engine.GenerateRequest{RequestID: "r1", ModelHandle: loaded.Handle, Session: engine.SessionContext{SessionID: "s1"}, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Generate(default) = %v, want unavailable", err)
	}
	if _, err := host.Stream(ctx, engine.GenerateRequest{RequestID: "r2", ModelHandle: loaded.Handle, Session: engine.SessionContext{SessionID: "s1"}, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Stream(default) = %v, want unavailable", err)
	}
	if _, err := host.Tokenize(ctx, engine.TokenizeRequest{ModelHandle: loaded.Handle, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Tokenize(default) = %v, want unavailable", err)
	}
	if _, err := host.ApplyChatTemplate(ctx, engine.TemplateRequest{ModelHandle: loaded.Handle, Messages: []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}}}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("ApplyChatTemplate(default) = %v, want unavailable", err)
	}
	if err := host.Cancel(ctx, engine.CancelRequest{RequestID: "missing", ModelHandle: loaded.Handle}); err != nil {
		t.Fatalf("Cancel(default) = %v", err)
	}
	if _, err := host.DeepHook(ctx, engine.DeepHookRequest{
		ModelHandle: loaded.Handle, Session: engine.SessionContext{SessionID: "s1"},
		Kind: engine.DeepHookLogits, Operation: engine.DeepHookInspect,
	}); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("DeepHook(default) = %v, want DEEP_HOOK_UNAVAILABLE", err)
	}
	if _, err := host.DeepHook(ctx, engine.DeepHookRequest{
		ModelHandle: "missing", Session: engine.SessionContext{SessionID: "s1"},
		Kind: engine.DeepHookLogits, Operation: engine.DeepHookInspect,
	}); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("DeepHook(missing handle) = %v, want NOT_FOUND", err)
	}
	restarted, err := host.RestartModel(ctx, loaded.Handle)
	if err != nil {
		t.Fatalf("RestartModel() = %v", err)
	}
	if _, err := host.Health(ctx, restarted.Handle); err != nil {
		t.Fatalf("Health(restarted) = %v", err)
	}
	if err := host.UnloadModel(ctx, restarted.Handle); err != nil {
		t.Fatalf("UnloadModel() = %v", err)
	}
	if err := host.UnloadModel(ctx, restarted.Handle); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("second UnloadModel() = %v, want NOT_FOUND", err)
	}
	if _, err := host.Health(ctx, restarted.Handle); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("Health(unloaded) = %v, want NOT_FOUND", err)
	}
	if err := host.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if err := host.Shutdown(ctx); err != nil {
		t.Fatalf("second Shutdown() = %v", err)
	}
	if err := host.RegisterModel(ctx, adapter, descriptor); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("RegisterModel(closed) = %v, want unavailable", err)
	}
	if _, err := host.Health(ctx, loaded.Handle); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Health(closed) = %v, want unavailable", err)
	}
}

func TestHarnessHostNewHostRegistrationInvalidLoadAndShutdownBranches(t *testing.T) {
	ctx := t.Context()
	descriptor := hostDescriptor()
	unloaded := false
	adapter := &testkit.Engine{
		LoadFn: func(context.Context, engine.LoadRequest) (engine.LoadResult, error) {
			return engine.LoadResult{Handle: "bad-handle"}, nil
		},
		UnloadFn: func(context.Context, engine.ModelHandle) error {
			unloaded = true
			return nil
		},
	}
	host := testkit.NewHost(adapter, descriptor)
	if _, err := host.LoadModel(ctx, descriptor.ID); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("LoadModel(invalid result) = %v, want INVALID_REQUEST", err)
	}
	if !unloaded {
		t.Fatal("invalid load result handle was not unloaded")
	}
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })
	if err := host.RegisterModel(ctx, adapter, descriptor); !engine.HasCode(err, engine.CodeAlreadyExists) {
		t.Fatalf("RegisterModel(pre-registered) = %v, want ALREADY_EXISTS", err)
	}
	if err := host.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if _, err := host.DeepHook(ctx, engine.DeepHookRequest{
		ModelHandle: "any", Session: engine.SessionContext{SessionID: "s1"},
		Kind: engine.DeepHookLogits, Operation: engine.DeepHookInspect,
	}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("DeepHook(closed) = %v, want UNAVAILABLE", err)
	}
}

func TestHarnessHostDeepHookProfileAndContextValidation(t *testing.T) {
	ctx := t.Context()
	descriptor := hostDescriptor()
	descriptor.Profile = engine.ProfileClosedShallow
	adapter := &testkit.Engine{}
	host := testkit.NewHost(nil, engine.ModelDescriptor{})
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })
	if err := host.RegisterModel(ctx, adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(ctx, descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	request := engine.DeepHookRequest{
		ModelHandle: loaded.Handle, Session: engine.SessionContext{SessionID: "s1"},
		Kind: engine.DeepHookLogits, Operation: engine.DeepHookInspect,
	}
	if _, err := host.DeepHook(ctx, request); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("DeepHook(closed profile) = %v, want DEEP_HOOK_UNAVAILABLE", err)
	}
	if _, err := host.LoadModel(ctx, "missing"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("LoadModel(missing) = %v, want NOT_FOUND", err)
	}
	if _, err := host.Health(ctx, "missing"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("Health(missing) = %v, want NOT_FOUND", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := host.LoadModel(canceled, descriptor.ID); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("LoadModel(canceled) = %v, want CANCELED", err)
	}
}

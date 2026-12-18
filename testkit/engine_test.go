package testkit_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/testkit"
)

func TestEngineDefaultAndScriptedHooks(t *testing.T) {
	ctx := t.Context()
	enginePart := &testkit.Engine{Clock: func() time.Time { return time.Unix(1, 0).UTC() }}
	descriptor := engine.ModelDescriptor{}
	if err := enginePart.Validate(ctx, descriptor); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("default Validate() = %v, want invalid request for zero descriptor", err)
	}
	info, err := enginePart.Info(ctx)
	if err != nil || info.Name == "" {
		t.Fatalf("default Info() = %+v, %v", info, err)
	}
	loaded, err := enginePart.Load(ctx, engine.LoadRequest{Model: descriptor})
	if err != nil || loaded.Handle == "" {
		t.Fatalf("default Load() = %+v, %v", loaded, err)
	}
	if err := enginePart.WarmUp(ctx, loaded.Handle); err != nil {
		t.Fatalf("default WarmUp() = %v", err)
	}
	if err := enginePart.Unload(ctx, loaded.Handle); err != nil {
		t.Fatalf("default Unload() = %v", err)
	}
	if err := enginePart.Shutdown(ctx); err != nil {
		t.Fatalf("default Shutdown() = %v", err)
	}
	health, err := enginePart.Health(ctx, loaded.Handle)
	if err != nil || health.Status != engine.HealthReady {
		t.Fatalf("default Health() = %+v, %v", health, err)
	}
	resources, err := enginePart.Resources(ctx, loaded.Handle)
	if err != nil || resources.ObservedAt.IsZero() {
		t.Fatalf("default Resources() = %+v, %v", resources, err)
	}
	if _, err := enginePart.Probe(ctx, engine.ProbeRequest{}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("default Probe() = %v, want unavailable", err)
	}
	if _, err := enginePart.Tokenize(ctx, engine.TokenizeRequest{}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("default Tokenize() = %v, want unavailable", err)
	}
	if _, err := enginePart.ApplyChatTemplate(ctx, engine.TemplateRequest{}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("default ApplyChatTemplate() = %v, want unavailable", err)
	}
	if _, err := enginePart.Generate(ctx, engine.GenerateRequest{}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("default Generate() = %v, want unavailable", err)
	}
	if _, err := enginePart.Stream(ctx, engine.GenerateRequest{}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("default Stream() = %v, want unavailable", err)
	}
	if err := enginePart.Cancel(ctx, engine.CancelRequest{}); err != nil {
		t.Fatalf("default Cancel() = %v", err)
	}
	if _, err := enginePart.DeepHook(ctx, engine.DeepHookRequest{}); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("default DeepHook() = %v, want deep hook unavailable", err)
	}

	sentinel := errors.New("sentinel")
	scripted := &testkit.Engine{
		InfoFn: func(context.Context) (engine.Info, error) {
			return engine.Info{Name: "scripted", Version: "1", ContractVersion: engine.ContractVersion}, nil
		},
		ValidateFn: func(context.Context, engine.ModelDescriptor) error { return nil },
		LoadFn: func(context.Context, engine.LoadRequest) (engine.LoadResult, error) {
			return engine.LoadResult{Handle: "scripted"}, nil
		},
		WarmUpFn:   func(context.Context, engine.ModelHandle) error { return nil },
		UnloadFn:   func(context.Context, engine.ModelHandle) error { return nil },
		ShutdownFn: func(context.Context) error { return nil },
		HealthFn: func(context.Context, engine.ModelHandle) (engine.HealthReport, error) {
			return engine.HealthReport{Status: engine.HealthReady}, nil
		},
		ResourcesFn: func(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
			return engine.ResourceReport{}, nil
		},
		ProbeFn: func(context.Context, engine.ProbeRequest) (engine.ProbeResult, error) {
			return engine.ProbeResult{}, nil
		},
		TokenizeFn: func(context.Context, engine.TokenizeRequest) (engine.TokenizeResult, error) {
			return engine.TokenizeResult{}, nil
		},
		ApplyChatTemplateFn: func(context.Context, engine.TemplateRequest) (engine.TemplateResult, error) {
			return engine.TemplateResult{}, nil
		},
		GenerateFn: func(context.Context, engine.GenerateRequest) (engine.GenerationResult, error) {
			return engine.GenerationResult{}, nil
		},
		StreamFn: func(context.Context, engine.GenerateRequest) (engine.Stream, error) { return nil, sentinel },
		CancelFn: func(context.Context, engine.CancelRequest) error { return sentinel },
		DeepHookFn: func(context.Context, engine.DeepHookRequest) (engine.DeepHookResult, error) {
			return engine.DeepHookResult{}, nil
		},
	}
	if info, err := scripted.Info(ctx); err != nil || info.Name != "scripted" {
		t.Fatalf("scripted Info() = %+v, %v", info, err)
	}
	if err := scripted.Validate(ctx, descriptor); err != nil {
		t.Fatalf("scripted Validate() = %v", err)
	}
	if loaded, err := scripted.Load(ctx, engine.LoadRequest{}); err != nil || loaded.Handle != "scripted" {
		t.Fatalf("scripted Load() = %+v, %v", loaded, err)
	}
	if err := scripted.WarmUp(ctx, "scripted"); err != nil {
		t.Fatalf("scripted WarmUp() = %v", err)
	}
	if err := scripted.Unload(ctx, "scripted"); err != nil {
		t.Fatalf("scripted Unload() = %v", err)
	}
	if err := scripted.Shutdown(ctx); err != nil {
		t.Fatalf("scripted Shutdown() = %v", err)
	}
	if _, err := scripted.Health(ctx, "scripted"); err != nil {
		t.Fatalf("scripted Health() = %v", err)
	}
	if _, err := scripted.Resources(ctx, "scripted"); err != nil {
		t.Fatalf("scripted Resources() = %v", err)
	}
	if _, err := scripted.Probe(ctx, engine.ProbeRequest{}); err != nil {
		t.Fatalf("scripted Probe() = %v", err)
	}
	if _, err := scripted.Tokenize(ctx, engine.TokenizeRequest{}); err != nil {
		t.Fatalf("scripted Tokenize() = %v", err)
	}
	if _, err := scripted.ApplyChatTemplate(ctx, engine.TemplateRequest{}); err != nil {
		t.Fatalf("scripted ApplyChatTemplate() = %v", err)
	}
	if _, err := scripted.Generate(ctx, engine.GenerateRequest{}); err != nil {
		t.Fatalf("scripted Generate() = %v", err)
	}
	if _, err := scripted.Stream(ctx, engine.GenerateRequest{}); !errors.Is(err, sentinel) {
		t.Fatalf("scripted Stream() = %v, want sentinel", err)
	}
	if err := scripted.Cancel(ctx, engine.CancelRequest{}); !errors.Is(err, sentinel) {
		t.Fatalf("scripted Cancel() = %v, want sentinel", err)
	}
	if _, err := scripted.DeepHook(ctx, engine.DeepHookRequest{}); err != nil {
		t.Fatalf("scripted DeepHook() = %v", err)
	}

	var provider engine.Engine = testkit.EngineNoDeepHook{Engine: enginePart}
	if _, ok := any(provider).(engine.DeepHookProvider); ok {
		t.Fatal("EngineNoDeepHook unexpectedly implements DeepHookProvider")
	}
}

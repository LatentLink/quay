package testkit

import (
	"context"
	"time"

	"github.com/LatentLink/quay/engine"
)

// Engine is a scriptable test-only engine adapter. Unset hooks return
// deterministic benign defaults so tests can override only the behavior under
// test.
type Engine struct {
	Clock func() time.Time

	DescriptorFn        func() engine.ModelDescriptor
	InfoFn              func(context.Context) (engine.Info, error)
	ValidateFn          func(context.Context, engine.ModelDescriptor) error
	LoadFn              func(context.Context, engine.LoadRequest) (engine.LoadResult, error)
	WarmUpFn            func(context.Context, engine.ModelHandle) error
	UnloadFn            func(context.Context, engine.ModelHandle) error
	ShutdownFn          func(context.Context) error
	HealthFn            func(context.Context, engine.ModelHandle) (engine.HealthReport, error)
	ResourcesFn         func(context.Context, engine.ModelHandle) (engine.ResourceReport, error)
	ProbeFn             func(context.Context, engine.ProbeRequest) (engine.ProbeResult, error)
	TokenizeFn          func(context.Context, engine.TokenizeRequest) (engine.TokenizeResult, error)
	ApplyChatTemplateFn func(context.Context, engine.TemplateRequest) (engine.TemplateResult, error)
	GenerateFn          func(context.Context, engine.GenerateRequest) (engine.GenerationResult, error)
	StreamFn            func(context.Context, engine.GenerateRequest) (engine.Stream, error)
	CancelFn            func(context.Context, engine.CancelRequest) error
	DeepHookFn          func(context.Context, engine.DeepHookRequest) (engine.DeepHookResult, error)
}

var (
	_ engine.Engine           = (*Engine)(nil)
	_ engine.DeepHookProvider = (*Engine)(nil)
)

func (e *Engine) now() time.Time {
	if e.Clock != nil {
		return e.Clock().UTC()
	}
	return time.Unix(1, 0).UTC()
}

// Descriptor returns the configured model descriptor when DescriptorFn is set.
func (e *Engine) Descriptor() engine.ModelDescriptor {
	if e.DescriptorFn != nil {
		return e.DescriptorFn()
	}
	return engine.ModelDescriptor{}
}

func (e *Engine) Info(ctx context.Context) (engine.Info, error) {
	if e.InfoFn != nil {
		return e.InfoFn(ctx)
	}
	return engine.Info{Name: "testkit", Version: "1", Build: "testkit", ContractVersion: engine.ContractVersion}, nil
}

func (e *Engine) Validate(ctx context.Context, descriptor engine.ModelDescriptor) error {
	if e.ValidateFn != nil {
		return e.ValidateFn(ctx, descriptor)
	}
	return descriptor.Validate()
}

func (e *Engine) Load(ctx context.Context, request engine.LoadRequest) (engine.LoadResult, error) {
	if e.LoadFn != nil {
		return e.LoadFn(ctx, request)
	}
	return engine.LoadResult{
		Handle: engine.ModelHandle("testkit:" + string(request.Model.ID)),
		Engine: engine.Info{Name: "testkit", Version: "1", Build: "testkit", ContractVersion: engine.ContractVersion},
		Resources: engine.ResourceReport{
			Usage:      []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 1}},
			ObservedAt: e.now(),
		},
		Determinism: request.Model.Determinism,
	}, nil
}

func (e *Engine) WarmUp(ctx context.Context, handle engine.ModelHandle) error {
	if e.WarmUpFn != nil {
		return e.WarmUpFn(ctx, handle)
	}
	return nil
}

func (e *Engine) Unload(ctx context.Context, handle engine.ModelHandle) error {
	if e.UnloadFn != nil {
		return e.UnloadFn(ctx, handle)
	}
	return nil
}

func (e *Engine) Shutdown(ctx context.Context) error {
	if e.ShutdownFn != nil {
		return e.ShutdownFn(ctx)
	}
	return nil
}

func (e *Engine) Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthReport, error) {
	if e.HealthFn != nil {
		return e.HealthFn(ctx, handle)
	}
	return engine.HealthReport{Status: engine.HealthReady, CheckedAt: e.now()}, nil
}

func (e *Engine) Resources(ctx context.Context, handle engine.ModelHandle) (engine.ResourceReport, error) {
	if e.ResourcesFn != nil {
		return e.ResourcesFn(ctx, handle)
	}
	return engine.ResourceReport{
		Usage:      []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 1}},
		ObservedAt: e.now(),
	}, nil
}

func (e *Engine) Probe(ctx context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
	if e.ProbeFn != nil {
		return e.ProbeFn(ctx, request)
	}
	return engine.ProbeResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "probe", "probe behavior not configured")
}

func (e *Engine) Tokenize(ctx context.Context, request engine.TokenizeRequest) (engine.TokenizeResult, error) {
	if e.TokenizeFn != nil {
		return e.TokenizeFn(ctx, request)
	}
	return engine.TokenizeResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "tokenize", "tokenize behavior not configured")
}

func (e *Engine) ApplyChatTemplate(ctx context.Context, request engine.TemplateRequest) (engine.TemplateResult, error) {
	if e.ApplyChatTemplateFn != nil {
		return e.ApplyChatTemplateFn(ctx, request)
	}
	return engine.TemplateResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "apply_chat_template", "template behavior not configured")
}

func (e *Engine) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	if e.GenerateFn != nil {
		return e.GenerateFn(ctx, request)
	}
	return engine.GenerationResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "generate", "generate behavior not configured")
}

func (e *Engine) Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error) {
	if e.StreamFn != nil {
		return e.StreamFn(ctx, request)
	}
	return nil, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "stream", "stream behavior not configured")
}

func (e *Engine) Cancel(ctx context.Context, request engine.CancelRequest) error {
	if e.CancelFn != nil {
		return e.CancelFn(ctx, request)
	}
	return nil
}

func (e *Engine) DeepHook(ctx context.Context, request engine.DeepHookRequest) (engine.DeepHookResult, error) {
	if e.DeepHookFn != nil {
		return e.DeepHookFn(ctx, request)
	}
	return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook", "testkit deep hook not configured")
}

// EngineNoDeepHook embeds the base Engine interface (not the concrete
// DeepHookProvider) so tests can exercise adapters that implement no deep-hook
// interface at all.
type EngineNoDeepHook struct {
	engine.Engine
}

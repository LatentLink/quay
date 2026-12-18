package harnessports

import (
	"context"

	"github.com/LatentLink/quay/engine"
)

// Host is the engine-facing runtime facade surface exercised by the
// subject-agnostic conformance driver. runtime.Host satisfies it structurally
// without importing runtime from production conformance code.
type Host interface {
	RegisterModel(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor) error
	LoadModel(ctx context.Context, id engine.ModelID) (engine.LoadResult, error)
	WarmUpModel(ctx context.Context, handle engine.ModelHandle) error
	UnloadModel(ctx context.Context, handle engine.ModelHandle) error
	RestartModel(ctx context.Context, handle engine.ModelHandle) (engine.LoadResult, error)
	Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthReport, error)
	Resources(ctx context.Context, handle engine.ModelHandle) (engine.ResourceReport, error)
	Probe(ctx context.Context, request engine.ProbeRequest) (engine.ProbeResult, error)
	Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error)
	Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error)
	Cancel(ctx context.Context, request engine.CancelRequest) error
	Tokenize(ctx context.Context, request engine.TokenizeRequest) (engine.TokenizeResult, error)
	ApplyChatTemplate(ctx context.Context, request engine.TemplateRequest) (engine.TemplateResult, error)
	Shutdown(ctx context.Context) error
}

// DeepHookHost is the optional deep-hook host surface.
type DeepHookHost interface {
	DeepHook(ctx context.Context, request engine.DeepHookRequest) (engine.DeepHookResult, error)
}

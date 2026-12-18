package testkit

import (
	"context"
	"fmt"
	"sync"

	"github.com/LatentLink/quay/conformance/harnessports"
	"github.com/LatentLink/quay/engine"
)

var (
	_ harnessports.Host         = (*Host)(nil)
	_ harnessports.DeepHookHost = (*Host)(nil)
)

// Host is a test-only in-memory harness host implementing the engine-facing
// harnessports.Host surface over a scripted engine adapter. It deliberately
// models only the structural host boundary; runtime behavior tests should use
// the real runtime facade.
type Host struct {
	mu          sync.Mutex
	descriptors map[engine.ModelID]engine.ModelDescriptor
	adapters    map[engine.ModelID]engine.Engine
	handles     map[engine.ModelHandle]engine.ModelID
	closed      bool
}

// NewHost constructs a harness host around one scripted engine adapter.
func NewHost(adapter engine.Engine, descriptor engine.ModelDescriptor) *Host {
	host := &Host{
		descriptors: make(map[engine.ModelID]engine.ModelDescriptor),
		adapters:    make(map[engine.ModelID]engine.Engine),
		handles:     make(map[engine.ModelHandle]engine.ModelID),
	}
	if adapter != nil && descriptor.ID != "" {
		host.descriptors[descriptor.ID] = descriptor
		host.adapters[descriptor.ID] = adapter
	}
	return host
}

// RegisterModel records one adapter/descriptor pair after validating both.
func (h *Host) RegisterModel(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor) error {
	if err := engine.ContextError(ctx, "register_model"); err != nil {
		return err
	}
	if adapter == nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "register_model", "adapter must not be nil")
	}
	if err := descriptor.Validate(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "register_model", "host is shut down")
	}
	if _, exists := h.descriptors[descriptor.ID]; exists {
		return engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "register_model",
			fmt.Sprintf("model %q is already registered", descriptor.ID))
	}
	h.descriptors[descriptor.ID] = descriptor
	h.adapters[descriptor.ID] = adapter
	return nil
}

// LoadModel loads a registered model and returns its adapter handle.
func (h *Host) LoadModel(ctx context.Context, id engine.ModelID) (engine.LoadResult, error) {
	if err := engine.ContextError(ctx, "load_model"); err != nil {
		return engine.LoadResult{}, err
	}
	h.mu.Lock()
	descriptor, ok := h.descriptors[id]
	adapter := h.adapterForLocked(id)
	closed := h.closed
	h.mu.Unlock()
	if closed {
		return engine.LoadResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "load_model", "host is shut down")
	}
	if !ok || adapter == nil {
		return engine.LoadResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "load_model",
			fmt.Sprintf("model %q is not registered", id))
	}
	loaded, err := adapter.Load(ctx, engine.LoadRequest{Model: descriptor, ResourceLimits: descriptor.ResourceEnvelope})
	if err != nil {
		return engine.LoadResult{}, engine.MapError("load_model", err)
	}
	if err := loaded.Validate(); err != nil {
		if loaded.Handle != "" {
			_ = adapter.Unload(ctx, loaded.Handle)
		}
		return engine.LoadResult{}, err
	}
	h.mu.Lock()
	closedNow := h.closed
	_, exists := h.handles[loaded.Handle]
	if !closedNow && !exists {
		h.handles[loaded.Handle] = id
	}
	h.mu.Unlock()
	if closedNow {
		_ = adapter.Unload(ctx, loaded.Handle)
		return engine.LoadResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "load_model", "host is shut down")
	}
	if exists {
		_ = adapter.Unload(ctx, loaded.Handle)
		return engine.LoadResult{}, engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "load_model",
			fmt.Sprintf("duplicate handle %q", loaded.Handle))
	}
	return loaded, nil
}

// WarmUpModel warms the loaded model handle.
func (h *Host) WarmUpModel(ctx context.Context, handle engine.ModelHandle) error {
	if err := engine.ContextError(ctx, "warmup_model"); err != nil {
		return err
	}
	adapter, err := h.adapterForHandle(handle, "warmup_model")
	if err != nil {
		return err
	}
	return adapter.WarmUp(ctx, handle)
}

// UnloadModel unloads one handle.
func (h *Host) UnloadModel(ctx context.Context, handle engine.ModelHandle) error {
	if err := engine.ContextError(ctx, "unload_model"); err != nil {
		return err
	}
	h.mu.Lock()
	id, ok := h.handles[handle]
	adapter := h.adapterForLocked(id)
	h.mu.Unlock()
	if !ok || adapter == nil {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "unload_model",
			fmt.Sprintf("model handle %q is not loaded", handle))
	}
	if err := adapter.Unload(ctx, handle); err != nil {
		return err
	}
	h.mu.Lock()
	if current, exists := h.handles[handle]; exists && current == id {
		delete(h.handles, handle)
	}
	h.mu.Unlock()
	return nil
}

// RestartModel unloads and reloads/warms a model handle.
func (h *Host) RestartModel(ctx context.Context, handle engine.ModelHandle) (engine.LoadResult, error) {
	if err := engine.ContextError(ctx, "restart_model"); err != nil {
		return engine.LoadResult{}, err
	}
	h.mu.Lock()
	id, ok := h.handles[handle]
	h.mu.Unlock()
	if !ok {
		return engine.LoadResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "restart_model",
			fmt.Sprintf("model handle %q is not loaded", handle))
	}
	if err := h.UnloadModel(ctx, handle); err != nil {
		return engine.LoadResult{}, err
	}
	loaded, err := h.LoadModel(ctx, id)
	if err != nil {
		return engine.LoadResult{}, err
	}
	if err := h.WarmUpModel(ctx, loaded.Handle); err != nil {
		return loaded, err
	}
	return loaded, nil
}

// Health delegates health to the loaded handle's adapter.
func (h *Host) Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthReport, error) {
	if err := engine.ContextError(ctx, "health"); err != nil {
		return engine.HealthReport{}, err
	}
	adapter, err := h.adapterForHandle(handle, "health")
	if err != nil {
		return engine.HealthReport{}, err
	}
	return adapter.Health(ctx, handle)
}

// Resources delegates resource reporting to the loaded handle's adapter.
func (h *Host) Resources(ctx context.Context, handle engine.ModelHandle) (engine.ResourceReport, error) {
	if err := engine.ContextError(ctx, "resources"); err != nil {
		return engine.ResourceReport{}, err
	}
	adapter, err := h.adapterForHandle(handle, "resources")
	if err != nil {
		return engine.ResourceReport{}, err
	}
	return adapter.Resources(ctx, handle)
}

// Probe delegates live capability probing to the loaded handle's adapter.
func (h *Host) Probe(ctx context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
	if err := engine.ContextError(ctx, "probe"); err != nil {
		return engine.ProbeResult{}, err
	}
	adapter, err := h.adapterForHandle(request.ModelHandle, "probe")
	if err != nil {
		return engine.ProbeResult{}, err
	}
	return adapter.Probe(ctx, request)
}

// Generate delegates generation to the loaded handle's adapter.
func (h *Host) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	if err := engine.ContextError(ctx, "generate"); err != nil {
		return engine.GenerationResult{}, err
	}
	adapter, err := h.adapterForHandle(request.ModelHandle, "generate")
	if err != nil {
		return engine.GenerationResult{}, err
	}
	return adapter.Generate(ctx, request)
}

// Stream delegates streaming to the loaded handle's adapter.
func (h *Host) Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error) {
	if err := engine.ContextError(ctx, "stream"); err != nil {
		return nil, err
	}
	adapter, err := h.adapterForHandle(request.ModelHandle, "stream")
	if err != nil {
		return nil, err
	}
	return adapter.Stream(ctx, request)
}

// Cancel delegates cancellation to the loaded handle's adapter.
func (h *Host) Cancel(ctx context.Context, request engine.CancelRequest) error {
	if err := engine.ContextError(ctx, "cancel"); err != nil {
		return err
	}
	adapter, err := h.adapterForHandle(request.ModelHandle, "cancel")
	if err != nil {
		return err
	}
	return adapter.Cancel(ctx, request)
}

// Tokenize delegates tokenization to the loaded handle's adapter.
func (h *Host) Tokenize(ctx context.Context, request engine.TokenizeRequest) (engine.TokenizeResult, error) {
	if err := engine.ContextError(ctx, "tokenize"); err != nil {
		return engine.TokenizeResult{}, err
	}
	adapter, err := h.adapterForHandle(request.ModelHandle, "tokenize")
	if err != nil {
		return engine.TokenizeResult{}, err
	}
	return adapter.Tokenize(ctx, request)
}

// ApplyChatTemplate delegates template rendering to the loaded handle's adapter.
func (h *Host) ApplyChatTemplate(ctx context.Context, request engine.TemplateRequest) (engine.TemplateResult, error) {
	if err := engine.ContextError(ctx, "apply_chat_template"); err != nil {
		return engine.TemplateResult{}, err
	}
	adapter, err := h.adapterForHandle(request.ModelHandle, "apply_chat_template")
	if err != nil {
		return engine.TemplateResult{}, err
	}
	return adapter.ApplyChatTemplate(ctx, request)
}

// DeepHook delegates deep hooks when the loaded adapter exposes them and the
// model profile permits deep access.
func (h *Host) DeepHook(ctx context.Context, request engine.DeepHookRequest) (engine.DeepHookResult, error) {
	if err := engine.ContextError(ctx, "deep_hook"); err != nil {
		return engine.DeepHookResult{}, err
	}
	h.mu.Lock()
	id, ok := h.handles[request.ModelHandle]
	descriptor := h.descriptors[id]
	adapter := h.adapterForLocked(id)
	closed := h.closed
	h.mu.Unlock()
	if closed {
		return engine.DeepHookResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "deep_hook", "host is shut down")
	}
	if !ok || adapter == nil {
		return engine.DeepHookResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "deep_hook",
			fmt.Sprintf("model handle %q is not loaded", request.ModelHandle))
	}
	if !descriptor.Profile.AllowsDeepHooks() {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("profile %q does not expose deep hooks", descriptor.Profile))
	}
	provider, ok := adapter.(engine.DeepHookProvider)
	if !ok {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook", "adapter does not implement deep hooks")
	}
	return provider.DeepHook(ctx, request)
}

// Shutdown shuts down configured adapters and clears host state.
func (h *Host) Shutdown(ctx context.Context) error {
	if err := engine.ContextError(ctx, "shutdown"); err != nil {
		return err
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	adapters := make([]engine.Engine, 0, len(h.adapters))
	seen := make(map[engine.Engine]struct{}, len(h.adapters))
	for _, adapter := range h.adapters {
		if adapter == nil {
			continue
		}
		if _, ok := seen[adapter]; ok {
			continue
		}
		seen[adapter] = struct{}{}
		adapters = append(adapters, adapter)
	}
	clear(h.handles)
	h.mu.Unlock()
	var firstErr error
	for _, adapter := range adapters {
		if err := adapter.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (h *Host) adapterForLocked(id engine.ModelID) engine.Engine {
	return h.adapters[id]
}

func (h *Host) adapterForHandle(handle engine.ModelHandle, op string) (engine.Engine, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op, "host is shut down")
	}
	id, ok := h.handles[handle]
	if !ok {
		return nil, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, op,
			fmt.Sprintf("model handle %q is not loaded", handle))
	}
	adapter := h.adapterForLocked(id)
	if adapter == nil {
		return nil, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, op,
			fmt.Sprintf("model %q has no adapter", id))
	}
	return adapter, nil
}

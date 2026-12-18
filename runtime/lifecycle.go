package runtime

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/LatentLink/quay/engine"
)

// LoadModel loads a registered model through its engine adapter.
func (h *Host) LoadModel(ctx context.Context, id engine.ModelID) (engine.LoadResult, error) {
	h.invalidateControlCapabilities()
	if err := engine.ContextError(ctx, "load_model"); err != nil {
		return engine.LoadResult{}, err
	}
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()
	return h.loadModel(ctx, id)
}

func (h *Host) loadModel(ctx context.Context, id engine.ModelID) (engine.LoadResult, error) {
	if err := h.closedError("load_model"); err != nil {
		return engine.LoadResult{}, err
	}
	entry, ok := h.lookupModel(id)
	if !ok {
		return engine.LoadResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "load_model",
			fmt.Sprintf("model %q is not registered", id), engine.WithDetail("model_id", string(id)))
	}
	if entry.handle != "" {
		return engine.LoadResult{}, engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "load_model",
			fmt.Sprintf("model %q is already loaded", id), engine.WithDetail("model_id", string(id)))
	}
	request := engine.LoadRequest{
		Model:            cloneDescriptor(entry.descriptor),
		ResourceLimits:   slices.Clone(entry.descriptor.ResourceEnvelope),
		DeviceAssignment: nil,
	}
	if err := request.Validate(); err != nil {
		return engine.LoadResult{}, err
	}
	result, err := entry.adapter.Load(ctx, request)
	if err != nil {
		return engine.LoadResult{}, h.mapError("load_model", err)
	}
	if err := result.Validate(); err != nil {
		return engine.LoadResult{}, malformed("load_model", "invalid load result", err)
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = entry.adapter.Unload(ctx, result.Handle)
		return engine.LoadResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "load_model", "runtime host is shut down")
	}
	stored, ok := h.models[id]
	if !ok {
		h.mu.Unlock()
		_ = entry.adapter.Unload(ctx, result.Handle)
		return engine.LoadResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "load_model",
			fmt.Sprintf("model %q was unregistered during load", id), engine.WithDetail("model_id", string(id)))
	}
	if stored.handle != "" {
		h.mu.Unlock()
		_ = entry.adapter.Unload(ctx, result.Handle)
		return engine.LoadResult{}, engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "load_model",
			fmt.Sprintf("model %q is already loaded", id), engine.WithDetail("model_id", string(id)))
	}
	if _, exists := h.handles[result.Handle]; exists {
		h.mu.Unlock()
		_ = entry.adapter.Unload(ctx, result.Handle)
		return engine.LoadResult{}, engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "load_model",
			fmt.Sprintf("engine returned duplicate handle %q", result.Handle), engine.WithDetail("handle", string(result.Handle)))
	}
	stored.handle = result.Handle
	stored.status = ModelStatusLoaded
	h.handles[result.Handle] = id
	h.mu.Unlock()
	h.emit(TelemetryEvent{
		EventType: "runtime_lifecycle", Severity: "info", Visibility: TelemetryVisibilityAgent,
		Payload: map[string]any{"action": "load_model", "model_id": string(id), "handle": string(result.Handle)},
	})
	return result, nil
}

// WarmUpModel warms a loaded model and marks it ready.
func (h *Host) WarmUpModel(ctx context.Context, handle engine.ModelHandle) error {
	h.invalidateControlCapabilities()
	if err := engine.ContextError(ctx, "warmup_model"); err != nil {
		return err
	}
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()
	return h.warmUpModel(ctx, handle)
}

func (h *Host) warmUpModel(ctx context.Context, handle engine.ModelHandle) error {
	if err := h.closedError("warmup_model"); err != nil {
		return err
	}
	id, entry, ok := h.lookupHandle(handle)
	if !ok {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "warmup_model",
			fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
	}
	if err := entry.adapter.WarmUp(ctx, handle); err != nil {
		return h.mapError("warmup_model", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	stored, ok := h.models[id]
	if !ok || stored.handle != handle {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "warmup_model",
			fmt.Sprintf("model handle %q is no longer loaded", handle), engine.WithDetail("handle", string(handle)))
	}
	stored.status = ModelStatusReady
	h.emit(TelemetryEvent{
		EventType: "runtime_lifecycle", Severity: "info", Visibility: TelemetryVisibilityAgent,
		Payload: map[string]any{"action": "warmup_model", "model_id": string(id), "handle": string(handle)},
	})
	return nil
}

// UnloadModel unloads a loaded model and clears its handle.
func (h *Host) UnloadModel(ctx context.Context, handle engine.ModelHandle) error {
	h.invalidateControlCapabilities()
	if err := engine.ContextError(ctx, "unload_model"); err != nil {
		return err
	}
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()
	return h.unloadModel(ctx, handle)
}

func (h *Host) unloadModel(ctx context.Context, handle engine.ModelHandle) error {
	id, entry, ok := h.lookupHandle(handle)
	if !ok {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "unload_model",
			fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
	}
	if err := entry.adapter.Unload(ctx, handle); err != nil {
		return h.mapError("unload_model", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if stored, ok := h.models[id]; ok && stored.handle == handle {
		stored.handle = ""
		stored.status = ModelStatusUnloaded
		delete(h.handles, handle)
	}
	h.emit(TelemetryEvent{
		EventType: "runtime_lifecycle", Severity: "info", Visibility: TelemetryVisibilityAgent,
		Payload: map[string]any{"action": "unload_model", "model_id": string(id), "handle": string(handle)},
	})
	return nil
}

// RestartModel unloads, reloads, and warms a model after a crash/failure.
func (h *Host) RestartModel(ctx context.Context, handle engine.ModelHandle) (engine.LoadResult, error) {
	h.invalidateControlCapabilities()
	if err := engine.ContextError(ctx, "restart_model"); err != nil {
		return engine.LoadResult{}, err
	}
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()
	id, _, ok := h.lookupHandle(handle)
	if !ok {
		return engine.LoadResult{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "restart_model",
			fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
	}
	if err := h.unloadModel(ctx, handle); err != nil {
		return engine.LoadResult{}, err
	}
	result, err := h.loadModel(ctx, id)
	if err != nil {
		return engine.LoadResult{}, err
	}
	if err := h.warmUpModel(ctx, result.Handle); err != nil {
		return result, err
	}
	h.emit(TelemetryEvent{
		EventType: "runtime_lifecycle", Severity: "warning", Visibility: TelemetryVisibilityAgent,
		Payload: map[string]any{"action": "restart_model", "model_id": string(id), "handle": string(result.Handle)},
	})
	return result, nil
}

// Health probes model health and updates lifecycle status.
func (h *Host) Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthReport, error) {
	h.invalidateControlCapabilities()
	if err := engine.ContextError(ctx, "health"); err != nil {
		return engine.HealthReport{}, err
	}
	id, entry, ok := h.lookupHandle(handle)
	if !ok {
		return engine.HealthReport{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "health",
			fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
	}
	report, err := entry.adapter.Health(ctx, handle)
	if err != nil {
		return engine.HealthReport{}, h.mapError("health", err)
	}
	report.Reason = h.redactString(report.Reason)
	if report.Details != nil {
		details := make(map[string]string, len(report.Details))
		for key, value := range report.Details {
			details[key] = h.redactString(value)
		}
		report.Details = details
	}
	if err := report.Validate(); err != nil {
		return engine.HealthReport{}, malformed("health", "invalid health report", err)
	}
	h.mu.Lock()
	if stored, ok := h.models[id]; ok && stored.handle == handle {
		switch report.Status {
		case engine.HealthReady:
			stored.status = ModelStatusReady
		case engine.HealthDegraded:
			stored.status = ModelStatusDegraded
		case engine.HealthNotReady, engine.HealthStopped:
			stored.status = ModelStatusLoaded
		}
	}
	h.mu.Unlock()
	return report, nil
}

// Resources returns current engine resource usage. Routine resource queries do
// not emit telemetry churn; degraded/availability transitions are emitted by
// lifecycle paths instead.
func (h *Host) Resources(ctx context.Context, handle engine.ModelHandle) (engine.ResourceReport, error) {
	return h.resourcesReport(ctx, handle, false)
}

func (h *Host) resourcesReport(ctx context.Context, handle engine.ModelHandle, emit bool) (engine.ResourceReport, error) {
	if err := engine.ContextError(ctx, "resources"); err != nil {
		return engine.ResourceReport{}, err
	}
	_, entry, ok := h.lookupHandle(handle)
	if !ok {
		return engine.ResourceReport{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "resources",
			fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
	}
	report, err := entry.adapter.Resources(ctx, handle)
	if err != nil {
		return engine.ResourceReport{}, h.mapError("resources", err)
	}
	report.Reason = h.redactString(report.Reason)
	if err := report.Validate(); err != nil {
		return engine.ResourceReport{}, malformed("resources", "invalid resource report", err)
	}
	if emit {
		h.emit(TelemetryEvent{
			EventType: "runtime_resource", Severity: "info", Visibility: TelemetryVisibilityAgent,
			Payload: map[string]any{
				"usage_count": len(report.Usage), "device_count": len(report.Devices),
				"degraded": report.Degraded, "reason": report.Reason,
				"observed_at": report.ObservedAt.UTC().Format(time.RFC3339),
			},
		})
	}
	return report, nil
}

// Watchdog periodically checks model health until ctx is done or health fails.
func (h *Host) Watchdog(ctx context.Context, handle engine.ModelHandle, interval time.Duration, observe func(engine.HealthReport)) error {
	if err := engine.ContextError(ctx, "watchdog"); err != nil {
		return err
	}
	if interval <= 0 {
		return invalid("watchdog", "interval", "must be positive")
	}
	if _, _, ok := h.lookupHandle(handle); !ok {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "watchdog",
			fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		report, err := h.Health(ctx, handle)
		if err != nil {
			return err
		}
		if observe != nil {
			observe(report)
		}
		select {
		case <-ctx.Done():
			return h.mapError("watchdog", ctx.Err())
		case <-ticker.C:
		}
	}
}

package runtime

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/kv"
	"github.com/LatentLink/quay/runtime/measure"
	"github.com/LatentLink/quay/runtime/resources"
	"github.com/LatentLink/quay/runtime/scheduler"
	"github.com/LatentLink/quay/runtime/security"
	"github.com/LatentLink/quay/runtime/telemetry"
)

// ModelStatus is the lifecycle state of a registered model.
type ModelStatus string

const (
	ModelStatusRegistered ModelStatus = "registered"
	ModelStatusLoaded     ModelStatus = "loaded"
	ModelStatusReady      ModelStatus = "ready"
	ModelStatusDegraded   ModelStatus = "degraded"
	ModelStatusUnloaded   ModelStatus = "unloaded"
)

type modelEntry struct {
	adapter    engine.Engine
	descriptor engine.ModelDescriptor
	info       engine.Info
	status     ModelStatus
	handle     engine.ModelHandle
}

// Host is a runtime instance. Each Host owns its own registry, lifecycle,
// handles, and configuration; there is no package-global mutable state.
type Host struct {
	mu               sync.RWMutex
	lifecycleMu      sync.Mutex
	config           Config
	effective        EffectiveConfig
	now              func() time.Time
	timebase         measure.Timebase
	kvStore          *kv.Store
	redactor         *security.Redactor
	secrets          *security.SecretBoundary
	telemetry        *telemetry.Hub
	trustMu          sync.RWMutex
	trust            *security.TrustBoundary
	scopedTrust      map[string]*security.TrustBoundary
	telemetryDropped atomic.Uint64
	controlCapMu     sync.RWMutex
	steeringCache    map[string]bool
	autoRecoveryMu   sync.Mutex
	autoRecoveryLast map[engine.ModelID]time.Time
	closed           bool
	models           map[engine.ModelID]*modelEntry
	handles          map[engine.ModelHandle]engine.ModelID
	sessionOpsMu     sync.Mutex
	sessionsMu       sync.Mutex
	sessions         map[sessionKey]*Session
	scopeContainment map[string]scopeContainment
	evictedSnapshots map[sessionKey]SessionSnapshot
	evictedOrder     []sessionKey
	scheduler        *scheduler.Scheduler
	accountant       *resources.Accountant
}

// NewHost constructs a runtime host with explicit options.
func NewHost(opts ...Option) (*Host, error) {
	h := &Host{
		config:           normalizeConfig(DefaultConfig()),
		now:              time.Now,
		models:           make(map[engine.ModelID]*modelEntry),
		handles:          make(map[engine.ModelHandle]engine.ModelID),
		sessions:         make(map[sessionKey]*Session),
		scopeContainment: make(map[string]scopeContainment),
		evictedSnapshots: make(map[sessionKey]SessionSnapshot),
		steeringCache:    make(map[string]bool),
		autoRecoveryLast: make(map[engine.ModelID]time.Time),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}
	h.config = normalizeConfig(h.config)
	effective, err := h.config.Effective()
	if err != nil {
		return nil, err
	}
	h.effective = effective
	h.timebase = effective.Timebase
	if h.now == nil {
		h.now = time.Now
	}
	now := func() time.Time { return h.now().UTC() }
	store, err := kv.NewStore(h.config.KVCheckpointDir, h.config.KVCheckpointRetention, now)
	if err != nil {
		return nil, err
	}
	store.SetMaxBytes(h.config.KVCheckpointMaxBytes)
	h.kvStore = store
	h.secrets = security.NewSecretBoundary()
	h.redactor = h.secrets.Redactor()
	h.telemetry = telemetry.NewHub(now, h.timebase.ID, h.config.TelemetryRetention, h.redactor)
	h.trust = security.NewTrustBoundary(security.TrustEvidence{})
	h.scopedTrust = make(map[string]*security.TrustBoundary)
	sched, err := scheduler.New(scheduler.Config{
		MaxConcurrent:           effective.MaxConcurrentRequests,
		MaxQueued:               effective.MaxQueuedRequests,
		PerSessionMaxConcurrent: effective.PerSessionMaxConcurrent,
		PerSessionMaxQueued:     effective.PerSessionMaxQueued,
	}, now)
	if err != nil {
		return nil, err
	}
	h.scheduler = sched
	h.accountant = resources.NewAccountant()
	return h, nil
}

// RegisterModel validates a model descriptor and engine adapter and adds the
// model to the host-local registry. Loading is a separate lifecycle step.
func (h *Host) RegisterModel(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor) error {
	if err := engine.ContextError(ctx, "register_model"); err != nil {
		return err
	}
	if adapter == nil {
		return invalid("register_model", "adapter", "must not be nil")
	}
	if err := descriptor.Validate(); err != nil {
		return err
	}
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()
	if err := h.closedError("register_model"); err != nil {
		return err
	}
	normalized := cloneDescriptor(descriptor)
	info, err := adapter.Info(ctx)
	if err != nil {
		return h.mapError("register_model", err)
	}
	if err := info.Validate(); err != nil {
		return malformed("register_model", "invalid engine info", err)
	}
	if err := adapter.Validate(ctx, cloneDescriptor(normalized)); err != nil {
		return h.mapError("register_model", err)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if _, exists := h.models[descriptor.ID]; exists {
		return engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "register_model",
			fmt.Sprintf("model %q is already registered", descriptor.ID), engine.WithDetail("model_id", string(descriptor.ID)))
	}
	h.models[descriptor.ID] = &modelEntry{
		adapter:    adapter,
		descriptor: normalized,
		info:       info,
		status:     ModelStatusRegistered,
	}
	h.emit(TelemetryEvent{
		EventType: "runtime_lifecycle", Severity: "info", Visibility: TelemetryVisibilityAgent,
		Payload: map[string]any{
			"action": "register_model", "model_id": string(descriptor.ID),
			"version": descriptor.Version, "profile": string(descriptor.Profile),
		},
	})
	return nil
}

// Models returns a deterministic snapshot of registered model descriptors.
func (h *Host) Models() []engine.ModelDescriptor {
	h.mu.RLock()
	defer h.mu.RUnlock()
	models := make([]engine.ModelDescriptor, 0, len(h.models))
	for _, entry := range h.models {
		models = append(models, cloneDescriptor(entry.descriptor))
	}
	slices.SortFunc(models, func(a, b engine.ModelDescriptor) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return models
}

// ModelStatus reports the lifecycle status for a loaded model handle.
func (h *Host) ModelStatus(handle engine.ModelHandle) (ModelStatus, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return "", false
	}
	id, ok := h.handles[handle]
	if !ok {
		return "", false
	}
	entry, ok := h.models[id]
	if !ok {
		return "", false
	}
	return entry.status, true
}

// ModelIDForHandle reports the model ID that owns a loaded model handle.
func (h *Host) ModelIDForHandle(handle engine.ModelHandle) (engine.ModelID, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return "", false
	}
	id, ok := h.handles[handle]
	return id, ok
}

// LoadedHandle returns the currently loaded handle for a registered model, if
// any. It lets shared-host composition roots reuse an existing model load.
func (h *Host) LoadedHandle(id engine.ModelID) (engine.ModelHandle, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return "", false
	}
	entry, ok := h.models[id]
	if !ok || entry.handle == "" {
		return "", false
	}
	return entry.handle, true
}

// EffectiveConfig returns the normalized configuration recorded by this host.
func (h *Host) EffectiveConfig() EffectiveConfig {
	return h.effective
}

// Shutdown shuts down all registered engine adapters and clears loaded handles.
func (h *Host) Shutdown(ctx context.Context) error {
	if err := engine.ContextError(ctx, "shutdown"); err != nil {
		return err
	}
	if h.scheduler != nil {
		_ = h.scheduler.Close()
	}
	h.lifecycleMu.Lock()
	defer h.lifecycleMu.Unlock()

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	h.invalidateControlCapabilities()
	adapters := make([]engine.Engine, 0, len(h.models))
	for _, entry := range h.models {
		adapters = append(adapters, entry.adapter)
	}
	h.mu.Unlock()
	h.emit(TelemetryEvent{
		EventType: "runtime_lifecycle", Severity: "info", Visibility: TelemetryVisibilityAgent,
		Payload: map[string]any{"action": "shutdown", "model_count": len(adapters)},
	})

	var errs []error
	for _, adapter := range adapters {
		if err := adapter.Shutdown(ctx); err != nil {
			errs = append(errs, h.mapError("shutdown", err))
		}
	}
	if len(errs) == 0 {
		h.mu.Lock()
		clear(h.handles)
		for _, entry := range h.models {
			entry.handle = ""
			entry.status = ModelStatusUnloaded
		}
		h.mu.Unlock()
		h.sessionOpsMu.Lock()
		h.sessionsMu.Lock()
		clear(h.sessions)
		clear(h.evictedSnapshots)
		h.evictedOrder = nil
		h.sessionsMu.Unlock()
		h.sessionOpsMu.Unlock()
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}
	return errors.Join(errs...)
}

func (h *Host) closedError(op string) error {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op, "runtime host is shut down")
	}
	return nil
}

func (h *Host) lookupModel(id engine.ModelID) (modelEntry, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return modelEntry{}, false
	}
	entry, ok := h.models[id]
	if !ok {
		return modelEntry{}, false
	}
	return *entry, true
}

func (h *Host) lookupHandle(handle engine.ModelHandle) (engine.ModelID, modelEntry, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		return "", modelEntry{}, false
	}
	id, ok := h.handles[handle]
	if !ok {
		return "", modelEntry{}, false
	}
	entry, ok := h.models[id]
	if !ok {
		return "", modelEntry{}, false
	}
	return id, *entry, true
}

func cloneDescriptor(d engine.ModelDescriptor) engine.ModelDescriptor {
	d.Modalities = slices.Clone(d.Modalities)
	d.Capabilities = slices.Clone(d.Capabilities)
	d.ResourceEnvelope = slices.Clone(d.ResourceEnvelope)
	d.Artifacts = slices.Clone(d.Artifacts)
	d.Determinism.Assumptions = slices.Clone(d.Determinism.Assumptions)
	return d
}

func invalid(op, field, message string) *engine.Error {
	return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, op, fmt.Sprintf("%s: %s", field, message))
}

func malformed(op, message string, cause error) *engine.Error {
	return engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, op, message, engine.WithCause(cause))
}

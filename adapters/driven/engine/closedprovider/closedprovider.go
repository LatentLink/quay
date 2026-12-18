package closedprovider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
)

// Provider-neutral sentinel error classes a client may return so the adapter
// can map failures without copying raw provider text. Structured *engine.Error
// values are preserved directly and take precedence.
var (
	ErrRateLimited = errors.New("closedprovider: rate limited")
	ErrCapacity    = errors.New("closedprovider: capacity exhausted")
	ErrTimeout     = errors.New("closedprovider: provider timeout")
	ErrAuth        = errors.New("closedprovider: authentication or authorization failed")
)

// Message is one role/content message in the provider-neutral API surface.
type Message struct {
	Role    string
	Content string
}

// Request is the provider-neutral agentic API request sent to a Client.
type Request struct {
	RequestID  engine.RequestID
	SessionID  engine.SessionID
	TurnID     engine.TurnID
	Messages   []Message
	Config     engine.GenerationConfig
	Provenance engine.Provenance
}

// Response is the provider-neutral API response.
type Response struct {
	Output       string
	FinishReason engine.FinishReason
	Usage        engine.Usage
	// ModelVersion, when set by the provider, must match the pinned configured
	// version; drift fails closed rather than silently selecting another model.
	ModelVersion string
}

// Streamer is an optional provider-neutral streaming client surface.
type Streamer interface {
	Stream(ctx context.Context, request Request) (Stream, error)
}

// Stream yields provider response chunks.
type Stream interface {
	Recv() (Chunk, error)
	Close() error
}

// Chunk is one provider stream chunk.
type Chunk struct {
	Text         string
	Done         bool
	FinishReason engine.FinishReason
	Usage        engine.Usage
	ModelVersion string
}

// Generator is the required provider-neutral generation client surface.
type Generator interface {
	Generate(ctx context.Context, request Request) (Response, error)
}

// HealthChecker is an optional provider health surface.
type HealthChecker interface {
	Health(ctx context.Context) (engine.HealthStatus, string, error)
}

// ResourceReporter is an optional provider resource/device surface.
type ResourceReporter interface {
	Resources(ctx context.Context) ([]engine.ResourceUsage, []engine.DeviceInfo, error)
}

// Config configures one closed/shallow provider model binding.
type Config struct {
	ModelID           engine.ModelID
	Version           string
	Hash              string
	Format            string
	Quantization      string
	ContextWindow     int
	MaxInputTokens    int
	Modalities        []engine.Modality
	ResourceEnvelope  []engine.ResourceBudget
	Deprecation       engine.DeprecationInfo
	License           engine.LicenseInfo
	Provenance        engine.Provenance
	Determinism       engine.DeterminismInfo
	SupportsStreaming bool
	Client            Generator
	Clock             func() time.Time
	Environment       string
}

// Adapter implements engine.Engine over an injected closed provider client. It
// intentionally does not implement engine.DeepHookProvider.
type Adapter struct {
	cfg        Config
	descriptor engine.ModelDescriptor
	now        func() time.Time

	mu     sync.Mutex
	loaded map[engine.ModelHandle]*loadedModel
	active map[engine.RequestID]*activeCall
	nextID int
	closed bool
}

type activeCall struct {
	handle engine.ModelHandle
	cancel context.CancelFunc
}

type loadedModel struct {
	descriptor engine.ModelDescriptor
	warmed     bool
}

// New constructs a closed/shallow provider adapter.
func New(config Config) (*Adapter, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	clock := config.Clock
	if clock == nil {
		clock = time.Now
	}
	format := config.Format
	if format == "" {
		format = "closed_api"
	}
	quantization := config.Quantization
	if quantization == "" {
		quantization = "provider"
	}
	modalities := config.Modalities
	if len(modalities) == 0 {
		modalities = []engine.Modality{engine.ModalityText}
	}
	capabilities := []engine.Capability{
		{Name: "generation", Kind: engine.CapabilityGeneration, Declared: engine.AvailabilityAvailable},
		{Name: "health", Kind: engine.CapabilityHealth, Declared: engine.AvailabilityAvailable},
		{Name: "resources", Kind: engine.CapabilityResources, Declared: engine.AvailabilityAvailable},
	}
	if config.SupportsStreaming {
		capabilities = append(capabilities, engine.Capability{Name: "streaming", Kind: engine.CapabilityStreaming, Declared: engine.AvailabilityAvailable})
	}
	for _, capability := range []struct {
		name string
		kind engine.CapabilityKind
		hook engine.DeepHookKind
	}{
		{"logits", engine.CapabilityLogits, engine.DeepHookLogits},
		{"activations", engine.CapabilityActivations, engine.DeepHookActivations},
		{"kv_state", engine.CapabilityKVState, engine.DeepHookKVState},
		{"steering", engine.CapabilitySteering, engine.DeepHookSteering},
	} {
		capabilities = append(capabilities, engine.Capability{
			Name: capability.name, Kind: capability.kind, HookKind: capability.hook,
			Declared: engine.AvailabilityUnavailable, Reason: "closed/shallow provider exposes no model internals",
		})
	}
	provenance := config.Provenance
	if provenance.Source == "" {
		provenance.Source = "closedprovider"
	}
	if provenance.Version == "" {
		provenance.Version = config.Version
	}
	determinism := config.Determinism
	if determinism.Precision == "" && determinism.NonDeterminismNotice == "" {
		determinism.NonDeterminismNotice = "closed provider may change remote serving behavior; runtime records pinned version assumptions"
	}
	descriptor := engine.ModelDescriptor{
		ID:             config.ModelID,
		Version:        config.Version,
		Hash:           config.Hash,
		Format:         format,
		Quantization:   quantization,
		Tokenizer:      engine.TokenizerInfo{Name: "provider-tokenizer-not-exposed", Version: "unknown"},
		ChatTemplate:   engine.ChatTemplateInfo{Name: "provider-chat-template", Version: "unknown", Format: "provider"},
		EngineBuild:    "quay-closedprovider",
		Profile:        engine.ProfileClosedShallow,
		ContextWindow:  config.ContextWindow,
		MaxInputTokens: config.MaxInputTokens,
		Modalities:     modalities,
		Capabilities:   capabilities,
		Caches: engine.CacheDeclaration{
			PromptPrefix:        engine.CacheScopeDisabled,
			KVCache:             engine.CacheScopeDisabled,
			OnDiskKVCheckpoints: engine.CacheScopeDisabled,
			GrammarSchema:       engine.CacheScopeDisabled,
			Disposable:          true,
			Quarantinable:       true,
			Notes:               "closed provider manages no Quay-scoped prompt/KV/grammar caches",
		},
		ResourceEnvelope: config.ResourceEnvelope,
		License:          config.License,
		Provenance:       provenance,
		Deprecation:      config.Deprecation,
		Determinism:      determinism,
	}
	descriptor.Modalities = slices.Clone(descriptor.Modalities)
	descriptor.ResourceEnvelope = slices.Clone(descriptor.ResourceEnvelope)
	descriptor.Determinism.Assumptions = slices.Clone(descriptor.Determinism.Assumptions)
	if err := descriptor.Validate(); err != nil {
		return nil, fmt.Errorf("closedprovider: invalid descriptor: %w", err)
	}
	return &Adapter{
		cfg:        config,
		descriptor: descriptor,
		now:        func() time.Time { return clock().UTC() },
		loaded:     make(map[engine.ModelHandle]*loadedModel),
		active:     make(map[engine.RequestID]*activeCall),
	}, nil
}

func (c Config) validate() error {
	if c.ModelID == "" || c.Version == "" || c.Hash == "" {
		return fmt.Errorf("closedprovider: model_id, version, and hash are required")
	}
	if c.Client == nil {
		return fmt.Errorf("closedprovider: client is required")
	}
	if c.ContextWindow < 0 || c.MaxInputTokens < 0 || (c.ContextWindow > 0 && c.MaxInputTokens > c.ContextWindow) {
		return fmt.Errorf("closedprovider: invalid context_window/max_input_tokens")
	}
	for _, modality := range c.Modalities {
		if modality != engine.ModalityText {
			return fmt.Errorf("closedprovider: modality %q is not supported by the reference adapter", modality)
		}
	}
	if c.SupportsStreaming {
		if _, ok := c.Client.(Streamer); !ok {
			return fmt.Errorf("closedprovider: streaming requested but client does not implement Streamer")
		}
	}
	return nil
}

// Descriptor returns the honest closed/shallow model descriptor.
func (a *Adapter) Descriptor() engine.ModelDescriptor { return cloneDescriptor(a.descriptor) }

// Info returns closed provider adapter metadata.
func (a *Adapter) Info(ctx context.Context) (engine.Info, error) {
	if err := engine.ContextError(ctx, "info"); err != nil {
		return engine.Info{}, err
	}
	return engine.Info{Name: "closedprovider", Version: "1", Build: a.descriptor.EngineBuild, ContractVersion: engine.ContractVersion}, nil
}

// Validate checks descriptor/profile honesty for closed/shallow providers.
func (a *Adapter) Validate(ctx context.Context, descriptor engine.ModelDescriptor) error {
	if err := engine.ContextError(ctx, "validate"); err != nil {
		return err
	}
	if err := descriptor.Validate(); err != nil {
		return err
	}
	if descriptor.Profile != engine.ProfileClosedShallow {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "validate",
			fmt.Sprintf("closed provider requires profile %q, got %q", engine.ProfileClosedShallow, descriptor.Profile))
	}
	if descriptor.ID != a.descriptor.ID || descriptor.Version != a.descriptor.Version || descriptor.Hash != a.descriptor.Hash {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "validate",
			"descriptor identity does not match configured closed provider model")
	}
	for _, capability := range descriptor.Capabilities {
		if capability.Kind.IsDeep() && capability.Declared != engine.AvailabilityUnavailable {
			return engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "validate",
				fmt.Sprintf("closed provider cannot declare deep capability %q available", capability.Name))
		}
	}
	return nil
}

// Load registers a bounded provider model handle.
func (a *Adapter) Load(ctx context.Context, request engine.LoadRequest) (engine.LoadResult, error) {
	if err := engine.ContextError(ctx, "load"); err != nil {
		return engine.LoadResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.LoadResult{}, err
	}
	if err := a.Validate(ctx, request.Model); err != nil {
		return engine.LoadResult{}, err
	}
	if len(request.DeviceAssignment) > 0 {
		return engine.LoadResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "load",
			"closed provider cannot honor device assignment", engine.WithDetail("reason", "device_assignment_unsupported"))
	}
	report, err := a.resourceReport(ctx)
	if err != nil {
		return engine.LoadResult{}, engine.MapError("load", err)
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return engine.LoadResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "load", "closed provider adapter is shut down")
	}
	a.nextID++
	handle := engine.ModelHandle(fmt.Sprintf("closed:%s:%d", request.Model.ID, a.nextID))
	a.loaded[handle] = &loadedModel{descriptor: cloneDescriptor(request.Model)}
	a.mu.Unlock()
	info, _ := a.Info(ctx)
	return engine.LoadResult{
		Handle:      handle,
		Engine:      info,
		Resources:   report,
		Determinism: cloneDescriptor(request.Model).Determinism,
	}, nil
}

// WarmUp marks a handle ready (providers are warmed externally if supported).
func (a *Adapter) WarmUp(ctx context.Context, handle engine.ModelHandle) error {
	if err := engine.ContextError(ctx, "warmup"); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	model, ok := a.loaded[handle]
	if !ok {
		return a.notFound("warmup", handle)
	}
	model.warmed = true
	return nil
}

// Unload cancels active provider calls and removes the model handle.
func (a *Adapter) Unload(ctx context.Context, handle engine.ModelHandle) error {
	if err := engine.ContextError(ctx, "unload"); err != nil {
		return err
	}
	a.mu.Lock()
	if _, ok := a.loaded[handle]; !ok {
		a.mu.Unlock()
		return a.notFound("unload", handle)
	}
	delete(a.loaded, handle)
	var cancels []context.CancelFunc
	for id, call := range a.active {
		if call.handle == handle {
			cancels = append(cancels, call.cancel)
			delete(a.active, id)
		}
	}
	a.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	return nil
}

// Shutdown cancels active provider calls and prevents new loads.
func (a *Adapter) Shutdown(ctx context.Context) error {
	if err := engine.ContextError(ctx, "shutdown"); err != nil {
		return err
	}
	a.mu.Lock()
	a.closed = true
	cancels := make([]context.CancelFunc, 0, len(a.active))
	for id, call := range a.active {
		cancels = append(cancels, call.cancel)
		delete(a.active, id)
	}
	clear(a.loaded)
	a.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	return nil
}

// Health reports provider health when supported, else local readiness.
func (a *Adapter) Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthReport, error) {
	if err := engine.ContextError(ctx, "health"); err != nil {
		return engine.HealthReport{}, err
	}
	a.mu.Lock()
	model, ok := a.loaded[handle]
	a.mu.Unlock()
	if !ok {
		return engine.HealthReport{}, a.notFound("health", handle)
	}
	if checker, ok := a.cfg.Client.(HealthChecker); ok {
		status, reason, err := checker.Health(ctx)
		if err != nil {
			return engine.HealthReport{}, mapClientError("health", err)
		}
		if !status.Valid() {
			return engine.HealthReport{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "health",
				fmt.Sprintf("closed provider returned invalid health status %q", status))
		}
		report := engine.HealthReport{Status: status, Reason: reason, CheckedAt: a.now()}
		if status != engine.HealthReady && reason == "" {
			report.Reason = "closed provider reported non-ready health"
		}
		if err := report.Validate(); err != nil {
			return engine.HealthReport{}, malformed("health", "invalid health report", err)
		}
		return report, nil
	}
	if !model.warmed {
		return engine.HealthReport{Status: engine.HealthNotReady, Reason: "model is not warmed", CheckedAt: a.now()}, nil
	}
	return engine.HealthReport{Status: engine.HealthReady, CheckedAt: a.now()}, nil
}

// Resources reports provider resources when supported, else an empty valid report.
func (a *Adapter) Resources(ctx context.Context, handle engine.ModelHandle) (engine.ResourceReport, error) {
	if err := engine.ContextError(ctx, "resources"); err != nil {
		return engine.ResourceReport{}, err
	}
	a.mu.Lock()
	_, ok := a.loaded[handle]
	a.mu.Unlock()
	if !ok {
		return engine.ResourceReport{}, a.notFound("resources", handle)
	}
	report, err := a.resourceReport(ctx)
	if err != nil {
		return engine.ResourceReport{}, mapClientError("resources", err)
	}
	a.mu.Lock()
	_, stillLoaded := a.loaded[handle]
	a.mu.Unlock()
	if !stillLoaded {
		return engine.ResourceReport{}, a.notFound("resources", handle)
	}
	return report, nil
}

func (a *Adapter) resourceReport(ctx context.Context) (engine.ResourceReport, error) {
	report := engine.ResourceReport{ObservedAt: a.now()}
	if reporter, ok := a.cfg.Client.(ResourceReporter); ok {
		usage, devices, err := reporter.Resources(ctx)
		if err != nil {
			return engine.ResourceReport{}, err
		}
		report.Usage = slices.Clone(usage)
		report.Devices = slices.Clone(devices)
	}
	if err := report.Validate(); err != nil {
		return engine.ResourceReport{}, malformed("resources", "invalid closed provider resource report", err)
	}
	return report, nil
}

// Probe returns honest closed/shallow capability evidence.
func (a *Adapter) Probe(ctx context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
	if err := engine.ContextError(ctx, "probe"); err != nil {
		return engine.ProbeResult{}, err
	}
	a.mu.Lock()
	_, ok := a.loaded[request.ModelHandle]
	a.mu.Unlock()
	if !ok {
		return engine.ProbeResult{}, a.notFound("probe", request.ModelHandle)
	}
	if err := request.Validate(); err != nil {
		return engine.ProbeResult{}, err
	}
	var capability engine.Capability
	found := false
	for _, candidate := range a.descriptor.Capabilities {
		if candidate.Name == request.Name {
			capability = candidate
			found = true
			break
		}
	}
	if !found {
		return engine.ProbeResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUndeclaredCapability, "probe",
			fmt.Sprintf("capability %q is not declared", request.Name))
	}
	if request.Kind != capability.Kind || request.HookKind != capability.HookKind {
		return engine.ProbeResult{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "probe",
			fmt.Sprintf("capability %q is declared as %q/%q, not %q/%q", request.Name, capability.Kind, capability.HookKind, request.Kind, request.HookKind))
	}
	effective := capability.Declared
	reason := capability.Reason
	if capability.Kind.IsDeep() {
		effective = engine.AvailabilityUnavailable
		reason = "closed/shallow provider exposes no model internals"
	}
	if effective != engine.AvailabilityAvailable && reason == "" {
		reason = "capability unavailable"
	}
	result := engine.ProbeResult{
		Name: capability.Name, Kind: capability.Kind, HookKind: capability.HookKind,
		Declared: capability.Declared, Effective: effective,
		Evidence: fmt.Sprintf("closed provider declared capability %s; no model-internal probe surface", capability.Name),
		Reason:   reason, CheckedAt: a.now(), Environment: a.effectiveEnvironment(),
	}
	if err := result.Validate(); err != nil {
		return engine.ProbeResult{}, malformed("probe", "invalid probe result", err)
	}
	return result, nil
}

func (a *Adapter) effectiveEnvironment() string {
	if a.cfg.Environment != "" {
		return a.cfg.Environment
	}
	return "closed-provider"
}

// Tokenize refuses because closed providers do not expose a tokenizer surface.
func (a *Adapter) Tokenize(ctx context.Context, _ engine.TokenizeRequest) (engine.TokenizeResult, error) {
	if err := engine.ContextError(ctx, "tokenize"); err != nil {
		return engine.TokenizeResult{}, err
	}
	return engine.TokenizeResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "tokenize",
		"closed provider does not expose tokenization")
}

// ApplyChatTemplate refuses because closed providers do not expose templates.
func (a *Adapter) ApplyChatTemplate(ctx context.Context, _ engine.TemplateRequest) (engine.TemplateResult, error) {
	if err := engine.ContextError(ctx, "apply_chat_template"); err != nil {
		return engine.TemplateResult{}, err
	}
	return engine.TemplateResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "apply_chat_template",
		"closed provider does not expose chat templates")
}

// Generate maps one runtime request onto the provider-neutral client.
func (a *Adapter) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	if err := engine.ContextError(ctx, "generate"); err != nil {
		return engine.GenerationResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.GenerationResult{}, err
	}
	a.mu.Lock()
	model, ok := a.loaded[request.ModelHandle]
	warmed := ok && model.warmed
	a.mu.Unlock()
	if !ok {
		return engine.GenerationResult{}, a.notFound("generate", request.ModelHandle)
	}
	if !warmed {
		return engine.GenerationResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "generate",
			"closed provider model is not warmed", engine.WithDetail("handle", string(request.ModelHandle)))
	}
	clientRequest, err := providerRequest(request)
	if err != nil {
		return engine.GenerationResult{}, err
	}
	reqCtx, cancel := context.WithCancel(ctx)
	call, exists := a.registerActive(request.RequestID, request.ModelHandle, cancel)
	if exists {
		cancel()
		return engine.GenerationResult{}, engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "generate",
			fmt.Sprintf("request %q is already active", request.RequestID))
	}
	defer a.finishActive(request.RequestID, call)
	response, err := a.cfg.Client.Generate(reqCtx, clientRequest)
	if err != nil {
		return engine.GenerationResult{}, mapClientError("generate", err)
	}
	if response.ModelVersion == "" {
		return engine.GenerationResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate",
			"closed provider response omitted model version")
	}
	if response.ModelVersion != model.descriptor.Version {
		return engine.GenerationResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate",
			fmt.Sprintf("closed provider model version drift: got %q, pinned %q", response.ModelVersion, model.descriptor.Version))
	}
	result, err := a.buildResult(request, model.descriptor, response.Output, response.FinishReason, response.Usage)
	if err != nil {
		return engine.GenerationResult{}, err
	}
	return result, nil
}

// Stream maps one runtime stream request onto an optional provider Streamer.
func (a *Adapter) Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error) {
	if err := engine.ContextError(ctx, "stream"); err != nil {
		return nil, err
	}
	if err := request.Validate(); err != nil {
		return nil, err
	}
	streamer, ok := a.cfg.Client.(Streamer)
	if !ok || !a.cfg.SupportsStreaming {
		return nil, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "stream",
			"closed provider streaming is not configured")
	}
	a.mu.Lock()
	model, loaded := a.loaded[request.ModelHandle]
	warmed := loaded && model.warmed
	a.mu.Unlock()
	if !loaded {
		return nil, a.notFound("stream", request.ModelHandle)
	}
	if !warmed {
		return nil, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "stream",
			"closed provider model is not warmed", engine.WithDetail("handle", string(request.ModelHandle)))
	}
	clientRequest, err := providerRequest(request)
	if err != nil {
		return nil, err
	}
	streamCtx, cancel := context.WithCancel(ctx)
	call, exists := a.registerActive(request.RequestID, request.ModelHandle, cancel)
	if exists {
		cancel()
		return nil, engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "stream",
			fmt.Sprintf("request %q is already active", request.RequestID))
	}
	inner, err := streamer.Stream(streamCtx, clientRequest)
	if err != nil {
		a.finishActive(request.RequestID, call)
		return nil, mapClientError("stream", err)
	}
	if inner == nil {
		a.finishActive(request.RequestID, call)
		return nil, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream",
			"closed provider returned nil stream")
	}
	return &providerStream{
		adapter: a, inner: inner, ctx: streamCtx, request: request, model: model.descriptor,
		call: call, sequence: -1, done: false,
	}, nil
}

// Cancel cancels an active provider generation/stream by request ID.
func (a *Adapter) Cancel(ctx context.Context, request engine.CancelRequest) error {
	if err := engine.ContextError(ctx, "cancel"); err != nil {
		return err
	}
	if err := request.Validate(); err != nil {
		return err
	}
	a.mu.Lock()
	call, ok := a.active[request.RequestID]
	a.mu.Unlock()
	if !ok || (request.ModelHandle != "" && call.handle != request.ModelHandle) {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "cancel",
			fmt.Sprintf("request %q is not active", request.RequestID))
	}
	call.cancel()
	return nil
}

func (a *Adapter) registerActive(id engine.RequestID, handle engine.ModelHandle, cancel context.CancelFunc) (*activeCall, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if existing, ok := a.active[id]; ok {
		return existing, true
	}
	call := &activeCall{handle: handle, cancel: cancel}
	a.active[id] = call
	return call, false
}

func (a *Adapter) finishActive(id engine.RequestID, call *activeCall) {
	if call == nil {
		return
	}
	a.mu.Lock()
	if current, ok := a.active[id]; ok && current == call {
		delete(a.active, id)
	}
	a.mu.Unlock()
	call.cancel()
}

func (a *Adapter) buildResult(request engine.GenerateRequest, descriptor engine.ModelDescriptor, output string, finish engine.FinishReason, usage engine.Usage) (engine.GenerationResult, error) {
	if finish == "" {
		finish = engine.FinishReasonStop
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.InputTokens + usage.OutputTokens
	}
	result := engine.GenerationResult{
		RequestID: request.RequestID, ModelHandle: request.ModelHandle,
		SessionID: request.Session.SessionID, TurnID: request.Session.TurnID,
		Output: output, FinishReason: finish,
		Stats: engine.GenerationStats{
			Usage: usage,
			Cache: engine.CacheReport{PromptCacheScope: engine.CacheScopeDisabled},
			Applied: engine.AppliedGeneration{
				ModelID: descriptor.ID, ModelVersion: descriptor.Version,
				EngineVersion: "closedprovider", EngineBuild: descriptor.EngineBuild,
				Template: descriptor.ChatTemplate, PromptCacheScope: engine.CacheScopeDisabled,
				ContextWindow: descriptor.ContextWindow,
			},
			Determinism: descriptor.Determinism,
		},
	}
	if request.Config.Seed != nil {
		result.Stats.Applied.Seed = new(*request.Config.Seed)
	}
	if err := result.Validate(); err != nil {
		return engine.GenerationResult{}, malformed("generate", "invalid closed provider result", err)
	}
	return result, nil
}

func providerRequest(request engine.GenerateRequest) (Request, error) {
	messages := make([]Message, 0, len(request.Context)+1)
	for _, message := range request.Context {
		content, err := textContent(message.Parts)
		if err != nil {
			return Request{}, err
		}
		messages = append(messages, Message{Role: message.Role, Content: content})
	}
	input, err := textContent(request.Input.Parts)
	if err != nil {
		return Request{}, err
	}
	messages = append(messages, Message{Role: "user", Content: input})
	return Request{
		RequestID: request.RequestID, SessionID: request.Session.SessionID, TurnID: request.Session.TurnID,
		Messages: messages, Config: request.Config, Provenance: request.Provenance,
	}, nil
}

func textContent(parts []engine.InputPart) (string, error) {
	content := make([]string, 0, len(parts))
	for _, part := range parts {
		if part.Modality != engine.ModalityText {
			return "", engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "generate",
				fmt.Sprintf("closed provider reference adapter supports text modality only; got %q", part.Modality),
				engine.WithDetail("modality", string(part.Modality)))
		}
		content = append(content, part.Text)
	}
	return strings.Join(content, " "), nil
}

type providerStream struct {
	adapter   *Adapter
	inner     Stream
	ctx       context.Context
	request   engine.GenerateRequest
	model     engine.ModelDescriptor
	call      *activeCall
	sequence  int
	done      bool
	pending   *Chunk
	seenModel string
	mu        sync.Mutex
	closed    bool
}

func (s *providerStream) Next() (engine.StreamFrame, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return engine.StreamFrame{}, io.EOF
	}
	s.mu.Unlock()
	if s.pending != nil {
		chunk := s.pending
		s.pending = nil
		return s.terminalFrame(*chunk)
	}
	if s.done {
		return engine.StreamFrame{}, io.EOF
	}
	if err := engine.ContextError(s.ctx, "stream"); err != nil {
		s.done = true
		s.adapter.finishActive(s.request.RequestID, s.call)
		return engine.StreamFrame{}, err
	}
	for {
		chunk, err := s.inner.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				s.done = true
				s.adapter.finishActive(s.request.RequestID, s.call)
				return engine.StreamFrame{}, io.EOF
			}
			s.done = true
			s.adapter.finishActive(s.request.RequestID, s.call)
			return engine.StreamFrame{}, mapClientError("stream", err)
		}
		if chunk.ModelVersion != "" {
			if s.seenModel != "" && s.seenModel != chunk.ModelVersion {
				s.done = true
				s.adapter.finishActive(s.request.RequestID, s.call)
				return engine.StreamFrame{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream", "closed provider model version changed mid-stream")
			}
			s.seenModel = chunk.ModelVersion
		}
		if chunk.Done {
			if chunk.ModelVersion == "" {
				chunk.ModelVersion = s.seenModel
			}
			if chunk.ModelVersion == "" {
				s.done = true
				s.adapter.finishActive(s.request.RequestID, s.call)
				return engine.StreamFrame{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream", "closed provider stream omitted model version")
			}
			if chunk.ModelVersion != s.model.Version {
				s.done = true
				s.adapter.finishActive(s.request.RequestID, s.call)
				return engine.StreamFrame{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream",
					fmt.Sprintf("closed provider model version drift: got %q, pinned %q", chunk.ModelVersion, s.model.Version))
			}
			if chunk.Text != "" {
				s.pending = &chunk
				return s.deltaFrame(chunk.Text)
			}
			return s.terminalFrame(chunk)
		}
		if chunk.Text == "" {
			continue
		}
		return s.deltaFrame(chunk.Text)
	}
}

func (s *providerStream) deltaFrame(text string) (engine.StreamFrame, error) {
	s.sequence++
	frame := engine.StreamFrame{
		RequestID: s.request.RequestID, Sequence: s.sequence, Kind: engine.StreamFrameDelta, TextDelta: text,
	}
	if err := frame.Validate(); err != nil {
		return engine.StreamFrame{}, malformed("stream", "invalid closed provider delta frame", err)
	}
	return frame, nil
}

func (s *providerStream) terminalFrame(chunk Chunk) (engine.StreamFrame, error) {
	s.done = true
	finish := chunk.FinishReason
	if finish == "" {
		finish = engine.FinishReasonStop
	}
	usage := normalizeUsage(chunk.Usage)
	stats := engine.GenerationStats{
		Usage: usage,
		Cache: engine.CacheReport{PromptCacheScope: engine.CacheScopeDisabled},
		Applied: engine.AppliedGeneration{
			ModelID: s.model.ID, ModelVersion: s.model.Version,
			EngineVersion: "closedprovider", EngineBuild: s.model.EngineBuild,
			Template: s.model.ChatTemplate, PromptCacheScope: engine.CacheScopeDisabled,
			ContextWindow: s.model.ContextWindow,
		},
		Determinism: s.model.Determinism,
	}
	if s.request.Config.Seed != nil {
		stats.Applied.Seed = new(*s.request.Config.Seed)
	}
	s.sequence++
	frame := engine.StreamFrame{
		RequestID: s.request.RequestID, Sequence: s.sequence, Kind: engine.StreamFrameTerminal,
		FinishReason: finish, Stats: &stats,
	}
	s.adapter.finishActive(s.request.RequestID, s.call)
	if err := frame.Validate(); err != nil {
		return engine.StreamFrame{}, malformed("stream", "invalid closed provider terminal frame", err)
	}
	return frame, nil
}

func (s *providerStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	err := s.inner.Close()
	s.adapter.finishActive(s.request.RequestID, s.call)
	if err != nil {
		return mapClientError("stream.close", err)
	}
	return nil
}

func mapClientError(op string, err error) *engine.Error {
	if err == nil {
		return nil
	}
	if structured, ok := engine.AsError(err); ok {
		cloned := *structured
		if cloned.Op == "" {
			cloned.Op = op
		}
		if cloned.Details != nil {
			details := make(map[string]string, len(cloned.Details))
			for k, v := range cloned.Details {
				details[k] = v
			}
			cloned.Details = details
		}
		return &cloned
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return engine.MapError(op, err)
	}
	switch {
	case errors.Is(err, ErrRateLimited), errors.Is(err, ErrCapacity):
		return engine.NewError(engine.ErrCapacity, engine.CodeCapacity, op, "closed provider capacity/rate limit unavailable", engine.WithRetryable(true))
	case errors.Is(err, ErrTimeout):
		return engine.NewError(engine.ErrTimeout, engine.CodeTimeout, op, "closed provider request timed out", engine.WithRetryable(true))
	case errors.Is(err, ErrAuth):
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op, "closed provider authentication/authorization failed", engine.WithRetryable(false))
	default:
		// Never copy provider error text/causes into agent-visible structured errors.
		return engine.NewError(engine.ErrInternal, engine.CodeInternal, op, "closed provider request failed")
	}
}

func normalizeUsage(usage engine.Usage) engine.Usage {
	if usage.TotalTokens == 0 && usage.InputTokens+usage.OutputTokens > 0 {
		usage.TotalTokens = usage.InputTokens + usage.OutputTokens
	}
	return usage
}

func (a *Adapter) notFound(op string, handle engine.ModelHandle) *engine.Error {
	return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, op,
		fmt.Sprintf("closed provider model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
}

func malformed(op, message string, cause error) *engine.Error {
	return engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, op, message, engine.WithCause(cause))
}

func cloneDescriptor(descriptor engine.ModelDescriptor) engine.ModelDescriptor {
	descriptor.Modalities = slices.Clone(descriptor.Modalities)
	descriptor.Capabilities = slices.Clone(descriptor.Capabilities)
	descriptor.ResourceEnvelope = slices.Clone(descriptor.ResourceEnvelope)
	descriptor.Artifacts = slices.Clone(descriptor.Artifacts)
	descriptor.Determinism.Assumptions = slices.Clone(descriptor.Determinism.Assumptions)
	return descriptor
}

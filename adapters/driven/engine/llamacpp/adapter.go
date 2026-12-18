package llamacpp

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

// Message is one provider-neutral chat message sent to the bridge.
type Message struct {
	Role    string
	Content string
}

// CompletionRequest is the session/cache-scoped bridge request for one
// generation or stream.
type CompletionRequest struct {
	RequestID    engine.RequestID
	SessionKey   string
	Messages     []Message
	Config       engine.GenerationConfig
	CacheEnabled bool
	CacheKey     string
	CacheScope   engine.CacheScope
	Priority     int
	Deadline     time.Time
	Provenance   engine.Provenance
}

// CompletionResponse is one bridge completion result.
type CompletionResponse struct {
	Output       string
	Tokens       []engine.Token
	FinishReason engine.FinishReason
	Usage        engine.Usage
	Cache        engine.CacheReport
	Degradation  []engine.DegradationRecord
	Model        string
	ModelVersion string
}

// CompletionChunk is one bridge stream chunk.
type CompletionChunk struct {
	Text         string
	Done         bool
	FinishReason engine.FinishReason
	Usage        engine.Usage
	Cache        engine.CacheReport
	Model        string
	ModelVersion string
}

// CompletionStream yields bridge chunks until a terminal chunk or io.EOF.
type CompletionStream interface {
	Recv() (CompletionChunk, error)
	Close() error
}

// Protocol is the thin engine-bridge boundary implemented by subprocess/HTTP
// or an injected fake. It must not expose vendor types across this package.
type Protocol interface {
	Load(ctx context.Context, request engine.LoadRequest) (engine.Info, []engine.ResourceUsage, []engine.DeviceInfo, error)
	WarmUp(ctx context.Context, handle engine.ModelHandle) error
	Unload(ctx context.Context, handle engine.ModelHandle) error
	Shutdown(ctx context.Context) error
	Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthStatus, string, error)
	Resources(ctx context.Context, handle engine.ModelHandle) ([]engine.ResourceUsage, []engine.DeviceInfo, error)
	Tokenize(ctx context.Context, handle engine.ModelHandle, request engine.TokenizeRequest) (engine.TokenizeResult, error)
	ApplyChatTemplate(ctx context.Context, handle engine.ModelHandle, request engine.TemplateRequest) (engine.TemplateResult, error)
	Complete(ctx context.Context, handle engine.ModelHandle, request CompletionRequest) (CompletionResponse, error)
	Stream(ctx context.Context, handle engine.ModelHandle, request CompletionRequest) (CompletionStream, error)
}

// DeepHookBridge is the optional typed deep-hook boundary.
type DeepHookBridge interface {
	DeepHook(ctx context.Context, handle engine.ModelHandle, request engine.DeepHookRequest) (engine.DeepHookResult, error)
}

// Config configures one reference llama.cpp model binding.
type Config struct {
	ModelID          engine.ModelID
	Version          string
	Hash             string
	Format           string
	Quantization     string
	ModelPath        string
	ContextWindow    int
	MaxInputTokens   int
	Modalities       []engine.Modality
	Tokenizer        engine.TokenizerInfo
	ChatTemplate     engine.ChatTemplateInfo
	ResourceEnvelope []engine.ResourceBudget
	License          engine.LicenseInfo
	Provenance       engine.Provenance
	Artifacts        []engine.ArtifactVariant
	Deprecation      engine.DeprecationInfo
	Determinism      engine.DeterminismInfo

	SupportsStreaming        bool
	SupportsTokenization     bool
	SupportsChatTemplate     bool
	SessionScopedPromptCache bool
	DeepHooks                []engine.DeepHookKind

	Protocol    Protocol
	Clock       func() time.Time
	Environment string
}

// Adapter implements engine.Engine (and engine.DeepHookProvider) over a
// llama.cpp bridge.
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

// New constructs the reference llama.cpp adapter with honest capability/cache
// declarations.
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
		format = "gguf"
	}
	quantization := config.Quantization
	if quantization == "" {
		quantization = "unspecified"
	}
	modalities := config.Modalities
	if len(modalities) == 0 {
		modalities = []engine.Modality{engine.ModalityText}
	}
	tokenizer := config.Tokenizer
	if tokenizer.Name == "" {
		tokenizer.Name = "llama.cpp-tokenizer"
		tokenizer.Version = "model"
	}
	chatTemplate := config.ChatTemplate
	if chatTemplate.Name == "" {
		chatTemplate = engine.ChatTemplateInfo{Name: "llama.cpp-chat-template", Version: "model", Format: "jinja"}
	}
	provenance := config.Provenance
	if provenance.Source == "" {
		provenance.Source = "llamacpp"
	}
	if provenance.Version == "" {
		provenance.Version = config.Version
	}
	determinism := config.Determinism
	if determinism.Precision == "" && determinism.NonDeterminismNotice == "" {
		determinism.NonDeterminismNotice = "llama.cpp hardware/kernel nondeterminism is possible; runtime records seed/config assumptions"
	}
	deepEnabled := make(map[engine.DeepHookKind]bool, len(config.DeepHooks))
	for _, kind := range config.DeepHooks {
		deepEnabled[kind] = true
	}
	capabilities := []engine.Capability{
		{Name: "generation", Kind: engine.CapabilityGeneration, Declared: engine.AvailabilityAvailable},
		{Name: "health", Kind: engine.CapabilityHealth, Declared: engine.AvailabilityAvailable},
		{Name: "resources", Kind: engine.CapabilityResources, Declared: engine.AvailabilityAvailable},
	}
	if config.SupportsStreaming {
		capabilities = append(capabilities, engine.Capability{Name: "streaming", Kind: engine.CapabilityStreaming, Declared: engine.AvailabilityAvailable})
	}
	if config.SupportsTokenization {
		capabilities = append(capabilities, engine.Capability{Name: "tokenization", Kind: engine.CapabilityTokenization, Declared: engine.AvailabilityAvailable})
	}
	if config.SupportsChatTemplate {
		capabilities = append(capabilities, engine.Capability{Name: "chat_template", Kind: engine.CapabilityChatTemplate, Declared: engine.AvailabilityAvailable})
	}
	promptCacheDeclared := engine.AvailabilityUnavailable
	promptCacheReason := "session-scoped prompt cache disabled"
	if config.SessionScopedPromptCache {
		promptCacheDeclared = engine.AvailabilityAvailable
		promptCacheReason = ""
	}
	capabilities = append(capabilities, engine.Capability{
		Name: "prompt_cache", Kind: engine.CapabilityPromptCache,
		Declared: promptCacheDeclared, Reason: promptCacheReason,
	})
	for _, hook := range []engine.DeepHookKind{
		engine.DeepHookLogits, engine.DeepHookActivations, engine.DeepHookKVState,
		engine.DeepHookSteering, engine.DeepHookEmbeddings, engine.DeepHookMultimodal,
	} {
		declared := engine.AvailabilityUnavailable
		reason := "llama.cpp bridge deep hook not configured"
		if deepEnabled[hook] {
			declared = engine.AvailabilityAvailable
			reason = ""
		}
		capabilities = append(capabilities, engine.Capability{
			Name: string(hook), Kind: hook.CapabilityKind(), HookKind: hook,
			Declared: declared, Reason: reason,
		})
	}
	caches := engine.CacheDeclaration{
		PromptPrefix:        engine.CacheScopeDisabled,
		KVCache:             engine.CacheScopeDisabled,
		OnDiskKVCheckpoints: engine.CacheScopeDisabled,
		GrammarSchema:       engine.CacheScopeDisabled,
		Disposable:          true,
		Quarantinable:       true,
		Notes:               "llama.cpp bridge caches disabled by default; session-scoped prompt cache requires explicit opt-in",
	}
	if config.SessionScopedPromptCache {
		caches.PromptPrefix = engine.CacheScopeSession
		caches.KVCache = engine.CacheScopeSession
		caches.Notes = "prompt/KV caches are keyed by session key (SessionID + MemoryScope) and require a protocol cache-partition receipt"
	}
	descriptor := engine.ModelDescriptor{
		ID:               config.ModelID,
		Version:          config.Version,
		Hash:             config.Hash,
		Format:           format,
		Quantization:     quantization,
		Tokenizer:        tokenizer,
		ChatTemplate:     chatTemplate,
		EngineBuild:      "quay-llamacpp",
		Profile:          engine.ProfileOpenDeep,
		ContextWindow:    config.ContextWindow,
		MaxInputTokens:   config.MaxInputTokens,
		Modalities:       slices.Clone(modalities),
		Capabilities:     capabilities,
		Caches:           caches,
		ResourceEnvelope: slices.Clone(config.ResourceEnvelope),
		License:          config.License,
		Provenance:       provenance,
		Artifacts:        slices.Clone(config.Artifacts),
		Deprecation:      config.Deprecation,
		Determinism:      determinism,
	}
	descriptor.Determinism.Assumptions = slices.Clone(descriptor.Determinism.Assumptions)
	if err := descriptor.Validate(); err != nil {
		return nil, fmt.Errorf("llamacpp: invalid descriptor: %w", err)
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
		return fmt.Errorf("llamacpp: model_id, version, and hash are required")
	}
	if c.Protocol == nil {
		return fmt.Errorf("llamacpp: protocol is required")
	}
	if c.ContextWindow < 0 || c.MaxInputTokens < 0 || (c.ContextWindow > 0 && c.MaxInputTokens > c.ContextWindow) {
		return fmt.Errorf("llamacpp: invalid context_window/max_input_tokens")
	}
	for _, modality := range c.Modalities {
		if modality != engine.ModalityText {
			return fmt.Errorf("llamacpp: modality %q is not supported by the reference adapter", modality)
		}
	}
	for _, kind := range c.DeepHooks {
		if !kind.Valid() {
			return fmt.Errorf("llamacpp: invalid deep hook %q", kind)
		}
		if _, ok := c.Protocol.(DeepHookBridge); !ok {
			return fmt.Errorf("llamacpp: deep hook %q requested but protocol does not implement DeepHookBridge", kind)
		}
	}
	if c.SessionScopedPromptCache {
		if _, isHTTP := c.Protocol.(*HTTPProtocol); isHTTP {
			return fmt.Errorf("llamacpp: session-scoped prompt cache refused for HTTPProtocol: transport does not transmit or prove cache partition keys")
		}
	}
	return nil
}

// Descriptor returns the honest open/deep descriptor for this llama.cpp model.
func (a *Adapter) Descriptor() engine.ModelDescriptor { return cloneDescriptor(a.descriptor) }

// Info returns adapter metadata.
func (a *Adapter) Info(ctx context.Context) (engine.Info, error) {
	if err := engine.ContextError(ctx, "info"); err != nil {
		return engine.Info{}, err
	}
	return engine.Info{Name: "llamacpp", Version: "1", Build: a.descriptor.EngineBuild, ContractVersion: engine.ContractVersion}, nil
}

// Validate checks descriptor honesty for the reference llama.cpp adapter.
func (a *Adapter) Validate(ctx context.Context, descriptor engine.ModelDescriptor) error {
	if err := engine.ContextError(ctx, "validate"); err != nil {
		return err
	}
	if err := descriptor.Validate(); err != nil {
		return err
	}
	if descriptor.Profile != engine.ProfileOpenDeep {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "validate",
			fmt.Sprintf("llama.cpp reference adapter requires profile %q, got %q", engine.ProfileOpenDeep, descriptor.Profile))
	}
	if descriptor.ID != a.descriptor.ID || descriptor.Version != a.descriptor.Version || descriptor.Hash != a.descriptor.Hash {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "validate",
			"descriptor identity does not match configured llama.cpp model")
	}
	allowedDeep := make(map[engine.DeepHookKind]bool, len(a.cfg.DeepHooks))
	for _, kind := range a.cfg.DeepHooks {
		allowedDeep[kind] = true
	}
	for _, capability := range descriptor.Capabilities {
		if capability.Kind.IsDeep() && capability.Declared != engine.AvailabilityUnavailable && !allowedDeep[capability.HookKind] {
			return engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "validate",
				fmt.Sprintf("deep capability %q is not configured on the llama.cpp bridge", capability.Name))
		}
	}
	return nil
}

// Load loads the model through the bridge and returns a handle.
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
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return engine.LoadResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "load", "llama.cpp adapter is shut down")
	}
	a.mu.Unlock()
	info, usage, devices, err := a.cfg.Protocol.Load(ctx, request)
	if err != nil {
		return engine.LoadResult{}, mapProtocolError("load", err)
	}
	if err := info.Validate(); err != nil {
		return engine.LoadResult{}, malformed("load", "invalid llama.cpp bridge info", err)
	}
	report := engine.ResourceReport{Usage: slices.Clone(usage), Devices: slices.Clone(devices), ObservedAt: a.now()}
	if err := report.Validate(); err != nil {
		return engine.LoadResult{}, malformed("load", "invalid llama.cpp bridge resource report", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return engine.LoadResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "load", "llama.cpp adapter is shut down")
	}
	a.nextID++
	handle := engine.ModelHandle(fmt.Sprintf("llamacpp:%s:%d", request.Model.ID, a.nextID))
	a.loaded[handle] = &loadedModel{descriptor: cloneDescriptor(request.Model)}
	return engine.LoadResult{
		Handle:      handle,
		Engine:      info,
		Resources:   report,
		Determinism: cloneDescriptor(request.Model).Determinism,
	}, nil
}

// WarmUp warms a loaded model handle.
func (a *Adapter) WarmUp(ctx context.Context, handle engine.ModelHandle) error {
	if err := engine.ContextError(ctx, "warmup"); err != nil {
		return err
	}
	a.mu.Lock()
	model, ok := a.loaded[handle]
	a.mu.Unlock()
	if !ok {
		return a.notFound("warmup", handle)
	}
	if err := a.cfg.Protocol.WarmUp(ctx, handle); err != nil {
		return mapProtocolError("warmup", err)
	}
	a.mu.Lock()
	if stored, ok := a.loaded[handle]; ok && stored == model {
		stored.warmed = true
	}
	a.mu.Unlock()
	return nil
}

// Unload cancels active calls and unloads the handle from the bridge.
func (a *Adapter) Unload(ctx context.Context, handle engine.ModelHandle) error {
	if err := engine.ContextError(ctx, "unload"); err != nil {
		return err
	}
	a.mu.Lock()
	if _, ok := a.loaded[handle]; !ok {
		a.mu.Unlock()
		return a.notFound("unload", handle)
	}
	a.mu.Unlock()
	if err := a.cfg.Protocol.Unload(ctx, handle); err != nil {
		return mapProtocolError("unload", err)
	}
	a.mu.Lock()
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

// Shutdown cancels active calls and shuts down the bridge.
func (a *Adapter) Shutdown(ctx context.Context) error {
	if err := engine.ContextError(ctx, "shutdown"); err != nil {
		return err
	}
	a.mu.Lock()
	a.closed = true
	cancels := a.cancelAllActiveLocked()
	clear(a.loaded)
	a.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if err := a.cfg.Protocol.Shutdown(ctx); err != nil {
		return mapProtocolError("shutdown", err)
	}
	return nil
}

func (a *Adapter) cancelAllActiveLocked() []context.CancelFunc {
	cancels := make([]context.CancelFunc, 0, len(a.active))
	for id, call := range a.active {
		cancels = append(cancels, call.cancel)
		delete(a.active, id)
	}
	return cancels
}

// Health reports bridge health.
func (a *Adapter) Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthReport, error) {
	if err := engine.ContextError(ctx, "health"); err != nil {
		return engine.HealthReport{}, err
	}
	a.mu.Lock()
	_, ok := a.loaded[handle]
	a.mu.Unlock()
	if !ok {
		return engine.HealthReport{}, a.notFound("health", handle)
	}
	status, reason, err := a.cfg.Protocol.Health(ctx, handle)
	if err != nil {
		return engine.HealthReport{}, mapProtocolError("health", err)
	}
	if !status.Valid() {
		return engine.HealthReport{}, malformed("health", fmt.Sprintf("llama.cpp bridge returned invalid health status %q", status), nil)
	}
	if status != engine.HealthReady && reason == "" {
		reason = "llama.cpp bridge reported non-ready health"
	}
	report := engine.HealthReport{Status: status, Reason: reason, CheckedAt: a.now()}
	if err := report.Validate(); err != nil {
		return engine.HealthReport{}, malformed("health", "invalid health report", err)
	}
	return report, nil
}

// Resources reports bridge resource/device state.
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
	usage, devices, err := a.cfg.Protocol.Resources(ctx, handle)
	if err != nil {
		return engine.ResourceReport{}, mapProtocolError("resources", err)
	}
	report := engine.ResourceReport{Usage: slices.Clone(usage), Devices: slices.Clone(devices), ObservedAt: a.now()}
	if err := report.Validate(); err != nil {
		return engine.ResourceReport{}, malformed("resources", "invalid llama.cpp resource report", err)
	}
	return report, nil
}

// Probe returns declared/effective capability evidence without over-claiming.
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
	if effective != engine.AvailabilityAvailable && reason == "" {
		reason = "capability unavailable"
	}
	result := engine.ProbeResult{
		Name: capability.Name, Kind: capability.Kind, HookKind: capability.HookKind,
		Declared: capability.Declared, Effective: effective,
		Evidence: fmt.Sprintf("llama.cpp bridge declared capability %s; deep hooks only when configured", capability.Name),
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
	return "llamacpp"
}

// Tokenize delegates to the bridge when declared available.
func (a *Adapter) Tokenize(ctx context.Context, request engine.TokenizeRequest) (engine.TokenizeResult, error) {
	if err := engine.ContextError(ctx, "tokenize"); err != nil {
		return engine.TokenizeResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.TokenizeResult{}, err
	}
	if !a.capabilityAvailable(engine.CapabilityTokenization) {
		return engine.TokenizeResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "tokenize", "tokenization is not declared available")
	}
	a.mu.Lock()
	_, ok := a.loaded[request.ModelHandle]
	a.mu.Unlock()
	if !ok {
		return engine.TokenizeResult{}, a.notFound("tokenize", request.ModelHandle)
	}
	if _, err := textContent(request.Input.Parts); err != nil {
		return engine.TokenizeResult{}, err
	}
	result, err := a.cfg.Protocol.Tokenize(ctx, request.ModelHandle, request)
	if err != nil {
		return engine.TokenizeResult{}, mapProtocolError("tokenize", err)
	}
	if err := result.Validate(); err != nil {
		return engine.TokenizeResult{}, malformed("tokenize", "invalid llama.cpp tokenize result", err)
	}
	return result, nil
}

// ApplyChatTemplate delegates to the engine/bridge chat-template path.
func (a *Adapter) ApplyChatTemplate(ctx context.Context, request engine.TemplateRequest) (engine.TemplateResult, error) {
	if err := engine.ContextError(ctx, "apply_chat_template"); err != nil {
		return engine.TemplateResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.TemplateResult{}, err
	}
	if !a.capabilityAvailable(engine.CapabilityChatTemplate) {
		return engine.TemplateResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "apply_chat_template", "chat_template is not declared available")
	}
	a.mu.Lock()
	_, ok := a.loaded[request.ModelHandle]
	a.mu.Unlock()
	if !ok {
		return engine.TemplateResult{}, a.notFound("apply_chat_template", request.ModelHandle)
	}
	for _, message := range request.Messages {
		if _, err := textContent(message.Parts); err != nil {
			return engine.TemplateResult{}, err
		}
	}
	result, err := a.cfg.Protocol.ApplyChatTemplate(ctx, request.ModelHandle, request)
	if err != nil {
		return engine.TemplateResult{}, mapProtocolError("apply_chat_template", err)
	}
	if result.Template.Name == "" {
		result.Template = a.descriptor.ChatTemplate
	}
	if err := result.Validate(); err != nil {
		return engine.TemplateResult{}, malformed("apply_chat_template", "invalid llama.cpp template result", err)
	}
	return result, nil
}

func (a *Adapter) capabilityAvailable(kind engine.CapabilityKind) bool {
	for _, capability := range a.descriptor.Capabilities {
		if capability.Kind == kind && capability.Declared == engine.AvailabilityAvailable {
			return true
		}
	}
	return false
}

// Generate maps one runtime request onto the session-scoped bridge request.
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
			"llama.cpp model is not warmed", engine.WithDetail("handle", string(request.ModelHandle)))
	}
	if !a.capabilityAvailable(engine.CapabilityGeneration) {
		return engine.GenerationResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "generate", "generation is not declared available")
	}
	bridgeReq, err := a.bridgeRequest(request)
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
	response, err := a.cfg.Protocol.Complete(reqCtx, request.ModelHandle, bridgeReq)
	if err != nil {
		return engine.GenerationResult{}, mapProtocolError("generate", err)
	}
	if response.Model == "" {
		return engine.GenerationResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate",
			"llama.cpp response omitted served model identity")
	}
	if response.Model != string(model.descriptor.ID) {
		return engine.GenerationResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate",
			fmt.Sprintf("llama.cpp served model mismatch: got %q, pinned %q", response.Model, model.descriptor.ID))
	}
	if response.ModelVersion != "" && response.ModelVersion != model.descriptor.Version {
		return engine.GenerationResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate",
			fmt.Sprintf("llama.cpp model version drift: got %q, pinned %q", response.ModelVersion, model.descriptor.Version))
	}
	result, err := a.buildResult(request, model.descriptor, response, bridgeReq)
	if err != nil {
		return engine.GenerationResult{}, err
	}
	return result, nil
}

// Stream maps one runtime stream request onto the session-scoped bridge.
func (a *Adapter) Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error) {
	if err := engine.ContextError(ctx, "stream"); err != nil {
		return nil, err
	}
	if err := request.Validate(); err != nil {
		return nil, err
	}
	if !a.capabilityAvailable(engine.CapabilityStreaming) {
		return nil, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "stream", "streaming is not declared available")
	}
	a.mu.Lock()
	model, ok := a.loaded[request.ModelHandle]
	warmed := ok && model.warmed
	a.mu.Unlock()
	if !ok {
		return nil, a.notFound("stream", request.ModelHandle)
	}
	if !warmed {
		return nil, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "stream",
			"llama.cpp model is not warmed", engine.WithDetail("handle", string(request.ModelHandle)))
	}
	bridgeReq, err := a.bridgeRequest(request)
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
	inner, err := a.cfg.Protocol.Stream(streamCtx, request.ModelHandle, bridgeReq)
	if err != nil {
		a.finishActive(request.RequestID, call)
		return nil, mapProtocolError("stream", err)
	}
	if inner == nil {
		a.finishActive(request.RequestID, call)
		return nil, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream", "llama.cpp bridge returned nil stream")
	}
	return &bridgeStream{
		adapter: a, inner: inner, ctx: streamCtx, request: request, model: model.descriptor,
		bridgeReq: bridgeReq, call: call, cancel: cancel, sequence: -1,
	}, nil
}

// Cancel cancels one active bridge request context.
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

// DeepHook delegates to the optional typed deep-hook bridge boundary.
func (a *Adapter) DeepHook(ctx context.Context, request engine.DeepHookRequest) (engine.DeepHookResult, error) {
	if err := engine.ContextError(ctx, "deep_hook"); err != nil {
		return engine.DeepHookResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.DeepHookResult{}, err
	}
	bridge, ok := a.cfg.Protocol.(DeepHookBridge)
	if !ok {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook", "llama.cpp bridge does not expose deep hooks")
	}
	enabled := false
	for _, kind := range a.cfg.DeepHooks {
		if kind == request.Kind {
			enabled = true
			break
		}
	}
	if !enabled {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("deep hook %q is not configured for this llama.cpp bridge", request.Kind))
	}
	a.mu.Lock()
	_, loaded := a.loaded[request.ModelHandle]
	a.mu.Unlock()
	if !loaded {
		return engine.DeepHookResult{}, a.notFound("deep_hook", request.ModelHandle)
	}
	result, err := bridge.DeepHook(ctx, request.ModelHandle, request)
	if err != nil {
		return engine.DeepHookResult{}, mapProtocolError("deep_hook", err)
	}
	if err := result.Validate(); err != nil {
		return engine.DeepHookResult{}, malformed("deep_hook", "invalid llama.cpp deep hook result", err)
	}
	if result.Kind != request.Kind {
		return engine.DeepHookResult{}, malformed("deep_hook", "result kind does not match request", nil)
	}
	if result.Metadata.SessionID != request.Session.SessionID {
		return engine.DeepHookResult{}, malformed("deep_hook", "deep hook result session does not match request", nil)
	}
	if request.Session.TurnID != "" && result.Metadata.TurnID != request.Session.TurnID {
		return engine.DeepHookResult{}, malformed("deep_hook", "deep hook result turn does not match request", nil)
	}
	return result, nil
}

func (a *Adapter) bridgeRequest(request engine.GenerateRequest) (CompletionRequest, error) {
	messages := make([]Message, 0, len(request.Context)+1)
	for _, message := range request.Context {
		content, err := textContent(message.Parts)
		if err != nil {
			return CompletionRequest{}, err
		}
		messages = append(messages, Message{Role: message.Role, Content: content})
	}
	content, err := textContent(request.Input.Parts)
	if err != nil {
		return CompletionRequest{}, err
	}
	messages = append(messages, Message{Role: "user", Content: content})
	sessionKey := sessionKey(request.Session.MemoryScope, request.Session.SessionID)
	cacheKey := fmt.Sprintf("%s|%s|%s|%s", a.descriptor.ID, a.descriptor.Hash, request.Session.KVHandle, sessionKey)
	cacheEnabled := false
	cacheScope := engine.CacheScopeDisabled
	if a.cfg.SessionScopedPromptCache {
		switch request.Cache.PromptCache {
		case engine.PromptCacheDisabled:
			cacheEnabled = false
		case engine.PromptCacheSession:
			cacheEnabled = true
			cacheScope = engine.CacheScopeSession
		default:
			cacheEnabled = true
			cacheScope = engine.CacheScopeSession
		}
	}
	return CompletionRequest{
		RequestID: request.RequestID, SessionKey: sessionKey, Messages: messages,
		Config: request.Config, CacheEnabled: cacheEnabled, CacheKey: cacheKey,
		CacheScope: cacheScope, Priority: request.Priority, Deadline: request.Deadline,
		Provenance: request.Provenance,
	}, nil
}

func sessionKey(scope string, sessionID engine.SessionID) string {
	return fmt.Sprintf("%d:%s:%s", len(scope), scope, sessionID)
}

func textContent(parts []engine.InputPart) (string, error) {
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		if part.Modality != engine.ModalityText {
			return "", engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "generate",
				fmt.Sprintf("llama.cpp reference adapter supports text modality only; got %q", part.Modality),
				engine.WithDetail("modality", string(part.Modality)))
		}
		cleaned = append(cleaned, part.Text)
	}
	return strings.Join(cleaned, " "), nil
}

func (a *Adapter) buildResult(request engine.GenerateRequest, descriptor engine.ModelDescriptor, response CompletionResponse, bridgeReq CompletionRequest) (engine.GenerationResult, error) {
	finish := response.FinishReason
	if finish == "" {
		finish = engine.FinishReasonStop
	}
	usage := normalizeUsage(response.Usage)
	cacheReport, err := cacheReportForRequest(response.Cache, bridgeReq, a.cfg.SessionScopedPromptCache, request.Cache.PromptCache.Normalized() == engine.PromptCacheDisabled)
	if err != nil {
		return engine.GenerationResult{}, err
	}
	result := engine.GenerationResult{
		RequestID: request.RequestID, ModelHandle: request.ModelHandle,
		SessionID: request.Session.SessionID, TurnID: request.Session.TurnID,
		Output: response.Output, Tokens: slices.Clone(response.Tokens), FinishReason: finish,
		Stats: engine.GenerationStats{
			Usage:       usage,
			Cache:       cacheReport,
			Degradation: slices.Clone(response.Degradation),
			Applied: engine.AppliedGeneration{
				ModelID: descriptor.ID, ModelVersion: descriptor.Version,
				EngineVersion: "llamacpp", EngineBuild: descriptor.EngineBuild,
				Template: descriptor.ChatTemplate, PromptCacheScope: cacheReport.PromptCacheScope,
				ContextWindow: descriptor.ContextWindow,
			},
			Determinism: descriptor.Determinism,
		},
	}
	if request.Config.Seed != nil {
		result.Stats.Applied.Seed = new(*request.Config.Seed)
	}
	if err := result.Validate(); err != nil {
		return engine.GenerationResult{}, malformed("generate", "invalid llama.cpp generation result", err)
	}
	return result, nil
}

func cacheReportForRequest(report engine.CacheReport, bridgeReq CompletionRequest, cacheConfigured, disabledByRequest bool) (engine.CacheReport, error) {
	if bridgeReq.CacheEnabled {
		if report.PromptCacheScope == "" || !report.PromptCacheEnforced ||
			report.PromptCacheScope != bridgeReq.CacheScope || report.PromptCachePartition == "" ||
			report.PromptCachePartition != bridgeReq.CacheKey {
			return engine.CacheReport{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate",
				"llama.cpp protocol omitted or failed to prove the requested cache partition receipt")
		}
		return report, nil
	}
	if report.PromptCacheScope == "" {
		reason := "prompt cache disabled by adapter configuration"
		if cacheConfigured && disabledByRequest {
			reason = "prompt cache disabled by request"
		}
		return engine.CacheReport{
			PromptCacheScope:  engine.CacheScopeDisabled,
			PromptCacheReason: reason,
		}, nil
	}
	if report.PromptCacheScope != engine.CacheScopeDisabled || report.PromptCacheEnforced {
		return engine.CacheReport{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate",
			"llama.cpp protocol reported enforced cache for a disabled cache request")
	}
	return report, nil
}

func normalizeUsage(usage engine.Usage) engine.Usage {
	if usage.TotalTokens == 0 && usage.InputTokens+usage.OutputTokens > 0 {
		usage.TotalTokens = usage.InputTokens + usage.OutputTokens
	}
	return usage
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

type bridgeStream struct {
	adapter   *Adapter
	inner     CompletionStream
	ctx       context.Context
	request   engine.GenerateRequest
	model     engine.ModelDescriptor
	bridgeReq CompletionRequest
	call      *activeCall
	cancel    context.CancelFunc
	sequence  int
	done      bool
	closed    bool
	pending   *CompletionChunk
	seenModel string
	mu        sync.Mutex
}

func (s *bridgeStream) Next() (engine.StreamFrame, error) {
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
			return engine.StreamFrame{}, mapProtocolError("stream", err)
		}
		if chunk.Model != "" {
			if chunk.Model != string(s.model.ID) {
				s.done = true
				s.adapter.finishActive(s.request.RequestID, s.call)
				return engine.StreamFrame{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream",
					fmt.Sprintf("llama.cpp served model mismatch: got %q, pinned %q", chunk.Model, s.model.ID))
			}
			s.seenModel = chunk.Model
		}
		if chunk.ModelVersion != "" && chunk.ModelVersion != s.model.Version {
			s.done = true
			s.adapter.finishActive(s.request.RequestID, s.call)
			return engine.StreamFrame{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream",
				fmt.Sprintf("llama.cpp model version drift: got %q, pinned %q", chunk.ModelVersion, s.model.Version))
		}
		if chunk.Done {
			if s.seenModel != string(s.model.ID) {
				s.done = true
				s.adapter.finishActive(s.request.RequestID, s.call)
				return engine.StreamFrame{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream",
					"llama.cpp stream omitted served model identity")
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

func (s *bridgeStream) deltaFrame(text string) (engine.StreamFrame, error) {
	s.sequence++
	frame := engine.StreamFrame{
		RequestID: s.request.RequestID, Sequence: s.sequence, Kind: engine.StreamFrameDelta, TextDelta: text,
	}
	if err := frame.Validate(); err != nil {
		return engine.StreamFrame{}, malformed("stream", "invalid llama.cpp delta frame", err)
	}
	return frame, nil
}

func (s *bridgeStream) terminalFrame(chunk CompletionChunk) (engine.StreamFrame, error) {
	s.done = true
	finish := chunk.FinishReason
	if finish == "" {
		finish = engine.FinishReasonStop
	}
	usage := normalizeUsage(chunk.Usage)
	cacheReport, err := cacheReportForRequest(chunk.Cache, s.bridgeReq, s.adapter.cfg.SessionScopedPromptCache, s.request.Cache.PromptCache.Normalized() == engine.PromptCacheDisabled)
	if err != nil {
		s.adapter.finishActive(s.request.RequestID, s.call)
		return engine.StreamFrame{}, err
	}
	stats := engine.GenerationStats{
		Usage: usage, Cache: cacheReport,
		Applied: engine.AppliedGeneration{
			ModelID: s.model.ID, ModelVersion: s.model.Version,
			EngineVersion: "llamacpp", EngineBuild: s.model.EngineBuild,
			Template: s.model.ChatTemplate, PromptCacheScope: cacheReport.PromptCacheScope,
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
		return engine.StreamFrame{}, malformed("stream", "invalid llama.cpp terminal frame", err)
	}
	return frame, nil
}

func (s *bridgeStream) Close() error {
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
		return mapProtocolError("stream.close", err)
	}
	return nil
}

func mapProtocolError(op string, err error) *engine.Error {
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
	// Never append unattributed bridge/process log text to the structured error.
	return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op, "llama.cpp bridge request failed")
}

func (a *Adapter) notFound(op string, handle engine.ModelHandle) *engine.Error {
	return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, op,
		fmt.Sprintf("llama.cpp model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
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

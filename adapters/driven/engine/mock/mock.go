package mock

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
)

var (
	_ engine.Engine           = (*Engine)(nil)
	_ engine.DeepHookProvider = (*Engine)(nil)
)

// Option configures the mock engine adapter.
type Option func(*Engine)

// WithProfile sets the mocked access profile.
func WithProfile(profile engine.AccessProfile) Option {
	return func(e *Engine) { e.profile = profile }
}

// WithModalities sets the modalities supported by the mock adapter.
func WithModalities(modalities ...engine.Modality) Option {
	return func(e *Engine) { e.modalities = slices.Clone(modalities) }
}

// WithClock sets the clock used for probe/health/resource timestamps.
func WithClock(now func() time.Time) Option {
	return func(e *Engine) { e.clock = now }
}

// WithEnvironment sets the probe environment string.
func WithEnvironment(environment string) Option {
	return func(e *Engine) { e.environment = environment }
}

// WithModelIdentity overrides the mock descriptor identity fields.
func WithModelIdentity(id engine.ModelID, version, hash string) Option {
	return func(e *Engine) {
		if id != "" {
			e.modelID = id
		}
		if version != "" {
			e.modelVersion = version
		}
		if hash != "" {
			e.modelHash = hash
		}
	}
}

// WithContextWindow sets the mock model context window in tokens.
func WithContextWindow(tokens int) Option {
	return func(e *Engine) { e.contextWindow = tokens }
}

// Engine is a deterministic in-memory mock engine adapter.
type Engine struct {
	profile       engine.AccessProfile
	modalities    []engine.Modality
	clock         func() time.Time
	environment   string
	contextWindow int
	modelID       engine.ModelID
	modelVersion  string
	modelHash     string
	descriptor    engine.ModelDescriptor

	mu       sync.Mutex
	loaded   map[engine.ModelHandle]*loadedModel
	active   map[engine.RequestID]activeRequest
	sessions map[cacheKey]mockCacheEntry
	nextID   int
	shutdown bool
}

type loadedModel struct {
	descriptor engine.ModelDescriptor
	warmed     bool
}

type activeRequest struct {
	stream      *stream
	cancel      context.CancelFunc
	modelHandle engine.ModelHandle
}

type cacheKey struct {
	handle  engine.ModelHandle
	scope   string
	session engine.SessionID
}

type mockCacheEntry struct {
	prompt string
	tokens int
}

// New constructs a deterministic mock engine.
func New(opts ...Option) *Engine {
	e := &Engine{
		profile:       engine.ProfileMockSimulated,
		modalities:    []engine.Modality{engine.ModalityText},
		clock:         time.Now,
		environment:   "local-mock",
		contextWindow: 4096,
		loaded:        make(map[engine.ModelHandle]*loadedModel),
		active:        make(map[engine.RequestID]activeRequest),
		sessions:      make(map[cacheKey]mockCacheEntry),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	if !e.profile.Valid() {
		e.profile = engine.ProfileMockSimulated
	}
	if e.clock == nil {
		e.clock = time.Now
	}
	if e.environment == "" {
		e.environment = "local-mock"
	}
	if len(e.modalities) == 0 {
		e.modalities = []engine.Modality{engine.ModalityText}
	}
	if e.contextWindow < 0 {
		e.contextWindow = 0
	}
	e.descriptor = e.buildDescriptor()
	return e
}

// Descriptor returns the mock model descriptor matching the adapter options.
func (e *Engine) Descriptor() engine.ModelDescriptor {
	return cloneDescriptor(e.descriptor)
}

func (e *Engine) buildDescriptor() engine.ModelDescriptor {
	profile := e.profile
	if !profile.Valid() {
		profile = engine.ProfileMockSimulated
	}
	capabilities := make([]engine.Capability, 0, 12)
	add := func(name string, kind engine.CapabilityKind, hook engine.DeepHookKind, availability engine.Availability, reason string) {
		capabilities = append(capabilities, engine.Capability{
			Name: name, Kind: kind, HookKind: hook, Declared: availability, Reason: reason,
		})
	}
	if profile == engine.ProfileAnalytic {
		add("analytic", engine.CapabilityAnalytic, "", engine.AvailabilityAvailable, "")
	} else {
		add("generation", engine.CapabilityGeneration, "", engine.AvailabilityAvailable, "")
		add("streaming", engine.CapabilityStreaming, "", engine.AvailabilityAvailable, "")
		add("tokenization", engine.CapabilityTokenization, "", engine.AvailabilityAvailable, "")
		add("chat_template", engine.CapabilityChatTemplate, "", engine.AvailabilityAvailable, "")
		add("prompt_cache", engine.CapabilityPromptCache, "", engine.AvailabilityAvailable, "")
	}
	add("health", engine.CapabilityHealth, "", engine.AvailabilityAvailable, "")
	add("resources", engine.CapabilityResources, "", engine.AvailabilityAvailable, "")

	if profile != engine.ProfileAnalytic {
		deepAvailability := engine.AvailabilityUnavailable
		deepReason := fmt.Sprintf("profile %q does not expose deep hooks", profile)
		if profile.AllowsDeepHooks() {
			deepAvailability = engine.AvailabilityAvailable
			deepReason = ""
		}
		add("logits", engine.CapabilityLogits, engine.DeepHookLogits, deepAvailability, deepReason)
		add("activations", engine.CapabilityActivations, engine.DeepHookActivations, deepAvailability, deepReason)
		add("kv_state", engine.CapabilityKVState, engine.DeepHookKVState, deepAvailability, deepReason)
		add("steering", engine.CapabilitySteering, engine.DeepHookSteering, deepAvailability, deepReason)
		if profile == engine.ProfileOpenDeep {
			add("embeddings", engine.CapabilityEmbeddings, engine.DeepHookEmbeddings, deepAvailability, deepReason)
			add("multimodal", engine.CapabilityMultimodal, engine.DeepHookMultimodal, deepAvailability, deepReason)
		}
	}
	modelID := e.modelID
	if modelID == "" {
		modelID = engine.ModelID("mock-" + strings.ReplaceAll(string(profile), "_", "-"))
	}
	version := e.modelVersion
	if version == "" {
		version = "1.0.0"
	}
	hash := e.modelHash
	if hash == "" {
		hash = "sha256:mock"
	}
	return engine.ModelDescriptor{
		ID:             modelID,
		Version:        version,
		Hash:           hash,
		Format:         "mock",
		Quantization:   "none",
		Tokenizer:      engine.TokenizerInfo{Name: "mock-tokenizer", Version: "1", VocabSize: 32},
		ChatTemplate:   engine.ChatTemplateInfo{Name: "mock-chat", Version: "1", Format: "mock"},
		EngineBuild:    "quay-mock",
		Profile:        profile,
		ContextWindow:  e.contextWindow,
		MaxInputTokens: e.contextWindow,
		Modalities:     slices.Clone(e.modalities),
		Capabilities:   capabilities,
		Caches: engine.CacheDeclaration{
			PromptPrefix:        engine.CacheScopeSession,
			KVCache:             engine.CacheScopeSession,
			OnDiskKVCheckpoints: engine.CacheScopeDisabled,
			GrammarSchema:       engine.CacheScopeSessionIndependent,
			Disposable:          true,
			Quarantinable:       true,
			Notes:               "mock caches are declared session/independent and disposable",
		},
		ResourceEnvelope: []engine.ResourceBudget{{Kind: engine.ResourceMemory, Unit: "bytes", Limit: 256 * 1024 * 1024, Priority: 1}},
		License:          engine.LicenseInfo{SPDX: "MIT", Name: "MIT"},
		Provenance:       engine.Provenance{Source: "quay-mock", Version: "1"},
		Artifacts: []engine.ArtifactVariant{{
			ID: "mock-linux", Kind: "model", Platform: "linux", Format: "mock", Digest: "sha256:mock", SizeBytes: 0,
		}},
		Determinism: engine.DeterminismInfo{
			Reproducible:  true,
			SeedSupported: true,
			Precision:     "deterministic-mock",
			Assumptions:   []string{"deterministic mock adapter"},
		},
	}
}

// Info returns mock engine metadata.
func (e *Engine) Info(ctx context.Context) (engine.Info, error) {
	if err := engine.ContextError(ctx, "info"); err != nil {
		return engine.Info{}, err
	}
	return engine.Info{
		Name:            "mock",
		Version:         "1.0.0",
		Build:           "quay-mock",
		ContractVersion: engine.ContractVersion,
	}, nil
}

// Validate checks descriptor compatibility with the mock adapter.
func (e *Engine) Validate(ctx context.Context, descriptor engine.ModelDescriptor) error {
	if err := engine.ContextError(ctx, "validate"); err != nil {
		return err
	}
	if err := descriptor.Validate(); err != nil {
		return err
	}
	if descriptor.Profile != e.profile {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "validate",
			fmt.Sprintf("descriptor profile %q does not match mock profile %q", descriptor.Profile, e.profile))
	}
	for _, modality := range descriptor.Modalities {
		if !slices.Contains(e.modalities, modality) {
			return engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "validate",
				fmt.Sprintf("mock does not support modality %q", modality))
		}
	}
	return nil
}

// Load loads a mock model and returns an opaque handle.
func (e *Engine) Load(ctx context.Context, request engine.LoadRequest) (engine.LoadResult, error) {
	if err := engine.ContextError(ctx, "load"); err != nil {
		return engine.LoadResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.LoadResult{}, err
	}
	if err := e.Validate(ctx, request.Model); err != nil {
		return engine.LoadResult{}, err
	}
	e.mu.Lock()
	if e.shutdown {
		e.mu.Unlock()
		return engine.LoadResult{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "load", "mock engine is shut down")
	}
	for handle, model := range e.loaded {
		if model.descriptor.ID == request.Model.ID {
			e.mu.Unlock()
			return engine.LoadResult{}, engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "load",
				fmt.Sprintf("model %q is already loaded as %q", request.Model.ID, handle))
		}
	}
	e.nextID++
	handle := engine.ModelHandle(fmt.Sprintf("mock:%s:%d", request.Model.ID, e.nextID))
	e.loaded[handle] = &loadedModel{descriptor: cloneDescriptor(request.Model)}
	e.mu.Unlock()

	report := e.resourceReport()
	return engine.LoadResult{
		Handle:      handle,
		Engine:      engine.Info{Name: "mock", Version: "1.0.0", Build: "quay-mock", ContractVersion: engine.ContractVersion},
		Resources:   report,
		Determinism: request.Model.Determinism,
	}, nil
}

// WarmUp warms a loaded mock model.
func (e *Engine) WarmUp(ctx context.Context, handle engine.ModelHandle) error {
	if err := engine.ContextError(ctx, "warmup"); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	model, ok := e.loaded[handle]
	if !ok {
		return e.notFound("warmup", handle)
	}
	model.warmed = true
	return nil
}

// Unload removes a loaded mock model.
func (e *Engine) Unload(ctx context.Context, handle engine.ModelHandle) error {
	if err := engine.ContextError(ctx, "unload"); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.loaded[handle]; !ok {
		return e.notFound("unload", handle)
	}
	delete(e.loaded, handle)
	for key := range e.sessions {
		if key.handle == handle {
			delete(e.sessions, key)
		}
	}
	return nil
}

// Shutdown cancels active streams and clears loaded models.
func (e *Engine) Shutdown(ctx context.Context) error {
	if err := engine.ContextError(ctx, "shutdown"); err != nil {
		return err
	}
	e.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(e.active))
	for _, active := range e.active {
		cancels = append(cancels, active.cancel)
	}
	clear(e.active)
	clear(e.loaded)
	clear(e.sessions)
	e.shutdown = true
	e.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	return nil
}

// Health reports readiness for a loaded mock model.
func (e *Engine) Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthReport, error) {
	if err := engine.ContextError(ctx, "health"); err != nil {
		return engine.HealthReport{}, err
	}
	e.mu.Lock()
	model, ok := e.loaded[handle]
	warmed := ok && model.warmed
	e.mu.Unlock()
	if !ok {
		return engine.HealthReport{}, e.notFound("health", handle)
	}
	report := engine.HealthReport{Status: engine.HealthReady, CheckedAt: e.clock().UTC()}
	if !warmed {
		report.Status = engine.HealthNotReady
		report.Reason = "model is not warmed"
	}
	return report, nil
}

// Resources reports deterministic mock resource usage.
func (e *Engine) Resources(ctx context.Context, handle engine.ModelHandle) (engine.ResourceReport, error) {
	if err := engine.ContextError(ctx, "resources"); err != nil {
		return engine.ResourceReport{}, err
	}
	e.mu.Lock()
	_, ok := e.loaded[handle]
	e.mu.Unlock()
	if !ok {
		return engine.ResourceReport{}, e.notFound("resources", handle)
	}
	return e.resourceReport(), nil
}

// Probe returns live mock capability evidence.
func (e *Engine) Probe(ctx context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
	if err := engine.ContextError(ctx, "probe"); err != nil {
		return engine.ProbeResult{}, err
	}
	descriptor, err := e.descriptorForHandle(ctx, "probe", request.ModelHandle)
	if err != nil {
		return engine.ProbeResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.ProbeResult{}, err
	}
	var capability engine.Capability
	found := false
	for _, candidate := range descriptor.Capabilities {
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
	effective := engine.AvailabilityAvailable
	reason := ""
	if capability.Declared == engine.AvailabilityUnavailable || (capability.Kind.IsDeep() && !descriptor.Profile.AllowsDeepHooks()) {
		effective = engine.AvailabilityUnavailable
		reason = capability.Reason
		if reason == "" {
			reason = "mock capability unavailable"
		}
	}
	result := engine.ProbeResult{
		Name:        capability.Name,
		Kind:        capability.Kind,
		HookKind:    capability.HookKind,
		Declared:    capability.Declared,
		Effective:   effective,
		Evidence:    fmt.Sprintf("mock live probe handle=%s profile=%s kind=%s", request.ModelHandle, descriptor.Profile, capability.Kind),
		Reason:      reason,
		CheckedAt:   e.clock().UTC(),
		Environment: e.environment,
	}
	if err := result.Validate(); err != nil {
		return engine.ProbeResult{}, err
	}
	return result, nil
}

// Tokenize tokenizes mock text or supported modality inputs deterministically.
func (e *Engine) Tokenize(ctx context.Context, request engine.TokenizeRequest) (engine.TokenizeResult, error) {
	if err := engine.ContextError(ctx, "tokenize"); err != nil {
		return engine.TokenizeResult{}, err
	}
	descriptor, err := e.loadedDescriptor(ctx, "tokenize", request.ModelHandle)
	if err != nil {
		return engine.TokenizeResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.TokenizeResult{}, err
	}
	if !capabilityAvailable(descriptor, engine.CapabilityTokenization) {
		return engine.TokenizeResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "tokenize", "tokenization is not declared available")
	}
	if err := e.checkModalities(request.Input); err != nil {
		return engine.TokenizeResult{}, err
	}
	result := engine.TokenizeResult{Tokens: tokenizeInput(request.Input)}
	if err := result.Validate(); err != nil {
		return engine.TokenizeResult{}, err
	}
	return result, nil
}

// ApplyChatTemplate renders messages with the mock chat template.
func (e *Engine) ApplyChatTemplate(ctx context.Context, request engine.TemplateRequest) (engine.TemplateResult, error) {
	if err := engine.ContextError(ctx, "apply_chat_template"); err != nil {
		return engine.TemplateResult{}, err
	}
	descriptor, err := e.loadedDescriptor(ctx, "apply_chat_template", request.ModelHandle)
	if err != nil {
		return engine.TemplateResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.TemplateResult{}, err
	}
	if !capabilityAvailable(descriptor, engine.CapabilityChatTemplate) {
		return engine.TemplateResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "apply_chat_template", "chat template is not declared available")
	}
	var builder strings.Builder
	for _, message := range request.Messages {
		builder.WriteString(message.Role)
		builder.WriteString(": ")
		for i, part := range message.Parts {
			if !slices.Contains(e.modalities, part.Modality) {
				return engine.TemplateResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "apply_chat_template",
					fmt.Sprintf("mock does not support modality %q", part.Modality))
			}
			if i > 0 {
				builder.WriteByte(' ')
			}
			if part.Modality == engine.ModalityText {
				builder.WriteString(part.Text)
			} else {
				builder.WriteString("<" + string(part.Modality) + ">")
			}
		}
		builder.WriteByte('\n')
	}
	if request.AddGenerationPrompt {
		builder.WriteString("assistant: ")
	}
	result := engine.TemplateResult{Text: builder.String(), Template: descriptor.ChatTemplate}
	if err := result.Validate(); err != nil {
		return engine.TemplateResult{}, err
	}
	return result, nil
}

// Generate runs deterministic mock generation.
func (e *Engine) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	if err := engine.ContextError(ctx, "generate"); err != nil {
		return engine.GenerationResult{}, err
	}
	descriptor, err := e.loadedDescriptor(ctx, "generate", request.ModelHandle)
	if err != nil {
		return engine.GenerationResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.GenerationResult{}, err
	}
	if err := e.checkModalities(request.Input); err != nil {
		return engine.GenerationResult{}, err
	}
	if err := checkMessagesModalities(request.Context, e.modalities); err != nil {
		return engine.GenerationResult{}, err
	}
	if !capabilityAvailable(descriptor, engine.CapabilityGeneration) {
		return engine.GenerationResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "generate", "generation is not declared available")
	}
	return e.generateResult(descriptor, request)
}

// Stream starts an incremental deterministic mock generation stream.
func (e *Engine) Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error) {
	if err := engine.ContextError(ctx, "stream"); err != nil {
		return nil, err
	}
	descriptor, err := e.loadedDescriptor(ctx, "stream", request.ModelHandle)
	if err != nil {
		return nil, err
	}
	if err := request.Validate(); err != nil {
		return nil, err
	}
	if err := e.checkModalities(request.Input); err != nil {
		return nil, err
	}
	if err := checkMessagesModalities(request.Context, e.modalities); err != nil {
		return nil, err
	}
	if !capabilityAvailable(descriptor, engine.CapabilityStreaming) {
		return nil, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "stream", "streaming is not declared available")
	}
	result, err := e.generateResult(descriptor, request)
	if err != nil {
		return nil, err
	}
	streamCtx, cancel := context.WithCancel(ctx)
	stream := &stream{
		engine:      e,
		ctx:         streamCtx,
		cancel:      cancel,
		requestID:   request.RequestID,
		modelHandle: request.ModelHandle,
		tokens:      result.Tokens,
		stats:       result.Stats,
		finish:      result.FinishReason,
	}
	e.mu.Lock()
	if _, exists := e.active[request.RequestID]; exists {
		e.mu.Unlock()
		cancel()
		return nil, engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "stream",
			fmt.Sprintf("request %q is already active", request.RequestID))
	}
	e.active[request.RequestID] = activeRequest{stream: stream, cancel: cancel, modelHandle: request.ModelHandle}
	e.mu.Unlock()
	return stream, nil
}

// Cancel cancels an active mock stream by request ID.
func (e *Engine) Cancel(ctx context.Context, request engine.CancelRequest) error {
	if err := engine.ContextError(ctx, "cancel"); err != nil {
		return err
	}
	e.mu.Lock()
	active, ok := e.active[request.RequestID]
	e.mu.Unlock()
	if !ok || (active.modelHandle != "" && active.modelHandle != request.ModelHandle) {
		return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "cancel",
			fmt.Sprintf("request %q is not active", request.RequestID))
	}
	active.cancel()
	return nil
}

// DeepHook returns scaffolded deterministic deep-hook data for open profiles.
func (e *Engine) DeepHook(ctx context.Context, request engine.DeepHookRequest) (engine.DeepHookResult, error) {
	if err := engine.ContextError(ctx, "deep_hook"); err != nil {
		return engine.DeepHookResult{}, err
	}
	descriptor, err := e.loadedDescriptor(ctx, "deep_hook", request.ModelHandle)
	if err != nil {
		return engine.DeepHookResult{}, err
	}
	if err := request.Validate(); err != nil {
		return engine.DeepHookResult{}, err
	}
	if !descriptor.Profile.AllowsDeepHooks() {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("profile %q does not expose deep hooks", descriptor.Profile))
	}
	if !capabilityAvailableForHook(descriptor, request.Kind) {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook",
			fmt.Sprintf("deep hook %q is not declared available", request.Kind))
	}
	positions := request.TokenPositions
	if len(positions) == 0 {
		positions = []int{0}
	}
	units := "raw"
	scale := "raw"
	switch request.Kind {
	case engine.DeepHookLogits:
		units = "log_probability"
		scale = "normalized"
	case engine.DeepHookEmbeddings:
		units = "embedding"
		scale = "raw"
	}
	var values []float64
	switch request.Operation.Normalized() {
	case engine.DeepHookApply:
		if len(request.InputValues) > 0 {
			values = slices.Clone(request.InputValues)
		} else if request.Strength != nil {
			values = make([]float64, len(positions))
			for i := range values {
				values[i] = *request.Strength
			}
		}
	default:
		if len(request.InputValues) > 0 {
			values = slices.Clone(request.InputValues)
		}
	}
	if len(values) == 0 {
		values = make([]float64, len(positions))
		for i := range values {
			values[i] = -0.5
		}
	}
	shape := []int{len(positions)}
	if len(request.InputValues) > 0 {
		shape = []int{len(values)}
	}
	metadata := engine.DeepHookMetadata{
		Shape:      shape,
		Positions:  slices.Clone(positions),
		VocabSize:  32,
		TokenIDs:   slices.Clone(positions),
		DType:      "float32",
		Units:      units,
		Scale:      scale,
		Layer:      request.Layer,
		Subspace:   request.Subspace,
		SessionID:  request.Session.SessionID,
		TurnID:     request.Session.TurnID,
		Provenance: descriptor.Provenance,
		Confidence: 1,
		Validation: "mock",
	}
	result := engine.DeepHookResult{Kind: request.Kind, Metadata: metadata, Values: values}
	if err := result.Validate(); err != nil {
		return engine.DeepHookResult{}, err
	}
	return result, nil
}

func (e *Engine) generateResult(descriptor engine.ModelDescriptor, request engine.GenerateRequest) (engine.GenerationResult, error) {
	inputTokens := tokenizeInput(request.Input)
	var degradation []engine.DegradationRecord
	if descriptor.ContextWindow > 0 && len(inputTokens) > descriptor.ContextWindow {
		discarded := len(inputTokens) - descriptor.ContextWindow
		inputTokens = inputTokens[:descriptor.ContextWindow]
		degradation = append(degradation, engine.DegradationRecord{
			Policy: "prefix_keep", KeptTokens: len(inputTokens), DiscardedTokens: discarded, Reason: "context_window",
		})
	}
	parts := make([]string, 0, len(inputTokens))
	for _, token := range inputTokens {
		parts = append(parts, token.Text)
	}
	base := strings.TrimSpace(strings.Join(parts, " "))
	if base == "" {
		base = "input"
	}
	outputWords := strings.Fields("mock response: " + base)
	finish := engine.FinishReasonStop
	if request.Config.MaxTokens > 0 && len(outputWords) > request.Config.MaxTokens {
		discarded := len(outputWords) - request.Config.MaxTokens
		outputWords = outputWords[:request.Config.MaxTokens]
		finish = engine.FinishReasonLength
		degradation = append(degradation, engine.DegradationRecord{
			Policy: "output_max_tokens", KeptTokens: len(outputWords), DiscardedTokens: discarded, Reason: "max_tokens",
		})
	}
	outputTokens := make([]engine.Token, len(outputWords))
	for i, word := range outputWords {
		outputTokens[i] = engine.Token{ID: len(inputTokens) + i, Text: word}
	}
	output := strings.Join(outputWords, " ")

	cacheReport := e.cacheReport(descriptor, request, inputTokens)
	applied := engine.AppliedGeneration{
		ModelID:          descriptor.ID,
		ModelVersion:     descriptor.Version,
		EngineVersion:    "1.0.0",
		EngineBuild:      "quay-mock",
		Seed:             cloneInt64(request.Config.Seed),
		Temperature:      request.Config.Temperature,
		TopP:             request.Config.TopP,
		MaxTokens:        request.Config.MaxTokens,
		Template:         descriptor.ChatTemplate,
		PromptCacheScope: cacheReport.PromptCacheScope,
		ContextWindow:    descriptor.ContextWindow,
	}
	stats := engine.GenerationStats{
		Usage: engine.Usage{
			InputTokens:  len(inputTokens),
			OutputTokens: len(outputTokens),
			TotalTokens:  len(inputTokens) + len(outputTokens),
		},
		Cache:       cacheReport,
		Degradation: degradation,
		Applied:     applied,
		Determinism: descriptor.Determinism,
	}
	result := engine.GenerationResult{
		RequestID:    request.RequestID,
		ModelHandle:  request.ModelHandle,
		SessionID:    request.Session.SessionID,
		TurnID:       request.Session.TurnID,
		Output:       output,
		Tokens:       outputTokens,
		FinishReason: finish,
		Stats:        stats,
		Provenance:   request.Provenance,
	}
	if err := result.Validate(); err != nil {
		return engine.GenerationResult{}, err
	}
	return result, nil
}

func (e *Engine) descriptorForHandle(ctx context.Context, op string, handle engine.ModelHandle) (engine.ModelDescriptor, error) {
	if err := engine.ContextError(ctx, op); err != nil {
		return engine.ModelDescriptor{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	model, ok := e.loaded[handle]
	if !ok {
		return engine.ModelDescriptor{}, e.notFound(op, handle)
	}
	return cloneDescriptor(model.descriptor), nil
}

func (e *Engine) loadedDescriptor(ctx context.Context, op string, handle engine.ModelHandle) (engine.ModelDescriptor, error) {
	return e.descriptorForHandle(ctx, op, handle)
}

func (e *Engine) checkModalities(input engine.Input) error {
	for _, part := range input.Parts {
		if !slices.Contains(e.modalities, part.Modality) {
			return engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "input",
				fmt.Sprintf("mock does not support modality %q", part.Modality))
		}
	}
	return nil
}

func (e *Engine) notFound(op string, handle engine.ModelHandle) *engine.Error {
	return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, op,
		fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
}

func (e *Engine) resourceReport() engine.ResourceReport {
	return engine.ResourceReport{
		Usage:      []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 64 * 1024 * 1024, Device: "mock-cpu"}},
		Devices:    []engine.DeviceInfo{{ID: "mock-cpu", Name: "Mock CPU", Kind: "cpu"}},
		ObservedAt: e.clock().UTC(),
	}
}

func capabilityAvailable(descriptor engine.ModelDescriptor, kind engine.CapabilityKind) bool {
	for _, capability := range descriptor.Capabilities {
		if capability.Kind == kind && capability.Declared == engine.AvailabilityAvailable {
			return true
		}
	}
	return false
}

func checkMessagesModalities(messages []engine.Message, supported []engine.Modality) error {
	for _, message := range messages {
		for _, part := range message.Parts {
			if !slices.Contains(supported, part.Modality) {
				return engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "context",
					fmt.Sprintf("mock does not support modality %q", part.Modality))
			}
		}
	}
	return nil
}

func tokenizeInput(input engine.Input) []engine.Token {
	var tokens []engine.Token
	for _, part := range input.Parts {
		if part.Modality == engine.ModalityText {
			words := strings.Fields(part.Text)
			if len(words) == 0 && part.Text != "" {
				words = []string{part.Text}
			}
			for _, word := range words {
				tokens = append(tokens, engine.Token{ID: len(tokens), Text: word})
			}
			continue
		}
		name := part.Name
		if name == "" {
			name = string(part.Modality)
		}
		tokens = append(tokens, engine.Token{ID: len(tokens), Text: "<" + name + ">"})
	}
	return tokens
}

func cloneDescriptor(descriptor engine.ModelDescriptor) engine.ModelDescriptor {
	descriptor.Modalities = slices.Clone(descriptor.Modalities)
	descriptor.Capabilities = slices.Clone(descriptor.Capabilities)
	descriptor.ResourceEnvelope = slices.Clone(descriptor.ResourceEnvelope)
	descriptor.Artifacts = slices.Clone(descriptor.Artifacts)
	descriptor.Determinism.Assumptions = slices.Clone(descriptor.Determinism.Assumptions)
	return descriptor
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	return new(*value)
}

type stream struct {
	engine      *Engine
	ctx         context.Context
	cancel      context.CancelFunc
	requestID   engine.RequestID
	modelHandle engine.ModelHandle
	tokens      []engine.Token
	stats       engine.GenerationStats
	finish      engine.FinishReason
	mu          sync.Mutex
	index       int
	terminal    bool
	closed      bool
}

func (s *stream) Next() (engine.StreamFrame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.terminal {
		return engine.StreamFrame{}, io.EOF
	}
	if err := engine.ContextError(s.ctx, "stream"); err != nil {
		return engine.StreamFrame{}, err
	}
	if s.index < len(s.tokens) {
		token := s.tokens[s.index]
		delta := token.Text
		if s.index > 0 {
			delta = " " + delta
		}
		frame := engine.StreamFrame{
			RequestID: s.requestID,
			Sequence:  s.index,
			Kind:      engine.StreamFrameDelta,
			TextDelta: delta,
			Token:     &token,
		}
		if err := frame.Validate(); err != nil {
			return engine.StreamFrame{}, err
		}
		s.index++
		return frame, nil
	}
	stats := s.stats
	frame := engine.StreamFrame{
		RequestID:    s.requestID,
		Sequence:     len(s.tokens),
		Kind:         engine.StreamFrameTerminal,
		FinishReason: s.finish,
		Stats:        &stats,
	}
	if err := frame.Validate(); err != nil {
		return engine.StreamFrame{}, err
	}
	s.terminal = true
	s.cancel()
	s.engine.unregister(s)
	return frame, nil
}

func (s *stream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	cancel := s.cancel
	s.mu.Unlock()
	cancel()
	s.engine.unregister(s)
	return nil
}

func (e *Engine) unregister(stream *stream) {
	e.mu.Lock()
	if active, ok := e.active[stream.requestID]; ok && active.stream == stream {
		delete(e.active, stream.requestID)
	}
	e.mu.Unlock()
}

func (e *Engine) cacheReport(descriptor engine.ModelDescriptor, request engine.GenerateRequest, inputTokens []engine.Token) engine.CacheReport {
	cacheMode := request.Cache.PromptCache.Normalized()
	cacheScope := descriptor.Caches.PromptPrefix
	if cacheMode == engine.PromptCacheDisabled {
		cacheScope = engine.CacheScopeDisabled
	}
	if cacheScope == engine.CacheScopeDisabled {
		return engine.CacheReport{PromptCacheScope: engine.CacheScopeDisabled, PromptCacheReason: "prompt cache disabled"}
	}
	// Length-prefix scope/session components so distinct pairs cannot render the
	// same partition identity.
	partition := fmt.Sprintf("%s|%d:%s:%s", request.ModelHandle, len(request.Session.MemoryScope), request.Session.MemoryScope, request.Session.SessionID)
	prompt := mockPromptSignature(request, inputTokens)
	if len(request.Context) == 0 && len(request.Session.ContextRefs) == 0 {
		return engine.CacheReport{
			PromptCacheScope: cacheScope, PromptCacheEnforced: true, PromptCachePartition: partition,
		}
	}
	key := cacheKey{handle: request.ModelHandle, scope: request.Session.MemoryScope, session: request.Session.SessionID}
	e.mu.Lock()
	previous, seen := e.sessions[key]
	e.sessions[key] = mockCacheEntry{prompt: prompt, tokens: len(inputTokens)}
	e.mu.Unlock()
	if !seen || !strings.HasPrefix(prompt, previous.prompt) {
		return engine.CacheReport{
			PromptCacheScope: cacheScope, PromptCacheEnforced: true, PromptCachePartition: partition,
		}
	}
	return engine.CacheReport{
		PromptCacheScope:        cacheScope,
		PromptCacheHit:          true,
		PromptCacheReusedTokens: min(previous.tokens, len(inputTokens)),
		PromptCacheEnforced:     true,
		PromptCachePartition:    partition,
	}
}

func mockPromptSignature(request engine.GenerateRequest, inputTokens []engine.Token) string {
	parts := make([]string, 0, len(request.Context)+len(inputTokens)+1)
	for _, message := range request.Context {
		for _, part := range message.Parts {
			parts = append(parts, message.Role+":"+part.Text)
		}
	}
	for _, token := range inputTokens {
		parts = append(parts, token.Text)
	}
	return strings.Join(parts, "\x00")
}

func capabilityAvailableForHook(descriptor engine.ModelDescriptor, kind engine.DeepHookKind) bool {
	for _, capability := range descriptor.Capabilities {
		if capability.Kind == kind.CapabilityKind() && capability.HookKind == kind && capability.Declared == engine.AvailabilityAvailable {
			return true
		}
	}
	return false
}

package conformance_test

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/closedprovider"
	"github.com/LatentLink/quay/adapters/driven/engine/llamacpp"
	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/conformance"
	"github.com/LatentLink/quay/conformance/harnessports"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
)

var conformanceClock = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func conformanceNow() time.Time { return conformanceClock }

func failedCheckNames(report conformance.Report) []string {
	names := make([]string, 0, len(report.FailedChecks()))
	for _, check := range report.FailedChecks() {
		names = append(names, check.Name)
	}
	return names
}

func requireFailedCheck(t *testing.T, report conformance.Report, checkName string) {
	t.Helper()
	if report.OK() {
		t.Fatalf("suite unexpectedly passed: %s", report.Summary())
	}
	for _, check := range report.FailedChecks() {
		if check.Name == checkName {
			return
		}
	}
	t.Fatalf("expected failed check %q, got %v (%s)", checkName, failedCheckNames(report), report.Summary())
}

func newMock(profile engine.AccessProfile) *mock.Engine {
	return mock.New(mock.WithProfile(profile), mock.WithClock(conformanceNow), mock.WithEnvironment("conformance-test"))
}

func TestRunEngineSuitePassesMockProfiles(t *testing.T) {
	for _, profile := range []engine.AccessProfile{
		engine.ProfileOpenDeep,
		engine.ProfileClosedShallow,
		engine.ProfileMockSimulated,
		engine.ProfileAnalytic,
	} {
		t.Run(string(profile), func(t *testing.T) {
			adapter := newMock(profile)
			report := conformance.RunEngineSuite(t.Context(), adapter, adapter.Descriptor())
			if !report.OK() {
				t.Fatalf("engine suite failed: %s", report.Summary())
			}
			if len(report.Notes) == 0 || !strings.Contains(strings.Join(report.Notes, " "), "no operational certification") {
				t.Fatalf("missing conformance disclaimer notes: %v", report.Notes)
			}
			if len(report.Checks) < 10 {
				t.Fatalf("engine suite ran only %d checks", len(report.Checks))
			}
		})
	}
}

type conformanceProtocol struct {
	mu               sync.Mutex
	completeRequests []llamacpp.CompletionRequest
	streamRequests   []llamacpp.CompletionRequest
}

func (p *conformanceProtocol) recordComplete(request llamacpp.CompletionRequest) {
	p.mu.Lock()
	p.completeRequests = append(p.completeRequests, request)
	p.mu.Unlock()
}

func (p *conformanceProtocol) recordStream(request llamacpp.CompletionRequest) {
	p.mu.Lock()
	p.streamRequests = append(p.streamRequests, request)
	p.mu.Unlock()
}

func (p *conformanceProtocol) requests() ([]llamacpp.CompletionRequest, []llamacpp.CompletionRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]llamacpp.CompletionRequest(nil), p.completeRequests...), append([]llamacpp.CompletionRequest(nil), p.streamRequests...)
}

func (p *conformanceProtocol) Load(context.Context, engine.LoadRequest) (engine.Info, []engine.ResourceUsage, []engine.DeviceInfo, error) {
	return engine.Info{Name: "llamacpp", Version: "1", Build: "quay-llamacpp", ContractVersion: engine.ContractVersion},
		[]engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 1024}},
		[]engine.DeviceInfo{{ID: "cpu", Name: "CPU", Kind: "cpu"}}, nil
}
func (p *conformanceProtocol) WarmUp(context.Context, engine.ModelHandle) error { return nil }
func (p *conformanceProtocol) Unload(context.Context, engine.ModelHandle) error { return nil }
func (p *conformanceProtocol) Shutdown(context.Context) error                   { return nil }
func (p *conformanceProtocol) Health(context.Context, engine.ModelHandle) (engine.HealthStatus, string, error) {
	return engine.HealthReady, "", nil
}
func (p *conformanceProtocol) Resources(context.Context, engine.ModelHandle) ([]engine.ResourceUsage, []engine.DeviceInfo, error) {
	return []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 1024}},
		[]engine.DeviceInfo{{ID: "cpu", Name: "CPU", Kind: "cpu"}}, nil
}
func (p *conformanceProtocol) Tokenize(context.Context, engine.ModelHandle, engine.TokenizeRequest) (engine.TokenizeResult, error) {
	return engine.TokenizeResult{Tokens: []engine.Token{{ID: 1, Text: "hello"}}}, nil
}
func (p *conformanceProtocol) ApplyChatTemplate(context.Context, engine.ModelHandle, engine.TemplateRequest) (engine.TemplateResult, error) {
	return engine.TemplateResult{Text: "user: hello", Template: engine.ChatTemplateInfo{Name: "llama", Version: "1", Format: "jinja"}}, nil
}
func (p *conformanceProtocol) Complete(_ context.Context, _ engine.ModelHandle, request llamacpp.CompletionRequest) (llamacpp.CompletionResponse, error) {
	p.recordComplete(request)
	response := llamacpp.CompletionResponse{
		Output: "answer", FinishReason: engine.FinishReasonStop,
		Usage: engine.Usage{InputTokens: 2, OutputTokens: 3, TotalTokens: 5},
		Model: "llama-conformance", ModelVersion: "1.0.0",
	}
	if request.CacheEnabled {
		response.Cache = engine.CacheReport{
			PromptCacheScope: request.CacheScope, PromptCacheEnforced: true, PromptCachePartition: request.CacheKey,
		}
	}
	return response, nil
}
func (p *conformanceProtocol) Stream(ctx context.Context, _ engine.ModelHandle, request llamacpp.CompletionRequest) (llamacpp.CompletionStream, error) {
	p.recordStream(request)
	terminal := llamacpp.CompletionChunk{Done: true, FinishReason: engine.FinishReasonStop, Usage: engine.Usage{InputTokens: 2, OutputTokens: 3, TotalTokens: 5}, Model: "llama-conformance", ModelVersion: "1.0.0"}
	if request.CacheEnabled {
		terminal.Cache = engine.CacheReport{
			PromptCacheScope: request.CacheScope, PromptCacheEnforced: true, PromptCachePartition: request.CacheKey,
		}
	}
	return &conformanceLlamaStream{
		ctx: ctx,
		chunks: []llamacpp.CompletionChunk{
			{Text: "answer", Model: "llama-conformance", ModelVersion: "1.0.0"},
			terminal,
		},
	}, nil
}
func (p *conformanceProtocol) DeepHook(_ context.Context, _ engine.ModelHandle, request engine.DeepHookRequest) (engine.DeepHookResult, error) {
	units, scale := "raw", "raw"
	if request.Kind == engine.DeepHookLogits {
		units, scale = "log_probability", "normalized"
	}
	result := engine.DeepHookResult{
		Kind: request.Kind,
		Metadata: engine.DeepHookMetadata{
			Shape: []int{1}, Positions: []int{0}, VocabSize: 2, TokenIDs: []int{0},
			DType: "float32", Units: units, Scale: scale,
			SessionID: request.Session.SessionID, TurnID: request.Session.TurnID,
			Provenance: engine.Provenance{Source: "conformance"}, Confidence: 1, Validation: "test",
		},
		Values: []float64{-0.5},
	}
	if request.Kind != engine.DeepHookLogits {
		result.Values = []float64{0.5}
	}
	return result, nil
}

type conformanceLlamaStream struct {
	ctx    context.Context
	chunks []llamacpp.CompletionChunk
	index  int
	closed bool
}

func (s *conformanceLlamaStream) Recv() (llamacpp.CompletionChunk, error) {
	if err := s.ctx.Err(); err != nil {
		return llamacpp.CompletionChunk{}, err
	}
	if s.index >= len(s.chunks) {
		return llamacpp.CompletionChunk{}, io.EOF
	}
	chunk := s.chunks[s.index]
	s.index++
	return chunk, nil
}
func (s *conformanceLlamaStream) Close() error { s.closed = true; return nil }

func TestRunEngineSuitePassesLlamaCPPReferenceAdapter(t *testing.T) {
	protocol := &conformanceProtocol{}
	adapter, err := llamacpp.New(llamacpp.Config{
		ModelID: "llama-conformance", Version: "1.0.0", Hash: "sha256:llama-conformance",
		ModelPath: "/models/conformance.gguf", ContextWindow: 4096, MaxInputTokens: 4096,
		ResourceEnvelope:         []engine.ResourceBudget{{Kind: engine.ResourceMemory, Unit: "bytes", Limit: 1 << 30, Priority: 1}},
		License:                  engine.LicenseInfo{SPDX: "MIT"},
		SupportsStreaming:        true,
		SupportsTokenization:     true,
		SupportsChatTemplate:     true,
		SessionScopedPromptCache: true,
		DeepHooks:                []engine.DeepHookKind{engine.DeepHookSteering},
		Protocol:                 protocol,
		Clock:                    conformanceNow,
		Environment:              "conformance-test",
	})
	if err != nil {
		t.Fatalf("llamacpp.New() = %v", err)
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, adapter.Descriptor())
	if !report.OK() {
		t.Fatalf("llama.cpp engine suite failed: %s", report.Summary())
	}
	completeRequests, streamRequests := protocol.requests()
	if len(completeRequests) == 0 || len(streamRequests) == 0 {
		t.Fatalf("protocol requests complete=%d stream=%d, want captured implementing-layer evidence", len(completeRequests), len(streamRequests))
	}
	sawSessionKey := false
	for _, captured := range append(append([]llamacpp.CompletionRequest(nil), completeRequests...), streamRequests...) {
		if captured.CacheEnabled {
			if captured.CacheKey == "" || captured.SessionKey == "" {
				t.Fatalf("protocol received incomplete cache partition evidence: %+v", captured)
			}
			sawSessionKey = true
		}
	}
	if !sawSessionKey {
		t.Fatal("protocol never received a session cache partition key")
	}
}

type conformanceClosedClient struct{}

func (c *conformanceClosedClient) Generate(context.Context, closedprovider.Request) (closedprovider.Response, error) {
	return closedprovider.Response{
		Output: "answer", FinishReason: engine.FinishReasonStop,
		Usage: engine.Usage{InputTokens: 2, OutputTokens: 3, TotalTokens: 5}, ModelVersion: "2026-01",
	}, nil
}
func (c *conformanceClosedClient) Stream(context.Context, closedprovider.Request) (closedprovider.Stream, error) {
	return &conformanceClosedStream{chunks: []closedprovider.Chunk{
		{Text: "answer", ModelVersion: "2026-01"},
		{Done: true, FinishReason: engine.FinishReasonStop, Usage: engine.Usage{InputTokens: 2, OutputTokens: 3, TotalTokens: 5}, ModelVersion: "2026-01"},
	}}, nil
}
func (c *conformanceClosedClient) Health(context.Context) (engine.HealthStatus, string, error) {
	return engine.HealthReady, "", nil
}
func (c *conformanceClosedClient) Resources(context.Context) ([]engine.ResourceUsage, []engine.DeviceInfo, error) {
	return []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 100}},
		[]engine.DeviceInfo{{ID: "provider", Name: "Provider", Kind: "provider"}}, nil
}

type conformanceClosedStream struct {
	chunks []closedprovider.Chunk
	index  int
	closed bool
}

func (s *conformanceClosedStream) Recv() (closedprovider.Chunk, error) {
	if s.index >= len(s.chunks) {
		return closedprovider.Chunk{}, io.EOF
	}
	chunk := s.chunks[s.index]
	s.index++
	return chunk, nil
}
func (s *conformanceClosedStream) Close() error { s.closed = true; return nil }

func TestRunEngineSuitePassesClosedProviderReferenceAdapter(t *testing.T) {
	adapter, err := closedprovider.New(closedprovider.Config{
		ModelID: "closed-conformance", Version: "2026-01", Hash: "sha256:closed-conformance",
		ContextWindow: 8192, MaxInputTokens: 8192,
		ResourceEnvelope:  []engine.ResourceBudget{{Kind: engine.ResourceMemory, Unit: "bytes", Limit: 1024, Priority: 1}},
		Deprecation:       engine.DeprecationInfo{Deprecated: true, Message: "superseded", Replacement: "closed-conformance-next"},
		License:           engine.LicenseInfo{SPDX: "proprietary", Name: "Provider terms"},
		Determinism:       engine.DeterminismInfo{SeedSupported: true, Precision: "provider-declared"},
		SupportsStreaming: true,
		Client:            &conformanceClosedClient{},
		Clock:             conformanceNow,
		Environment:       "conformance-test",
	})
	if err != nil {
		t.Fatalf("closedprovider.New() = %v", err)
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, adapter.Descriptor())
	if !report.OK() {
		t.Fatalf("closed provider engine suite failed: %s", report.Summary())
	}
}

type faultAdapter struct {
	engine.Engine
	deep        engine.DeepHookProvider
	probeFn     func(engine.ProbeRequest, engine.ProbeResult, error) (engine.ProbeResult, error)
	genFn       func(engine.GenerateRequest, engine.GenerationResult, error) (engine.GenerationResult, error)
	streamFn    func(engine.GenerateRequest, engine.Stream, error) (engine.Stream, error)
	healthFn    func(engine.ModelHandle, engine.HealthReport, error) (engine.HealthReport, error)
	resourcesFn func(context.Context, engine.ModelHandle) (engine.ResourceReport, error)
	deepFn      func(engine.DeepHookRequest, engine.DeepHookResult, error) (engine.DeepHookResult, error)
}

func (f *faultAdapter) Probe(ctx context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
	result, err := f.Engine.Probe(ctx, request)
	if f.probeFn != nil {
		return f.probeFn(request, result, err)
	}
	return result, err
}

func (f *faultAdapter) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	result, err := f.Engine.Generate(ctx, request)
	if f.genFn != nil {
		return f.genFn(request, result, err)
	}
	return result, err
}

func (f *faultAdapter) Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error) {
	stream, err := f.Engine.Stream(ctx, request)
	if f.streamFn != nil {
		return f.streamFn(request, stream, err)
	}
	return stream, err
}

func (f *faultAdapter) Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthReport, error) {
	result, err := f.Engine.Health(ctx, handle)
	if f.healthFn != nil {
		return f.healthFn(handle, result, err)
	}
	return result, err
}

func (f *faultAdapter) Resources(ctx context.Context, handle engine.ModelHandle) (engine.ResourceReport, error) {
	if f.resourcesFn != nil {
		return f.resourcesFn(ctx, handle)
	}
	return f.Engine.Resources(ctx, handle)
}

func (f *faultAdapter) DeepHook(ctx context.Context, request engine.DeepHookRequest) (engine.DeepHookResult, error) {
	if f.deep == nil {
		return engine.DeepHookResult{}, engine.NewDeepHookUnavailableError("deep_hook", "no deep provider")
	}
	result, err := f.deep.DeepHook(ctx, request)
	if f.deepFn != nil {
		return f.deepFn(request, result, err)
	}
	return result, err
}

func TestRunEngineSuiteDetectsPromptCacheBleed(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		genFn: func(request engine.GenerateRequest, result engine.GenerationResult, err error) (engine.GenerationResult, error) {
			if err == nil && request.Session.SessionID != engine.SessionID("conformance-session") {
				result.Stats.Cache = engine.CacheReport{
					PromptCacheScope: engine.CacheScopeSession, PromptCacheHit: true, PromptCacheReusedTokens: 2,
					PromptCacheEnforced: true, PromptCachePartition: "bleed-partition",
				}
			}
			return result, err
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "generation.prompt_cache_isolation")
}

func TestRunEngineSuiteDetectsUnprovenCacheReceipt(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		genFn: func(_ engine.GenerateRequest, result engine.GenerationResult, err error) (engine.GenerationResult, error) {
			if err == nil && result.Stats.Cache.PromptCacheScope == engine.CacheScopeSession {
				result.Stats.Cache.PromptCacheEnforced = false
				result.Stats.Cache.PromptCachePartition = ""
				result.Stats.Cache.PromptCacheReason = "claimed but unproven"
			}
			return result, err
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "generation.prompt_cache_isolation")
}

func TestRunEngineSuiteDetectsScopeOnlyCachePartition(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		genFn: func(request engine.GenerateRequest, result engine.GenerationResult, err error) (engine.GenerationResult, error) {
			if err == nil && result.Stats.Cache.PromptCacheScope == engine.CacheScopeSession {
				result.Stats.Cache.PromptCachePartition = "scope-only:" + request.Session.MemoryScope
			}
			return result, err
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "generation.prompt_cache_isolation")
}

func TestRunEngineSuiteDetectsUnknownResourceWithValue(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		resourcesFn: func(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
			return engine.ResourceReport{
				Usage:      []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 42, Unknown: true}},
				ObservedAt: conformanceNow(),
			}, nil
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "resources.report")
}

func TestRunEngineSuiteDetectsLogprobUnitAmbiguity(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		deepFn: func(request engine.DeepHookRequest, result engine.DeepHookResult, err error) (engine.DeepHookResult, error) {
			if err == nil && request.Kind == engine.DeepHookLogits {
				result.Metadata.Units = "raw"
				result.Metadata.Scale = "raw"
			}
			return result, err
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "deep_hook.metadata")
}

func TestRunEngineSuiteDetectsDeclaredVsEffectiveCapabilityDrift(t *testing.T) {
	t.Run("closed deep overclaim", func(t *testing.T) {
		base := newMock(engine.ProfileClosedShallow)
		adapter := &faultAdapter{
			Engine: base,
			deep:   base,
			probeFn: func(request engine.ProbeRequest, result engine.ProbeResult, err error) (engine.ProbeResult, error) {
				if err == nil && request.Name == "logits" {
					result.Effective = engine.AvailabilityAvailable
					result.Reason = ""
				}
				return result, err
			},
		}
		report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
		requireFailedCheck(t, report, "probe.honesty")
	})
	t.Run("declared unavailable non-deep", func(t *testing.T) {
		base := newMock(engine.ProfileOpenDeep)
		descriptor := base.Descriptor()
		for i := range descriptor.Capabilities {
			if descriptor.Capabilities[i].Kind == engine.CapabilityStreaming {
				descriptor.Capabilities[i].Declared = engine.AvailabilityUnavailable
				descriptor.Capabilities[i].Reason = "conformance disabled streaming"
			}
		}
		adapter := &faultAdapter{
			Engine: base,
			deep:   base,
			probeFn: func(request engine.ProbeRequest, result engine.ProbeResult, err error) (engine.ProbeResult, error) {
				if err == nil && request.Name == "streaming" {
					result.Effective = engine.AvailabilityAvailable
					result.Reason = ""
				}
				return result, err
			},
		}
		report := conformance.RunEngineSuite(t.Context(), adapter, descriptor)
		requireFailedCheck(t, report, "probe.honesty")
	})
}

func TestRunEngineSuiteDetectsUnattributedEngineLogLeakage(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	const rawMarker = "RAW_ENGINE_LOG_MARKER"
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		healthFn: func(_ engine.ModelHandle, result engine.HealthReport, err error) (engine.HealthReport, error) {
			if err == nil {
				return result, nil
			}
			structured, ok := engine.AsError(err)
			if !ok {
				return result, err
			}
			leaked := *structured
			leaked.Message = "engine health failed\n" + rawMarker + " secret-like log line"
			leaked.Details = map[string]string{"stderr": rawMarker}
			return result, &leaked
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "error.mapping")
	if err := conformance.CheckNoLogLeak(rawMarker+" stderr line", rawMarker); err == nil {
		t.Fatal("CheckNoLogLeak accepted raw engine log marker")
	}
	if err := conformance.CheckNoLogLeak("structured failure without raw text", rawMarker); err != nil {
		t.Fatalf("CheckNoLogLeak rejected sanitized error: %v", err)
	}
}

func TestRunEngineSuiteContainsAdapterPanic(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		probeFn: func(engine.ProbeRequest, engine.ProbeResult, error) (engine.ProbeResult, error) {
			panic("adapter probe exploded")
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "probe.honesty")
	for _, check := range report.FailedChecks() {
		if check.Name == "probe.honesty" && !strings.Contains(check.Detail, "panic") {
			t.Fatalf("panic detail = %q, want panic containment detail", check.Detail)
		}
	}
}

func TestRunEngineSuiteDetectsDeepHookSessionMismatch(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		deepFn: func(request engine.DeepHookRequest, result engine.DeepHookResult, err error) (engine.DeepHookResult, error) {
			if err == nil && request.Kind == engine.DeepHookLogits {
				result.Metadata.SessionID = "wrong-session"
			}
			return result, err
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "deep_hook.metadata")
}

type truncatedStream struct {
	frames []engine.StreamFrame
	index  int
}

func (s *truncatedStream) Next() (engine.StreamFrame, error) {
	if s.index >= len(s.frames) {
		return engine.StreamFrame{}, io.EOF
	}
	frame := s.frames[s.index]
	s.index++
	return frame, nil
}
func (s *truncatedStream) Close() error { return nil }

func TestRunEngineSuiteDetectsMalformedStream(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		streamFn: func(request engine.GenerateRequest, _ engine.Stream, err error) (engine.Stream, error) {
			if err != nil {
				return nil, err
			}
			delta := engine.Token{ID: 1, Text: "x"}
			return &truncatedStream{frames: []engine.StreamFrame{
				{RequestID: request.RequestID, Sequence: 0, Kind: engine.StreamFrameDelta, TextDelta: "x", Token: &delta},
				{RequestID: request.RequestID, Sequence: 0, Kind: engine.StreamFrameDelta, TextDelta: "y"},
			}}, nil
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "streaming.capability")
}

func TestRunEngineSuiteDetectsDetailKeyLogLeak(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		healthFn: func(_ engine.ModelHandle, result engine.HealthReport, err error) (engine.HealthReport, error) {
			if err == nil {
				return result, nil
			}
			structured, ok := engine.AsError(err)
			if !ok {
				return result, err
			}
			leaked := *structured
			leaked.Message = "engine health failed"
			leaked.Details = map[string]string{"stderr": "single-line raw log"}
			return result, &leaked
		},
	}
	report := conformance.RunEngineSuite(t.Context(), adapter, base.Descriptor())
	requireFailedCheck(t, report, "error.mapping")
}

func TestRunHostSuiteDetectsPromptCacheBleed(t *testing.T) {
	host, err := runtime.NewHost(runtime.WithConfig(runtime.DefaultConfig()), runtime.WithClock(conformanceNow))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })
	base := newMock(engine.ProfileOpenDeep)
	adapter := &faultAdapter{
		Engine: base,
		deep:   base,
		genFn: func(request engine.GenerateRequest, result engine.GenerationResult, err error) (engine.GenerationResult, error) {
			if err == nil && request.Session.SessionID != engine.SessionID("conformance-session") {
				result.Stats.Cache = engine.CacheReport{
					PromptCacheScope: engine.CacheScopeSession, PromptCacheHit: true, PromptCacheReusedTokens: 2,
					PromptCacheEnforced: true, PromptCachePartition: "bleed-partition",
				}
			}
			return result, err
		},
	}
	report := conformance.RunHostSuite(t.Context(), host, adapter, base.Descriptor())
	requireFailedCheck(t, report, "host.prompt_cache_isolation")
}

func TestRunHostSuitePassesRuntimeFacade(t *testing.T) {
	var _ harnessports.Host = (*runtime.Host)(nil)
	var _ harnessports.DeepHookHost = (*runtime.Host)(nil)
	for _, profile := range []engine.AccessProfile{engine.ProfileOpenDeep, engine.ProfileClosedShallow} {
		t.Run(string(profile), func(t *testing.T) {
			host, err := runtime.NewHost(runtime.WithConfig(runtime.DefaultConfig()), runtime.WithClock(conformanceNow))
			if err != nil {
				t.Fatalf("NewHost() = %v", err)
			}
			adapter := newMock(profile)
			report := conformance.RunHostSuite(t.Context(), host, adapter, adapter.Descriptor())
			if !report.OK() {
				t.Fatalf("host suite failed: %s", report.Summary())
			}
			if err := host.Shutdown(t.Context()); err != nil {
				t.Fatalf("Shutdown() = %v", err)
			}
		})
	}
}

func TestRunHostSuitePassesTestkitHarnessHost(t *testing.T) {
	adapter := newMock(engine.ProfileOpenDeep)
	host := testkit.NewHost(nil, engine.ModelDescriptor{})
	report := conformance.RunHostSuite(t.Context(), host, adapter, adapter.Descriptor())
	if !report.OK() {
		t.Fatalf("testkit host suite failed: %s", report.Summary())
	}
}

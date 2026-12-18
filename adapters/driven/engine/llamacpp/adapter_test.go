package llamacpp_test

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/llamacpp"
	"github.com/LatentLink/quay/engine"
)

type fakeStream struct {
	chunks []llamacpp.CompletionChunk
	index  int
	closed bool
}

func (s *fakeStream) Recv() (llamacpp.CompletionChunk, error) {
	if s.index >= len(s.chunks) {
		return llamacpp.CompletionChunk{}, io.EOF
	}
	chunk := s.chunks[s.index]
	s.index++
	return chunk, nil
}

func (s *fakeStream) Close() error { s.closed = true; return nil }

type fakeProtocol struct {
	mu               sync.Mutex
	lastComplete     llamacpp.CompletionRequest
	loadRequest      engine.LoadRequest
	response         llamacpp.CompletionResponse
	err              error
	stream           *fakeStream
	health           engine.HealthStatus
	healthReason     string
	usage            []engine.ResourceUsage
	devices          []engine.DeviceInfo
	block            chan struct{}
	canceled         bool
	tokenize         engine.TokenizeResult
	template         engine.TemplateResult
	unloaded         bool
	shutdown         bool
	deepResult       engine.DeepHookResult
	deepRequest      engine.DeepHookRequest
	omitCacheReceipt bool
}

func (f *fakeProtocol) Load(_ context.Context, request engine.LoadRequest) (engine.Info, []engine.ResourceUsage, []engine.DeviceInfo, error) {
	f.mu.Lock()
	f.loadRequest = request
	f.mu.Unlock()
	if f.err != nil {
		return engine.Info{}, nil, nil, f.err
	}
	return engine.Info{Name: "llamacpp", Version: "1", Build: "quay-llamacpp", ContractVersion: engine.ContractVersion}, f.usage, f.devices, nil
}
func (f *fakeProtocol) WarmUp(context.Context, engine.ModelHandle) error { return nil }
func (f *fakeProtocol) Unload(context.Context, engine.ModelHandle) error {
	f.mu.Lock()
	f.unloaded = true
	f.mu.Unlock()
	return nil
}
func (f *fakeProtocol) Shutdown(context.Context) error {
	f.mu.Lock()
	f.shutdown = true
	f.mu.Unlock()
	return nil
}
func (f *fakeProtocol) Health(context.Context, engine.ModelHandle) (engine.HealthStatus, string, error) {
	return f.health, f.healthReason, nil
}
func (f *fakeProtocol) Resources(context.Context, engine.ModelHandle) ([]engine.ResourceUsage, []engine.DeviceInfo, error) {
	return f.usage, f.devices, f.err
}
func (f *fakeProtocol) Tokenize(context.Context, engine.ModelHandle, engine.TokenizeRequest) (engine.TokenizeResult, error) {
	return f.tokenize, f.err
}
func (f *fakeProtocol) ApplyChatTemplate(context.Context, engine.ModelHandle, engine.TemplateRequest) (engine.TemplateResult, error) {
	return f.template, f.err
}
func (f *fakeProtocol) Complete(ctx context.Context, _ engine.ModelHandle, request llamacpp.CompletionRequest) (llamacpp.CompletionResponse, error) {
	f.mu.Lock()
	f.lastComplete = request
	block := f.block
	f.mu.Unlock()
	if block != nil {
		select {
		case <-ctx.Done():
			f.mu.Lock()
			f.canceled = true
			f.mu.Unlock()
			return llamacpp.CompletionResponse{}, ctx.Err()
		case <-block:
		}
	}
	if f.err != nil {
		return llamacpp.CompletionResponse{}, f.err
	}
	response := f.response
	if !f.omitCacheReceipt && request.CacheEnabled && response.Cache.PromptCacheScope == "" {
		response.Cache = engine.CacheReport{
			PromptCacheScope: request.CacheScope, PromptCacheEnforced: true, PromptCachePartition: request.CacheKey,
		}
	}
	if response.FinishReason == "" && response.Output == "" && response.Cache.PromptCacheScope == "" {
		return response, nil
	}
	return response, nil
}
func (f *fakeProtocol) Stream(_ context.Context, _ engine.ModelHandle, request llamacpp.CompletionRequest) (llamacpp.CompletionStream, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.stream == nil {
		chunks := []llamacpp.CompletionChunk{
			{Text: "hello ", Model: "llama-test"},
			{Done: true, FinishReason: engine.FinishReasonStop, Usage: engine.Usage{InputTokens: 2, OutputTokens: 3}, Model: "llama-test"},
		}
		if request.CacheEnabled && !f.omitCacheReceipt {
			chunks[len(chunks)-1].Cache = engine.CacheReport{
				PromptCacheScope: request.CacheScope, PromptCacheEnforced: true, PromptCachePartition: request.CacheKey,
			}
		}
		f.stream = &fakeStream{chunks: chunks}
		return f.stream, nil
	}
	if request.CacheEnabled && !f.omitCacheReceipt {
		chunks := make([]llamacpp.CompletionChunk, len(f.stream.chunks))
		copy(chunks, f.stream.chunks)
		for i := range chunks {
			if chunks[i].Done && chunks[i].Cache.PromptCacheScope == "" {
				chunks[i].Cache = engine.CacheReport{
					PromptCacheScope: request.CacheScope, PromptCacheEnforced: true, PromptCachePartition: request.CacheKey,
				}
			}
		}
		return &fakeStream{chunks: chunks}, nil
	}
	return f.stream, nil
}

type fakeDeepProtocol struct {
	*fakeProtocol
}

func (f *fakeDeepProtocol) DeepHook(_ context.Context, _ engine.ModelHandle, request engine.DeepHookRequest) (engine.DeepHookResult, error) {
	f.mu.Lock()
	f.deepRequest = request
	f.mu.Unlock()
	if f.err != nil {
		return engine.DeepHookResult{}, f.err
	}
	return f.deepResult, nil
}

func newAdapter(t *testing.T, protocol llamacpp.Protocol, configure func(*llamacpp.Config)) *llamacpp.Adapter {
	t.Helper()
	config := llamacpp.Config{
		ModelID: "llama-test", Version: "1.0", Hash: "sha256:llama", ModelPath: "/models/test.gguf",
		ContextWindow: 4096, MaxInputTokens: 4096,
		ResourceEnvelope:  []engine.ResourceBudget{{Kind: engine.ResourceMemory, Unit: "bytes", Limit: 1 << 30, Priority: 1}},
		License:           engine.LicenseInfo{SPDX: "MIT"},
		SupportsStreaming: true, SupportsTokenization: true, SupportsChatTemplate: true,
		Protocol: protocol, Clock: func() time.Time { return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC) },
		Environment: "test",
	}
	if configure != nil {
		configure(&config)
	}
	adapter, err := llamacpp.New(config)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	return adapter
}

func loadWarm(t *testing.T, adapter *llamacpp.Adapter, descriptor engine.ModelDescriptor) engine.ModelHandle {
	t.Helper()
	loaded, err := adapter.Load(t.Context(), engine.LoadRequest{Model: descriptor, ResourceLimits: descriptor.ResourceEnvelope})
	if err != nil {
		t.Fatalf("Load() = %v", err)
	}
	if err := adapter.WarmUp(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUp() = %v", err)
	}
	return loaded.Handle
}

func TestLlamaCppAdapterLifecycleCapabilitiesScopingAndErrors(t *testing.T) {
	protocol := &fakeProtocol{
		response: llamacpp.CompletionResponse{
			Output: "answer", FinishReason: engine.FinishReasonStop,
			Usage: engine.Usage{InputTokens: 3, OutputTokens: 4, TotalTokens: 7},
			Model: "llama-test",
		},
		health:   engine.HealthReady,
		usage:    []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 512}},
		devices:  []engine.DeviceInfo{{ID: "gpu0", Name: "GPU 0", Kind: "gpu"}},
		tokenize: engine.TokenizeResult{Tokens: []engine.Token{{ID: 1, Text: "hi"}}},
		template: engine.TemplateResult{Text: "user: hi"},
	}
	adapter := newAdapter(t, protocol, func(c *llamacpp.Config) { c.SessionScopedPromptCache = true })
	descriptor := adapter.Descriptor()
	if descriptor.Profile != engine.ProfileOpenDeep || descriptor.Format != "gguf" ||
		descriptor.Caches.PromptPrefix != engine.CacheScopeSession || descriptor.Caches.KVCache != engine.CacheScopeSession {
		t.Fatalf("descriptor = %+v", descriptor)
	}
	handle := loadWarm(t, adapter, descriptor)
	if len(protocol.loadRequest.ResourceLimits) != 1 || protocol.loadRequest.Model.ID != descriptor.ID {
		t.Fatalf("Load request = %+v", protocol.loadRequest)
	}
	if health, err := adapter.Health(t.Context(), handle); err != nil || health.Status != engine.HealthReady {
		t.Fatalf("Health() = %+v, %v", health, err)
	}
	report, err := adapter.Resources(t.Context(), handle)
	if err != nil || len(report.Usage) != 1 || len(report.Devices) != 1 {
		t.Fatalf("Resources() = %+v, %v", report, err)
	}
	probe, err := adapter.Probe(t.Context(), engine.ProbeRequest{ModelHandle: handle, Name: "streaming", Kind: engine.CapabilityStreaming})
	if err != nil || probe.Effective != engine.AvailabilityAvailable {
		t.Fatalf("Probe(streaming) = %+v, %v", probe, err)
	}
	deepProbe, err := adapter.Probe(t.Context(), engine.ProbeRequest{ModelHandle: handle, Name: string(engine.DeepHookSteering), Kind: engine.CapabilitySteering, HookKind: engine.DeepHookSteering})
	if err != nil || deepProbe.Effective != engine.AvailabilityUnavailable || deepProbe.Reason == "" {
		t.Fatalf("Probe(steering) = %+v, %v", deepProbe, err)
	}
	if tokenized, err := adapter.Tokenize(t.Context(), engine.TokenizeRequest{ModelHandle: handle, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hi"}}}}); err != nil || len(tokenized.Tokens) != 1 {
		t.Fatalf("Tokenize() = %+v, %v", tokenized, err)
	}
	templated, err := adapter.ApplyChatTemplate(t.Context(), engine.TemplateRequest{ModelHandle: handle, Messages: []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hi"}}}}})
	if err != nil || templated.Text != "user: hi" || templated.Template.Name == "" {
		t.Fatalf("ApplyChatTemplate() = %+v, %v", templated, err)
	}

	// Session/cache scoping: distinct session/scope keys, disabled cache requested.
	reqA := engine.GenerateRequest{
		RequestID: "req-a", ModelHandle: handle,
		Session: engine.SessionContext{SessionID: "s1", TurnID: "t1", MemoryScope: "scope"},
		Context: []engine.Message{{Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "role"}}}},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}},
		Config:  engine.GenerationConfig{Temperature: 0.2, TopP: 0.9, TopK: 4, MaxTokens: 16, Seed: new(int64(9))},
		Cache:   engine.CacheRequest{PromptCache: engine.PromptCacheSession},
	}
	result, err := adapter.Generate(t.Context(), reqA)
	if err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if result.Output != "answer" || result.Stats.Usage.TotalTokens != 7 || result.Stats.Cache.PromptCacheScope != engine.CacheScopeSession || result.Stats.Applied.Seed == nil || *result.Stats.Applied.Seed != 9 {
		t.Fatalf("Generate() result = %+v", result)
	}
	if !protocol.lastComplete.CacheEnabled || protocol.lastComplete.CacheScope != engine.CacheScopeSession || protocol.lastComplete.CacheKey == "" {
		t.Fatalf("CompletionRequest cache = %+v", protocol.lastComplete)
	}
	keyA := protocol.lastComplete.CacheKey
	reqB := reqA
	reqB.RequestID = "req-b"
	reqB.Session.SessionID = "s2"
	if _, err := adapter.Generate(t.Context(), reqB); err != nil {
		t.Fatalf("Generate(b) = %v", err)
	}
	if keyB := protocol.lastComplete.CacheKey; keyB == keyA || protocol.lastComplete.SessionKey != "5:scope:s2" {
		t.Fatalf("session keys not isolated: a=%q b=%q session=%q", keyA, keyB, protocol.lastComplete.SessionKey)
	}
	reqDisabled := reqA
	reqDisabled.RequestID = "req-disabled"
	reqDisabled.Cache.PromptCache = engine.PromptCacheDisabled
	if _, err := adapter.Generate(t.Context(), reqDisabled); err != nil {
		t.Fatalf("Generate(disabled) = %v", err)
	}
	if protocol.lastComplete.CacheEnabled || protocol.lastComplete.CacheScope != engine.CacheScopeDisabled {
		t.Fatalf("disabled cache request = %+v", protocol.lastComplete)
	}

	// Version drift fails closed.
	protocol.response.ModelVersion = "2.0"
	if _, err := adapter.Generate(t.Context(), reqA); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("Generate(version drift) = %v", err)
	}
	protocol.response.ModelVersion = ""

	// Plain upstream errors are sanitized without unattributed log text.
	protocol.err = errors.New("shared runner log line: key=secret")
	if _, err := adapter.Generate(t.Context(), reqA); err == nil || !engine.HasCode(err, engine.CodeUnavailable) ||
		strings.Contains(err.Error(), "shared runner log") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("Generate(plain error) = %v", err)
	}
	protocol.err = nil

	// Cancel aborts active call context.
	protocol.block = make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := adapter.Generate(t.Context(), reqA)
		done <- err
	}()
	deadline := time.Now().Add(time.Second)
	for {
		if err := adapter.Cancel(t.Context(), engine.CancelRequest{RequestID: reqA.RequestID, ModelHandle: handle}); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("Cancel() never saw active request: %v", err)
		}
		time.Sleep(time.Millisecond)
	}
	if err := <-done; !engine.HasCode(err, engine.CodeCanceled) || !protocol.canceled {
		t.Fatalf("Generate(canceled) = %v canceled=%t", err, protocol.canceled)
	}
	protocol.block = nil

	// Streaming/cancel/usage.
	stream, err := adapter.Stream(t.Context(), reqA)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	frame, err := stream.Next()
	if err != nil || frame.Kind != engine.StreamFrameDelta || frame.TextDelta != "hello " {
		t.Fatalf("Stream.Next(1) = %+v, %v", frame, err)
	}
	terminal, err := stream.Next()
	if err != nil || terminal.Kind != engine.StreamFrameTerminal || terminal.Stats == nil || terminal.Stats.Usage.TotalTokens != 5 {
		t.Fatalf("Stream.Next(terminal) = %+v, %v", terminal, err)
	}
	if _, err := stream.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Stream.Next(EOF) = %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("Stream.Close() = %v", err)
	}

	// Capability honesty and validation.
	open := descriptor
	open.Profile = engine.ProfileClosedShallow
	if err := adapter.Validate(t.Context(), open); err == nil {
		t.Fatal("closed profile accepted for llama.cpp open adapter")
	}
	deepAvailable := descriptor
	deepAvailable.Capabilities = append(deepAvailable.Capabilities, engine.Capability{
		Name: "extra_steer", Kind: engine.CapabilitySteering, HookKind: engine.DeepHookSteering, Declared: engine.AvailabilityAvailable,
	})
	if err := adapter.Validate(t.Context(), deepAvailable); err == nil {
		t.Fatal("unconfigured deep capability accepted")
	}
	if err := adapter.Unload(t.Context(), handle); err != nil || !protocol.unloaded {
		t.Fatalf("Unload() = %v unloaded=%t", err, protocol.unloaded)
	}
	if err := adapter.Shutdown(t.Context()); err != nil || !protocol.shutdown {
		t.Fatalf("Shutdown() = %v shutdown=%t", err, protocol.shutdown)
	}
	if _, err := adapter.Tokenize(t.Context(), engine.TokenizeRequest{ModelHandle: handle, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}}); !engine.HasCode(err, engine.CodeNotFound) && !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("Tokenize(unloaded/unavailable) = %v", err)
	}
}

func TestLlamaCppDeepHookBoundaryAndCapabilityGating(t *testing.T) {
	protocol := &fakeDeepProtocol{fakeProtocol: &fakeProtocol{
		health: engine.HealthReady,
		deepResult: engine.DeepHookResult{
			Kind: engine.DeepHookSteering,
			Metadata: engine.DeepHookMetadata{
				Shape: []int{1}, DType: "float32", Units: "raw", Scale: "raw",
				Layer: "0", SessionID: "s1", TurnID: "t1",
				Provenance: engine.Provenance{Source: "test"}, Confidence: 0.9,
				Validation: "ok",
			},
			Values: []float64{0.1},
		},
	}}
	noDeep := newAdapter(t, protocol, nil)
	descriptor := noDeep.Descriptor()
	handle := loadWarm(t, noDeep, descriptor)
	if _, err := noDeep.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: handle, Session: engine.SessionContext{SessionID: "s1", TurnID: "t1", MemoryScope: "scope"},
		Kind: engine.DeepHookSteering, Operation: engine.DeepHookInspect,
	}); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("DeepHook(unconfigured) = %v, want unavailable", err)
	}

	withDeep := newAdapter(t, protocol, func(c *llamacpp.Config) {
		c.DeepHooks = []engine.DeepHookKind{engine.DeepHookSteering}
	})
	withHandle := loadWarm(t, withDeep, withDeep.Descriptor())
	result, err := withDeep.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: withHandle, Session: engine.SessionContext{SessionID: "s1", TurnID: "t1", MemoryScope: "scope"},
		Kind: engine.DeepHookSteering, Operation: engine.DeepHookInspect,
	})
	if err != nil || result.Kind != engine.DeepHookSteering {
		t.Fatalf("DeepHook(configured) = %+v, %v", result, err)
	}
	if protocol.deepRequest.Kind != engine.DeepHookSteering {
		t.Fatalf("deep request = %+v", protocol.deepRequest)
	}
	// Configuration requesting a deep hook without bridge support fails closed.
	if _, err := llamacpp.New(llamacpp.Config{
		ModelID: "m", Version: "1", Hash: "h",
		Protocol: &fakeProtocol{}, DeepHooks: []engine.DeepHookKind{engine.DeepHookSteering},
	}); err == nil {
		t.Fatal("deep hook config without DeepHookBridge accepted")
	}
	// Missing/bad deep hook metadata is rejected.
	protocol.deepResult.Metadata.SessionID = "wrong"
	if _, err := withDeep.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: withHandle, Session: engine.SessionContext{SessionID: "s1", TurnID: "t1", MemoryScope: "scope"},
		Kind: engine.DeepHookSteering, Operation: engine.DeepHookInspect,
	}); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("DeepHook(session mismatch) = %v, want malformed", err)
	}
}

func TestLlamaCppLaunchArgsEnvironmentAndLoopbackValidation(t *testing.T) {
	args, err := llamacpp.BuildArgs(llamacpp.LaunchConfig{
		BinaryPath: "/bin/llama-server", ModelPath: "/models/m.gguf", Port: 8080,
	})
	if err != nil {
		t.Fatalf("BuildArgs() = %v", err)
	}
	joined := strings.Join(args, " ")
	for _, required := range []string{"--model /models/m.gguf", "--host 127.0.0.1", "--port 8080", "--offline", "--no-webui"} {
		if !strings.Contains(joined, required) {
			t.Fatalf("args missing %q: %v", required, args)
		}
	}
	if strings.Contains(joined, "-ngl") || strings.Contains(joined, " -t ") {
		t.Fatalf("args injected -ngl/-t by default: %v", args)
	}
	gpu, threads, ctxSize, batch, parallel := 0, 2, 4096, 512, 1
	args, err = llamacpp.BuildArgs(llamacpp.LaunchConfig{
		BinaryPath: "/bin/llama-server", ModelPath: "/models/m.gguf", Port: 8081,
		GPULayers: &gpu, Threads: &threads, ContextSize: &ctxSize, BatchSize: &batch, ParallelSlots: &parallel,
	})
	if err != nil {
		t.Fatalf("BuildArgs(explicit) = %v", err)
	}
	joined = strings.Join(args, " ")
	for _, required := range []string{"-ngl 0", "-t 2", "--ctx-size 4096", "--batch-size 512", "--parallel 1"} {
		if !strings.Contains(joined, required) {
			t.Fatalf("explicit args missing %q: %v", required, args)
		}
	}
	if _, err := llamacpp.BuildArgs(llamacpp.LaunchConfig{
		BinaryPath: "/bin/llama-server", ModelPath: "/m.gguf", Host: "192.0.2.10", Port: 8080,
	}); err == nil {
		t.Fatal("non-loopback launch host accepted")
	}
	if _, err := llamacpp.BuildArgs(llamacpp.LaunchConfig{BinaryPath: "/bin/llama-server", ModelPath: "/m.gguf", Port: 0}); err == nil {
		t.Fatal("invalid port accepted")
	}
	env := llamacpp.MinimalEnvironment([]string{"LANG", "PATH"}, []string{
		"PATH=/bin", "HOME=/home/secret", "LANG=C", "API_KEY=leak",
	})
	if strings.Join(env, ",") != "LANG=C,PATH=/bin" {
		t.Fatalf("MinimalEnvironment() = %v", env)
	}
	cmd, err := llamacpp.Command(t.Context(), llamacpp.LaunchConfig{
		BinaryPath: "/bin/llama-server", ModelPath: "/models/m.gguf", Port: 8080, EnvAllowlist: []string{"PATH"},
	})
	if err != nil {
		t.Fatalf("Command() = %v", err)
	}
	for _, entry := range cmd.Env {
		if strings.HasPrefix(entry, "HOME=") || strings.HasPrefix(entry, "API_KEY=") {
			t.Fatalf("Command env inherited host variable: %v", cmd.Env)
		}
	}
	if _, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{BaseURL: "http://192.0.2.10:8080"}); err == nil {
		t.Fatal("non-loopback HTTP base URL accepted")
	}
	if _, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{BaseURL: "http://user:pass@127.0.0.1:8080"}); err == nil {
		t.Fatal("userinfo HTTP base URL accepted")
	}
	_ = os.Getenv("QUAY_LLAMACPP_TEST_BASE_URL")
}

func TestLlamaCppTwoHandleUnloadNonTextAndTerminalText(t *testing.T) {
	protocol := &fakeProtocol{
		health: engine.HealthReady,
		response: llamacpp.CompletionResponse{
			Output: "ok", FinishReason: engine.FinishReasonStop,
			Usage: engine.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2}, Model: "llama-test",
		},
		stream: &fakeStream{chunks: []llamacpp.CompletionChunk{
			{Text: "final", Done: true, FinishReason: engine.FinishReasonStop, Usage: engine.Usage{InputTokens: 1, OutputTokens: 1}, Model: "llama-test"},
		}},
	}
	adapter := newAdapter(t, protocol, nil)
	descriptor := adapter.Descriptor()
	h1 := loadWarm(t, adapter, descriptor)
	h2 := loadWarm(t, adapter, descriptor)
	protocol.block = make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := adapter.Generate(t.Context(), engine.GenerateRequest{
			RequestID: "req-h2", ModelHandle: h2,
			Session: engine.SessionContext{SessionID: "s", TurnID: "t", MemoryScope: "scope"},
			Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}},
		})
		done <- err
	}()
	if err := adapter.Unload(t.Context(), h1); err != nil {
		t.Fatalf("Unload(h1) = %v", err)
	}
	close(protocol.block)
	if err := <-done; err != nil {
		t.Fatalf("Generate(h2 after h1 unload) = %v", err)
	}
	if _, err := adapter.Generate(t.Context(), engine.GenerateRequest{
		RequestID: "req-nontext", ModelHandle: h2,
		Session: engine.SessionContext{SessionID: "s", MemoryScope: "scope"},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityImage, Name: "img", Data: []byte("x")}}},
	}); !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("Generate(non-text) = %v, want unsupported", err)
	}
	stream, err := adapter.Stream(t.Context(), engine.GenerateRequest{
		RequestID: "req-terminal-text", ModelHandle: h2,
		Session: engine.SessionContext{SessionID: "s", TurnID: "t", MemoryScope: "scope"},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}},
	})
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	delta, err := stream.Next()
	if err != nil || delta.Kind != engine.StreamFrameDelta || delta.TextDelta != "final" || delta.Token != nil {
		t.Fatalf("Stream.Next(delta) = %+v, %v", delta, err)
	}
	terminal, err := stream.Next()
	if err != nil || terminal.Kind != engine.StreamFrameTerminal {
		t.Fatalf("Stream.Next(terminal) = %+v, %v", terminal, err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("Stream.Close() = %v", err)
	}
}

func TestLlamaCppCacheReceiptRequiredAndHTTPProtocolRefusesSessionCache(t *testing.T) {
	protocol := &fakeProtocol{
		health: engine.HealthReady,
		response: llamacpp.CompletionResponse{
			Output: "answer", FinishReason: engine.FinishReasonStop,
			Usage: engine.Usage{InputTokens: 2, OutputTokens: 3, TotalTokens: 5}, Model: "llama-test",
		},
	}
	adapter := newAdapter(t, protocol, func(c *llamacpp.Config) { c.SessionScopedPromptCache = true })
	handle := loadWarm(t, adapter, adapter.Descriptor())
	request := engine.GenerateRequest{
		RequestID: "req-receipt", ModelHandle: handle,
		Session: engine.SessionContext{SessionID: "s1", TurnID: "t1", MemoryScope: "scope"},
		Context: []engine.Message{{Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "role"}}}},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}},
		Cache:   engine.CacheRequest{PromptCache: engine.PromptCacheSession},
	}
	result, err := adapter.Generate(t.Context(), request)
	if err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if !result.Stats.Cache.PromptCacheEnforced || result.Stats.Cache.PromptCachePartition == "" ||
		result.Stats.Applied.PromptCacheScope != engine.CacheScopeSession {
		t.Fatalf("cache receipt = %+v applied=%q", result.Stats.Cache, result.Stats.Applied.PromptCacheScope)
	}
	protocol.omitCacheReceipt = true
	if _, err := adapter.Generate(t.Context(), request); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("Generate(missing receipt) = %v, want malformed", err)
	}
	stream, err := adapter.Stream(t.Context(), request)
	if err != nil {
		t.Fatalf("Stream(missing receipt) setup = %v", err)
	}
	for {
		_, nextErr := stream.Next()
		if nextErr == nil {
			continue
		}
		if !engine.HasCode(nextErr, engine.CodeMalformedOutput) {
			t.Fatalf("Stream(missing receipt) = %v, want malformed", nextErr)
		}
		break
	}
	_ = stream.Close()
	// A forged/unrelated partition identity is not accepted as proof.
	protocol.response.Cache = engine.CacheReport{
		PromptCacheScope: engine.CacheScopeSession, PromptCacheEnforced: true, PromptCachePartition: "unrelated-partition",
	}
	if _, err := adapter.Generate(t.Context(), request); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("Generate(wrong partition) = %v, want malformed", err)
	}
	protocol.response.Cache = engine.CacheReport{}
	protocol.omitCacheReceipt = false

	// Disabled adapter configuration reports the true reason, not "by request".
	disabledAdapter := newAdapter(t, protocol, nil)
	disabledHandle := loadWarm(t, disabledAdapter, disabledAdapter.Descriptor())
	disabledReq := request
	disabledReq.ModelHandle = disabledHandle
	disabledReq.RequestID = "req-config-disabled"
	disabledResult, err := disabledAdapter.Generate(t.Context(), disabledReq)
	if err != nil {
		t.Fatalf("Generate(config disabled) = %v", err)
	}
	if disabledResult.Stats.Cache.PromptCacheScope != engine.CacheScopeDisabled ||
		!strings.Contains(disabledResult.Stats.Cache.PromptCacheReason, "configuration") {
		t.Fatalf("config-disabled cache report = %+v", disabledResult.Stats.Cache)
	}

	httpProtocol, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{BaseURL: "http://127.0.0.1:8080", Model: "llama-test"})
	if err != nil {
		t.Fatalf("NewHTTPProtocol() = %v", err)
	}
	if _, err := llamacpp.New(llamacpp.Config{
		ModelID: "llama-test", Version: "1.0", Hash: "sha256:llama",
		SessionScopedPromptCache: true, Protocol: httpProtocol,
	}); err == nil {
		t.Fatal("SessionScopedPromptCache accepted for HTTPProtocol without a partition transport")
	}
}

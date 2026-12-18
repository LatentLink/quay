package closedprovider_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/closedprovider"
	"github.com/LatentLink/quay/engine"
)

type fakeStream struct {
	chunks []closedprovider.Chunk
	index  int
	closed bool
}

func (s *fakeStream) Recv() (closedprovider.Chunk, error) {
	if s.index >= len(s.chunks) {
		return closedprovider.Chunk{}, io.EOF
	}
	chunk := s.chunks[s.index]
	s.index++
	return chunk, nil
}

func (s *fakeStream) Close() error { s.closed = true; return nil }

type fakeClient struct {
	lastRequest  closedprovider.Request
	response     closedprovider.Response
	err          error
	stream       *fakeStream
	health       engine.HealthStatus
	healthErr    error
	usage        []engine.ResourceUsage
	devices      []engine.DeviceInfo
	resourcesErr error
	canceled     bool
	block        chan struct{}
}

func (f *fakeClient) Generate(ctx context.Context, request closedprovider.Request) (closedprovider.Response, error) {
	f.lastRequest = request
	if f.block != nil {
		select {
		case <-ctx.Done():
			f.canceled = true
			return closedprovider.Response{}, ctx.Err()
		case <-f.block:
		}
	}
	if f.err != nil {
		return closedprovider.Response{}, f.err
	}
	return f.response, nil
}

func (f *fakeClient) Stream(_ context.Context, request closedprovider.Request) (closedprovider.Stream, error) {
	f.lastRequest = request
	if f.err != nil {
		return nil, f.err
	}
	if f.stream == nil {
		f.stream = &fakeStream{chunks: []closedprovider.Chunk{
			{Text: "hello ", ModelVersion: "2026-01"}, {Text: "world", ModelVersion: "2026-01"},
			{Done: true, FinishReason: engine.FinishReasonStop, Usage: engine.Usage{InputTokens: 2, OutputTokens: 2}, ModelVersion: "2026-01"},
		}}
	}
	return f.stream, nil
}

func (f *fakeClient) Health(context.Context) (engine.HealthStatus, string, error) {
	return f.health, "", f.healthErr
}

func (f *fakeClient) Resources(context.Context) ([]engine.ResourceUsage, []engine.DeviceInfo, error) {
	return f.usage, f.devices, f.resourcesErr
}

type generateOnly struct{}

func (generateOnly) Generate(_ context.Context, _ closedprovider.Request) (closedprovider.Response, error) {
	return closedprovider.Response{Output: "ok"}, nil
}

func newAdapter(t *testing.T, client closedprovider.Generator, streaming bool) *closedprovider.Adapter {
	t.Helper()
	clock := func() time.Time { return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC) }
	adapter, err := closedprovider.New(closedprovider.Config{
		ModelID: "closed-model", Version: "2026-01", Hash: "sha256:closed",
		ContextWindow: 8192, MaxInputTokens: 8192,
		ResourceEnvelope:  []engine.ResourceBudget{{Kind: engine.ResourceMemory, Unit: "bytes", Limit: 1024, Priority: 1}},
		Deprecation:       engine.DeprecationInfo{Deprecated: true, Message: "superseded", Replacement: "closed-model-next"},
		License:           engine.LicenseInfo{SPDX: "proprietary", Name: "Provider terms"},
		Provenance:        engine.Provenance{Source: "provider", Version: "2026-01"},
		Determinism:       engine.DeterminismInfo{SeedSupported: true, Precision: "provider-declared"},
		SupportsStreaming: streaming,
		Client:            client, Clock: clock,
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	return adapter
}

func loadWarm(t *testing.T, adapter *closedprovider.Adapter) engine.ModelHandle {
	t.Helper()
	descriptor := adapter.Descriptor()
	loaded, err := adapter.Load(t.Context(), engine.LoadRequest{Model: descriptor, ResourceLimits: descriptor.ResourceEnvelope})
	if err != nil {
		t.Fatalf("Load() = %v", err)
	}
	if err := adapter.WarmUp(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUp() = %v", err)
	}
	return loaded.Handle
}

func TestClosedProviderHonestyLifecycleGenerateAndErrors(t *testing.T) {
	client := &fakeClient{
		response: closedprovider.Response{
			Output: "answer", FinishReason: engine.FinishReasonStop,
			Usage: engine.Usage{InputTokens: 3, OutputTokens: 4, TotalTokens: 7}, ModelVersion: "2026-01",
		},
		health:  engine.HealthReady,
		usage:   []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 100}},
		devices: []engine.DeviceInfo{{ID: "provider", Name: "Remote", Kind: "provider"}},
	}
	adapter := newAdapter(t, client, false)
	if _, ok := any(adapter).(engine.DeepHookProvider); ok {
		t.Fatal("closed provider adapter implements DeepHookProvider")
	}
	descriptor := adapter.Descriptor()
	if descriptor.Profile != engine.ProfileClosedShallow || !descriptor.Deprecation.Deprecated ||
		descriptor.License.SPDX != "proprietary" || descriptor.Caches.KVCache != engine.CacheScopeDisabled {
		t.Fatalf("descriptor = %+v", descriptor)
	}
	for _, capability := range descriptor.Capabilities {
		if capability.Kind.IsDeep() && capability.Declared != engine.AvailabilityUnavailable {
			t.Fatalf("deep capability over-claimed: %+v", capability)
		}
	}
	handle := loadWarm(t, adapter)
	if health, err := adapter.Health(t.Context(), handle); err != nil || health.Status != engine.HealthReady {
		t.Fatalf("Health() = %+v, %v", health, err)
	}
	report, err := adapter.Resources(t.Context(), handle)
	if err != nil || len(report.Usage) != 1 || len(report.Devices) != 1 {
		t.Fatalf("Resources() = %+v, %v", report, err)
	}
	probe, err := adapter.Probe(t.Context(), engine.ProbeRequest{ModelHandle: handle, Name: "logits", Kind: engine.CapabilityLogits, HookKind: engine.DeepHookLogits})
	if err != nil || probe.Effective != engine.AvailabilityUnavailable || probe.Reason == "" {
		t.Fatalf("Probe(deep) = %+v, %v", probe, err)
	}
	if _, err := adapter.Probe(t.Context(), engine.ProbeRequest{ModelHandle: handle, Name: "missing", Kind: engine.CapabilityGeneration}); !engine.HasCode(err, engine.CodeUndeclaredCapability) {
		t.Fatalf("Probe(undeclared) = %v", err)
	}
	if _, err := adapter.Tokenize(t.Context(), engine.TokenizeRequest{ModelHandle: handle, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}}); !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("Tokenize() = %v", err)
	}
	if _, err := adapter.ApplyChatTemplate(t.Context(), engine.TemplateRequest{ModelHandle: handle, Messages: []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}}}); !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("ApplyChatTemplate() = %v", err)
	}
	request := engine.GenerateRequest{
		RequestID: "req-1", ModelHandle: handle,
		Session: engine.SessionContext{SessionID: "s1", TurnID: "t1", MemoryScope: "scope"},
		Context: []engine.Message{{Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "role"}}}},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}},
		Config:  engine.GenerationConfig{Temperature: 0.2, TopP: 0.9, TopK: 4, MaxTokens: 16, Seed: new(int64(42))},
	}
	result, err := adapter.Generate(t.Context(), request)
	if err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if result.Output != "answer" || result.Stats.Usage.TotalTokens != 7 || result.Stats.Applied.ModelVersion != "2026-01" ||
		result.Stats.Cache.PromptCacheScope != engine.CacheScopeDisabled || result.Stats.Applied.Seed == nil || *result.Stats.Applied.Seed != 42 {
		t.Fatalf("Generate() result = %+v", result)
	}
	if len(client.lastRequest.Messages) != 2 || client.lastRequest.Messages[1].Role != "user" || client.lastRequest.Messages[1].Content != "hello" {
		t.Fatalf("provider request = %+v", client.lastRequest)
	}

	// Provider model version drift fails closed.
	client.response.ModelVersion = "2027-01"
	if _, err := adapter.Generate(t.Context(), request); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("Generate(version drift) = %v, want malformed", err)
	}
	client.response.ModelVersion = "2026-01"

	// Structured/rate-limit/plain error mapping.
	client.err = engine.NewError(engine.ErrOOM, engine.CodeOOM, "provider", "oom")
	if _, err := adapter.Generate(t.Context(), engine.GenerateRequest{RequestID: "req-oom", ModelHandle: handle, Session: request.Session, Input: request.Input}); !engine.HasCode(err, engine.CodeOOM) {
		t.Fatalf("Generate(OOM) = %v, want OOM", err)
	}
	client.err = engine.NewError(engine.ErrCapacity, engine.CodeCapacity, "provider", "rate limit exceeded")
	if _, err := adapter.Generate(t.Context(), engine.GenerateRequest{RequestID: "req-rate", ModelHandle: handle, Session: request.Session, Input: request.Input}); !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("Generate(rate limit) = %v, want capacity", err)
	}
	client.err = nil

	// Cancel aborts an active provider Generate.
	client.block = make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := adapter.Generate(t.Context(), engine.GenerateRequest{RequestID: "req-cancel", ModelHandle: handle, Session: request.Session, Input: request.Input})
		done <- err
	}()
	deadline := time.Now().Add(time.Second)
	for {
		if err := adapter.Cancel(t.Context(), engine.CancelRequest{RequestID: "req-cancel", ModelHandle: handle}); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("Cancel() never saw active request: %v", err)
		}
		time.Sleep(time.Millisecond)
	}
	if err := <-done; !engine.HasCode(err, engine.CodeCanceled) || !client.canceled {
		t.Fatalf("Generate(canceled) = %v canceled=%t", err, client.canceled)
	}
	client.block = nil

	// Streaming and terminal usage.
	streamAdapter := newAdapter(t, client, true)
	streamHandle := loadWarm(t, streamAdapter)
	stream, err := streamAdapter.Stream(t.Context(), engine.GenerateRequest{RequestID: "req-stream", ModelHandle: streamHandle, Session: request.Session, Input: request.Input})
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	frame, err := stream.Next()
	if err != nil || frame.Kind != engine.StreamFrameDelta || frame.TextDelta != "hello " {
		t.Fatalf("Stream.Next(1) = %+v, %v", frame, err)
	}
	if _, err := stream.Next(); err != nil {
		t.Fatalf("Stream.Next(2) = %v", err)
	}
	terminal, err := stream.Next()
	if err != nil || terminal.Kind != engine.StreamFrameTerminal || terminal.Stats == nil || terminal.Stats.Usage.TotalTokens != 4 {
		t.Fatalf("Stream.Next(terminal) = %+v, %v", terminal, err)
	}
	if _, err := stream.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Stream.Next(EOF) = %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("Stream.Close() = %v", err)
	}

	// Validation honesty: wrong profile/deep claim/identity mismatch/stream misconfig.
	wrongProfile := descriptor
	wrongProfile.Profile = engine.ProfileOpenDeep
	if err := adapter.Validate(t.Context(), wrongProfile); err == nil {
		t.Fatal("open profile accepted for closed provider")
	}
	deepAvailable := descriptor
	deepAvailable.Capabilities = append(deepAvailable.Capabilities, engine.Capability{
		Name: "extra_logits", Kind: engine.CapabilityLogits, HookKind: engine.DeepHookLogits, Declared: engine.AvailabilityAvailable,
	})
	if err := adapter.Validate(t.Context(), deepAvailable); err == nil {
		t.Fatal("deep available capability accepted for closed provider")
	}
	if _, err := adapter.Load(t.Context(), engine.LoadRequest{
		Model: descriptor, ResourceLimits: descriptor.ResourceEnvelope, DeviceAssignment: []string{"gpu0"},
	}); !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("Load(device assignment) = %v, want unsupported", err)
	}
	if _, err := closedprovider.New(closedprovider.Config{
		ModelID: "m", Version: "1", Hash: "h", Client: generateOnly{}, SupportsStreaming: true,
	}); err == nil {
		t.Fatal("streaming config with non-streamer client accepted")
	}
	if _, err := closedprovider.New(closedprovider.Config{ModelID: "m", Version: "1", Hash: "h"}); err == nil {
		t.Fatal("nil client accepted")
	}
	// Client without ResourceReporter returns an empty-valid baseline report
	// (usage unknown, not a fabricated zero).
	baselineAdapter := newAdapter(t, generateOnly{}, false)
	baselineHandle := loadWarm(t, baselineAdapter)
	baselineReport, err := baselineAdapter.Resources(t.Context(), baselineHandle)
	if err != nil || len(baselineReport.Usage) != 0 || len(baselineReport.Devices) != 0 {
		t.Fatalf("Resources(no reporter) = %+v, %v", baselineReport, err)
	}
	// Health failure and invalid resource usage map explicitly.
	client.health = engine.HealthDegraded
	client.healthErr = errors.New("provider unavailable")
	if _, err := adapter.Health(t.Context(), handle); err == nil || strings.Contains(err.Error(), "untrusted log") {
		t.Fatalf("Health(failure) = %v", err)
	}
	client.usage = []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: -1}}
	if _, err := adapter.Resources(t.Context(), handle); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("Resources(negative) = %v, want malformed", err)
	}
	if err := adapter.Unload(t.Context(), handle); err != nil {
		t.Fatalf("Unload() = %v", err)
	}
	if err := adapter.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
}

func TestClosedProviderTwoHandleUnloadNonTextAndPlainErrorSanitization(t *testing.T) {
	client := &fakeClient{
		response: closedprovider.Response{
			Output: "ok", FinishReason: engine.FinishReasonStop,
			Usage: engine.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2}, ModelVersion: "2026-01",
		},
	}
	adapter := newAdapter(t, client, false)
	descriptor := adapter.Descriptor()
	h1, err := adapter.Load(t.Context(), engine.LoadRequest{Model: descriptor, ResourceLimits: descriptor.ResourceEnvelope})
	if err != nil {
		t.Fatalf("Load(h1) = %v", err)
	}
	h2, err := adapter.Load(t.Context(), engine.LoadRequest{Model: descriptor, ResourceLimits: descriptor.ResourceEnvelope})
	if err != nil {
		t.Fatalf("Load(h2) = %v", err)
	}
	for _, h := range []engine.ModelHandle{h1.Handle, h2.Handle} {
		if err := adapter.WarmUp(t.Context(), h); err != nil {
			t.Fatalf("WarmUp(%s) = %v", h, err)
		}
	}
	client.block = make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := adapter.Generate(t.Context(), engine.GenerateRequest{
			RequestID: "req-h2", ModelHandle: h2.Handle,
			Session: engine.SessionContext{SessionID: "s", TurnID: "t", MemoryScope: "scope"},
			Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}},
		})
		done <- err
	}()
	if err := adapter.Unload(t.Context(), h1.Handle); err != nil {
		t.Fatalf("Unload(h1) = %v", err)
	}
	close(client.block)
	if err := <-done; err != nil {
		t.Fatalf("Generate(h2 after h1 unload) = %v", err)
	}
	if _, err := adapter.Generate(t.Context(), engine.GenerateRequest{
		RequestID: "req-nontext", ModelHandle: h2.Handle,
		Session: engine.SessionContext{SessionID: "s", MemoryScope: "scope"},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityImage, Name: "img", Data: []byte("x")}}},
	}); !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("Generate(non-text) = %v, want unsupported", err)
	}
	client.err = errors.New("provider secret log line")
	if _, err := adapter.Generate(t.Context(), engine.GenerateRequest{
		RequestID: "req-plain", ModelHandle: h2.Handle,
		Session: engine.SessionContext{SessionID: "s", MemoryScope: "scope"},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}},
	}); err == nil || strings.Contains(err.Error(), "provider secret") {
		t.Fatalf("Generate(plain error) leaked provider text: %v", err)
	}
}

func TestClosedProviderErrorMappingCategoriesAndSanitization(t *testing.T) {
	client := &fakeClient{
		response: closedprovider.Response{
			Output: "answer", FinishReason: engine.FinishReasonStop,
			Usage: engine.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2}, ModelVersion: "2026-01",
		},
		health: engine.HealthReady,
	}
	adapter := newAdapter(t, client, false)
	handle := loadWarm(t, adapter)
	request := engine.GenerateRequest{
		RequestID: "req-errors", ModelHandle: handle,
		Session: engine.SessionContext{SessionID: "s", TurnID: "t", MemoryScope: "scope"},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}},
	}
	cases := []struct {
		name      string
		err       error
		kind      engine.ErrorKind
		retryable bool
	}{
		{"rate-limited", closedprovider.ErrRateLimited, engine.ErrCapacity, true},
		{"capacity", closedprovider.ErrCapacity, engine.ErrCapacity, true},
		{"timeout", closedprovider.ErrTimeout, engine.ErrTimeout, true},
		{"auth", closedprovider.ErrAuth, engine.ErrUnavailable, false},
		{"unknown-secret", errors.New("provider raw SECRET text"), engine.ErrInternal, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client.err = tc.err
			_, err := adapter.Generate(t.Context(), request)
			structured, ok := engine.AsError(err)
			if !ok {
				t.Fatalf("Generate() = %v, want structured error", err)
			}
			if structured.Kind != tc.kind || structured.Retryable != tc.retryable {
				t.Fatalf("error kind/retryable = %q/%t, want %q/%t", structured.Kind, structured.Retryable, tc.kind, tc.retryable)
			}
			if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "raw provider") ||
				strings.Contains(err.Error(), "provider raw") {
				t.Fatalf("error leaked raw provider text: %q", err.Error())
			}
		})
	}
	client.err = nil
}

func TestClosedProviderLoadMapsStructuredResourceErrors(t *testing.T) {
	client := &fakeClient{resourcesErr: closedprovider.ErrRateLimited}
	adapter := newAdapter(t, client, false)
	descriptor := adapter.Descriptor()
	_, err := adapter.Load(t.Context(), engine.LoadRequest{Model: descriptor, ResourceLimits: descriptor.ResourceEnvelope})
	structured, ok := engine.AsError(err)
	if !ok || structured.Kind != engine.ErrCapacity || !structured.Retryable {
		t.Fatalf("Load(resource rate limited) = %v, want retryable capacity error", err)
	}
}

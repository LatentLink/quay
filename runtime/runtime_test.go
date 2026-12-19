package runtime_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
)

var fixedTime = time.Unix(1700000000, 0).UTC()

func fixedClock() time.Time { return fixedTime }

func testConfig() runtime.Config {
	return runtime.Config{
		Environment:          "test-env",
		RuntimeVersion:       "test-1",
		ParallelSlots:        2,
		ContextWindowPerSlot: 128,
		TruncationPolicy:     "prefix_keep",
		PromptCacheMode:      engine.PromptCacheSession,
		TrustSignalVerifier:  func(runtime.TrustSignal) error { return nil },
	}
}

func setupHost(t *testing.T, adapter engine.Engine, descriptor engine.ModelDescriptor) (*runtime.Host, engine.ModelHandle) {
	t.Helper()
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	return host, loaded.Handle
}

func setupMockHost(t *testing.T, profile engine.AccessProfile, opts ...mock.Option) (*runtime.Host, *mock.Engine, engine.ModelHandle) {
	t.Helper()
	options := []mock.Option{mock.WithProfile(profile), mock.WithClock(fixedClock), mock.WithEnvironment("test-env")}
	adapter := mock.New(append(options, opts...)...)
	host, handle := setupHost(t, adapter, adapter.Descriptor())
	return host, adapter, handle
}

func makeRequest(handle engine.ModelHandle, requestID engine.RequestID) engine.GenerateRequest {
	return engine.GenerateRequest{
		RequestID:   requestID,
		ModelHandle: handle,
		Session: engine.SessionContext{
			SessionID:    "session-1",
			TurnID:       "turn-1",
			ContextRefs:  []engine.ContextRef{"ctx-1"},
			RoleStateRef: "role-1",
		},
		Context: []engine.Message{{Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "role"}}}},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello world"}}},
		Config: engine.GenerationConfig{
			Temperature: 0.2,
			TopP:        0.9,
			TopK:        4,
			MaxTokens:   16,
			Seed:        new(int64(7)),
		},
		Cache: engine.CacheRequest{PromptCache: engine.PromptCacheSession},
	}
}

func TestEffectiveConfigAndRegistry(t *testing.T) {
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	effective := host.EffectiveConfig()
	if effective.EffectiveContextTokens != 256 {
		t.Fatalf("EffectiveContextTokens = %d, want 256", effective.EffectiveContextTokens)
	}
	if !effective.FixedModels || effective.HiddenLearning || effective.EgressAllowed {
		t.Fatalf("effective safety fields = %+v", effective)
	}
	if effective.TruncationPolicy != "prefix_keep" || effective.PromptCacheMode != engine.PromptCacheSession {
		t.Fatalf("effective config = %+v", effective)
	}
	if _, err := runtime.NewHost(runtime.WithConfig(runtime.Config{ParallelSlots: -1})); err == nil {
		t.Fatal("invalid config accepted")
	}
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock))
	descriptor := adapter.Descriptor()
	if err := host.RegisterModel(t.Context(), adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, descriptor); !engine.HasCode(err, engine.CodeAlreadyExists) {
		t.Fatalf("duplicate RegisterModel() = %v, want already exists", err)
	}
	models := host.Models()
	if len(models) != 1 || models[0].ID != descriptor.ID {
		t.Fatalf("Models() = %+v", models)
	}
}

func TestLifecycleHealthRestartShutdown(t *testing.T) {
	host, _, handle := setupMockHost(t, engine.ProfileOpenDeep)
	if status, ok := host.ModelStatus(handle); !ok || status != runtime.ModelStatusReady {
		t.Fatalf("ModelStatus() = %q, %v, want ready", status, ok)
	}
	modelID, ok := host.ModelIDForHandle(handle)
	if !ok || modelID != engine.ModelID("mock-open-deep") {
		t.Fatalf("ModelIDForHandle() = %q, %v, want mock-open-deep", modelID, ok)
	}
	health, err := host.Health(t.Context(), handle)
	if err != nil || health.Status != engine.HealthReady {
		t.Fatalf("Health() = %+v, %v", health, err)
	}
	resources, err := host.Resources(t.Context(), handle)
	if err != nil {
		t.Fatalf("Resources() = %v", err)
	}
	if err := resources.Validate(); err != nil {
		t.Fatalf("resource report invalid: %v", err)
	}
	restarted, err := host.RestartModel(t.Context(), handle)
	if err != nil {
		t.Fatalf("RestartModel() = %v", err)
	}
	if restarted.Handle == handle {
		t.Fatal("RestartModel() reused old handle")
	}
	if status, ok := host.ModelStatus(restarted.Handle); !ok || status != runtime.ModelStatusReady {
		t.Fatalf("restarted status = %q, %v", status, ok)
	}
	if _, err := host.Health(t.Context(), handle); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("old handle Health() = %v, want not found", err)
	}
	if err := host.UnloadModel(t.Context(), restarted.Handle); err != nil {
		t.Fatalf("UnloadModel() = %v", err)
	}
	if _, err := host.Resources(t.Context(), restarted.Handle); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("unloaded Resources() = %v, want not found", err)
	}
	if err := host.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if _, ok := host.ModelStatus(handle); ok {
		t.Fatal("handle still present after Shutdown")
	}
	if _, ok := host.ModelIDForHandle(handle); ok {
		t.Fatal("ModelIDForHandle still present after Shutdown")
	}
}

func TestGenerateProbeAndDeepHook(t *testing.T) {
	host, _, handle := setupMockHost(t, engine.ProfileOpenDeep)
	result, err := host.Generate(t.Context(), makeRequest(handle, "req-1"))
	if err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if result.Output == "" || result.SessionID != "session-1" || result.TurnID != "turn-1" {
		t.Fatalf("result = %+v", result)
	}
	if err := result.Validate(); err != nil {
		t.Fatalf("result invalid: %v", err)
	}
	probe, err := host.Probe(t.Context(), engine.ProbeRequest{
		ModelHandle: handle,
		Name:        "logits",
	})
	if err != nil {
		t.Fatalf("Probe() = %v", err)
	}
	if probe.Declared != engine.AvailabilityAvailable || probe.Effective != engine.AvailabilityAvailable {
		t.Fatalf("probe = %+v", probe)
	}
	hook, err := host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: handle,
		Session:     engine.SessionContext{SessionID: "session-1", TurnID: "turn-1"},
		Kind:        engine.DeepHookLogits,
	})
	if err != nil {
		t.Fatalf("DeepHook() = %v", err)
	}
	if err := hook.Validate(); err != nil {
		t.Fatalf("hook invalid: %v", err)
	}
	if _, err := host.Probe(t.Context(), engine.ProbeRequest{
		ModelHandle: handle,
		Name:        "undeclared",
		Kind:        engine.CapabilityGeneration,
	}); !engine.HasCode(err, engine.CodeUndeclaredCapability) {
		t.Fatalf("undeclared probe = %v", err)
	}
}

func TestClosedProfileRefusesDeepHooks(t *testing.T) {
	closedAdapter := mock.New(mock.WithProfile(engine.ProfileClosedShallow), mock.WithClock(fixedClock))
	fallback := &testkit.Engine{
		Clock: fixedClock,
		ProbeFn: func(_ context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
			return engine.ProbeResult{
				Name:        request.Name,
				Kind:        request.Kind,
				HookKind:    request.HookKind,
				Declared:    engine.AvailabilityAvailable,
				Effective:   engine.AvailabilityAvailable,
				Evidence:    "fallback prober claims available",
				CheckedAt:   fixedTime,
				Environment: "test-env",
			}, nil
		},
	}
	host, handle := setupHost(t, fallback, closedAdapter.Descriptor())
	probe, err := host.Probe(t.Context(), engine.ProbeRequest{
		ModelHandle: handle,
		Name:        "logits",
	})
	if err != nil {
		t.Fatalf("Probe() = %v", err)
	}
	if probe.Effective != engine.AvailabilityUnavailable || probe.Declared != engine.AvailabilityUnavailable {
		t.Fatalf("closed deep probe = %+v, want unavailable", probe)
	}
	if !strings.Contains(probe.Evidence, "profile guard") || probe.Reason == "" {
		t.Fatalf("closed deep probe evidence = %+v", probe)
	}
	if _, err := host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: handle,
		Session:     engine.SessionContext{SessionID: "session-1"},
		Kind:        engine.DeepHookLogits,
	}); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("closed DeepHook() = %v, want unavailable", err)
	}
}

func TestProbeInferredAndMalformedAdapterResults(t *testing.T) {
	descriptorAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock))
	descriptor := descriptorAdapter.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedClock,
		ProbeFn: func(_ context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
			return engine.ProbeResult{
				Name:        request.Name,
				Kind:        request.Kind,
				HookKind:    request.HookKind,
				Declared:    engine.AvailabilityAvailable,
				Effective:   engine.AvailabilityDegraded,
				Inferred:    true,
				Evidence:    "heuristic template inference",
				Reason:      "live probe degraded",
				CheckedAt:   fixedTime,
				Environment: "test-env",
			}, nil
		},
	}
	host, handle := setupHost(t, scripted, descriptor)
	probe, err := host.Probe(t.Context(), engine.ProbeRequest{
		ModelHandle: handle,
		Name:        "streaming",
	})
	if err != nil {
		t.Fatalf("Probe() = %v", err)
	}
	if !probe.Inferred || probe.Effective != engine.AvailabilityDegraded || probe.Evidence == "" {
		t.Fatalf("inferred probe = %+v", probe)
	}

	invalid := &testkit.Engine{
		Clock: fixedClock,
		ProbeFn: func(_ context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
			return engine.ProbeResult{Name: request.Name, Kind: request.Kind, Declared: engine.AvailabilityAvailable, Effective: engine.AvailabilityAvailable}, nil
		},
	}
	invalidHost, invalidHandle := setupHost(t, invalid, descriptor)
	if _, err := invalidHost.Probe(t.Context(), engine.ProbeRequest{ModelHandle: invalidHandle, Name: "streaming"}); !engine.HasCode(err, engine.CodeInvalidProbeResult) {
		t.Fatalf("invalid probe result error = %v", err)
	}
}

func TestStreamCancelAndContextCancellation(t *testing.T) {
	host, _, handle := setupMockHost(t, engine.ProfileOpenDeep)
	request := makeRequest(handle, "req-stream")
	stream, err := host.Stream(t.Context(), request)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	var deltas []string
	for {
		frame, err := stream.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Next() = %v", err)
		}
		if frame.Kind == engine.StreamFrameDelta {
			deltas = append(deltas, frame.TextDelta)
		}
	}
	if len(deltas) == 0 {
		t.Fatal("no streamed deltas")
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	cancelRequest := makeRequest(handle, "req-cancel")
	cancellable, err := host.Stream(t.Context(), cancelRequest)
	if err != nil {
		t.Fatalf("Stream(cancel) = %v", err)
	}
	if err := host.Cancel(t.Context(), engine.CancelRequest{
		RequestID:   cancelRequest.RequestID,
		ModelHandle: handle,
		SessionID:   cancelRequest.Session.SessionID,
		TurnID:      cancelRequest.Session.TurnID,
	}); err != nil {
		t.Fatalf("Cancel() = %v", err)
	}
	if _, err := cancellable.Next(); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("Next() after Cancel = %v, want canceled", err)
	}
	_ = cancellable.Close()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	streamRequest := makeRequest(handle, "req-canceled")
	if _, err := host.Stream(ctx, streamRequest); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("Stream(canceled ctx) = %v, want canceled", err)
	}
	if _, err := host.Generate(ctx, streamRequest); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("Generate(canceled ctx) = %v, want canceled", err)
	}
}

func TestAdapterFailuresAndResourceValidation(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock))
	descriptor := adapter.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedClock,
		ResourcesFn: func(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
			return engine.ResourceReport{
				Usage:      []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: -1}},
				ObservedAt: fixedTime,
			}, nil
		},
		GenerateFn: func(context.Context, engine.GenerateRequest) (engine.GenerationResult, error) {
			return engine.GenerationResult{}, engine.NewError(engine.ErrOOM, engine.CodeOOM, "generate", "out of memory", engine.WithRetryable(true))
		},
	}
	host, handle := setupHost(t, scripted, descriptor)
	if _, err := host.Resources(t.Context(), handle); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("negative resource report error = %v, want malformed", err)
	}
	if _, err := host.Generate(t.Context(), makeRequest(handle, "req-oom")); !engine.HasCode(err, engine.CodeOOM) {
		t.Fatalf("OOM error = %v, want OOM", err)
	}

	mismatch := &testkit.Engine{
		Clock: fixedClock,
		GenerateFn: func(_ context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
			result := engine.GenerationResult{
				RequestID:    request.RequestID,
				ModelHandle:  request.ModelHandle,
				SessionID:    "wrong-session",
				TurnID:       request.Session.TurnID,
				Output:       "bad",
				FinishReason: engine.FinishReasonStop,
				Stats: engine.GenerationStats{
					Usage: engine.Usage{TotalTokens: 0},
					Cache: engine.CacheReport{PromptCacheScope: engine.CacheScopeSession, PromptCacheEnforced: true, PromptCachePartition: "test-partition"},
					Applied: engine.AppliedGeneration{
						ModelID:          descriptor.ID,
						ModelVersion:     descriptor.Version,
						EngineVersion:    "1",
						PromptCacheScope: engine.CacheScopeSession,
						ContextWindow:    descriptor.ContextWindow,
					},
				},
			}
			return result, nil
		},
	}
	mismatchHost, mismatchHandle := setupHost(t, mismatch, descriptor)
	if _, err := mismatchHost.Generate(t.Context(), makeRequest(mismatchHandle, "req-mismatch")); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("mismatched result error = %v, want malformed", err)
	}
}

func TestWatchdog(t *testing.T) {
	host, _, handle := setupMockHost(t, engine.ProfileOpenDeep)
	ctx, cancel := context.WithCancel(t.Context())
	reports := make(chan engine.HealthReport, 1)
	errs := make(chan error, 1)
	go func() {
		errs <- host.Watchdog(ctx, handle, time.Millisecond, func(report engine.HealthReport) {
			select {
			case reports <- report:
			default:
			}
		})
	}()
	select {
	case report := <-reports:
		if report.Status != engine.HealthReady {
			t.Fatalf("watchdog report = %+v", report)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for watchdog report")
	}
	cancel()
	select {
	case err := <-errs:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("watchdog error = %v, want context canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("watchdog did not stop after cancel")
	}
}

type fakeStream struct {
	frames []engine.StreamFrame
	idx    int
	closed bool
}

func (s *fakeStream) Next() (engine.StreamFrame, error) {
	if s.idx >= len(s.frames) {
		return engine.StreamFrame{}, io.EOF
	}
	frame := s.frames[s.idx]
	s.idx++
	return frame, nil
}

func (s *fakeStream) Close() error {
	s.closed = true
	return nil
}

func TestProbeKindMismatchAndInferredAvailable(t *testing.T) {
	closedAdapter := mock.New(mock.WithProfile(engine.ProfileClosedShallow), mock.WithClock(fixedClock))
	probeCalls := 0
	fallback := &testkit.Engine{
		Clock: fixedClock,
		ProbeFn: func(_ context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
			probeCalls++
			return engine.ProbeResult{
				Name:        request.Name,
				Kind:        request.Kind,
				HookKind:    request.HookKind,
				Declared:    engine.AvailabilityAvailable,
				Effective:   engine.AvailabilityAvailable,
				Evidence:    "fallback prober",
				CheckedAt:   fixedTime,
				Environment: "test-env",
			}, nil
		},
	}
	host, handle := setupHost(t, fallback, closedAdapter.Descriptor())
	_, err := host.Probe(t.Context(), engine.ProbeRequest{
		ModelHandle: handle,
		Name:        "streaming",
		Kind:        engine.CapabilityLogits,
		HookKind:    engine.DeepHookLogits,
	})
	if !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("mismatched probe error = %v, want invalid request", err)
	}
	if probeCalls != 0 {
		t.Fatalf("adapter probe called %d times for mismatched capability", probeCalls)
	}

	inferred := &testkit.Engine{
		Clock: fixedClock,
		ProbeFn: func(_ context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
			return engine.ProbeResult{
				Name:        request.Name,
				Kind:        request.Kind,
				HookKind:    request.HookKind,
				Declared:    engine.AvailabilityAvailable,
				Effective:   engine.AvailabilityAvailable,
				Inferred:    true,
				Evidence:    "heuristic inference",
				CheckedAt:   fixedTime,
				Environment: "test-env",
			}, nil
		},
	}
	openDescriptor := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock)).Descriptor()
	inferredHost, inferredHandle := setupHost(t, inferred, openDescriptor)
	probe, err := inferredHost.Probe(t.Context(), engine.ProbeRequest{ModelHandle: inferredHandle, Name: "streaming"})
	if err != nil {
		t.Fatalf("inferred Probe() = %v", err)
	}
	if probe.Effective != engine.AvailabilityDegraded || probe.Reason == "" || !probe.Inferred {
		t.Fatalf("inferred positive claim = %+v, want degraded with reason", probe)
	}
}

func TestStreamFrameValidationAndReadyGate(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock))
	descriptor := adapter.Descriptor()
	badFrameStream := &fakeStream{frames: []engine.StreamFrame{{
		RequestID: "wrong-request",
		Sequence:  0,
		Kind:      engine.StreamFrameDelta,
		TextDelta: "x",
	}}}
	scripted := &testkit.Engine{
		Clock: fixedClock,
		StreamFn: func(context.Context, engine.GenerateRequest) (engine.Stream, error) {
			return badFrameStream, nil
		},
	}
	host, handle := setupHost(t, scripted, descriptor)
	stream, err := host.Stream(t.Context(), makeRequest(handle, "req-valid"))
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	if _, err := stream.Next(); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("malformed stream Next() = %v, want malformed output", err)
	}
	if !badFrameStream.closed {
		t.Fatal("malformed stream was not closed")
	}
	scripted.StreamFn = func(context.Context, engine.GenerateRequest) (engine.Stream, error) {
		return &fakeStream{}, nil
	}
	noTerminal, err := host.Stream(t.Context(), makeRequest(handle, "req-no-terminal"))
	if err != nil {
		t.Fatalf("Stream(no-terminal) = %v", err)
	}
	if _, err := noTerminal.Next(); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("stream without terminal Next() = %v, want malformed output", err)
	}

	rawHost, err := runtime.NewHost(runtime.WithConfig(testConfig()))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := rawHost.RegisterModel(t.Context(), adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := rawHost.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if _, err := rawHost.Generate(t.Context(), makeRequest(loaded.Handle, "req-unready")); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Generate on un-warmed model = %v, want unavailable", err)
	}
	if _, err := rawHost.Tokenize(t.Context(), engine.TokenizeRequest{ModelHandle: loaded.Handle, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hi"}}}}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Tokenize on un-warmed model = %v, want unavailable", err)
	}
	if err := rawHost.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	tokens, err := rawHost.Tokenize(t.Context(), engine.TokenizeRequest{ModelHandle: loaded.Handle, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello world"}}}})
	if err != nil || len(tokens.Tokens) != 2 {
		t.Fatalf("Tokenize() = %+v, %v", tokens, err)
	}
	template, err := rawHost.ApplyChatTemplate(t.Context(), engine.TemplateRequest{
		ModelHandle: loaded.Handle,
		Messages:    []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hi"}}}},
	})
	if err != nil || template.Text == "" {
		t.Fatalf("ApplyChatTemplate() = %+v, %v", template, err)
	}
}

func TestConcurrentLoadAndShutdown(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock))
	descriptor := adapter.Descriptor()
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	type loadOutcome struct {
		result engine.LoadResult
		err    error
	}
	outcomes := make(chan loadOutcome, 2)
	var wg sync.WaitGroup
	wg.Go(func() {
		result, err := host.LoadModel(t.Context(), descriptor.ID)
		outcomes <- loadOutcome{result: result, err: err}
	})
	wg.Go(func() {
		result, err := host.LoadModel(t.Context(), descriptor.ID)
		outcomes <- loadOutcome{result: result, err: err}
	})
	wg.Wait()
	close(outcomes)
	successes := 0
	var handle engine.ModelHandle
	for outcome := range outcomes {
		switch {
		case outcome.err == nil:
			successes++
			handle = outcome.result.Handle
		case !engine.HasCode(outcome.err, engine.CodeAlreadyExists):
			t.Fatalf("concurrent load error = %v, want already exists", outcome.err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent load successes = %d, want 1", successes)
	}
	if _, err := host.Health(t.Context(), handle); err != nil {
		t.Fatalf("Health() = %v", err)
	}
	if err := host.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, descriptor); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("RegisterModel after Shutdown = %v, want unavailable", err)
	}
	if _, err := host.LoadModel(t.Context(), descriptor.ID); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("LoadModel after Shutdown = %v, want unavailable", err)
	}
}

func TestDeepHookWithoutProvider(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock))
	descriptor := adapter.Descriptor()
	var base engine.Engine = &testkit.Engine{Clock: fixedClock}
	host, handle := setupHost(t, testkit.EngineNoDeepHook{Engine: base}, descriptor)
	if _, err := host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: handle,
		Session:     engine.SessionContext{SessionID: "session-1", TurnID: "turn-1"},
		Kind:        engine.DeepHookLogits,
	}); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("DeepHook() without provider = %v, want deep hook unavailable", err)
	}
}

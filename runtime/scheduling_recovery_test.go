package runtime_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
)

func TestSchedulingAdmissionBackpressureCapacityAndStreamLease(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	started := make(chan engine.RequestID, 4)
	release := make(chan struct{})
	scripted := &testkit.Engine{
		Clock: fixedClock,
		GenerateFn: func(_ context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
			started <- request.RequestID
			<-release
			result := testGenerationResult(request, descriptor, "ok")
			result.Stats.Usage = engine.Usage{InputTokens: 2, OutputTokens: 3, TotalTokens: 5}
			return result, nil
		},
	}
	config := testConfig()
	config.MaxConcurrentRequests = 1
	config.MaxQueuedRequests = 1
	config.PerSessionMaxConcurrent = 1
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), scripted, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	makeReq := func(session, requestID string) engine.GenerateRequest {
		request := makeRequest(loaded.Handle, engine.RequestID(requestID))
		request.Session.SessionID = engine.SessionID(session)
		request.Session.MemoryScope = "scope"
		request.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}}
		return request
	}
	type genOutcome struct {
		err error
	}
	result1 := make(chan genOutcome, 1)
	go func() {
		_, err := host.Generate(t.Context(), makeReq("s1", "req1"))
		result1 <- genOutcome{err: err}
	}()
	if got := <-started; got != "req1" {
		t.Fatalf("started request = %q", got)
	}
	result2 := make(chan genOutcome, 1)
	go func() {
		_, err := host.Generate(t.Context(), makeReq("s2", "req2"))
		result2 <- genOutcome{err: err}
	}()
	deadline := time.Now().Add(time.Second)
	for host.CapacityReport().QueuedRequests != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if _, err := host.Generate(t.Context(), makeReq("s3", "req3")); !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("Generate(queue full) = %v, want capacity", err)
	}
	capacity := host.CapacityReport()
	if capacity.ActiveRequests != 1 || capacity.QueuedRequests != 1 || capacity.RejectedQueueFull != 1 ||
		!capacity.Overloaded || capacity.MaxConcurrentRequests != 1 || capacity.MaxQueuedRequests != 1 {
		t.Fatalf("CapacityReport(overloaded) = %+v", capacity)
	}
	release <- struct{}{}
	if outcome := <-result1; outcome.err != nil {
		t.Fatalf("Generate(req1) = %v", outcome.err)
	}
	if got := <-started; got != "req2" {
		t.Fatalf("second started request = %q", got)
	}
	release <- struct{}{}
	if outcome := <-result2; outcome.err != nil {
		t.Fatalf("Generate(req2) = %v", outcome.err)
	}
	capacity = host.CapacityReport()
	if capacity.ActiveRequests != 0 || capacity.QueuedRequests != 0 || capacity.Admitted != 2 {
		t.Fatalf("CapacityReport(final) = %+v", capacity)
	}
	if len(capacity.Sessions) != 2 || capacity.Sessions[0].SessionID != "s1" || capacity.Sessions[0].Completed != 1 ||
		capacity.Sessions[0].TotalTokens != 5 || capacity.Sessions[1].Completed != 1 {
		t.Fatalf("CapacityReport sessions = %+v", capacity.Sessions)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "scheduler_admission"}); len(events) < 3 {
		t.Fatalf("scheduler telemetry events = %d", len(events))
	}

	// Streaming holds an admission lease until terminal/close.
	streamConfig := testConfig()
	streamConfig.MaxConcurrentRequests = 1
	streamConfig.MaxQueuedRequests = 1
	mockAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	streamHost, err := runtime.NewHost(runtime.WithConfig(streamConfig), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost(stream) = %v", err)
	}
	if err := streamHost.RegisterModel(t.Context(), mockAdapter, mockAdapter.Descriptor()); err != nil {
		t.Fatalf("RegisterModel(stream) = %v", err)
	}
	streamLoaded, err := streamHost.LoadModel(t.Context(), mockAdapter.Descriptor().ID)
	if err != nil {
		t.Fatalf("LoadModel(stream) = %v", err)
	}
	if err := streamHost.WarmUpModel(t.Context(), streamLoaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(stream) = %v", err)
	}
	streamReq := makeReq("stream-session", "req-stream")
	streamReq.ModelHandle = streamLoaded.Handle
	stream, err := streamHost.Stream(t.Context(), streamReq)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	queuedDone := make(chan error, 1)
	go func() {
		_, err := streamHost.Generate(t.Context(), streamReq)
		queuedDone <- err
	}()
	deadline = time.Now().Add(time.Second)
	for streamHost.CapacityReport().QueuedRequests != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if _, err := streamHost.Generate(t.Context(), streamReq); !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("Generate(stream lease active + queue full) = %v, want capacity", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("stream.Close() = %v", err)
	}
	if err := <-queuedDone; err != nil {
		t.Fatalf("Generate(queued after stream close) = %v", err)
	}
	// Close released the lease; a fresh request is admitted.
	second := makeReq("stream-session", "req-after")
	second.ModelHandle = streamLoaded.Handle
	second.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "again"}}}
	if _, err := streamHost.Generate(t.Context(), second); err != nil {
		t.Fatalf("Generate(after stream close) = %v", err)
	}
}

func TestAdmissionDeadlineAndCancellation(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	scripted := &testkit.Engine{
		Clock: fixedClock,
		GenerateFn: func(_ context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
			started <- struct{}{}
			<-release
			return testGenerationResult(request, descriptor, "ok"), nil
		},
	}
	config := testConfig()
	config.MaxConcurrentRequests = 1
	config.MaxQueuedRequests = 1
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), scripted, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	request := func(session, id string) engine.GenerateRequest {
		req := makeRequest(loaded.Handle, engine.RequestID(id))
		req.Session.SessionID = engine.SessionID(session)
		req.Session.MemoryScope = "scope"
		req.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}
		return req
	}
	done := make(chan error, 1)
	go func() {
		_, err := host.Generate(t.Context(), request("s1", "hold"))
		done <- err
	}()
	<-started
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if _, err := host.Generate(ctx, request("s2", "deadline")); !engine.HasCode(err, engine.CodeTimeout) {
		t.Fatalf("Generate(deadline) = %v, want timeout", err)
	}
	deadlineReq := request("s3", "request-deadline")
	deadlineReq.Deadline = time.Now().Add(25 * time.Millisecond)
	if _, err := host.Generate(t.Context(), deadlineReq); !engine.HasCode(err, engine.CodeTimeout) {
		t.Fatalf("Generate(request deadline) = %v, want timeout", err)
	}
	cancelCtx, cancelNow := context.WithCancel(t.Context())
	go func() {
		time.Sleep(15 * time.Millisecond)
		cancelNow()
	}()
	if _, err := host.Generate(cancelCtx, request("s4", "cancel")); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("Generate(cancel) = %v, want canceled", err)
	}
	release <- struct{}{}
	if err := <-done; err != nil {
		t.Fatalf("Generate(hold) = %v", err)
	}
	if capacity := host.CapacityReport(); capacity.ActiveRequests != 0 || capacity.QueuedRequests != 0 {
		t.Fatalf("CapacityReport after cancel/deadline = %+v", capacity)
	}
}

func TestOOMDegradedRecoveryPolicyFallbackAndSelection(t *testing.T) {
	primary := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	primaryDescriptor := primary.Descriptor()
	fallback := mock.New(mock.WithProfile(engine.ProfileClosedShallow), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	fallbackDescriptor := fallback.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedClock,
		GenerateFn: func(context.Context, engine.GenerateRequest) (engine.GenerationResult, error) {
			return engine.GenerationResult{}, engine.NewError(engine.ErrOOM, engine.CodeOOM, "generate", "out of memory")
		},
	}
	config := testConfig()
	config.Recovery = runtime.RecoveryPolicy{BlastRadius: runtime.RecoveryBlastRadiusSession}
	config.FallbackModels = map[engine.ModelID]engine.ModelID{primaryDescriptor.ID: fallbackDescriptor.ID}
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	for _, model := range []struct {
		adapter engine.Engine
		desc    engine.ModelDescriptor
	}{{scripted, primaryDescriptor}, {fallback, fallbackDescriptor}} {
		if err := host.RegisterModel(t.Context(), model.adapter, model.desc); err != nil {
			t.Fatalf("RegisterModel(%s) = %v", model.desc.ID, err)
		}
		loaded, err := host.LoadModel(t.Context(), model.desc.ID)
		if err != nil {
			t.Fatalf("LoadModel(%s) = %v", model.desc.ID, err)
		}
		if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
			t.Fatalf("WarmUpModel(%s) = %v", model.desc.ID, err)
		}
	}
	// Model handle is deterministic for testkit: "testkit:<model-id>".
	primaryHandle := engine.ModelHandle("testkit:" + string(primaryDescriptor.ID))
	for _, ref := range []runtime.SessionRef{
		{SessionID: "s1", Scope: "scope"}, {SessionID: "s2", Scope: "scope"},
	} {
		session, err := host.OpenSession(t.Context(), ref)
		if err != nil {
			t.Fatalf("OpenSession(%s) = %v", ref.SessionID, err)
		}
		if err := session.BindModel(primaryDescriptor.ID); err != nil {
			t.Fatalf("BindModel(%s) = %v", ref.SessionID, err)
		}
	}
	request := makeRequest(primaryHandle, "req-oom")
	request.Session.SessionID = "s1"
	request.Session.MemoryScope = "scope"
	request.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}
	if _, err := host.Generate(t.Context(), request); !engine.HasCode(err, engine.CodeOOM) {
		t.Fatalf("Generate(OOM) = %v, want OOM", err)
	}
	if status, ok := host.ModelStatus(primaryHandle); !ok || status != runtime.ModelStatusDegraded {
		t.Fatalf("ModelStatus after OOM = %s, %v, want degraded", status, ok)
	}
	if capacity := host.CapacityReport(); !capacity.Degraded || !strings.Contains(capacity.Reason, string(primaryDescriptor.ID)) {
		t.Fatalf("CapacityReport(degraded) = %+v", capacity)
	}
	report, err := host.Recover(t.Context(), runtime.RecoveryRequest{
		Action: runtime.RecoveryActionRestartModel, ModelID: primaryDescriptor.ID,
		Session: runtime.SessionRef{SessionID: "s1", Scope: "scope"}, Reason: "operator restart",
	})
	if !engine.HasCode(err, engine.CodeUnavailable) || report.Allowed || len(report.Affected) != 2 {
		t.Fatalf("Recover(session policy, 2 affected) = %+v, %v", report, err)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "recovery_event"}); len(events) == 0 {
		t.Fatal("missing recovery denial telemetry")
	}

	// Fallback selection resolves explicit degraded selection.
	selection, err := host.SelectModel(t.Context(), primaryDescriptor.ID)
	if err != nil || selection.Selected != primaryDescriptor.ID || selection.Status != runtime.ModelStatusDegraded || !selection.Degraded {
		t.Fatalf("SelectModel(degraded primary) = %+v, %v", selection, err)
	}
	// Explicit session fallback action binds the session to the configured fallback.
	fallbackReport, err := host.Recover(t.Context(), runtime.RecoveryRequest{
		Action:  runtime.RecoveryActionFallbackSession,
		ModelID: primaryDescriptor.ID,
		Session: runtime.SessionRef{SessionID: "s1", Scope: "scope"},
		Reason:  "fallback to closed provider",
	})
	if err != nil || !fallbackReport.Allowed || !fallbackReport.Completed {
		t.Fatalf("Recover(fallback_session) = %+v, %v", fallbackReport, err)
	}
	fallbackSession, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s1", Scope: "scope"})
	if fallbackSession.BoundModel() != fallbackDescriptor.ID {
		t.Fatalf("BoundModel after fallback = %q, want %q", fallbackSession.BoundModel(), fallbackDescriptor.ID)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "availability_event"}); len(events) == 0 {
		t.Fatal("missing availability/fallback telemetry")
	}

	// Model-scoped policy allows restart with per-agent accounting.
	modelConfig := config
	modelConfig.Recovery = runtime.RecoveryPolicy{BlastRadius: runtime.RecoveryBlastRadiusModel, AutoRecoverOnFailure: true}
	modelHost, err := runtime.NewHost(runtime.WithConfig(modelConfig), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost(model policy) = %v", err)
	}
	if err := modelHost.RegisterModel(t.Context(), scripted, primaryDescriptor); err != nil {
		t.Fatalf("RegisterModel(model policy) = %v", err)
	}
	loaded, err := modelHost.LoadModel(t.Context(), primaryDescriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel(model policy) = %v", err)
	}
	if err := modelHost.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(model policy) = %v", err)
	}
	session, _ := modelHost.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s1", Scope: "scope"})
	_ = session.BindModel(primaryDescriptor.ID)
	req := makeRequest(loaded.Handle, "req-auto")
	req.Session.SessionID = "s1"
	req.Session.MemoryScope = "scope"
	req.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}
	if _, err := modelHost.Generate(t.Context(), req); !engine.HasCode(err, engine.CodeOOM) {
		t.Fatalf("Generate(auto recovery) = %v, want OOM", err)
	}
	var completed bool
	for _, event := range modelHost.Telemetry().Events(runtime.TelemetryFilter{EventType: "recovery_event"}) {
		if event.Payload["allowed"] == true && event.Payload["completed"] == true {
			completed = true
		}
	}
	if !completed {
		t.Fatal("auto recovery did not complete under model policy")
	}
	// SelectModel uses fallback when requested model is not loaded.
	fallback2 := mock.New(mock.WithProfile(engine.ProfileClosedShallow), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	if err := modelHost.RegisterModel(t.Context(), fallback2, fallback2.Descriptor()); err != nil {
		t.Fatalf("RegisterModel(fallback) = %v", err)
	}
	fallbackLoaded, err := modelHost.LoadModel(t.Context(), fallback2.Descriptor().ID)
	if err != nil {
		t.Fatalf("LoadModel(fallback) = %v", err)
	}
	if err := modelHost.WarmUpModel(t.Context(), fallbackLoaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(fallback) = %v", err)
	}
	if err := modelHost.UnloadModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("UnloadModel(primary) = %v", err)
	}
	selection, err = modelHost.SelectModel(t.Context(), primaryDescriptor.ID)
	if err != nil || selection.Selected != fallbackDescriptor.ID || !selection.Fallback || !selection.Degraded {
		t.Fatalf("SelectModel(fallback) = %+v, %v", selection, err)
	}
	if _, err := modelHost.SelectModel(t.Context(), "missing-model"); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("SelectModel(missing) = %v, want unavailable", err)
	}
	// Invalid fallback graph is rejected by configuration validation.
	badConfig := testConfig()
	badConfig.FallbackModels = map[engine.ModelID]engine.ModelID{"a": "b", "b": "a"}
	if _, err := runtime.NewHost(runtime.WithConfig(badConfig)); err == nil {
		t.Fatal("fallback cycle accepted")
	}
}

func TestDeviceFailureDegradesAndReportsAvailability(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedClock,
		GenerateFn: func(context.Context, engine.GenerateRequest) (engine.GenerationResult, error) {
			return engine.GenerationResult{}, engine.NewError(engine.ErrDeviceLost, engine.CodeDeviceLost, "generate", "device lost")
		},
	}
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), scripted, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	request := makeRequest(loaded.Handle, "req-device-lost")
	request.Session.SessionID = "device-session"
	request.Session.MemoryScope = "scope"
	request.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}
	if _, err := host.Generate(t.Context(), request); !engine.HasCode(err, engine.CodeDeviceLost) {
		t.Fatalf("Generate(device lost) = %v, want device lost", err)
	}
	if status, ok := host.ModelStatus(loaded.Handle); !ok || status != runtime.ModelStatusDegraded {
		t.Fatalf("ModelStatus(device lost) = %s, %v", status, ok)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "availability_event"}); len(events) == 0 {
		t.Fatal("missing degraded availability event")
	}
}

type failingStream struct {
	frames []engine.StreamFrame
	index  int
	err    error
}

func (s *failingStream) Next() (engine.StreamFrame, error) {
	if s.index < len(s.frames) {
		frame := s.frames[s.index]
		s.index++
		return frame, nil
	}
	return engine.StreamFrame{}, s.err
}
func (s *failingStream) Close() error { return nil }

func TestSessionBindingMismatchAndMidStreamDegradation(t *testing.T) {
	openAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	closedAdapter := mock.New(mock.WithProfile(engine.ProfileClosedShallow), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	handles := map[engine.ModelID]engine.ModelHandle{}
	for _, adapter := range []*mock.Engine{openAdapter, closedAdapter} {
		if err := host.RegisterModel(t.Context(), adapter, adapter.Descriptor()); err != nil {
			t.Fatalf("RegisterModel(%s) = %v", adapter.Descriptor().ID, err)
		}
		loaded, err := host.LoadModel(t.Context(), adapter.Descriptor().ID)
		if err != nil {
			t.Fatalf("LoadModel(%s) = %v", adapter.Descriptor().ID, err)
		}
		if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
			t.Fatalf("WarmUpModel(%s) = %v", adapter.Descriptor().ID, err)
		}
		handles[adapter.Descriptor().ID] = loaded.Handle
	}
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "bound", Scope: "scope"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if err := session.BindModel(openAdapter.Descriptor().ID); err != nil {
		t.Fatalf("BindModel() = %v", err)
	}
	mismatch := makeRequest(handles[closedAdapter.Descriptor().ID], "req-mismatch")
	mismatch.Session.SessionID = "bound"
	mismatch.Session.MemoryScope = "scope"
	mismatch.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}
	if _, err := host.Generate(t.Context(), mismatch); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("Generate(bound to different model) = %v, want invalid", err)
	}

	// Mid-stream OOM degrades the model and emits availability telemetry.
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedClock,
		StreamFn: func(_ context.Context, request engine.GenerateRequest) (engine.Stream, error) {
			return &failingStream{
				frames: []engine.StreamFrame{{RequestID: request.RequestID, Sequence: 0, Kind: engine.StreamFrameDelta, TextDelta: "partial"}},
				err:    engine.NewError(engine.ErrOOM, engine.CodeOOM, "stream", "out of memory"),
			}, nil
		},
	}
	streamHost, streamHandle := setupHost(t, scripted, descriptor)
	streamReq := makeRequest(streamHandle, "req-stream-oom")
	streamReq.Session.SessionID = "stream-oom"
	streamReq.Session.MemoryScope = "scope"
	streamReq.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}}
	stream, err := streamHost.Stream(t.Context(), streamReq)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	if _, err := stream.Next(); err != nil {
		t.Fatalf("Stream.Next(delta) = %v", err)
	}
	if _, err := stream.Next(); !engine.HasCode(err, engine.CodeOOM) {
		t.Fatalf("Stream.Next(OOM) = %v, want OOM", err)
	}
	if status, ok := streamHost.ModelStatus(streamHandle); !ok || status != runtime.ModelStatusDegraded {
		t.Fatalf("ModelStatus(mid-stream OOM) = %s, %v, want degraded", status, ok)
	}
	if events := streamHost.Telemetry().Events(runtime.TelemetryFilter{EventType: "availability_event"}); len(events) == 0 {
		t.Fatal("missing availability event for mid-stream OOM")
	}
	_ = stream.Close()
}

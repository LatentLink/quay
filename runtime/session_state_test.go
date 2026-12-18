package runtime_test

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/runtime/representation"
	"github.com/LatentLink/quay/testkit"
)

func artifact(key, value string) runtime.MemoryArtifact {
	confidence := 0.8
	return runtime.MemoryArtifact{
		Key:        key,
		Kind:       runtime.MemoryKindMemory,
		Value:      []byte(value),
		Provenance: engine.Provenance{Source: "local", Version: "1"},
		Confidence: &confidence,
		Visibility: runtime.MemoryVisibilityAgent,
		ObservedAt: fixedTime,
		ExpiresAt:  fixedTime.Add(time.Hour),
	}
}

func TestSessionIsolationContextMemorySnapshotRollbackQuarantineWipe(t *testing.T) {
	config := testConfig()
	config.Timebase = runtime.Timebase{ID: "mission-clock", Monotonic: true}
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	sessionA, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-1", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(a) = %v", err)
	}
	sessionB, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-1", Scope: "agent-b"})
	if err != nil {
		t.Fatalf("OpenSession(b) = %v", err)
	}
	if sessionA == sessionB {
		t.Fatal("different scopes shared a Session")
	}
	if _, err := sessionA.PutArtifact(t.Context(), artifact("goal", "survey")); err != nil {
		t.Fatalf("PutArtifact(a) = %v", err)
	}
	if _, err := sessionB.GetArtifact(t.Context(), "goal"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GetArtifact(b) = %v, want isolated not found", err)
	}
	entry := runtime.ContextEntry{
		Key: "ctx-1", Role: "user",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: "one two"}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: fixedTime,
	}
	evaluator := runtime.ContextEntry{
		Key: "eval-1", Role: "system",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: "secret ground truth"}},
		Provenance: engine.Provenance{Source: "evaluator"}, ObservedAt: fixedTime,
		Visibility: string(runtime.MemoryVisibilityEvaluator),
	}
	if err := sessionA.AppendContext(t.Context(), entry); err != nil {
		t.Fatalf("AppendContext() = %v", err)
	}
	if err := sessionA.AppendContext(t.Context(), evaluator); err != nil {
		t.Fatalf("AppendContext(evaluator) = %v", err)
	}
	assembly, err := sessionA.AssembleContext(t.Context(), runtime.ContextBudget{TokenLimit: 2, Policy: runtime.ContextPolicyPrefixKeep})
	if err != nil {
		t.Fatalf("AssembleContext() = %v", err)
	}
	if len(assembly.Messages) != 1 || assembly.AttentionTokensSquared != 4 {
		t.Fatalf("assembly = %+v", assembly)
	}
	for _, message := range assembly.Messages {
		if message.Role == "system" {
			t.Fatalf("evaluator-only context leaked into assembly: %+v", assembly)
		}
	}
	snapshot, err := sessionA.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	if _, err := sessionA.SaveKVCheckpoint(t.Context(), []byte("kv-a")); err != nil {
		t.Fatalf("SaveKVCheckpoint() = %v", err)
	}
	if _, err := sessionA.CompactContext(t.Context(), runtime.ContextBudget{TokenLimit: 1, Policy: runtime.ContextPolicyPrefixKeep}); err != nil {
		t.Fatalf("CompactContext() = %v", err)
	}
	if err := sessionA.InvalidateArtifact(t.Context(), "goal"); err != nil {
		t.Fatalf("InvalidateArtifact() = %v", err)
	}
	if err := sessionA.Rollback(t.Context(), snapshot); err != nil {
		t.Fatalf("Rollback() = %v", err)
	}
	if got, err := sessionA.GetArtifact(t.Context(), "goal"); err != nil || string(got.Value) != "survey" {
		t.Fatalf("GetArtifact(after rollback) = %+v, %v", got, err)
	}
	if checkpoints, err := sessionA.ListKVCheckpoints(t.Context()); err != nil || len(checkpoints) != 0 {
		t.Fatalf("ListKVCheckpoints(after rollback) = %+v, %v, want empty snapshot state", checkpoints, err)
	}
	if entries := sessionA.ContextEntries(); len(entries) != 2 {
		t.Fatalf("ContextEntries(after rollback) = %+v, want 2", entries)
	}
	if err := sessionA.Quarantine(t.Context()); err != nil {
		t.Fatalf("Quarantine() = %v", err)
	}
	if _, err := sessionA.PutArtifact(t.Context(), artifact("blocked", "x")); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("PutArtifact(quarantined) = %v, want unavailable", err)
	}
	if err := sessionA.Wipe(t.Context()); err != nil {
		t.Fatalf("Wipe() = %v", err)
	}
	if entries := sessionA.ContextEntries(); len(entries) != 0 {
		t.Fatalf("ContextEntries(after wipe) = %+v", entries)
	}
	if _, err := sessionA.GetArtifact(t.Context(), "goal"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GetArtifact(after wipe) = %v, want not found", err)
	}
	if metrics, err := sessionA.Metrics(t.Context()); err != nil || metrics.StepCount != 0 {
		t.Fatalf("Metrics(after wipe) = %+v, %v", metrics, err)
	}
}

func TestRepresentationArtifactAndDiagnosticsThroughSession(t *testing.T) {
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-rep"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	confidence := 0.6
	rep := artifact("proxy", "values")
	rep.Kind = runtime.MemoryKindRepresentation
	rep.Confidence = &confidence
	rep.Representation = &representation.Metadata{
		Kind:        representation.KindRepresentation,
		SourceModel: "model-a",
		Validation:  "offline-validation",
		Limitations: []string{"no cross-model transfer guarantee"},
	}
	if _, err := session.PutArtifact(t.Context(), rep); err != nil {
		t.Fatalf("PutArtifact(representation) = %v", err)
	}
	stale := artifact("stale", "old")
	stale.ExpiresAt = fixedTime.Add(-time.Second)
	if _, err := session.PutArtifact(t.Context(), stale); err != nil {
		t.Fatalf("PutArtifact(stale) = %v", err)
	}
	report, err := session.Diagnostics(t.Context(), runtime.DiagnosticPolicy{RequiredKeys: []string{"missing"}})
	if err != nil {
		t.Fatalf("Diagnostics() = %v", err)
	}
	if !report.Flags.Stale || !report.Flags.Incomplete {
		t.Fatalf("diagnostics flags = %+v", report.Flags)
	}
}

func TestHostOnDiskKVCheckpointReconstructAndIsolation(t *testing.T) {
	config := testConfig()
	config.KVCheckpointDir = t.TempDir()
	config.KVCheckpointRetention = 2
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	sessionA, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-kv", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(a) = %v", err)
	}
	sessionB, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-kv", Scope: "agent-b"})
	if err != nil {
		t.Fatalf("OpenSession(b) = %v", err)
	}
	handle, err := sessionA.NewKVHandle(t.Context())
	if err != nil {
		t.Fatalf("NewKVHandle() = %v", err)
	}
	if err := sessionB.ValidateKVHandle(t.Context(), handle); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("ValidateKVHandle(other scope) = %v, want invalid", err)
	}
	first, err := sessionA.SaveKVCheckpoint(t.Context(), []byte("one"))
	if err != nil {
		t.Fatalf("SaveKVCheckpoint(1) = %v", err)
	}
	second, err := sessionA.SaveKVCheckpoint(t.Context(), []byte("two"))
	if err != nil {
		t.Fatalf("SaveKVCheckpoint(2) = %v", err)
	}
	if _, err := sessionA.SaveKVCheckpoint(t.Context(), []byte("three")); err != nil {
		t.Fatalf("SaveKVCheckpoint(3) = %v", err)
	}
	if checkpoints, _ := sessionA.ListKVCheckpoints(t.Context()); len(checkpoints) != 2 || checkpoints[0].ID == first.ID {
		t.Fatalf("ListKVCheckpoints(retention) = %+v", checkpoints)
	}
	if err := sessionA.QuarantineKVCheckpoints(t.Context()); err != nil {
		t.Fatalf("QuarantineKVCheckpoints() = %v", err)
	}
	if _, err := sessionA.LoadKVCheckpoint(t.Context(), second.ID); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("LoadKVCheckpoint(quarantined) = %v, want unavailable", err)
	}
	if err := host.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	reopened, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost(reopen) = %v", err)
	}
	reopenedSession, err := reopened.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-kv", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(reopen) = %v", err)
	}
	if _, err := reopenedSession.LoadKVCheckpoint(t.Context(), second.ID); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("LoadKVCheckpoint(reopen quarantine) = %v, want unavailable", err)
	}
	if err := reopenedSession.QuarantineKVCheckpoints(t.Context()); err != nil {
		t.Fatalf("QuarantineKVCheckpoints(reopen) = %v", err)
	}
	if _, err := reopenedSession.LoadKVCheckpoint(t.Context(), second.ID); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("LoadKVCheckpoint(reopen quarantine 2) = %v, want unavailable", err)
	}
	if err := reopenedSession.WipeKVCheckpoints(t.Context()); err != nil {
		t.Fatalf("WipeKVCheckpoints() = %v", err)
	}
}

func TestHostMeasurementCancelErrorAndPromptCacheIsolation(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	config := testConfig()
	config.Timebase = runtime.Timebase{ID: "test-clock"}
	config.ContextWindowPerSlot = 16
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, adapter.Descriptor()); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), adapter.Descriptor().ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	sessionA, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-a"})
	if err != nil {
		t.Fatalf("OpenSession(a) = %v", err)
	}
	sessionB, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-b"})
	if err != nil {
		t.Fatalf("OpenSession(b) = %v", err)
	}
	request := makeRequest(loaded.Handle, "req-cache-a")
	request.Session.SessionID = "session-a"
	request.Session.TurnID = ""
	first, err := host.Generate(t.Context(), request)
	if err != nil {
		t.Fatalf("Generate(a1) = %v", err)
	}
	if first.SessionID != "session-a" || first.TurnID != "turn-1" {
		t.Fatalf("Generate(a1) identity = %s/%s", first.SessionID, first.TurnID)
	}
	request.RequestID = "req-cache-a2"
	second, err := host.Generate(t.Context(), request)
	if err != nil || !second.Stats.Cache.PromptCacheHit || second.TurnID != "turn-2" {
		t.Fatalf("Generate(a2) = %+v, %v, want cache hit new turn", second, err)
	}
	requestB := request
	requestB.RequestID = "req-cache-b"
	requestB.Session.SessionID = "session-b"
	firstB, err := host.Generate(t.Context(), requestB)
	if err != nil || firstB.Stats.Cache.PromptCacheHit {
		t.Fatalf("Generate(b) = %+v, %v, want no cross-session cache hit", firstB, err)
	}
	metricsA, err := sessionA.Metrics(t.Context())
	if err != nil || metricsA.StepCount != 2 || metricsA.TurnCount != 2 || metricsA.Timebase.ID != "test-clock" {
		t.Fatalf("Metrics(a) = %+v, %v", metricsA, err)
	}
	if metricsA.Outcomes["completed"] != 2 {
		t.Fatalf("Metrics(a) outcomes = %+v", metricsA.Outcomes)
	}
	metricsB, err := sessionB.Metrics(t.Context())
	if err != nil || metricsB.StepCount != 1 {
		t.Fatalf("Metrics(b) = %+v, %v", metricsB, err)
	}

	streamReq := makeRequest(loaded.Handle, "req-stream-cancel")
	streamReq.Session.SessionID = "session-a"
	streamReq.Session.TurnID = ""
	stream, err := host.Stream(t.Context(), streamReq)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	if err := host.Cancel(t.Context(), engine.CancelRequest{
		RequestID: streamReq.RequestID, ModelHandle: loaded.Handle, SessionID: "session-a",
	}); err != nil {
		t.Fatalf("Cancel() = %v", err)
	}
	if _, err := stream.Next(); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("Next() after Cancel = %v, want canceled", err)
	}
	_ = stream.Close()
	metricsA, _ = sessionA.Metrics(t.Context())
	if metricsA.Outcomes["canceled"] == 0 {
		t.Fatalf("Metrics(a) outcomes after cancel = %+v", metricsA.Outcomes)
	}

	closedAdapter := mock.New(mock.WithProfile(engine.ProfileAnalytic), mock.WithClock(fixedClock))
	closedHost, closedHandle := setupHost(t, closedAdapter, closedAdapter.Descriptor())
	closedSession, err := closedHost.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-err"})
	if err != nil {
		t.Fatalf("OpenSession(err) = %v", err)
	}
	errReq := makeRequest(closedHandle, "req-analytic-error")
	errReq.Session.SessionID = "session-err"
	errReq.Session.TurnID = ""
	if _, err := closedHost.Generate(t.Context(), errReq); err == nil {
		t.Fatal("Generate(analytic) returned nil error")
	}
	errMetrics, _ := closedSession.Metrics(t.Context())
	if errMetrics.Outcomes["error"] != 1 || errMetrics.LastErrorCode == "" {
		t.Fatalf("error metrics = %+v", errMetrics)
	}

	// Same caller SessionID under a different scope must not share engine-side
	// prompt/prefix cache entries.
	scopedA := makeRequest(loaded.Handle, "req-scoped-a")
	scopedA.Session.SessionID = "shared-id"
	scopedA.Session.MemoryScope = "agent-a"
	if _, err := host.Generate(t.Context(), scopedA); err != nil {
		t.Fatalf("Generate(scope a) = %v", err)
	}
	scopedB := makeRequest(loaded.Handle, "req-scoped-b")
	scopedB.Session.SessionID = "shared-id"
	scopedB.Session.MemoryScope = "agent-b"
	scopedResultB, err := host.Generate(t.Context(), scopedB)
	if err != nil {
		t.Fatalf("Generate(scope b) = %v", err)
	}
	if scopedResultB.Stats.Cache.PromptCacheHit {
		t.Fatal("cross-scope prompt cache bleed: same SessionID with different MemoryScope hit cached prefix")
	}

	// KV handle from session A is rejected in session B's generation.
	handleA, err := sessionA.NewKVHandle(t.Context())
	if err != nil {
		t.Fatalf("NewKVHandle() = %v", err)
	}
	requestB.RequestID = "req-bad-kv"
	requestB.Session.KVHandle = handleA
	if _, err := host.Generate(t.Context(), requestB); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("Generate(borrowed KV handle) = %v, want invalid", err)
	}
}

func TestDeepHookTypedOperationsAndSessionHandleIsolation(t *testing.T) {
	host, _, handle := setupMockHost(t, engine.ProfileOpenDeep)
	sessionA, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-a"})
	if err != nil {
		t.Fatalf("OpenSession(a) = %v", err)
	}
	if _, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-b"}); err != nil {
		t.Fatalf("OpenSession(b) = %v", err)
	}
	kvA, err := sessionA.NewKVHandle(t.Context())
	if err != nil {
		t.Fatalf("NewKVHandle() = %v", err)
	}
	result, err := host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle:    handle,
		Session:        engine.SessionContext{SessionID: "session-a", TurnID: "turn-1", KVHandle: kvA},
		Kind:           engine.DeepHookLogits,
		TokenPositions: []int{0, 1},
	})
	if err != nil {
		t.Fatalf("DeepHook(logits inspect) = %v", err)
	}
	if result.Metadata.SessionID != "session-a" || result.Metadata.DType != "float32" ||
		result.Metadata.Units != "log_probability" || result.Metadata.Scale != "normalized" {
		t.Fatalf("deep hook metadata = %+v", result.Metadata)
	}
	if _, err := host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: handle,
		Session:     engine.SessionContext{SessionID: "session-b", KVHandle: kvA},
		Kind:        engine.DeepHookLogits,
	}); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("DeepHook(borrowed KV handle) = %v, want invalid", err)
	}
	restore, err := host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: handle,
		Session:     engine.SessionContext{SessionID: "session-a", TurnID: "turn-1", KVHandle: kvA},
		Kind:        engine.DeepHookKVState,
		Operation:   engine.DeepHookRestore,
		InputValues: []float64{0.1, 0.2},
	})
	if err != nil {
		t.Fatalf("DeepHook(kv restore) = %v", err)
	}
	if len(restore.Values) != 2 || restore.Values[0] != 0.1 || restore.Values[1] != 0.2 {
		t.Fatalf("restore values = %+v", restore.Values)
	}
	for _, kind := range []engine.DeepHookKind{engine.DeepHookEmbeddings, engine.DeepHookMultimodal} {
		if _, err := host.DeepHook(t.Context(), engine.DeepHookRequest{
			ModelHandle: handle,
			Session:     engine.SessionContext{SessionID: "session-a"},
			Kind:        kind,
		}); err != nil {
			t.Fatalf("DeepHook(%s) = %v", kind, err)
		}
	}
	if _, err := host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: handle,
		Session:     engine.SessionContext{SessionID: "session-a"},
		Kind:        engine.DeepHookKVState,
		Operation:   engine.DeepHookRestore,
	}); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("DeepHook(restore without values) = %v, want invalid", err)
	}
	if _, err := host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle:    handle,
		Session:        engine.SessionContext{SessionID: "session-a"},
		Kind:           engine.DeepHookLogits,
		TokenPositions: []int{4096},
	}); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("DeepHook(position beyond context window) = %v, want invalid", err)
	}

	degradedDescriptor := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock)).Descriptor()
	degradedAdapter := &testkit.Engine{
		Clock: fixedClock,
		ProbeFn: func(_ context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
			claimed := engine.Capability{}
			for _, capability := range degradedDescriptor.Capabilities {
				if capability.Name == request.Name {
					claimed = capability
					break
				}
			}
			return engine.ProbeResult{
				Name: request.Name, Kind: request.Kind, HookKind: request.HookKind, Declared: claimed.Declared,
				Effective: engine.AvailabilityDegraded, Evidence: "live probe degraded",
				Reason: "probe degraded", CheckedAt: fixedTime, Environment: "test-env",
			}, nil
		},
		DeepHookFn: func(context.Context, engine.DeepHookRequest) (engine.DeepHookResult, error) {
			return engine.DeepHookResult{}, nil
		},
	}
	degradedHost, degradedHandle := setupHost(t, degradedAdapter, degradedDescriptor)
	if _, err := degradedHost.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: degradedHandle,
		Session:     engine.SessionContext{SessionID: "session-degraded"},
		Kind:        engine.DeepHookLogits,
	}); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("DeepHook(live probe degraded) = %v, want deep hook unavailable", err)
	}

	closedHost, _, closedHandle := setupMockHost(t, engine.ProfileClosedShallow)
	for _, tc := range []struct {
		kind engine.DeepHookKind
		op   engine.DeepHookOperation
	}{
		{kind: engine.DeepHookLogits},
		{kind: engine.DeepHookEmbeddings},
		{kind: engine.DeepHookMultimodal},
		{kind: engine.DeepHookKVState, op: engine.DeepHookRestore},
	} {
		request := engine.DeepHookRequest{
			ModelHandle: closedHandle,
			Session:     engine.SessionContext{SessionID: "session-closed"},
			Kind:        tc.kind,
			Operation:   tc.op,
		}
		if tc.op == engine.DeepHookRestore {
			request.InputValues = []float64{0.1}
		}
		if _, err := closedHost.DeepHook(t.Context(), request); !engine.IsDeepHookUnavailable(err) {
			t.Fatalf("closed DeepHook(%s/%s) = %v, want unavailable", tc.kind, tc.op, err)
		}
	}
}

func TestSessionSnapshotExportReconstructAcrossRestart(t *testing.T) {
	config := testConfig()
	config.KVCheckpointDir = t.TempDir()
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, adapter.Descriptor()); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), adapter.Descriptor().ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	ref := runtime.SessionRef{SessionID: "session-long", Scope: "agent-a"}
	session, err := host.OpenSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), artifact("goal", "persist")); err != nil {
		t.Fatalf("PutArtifact() = %v", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Key: "ctx", Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "remember me"}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext() = %v", err)
	}
	checkpoint, err := session.SaveKVCheckpoint(t.Context(), []byte("kv-state"))
	if err != nil {
		t.Fatalf("SaveKVCheckpoint() = %v", err)
	}
	req := makeRequest(loaded.Handle, "req-export")
	req.Session.SessionID = "session-long"
	req.Session.MemoryScope = "agent-a"
	req.Session.TurnID = ""
	if _, err := host.Generate(t.Context(), req); err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if err := session.RecordRestart(t.Context()); err != nil {
		t.Fatalf("RecordRestart() = %v", err)
	}
	snapshot, err := session.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	if err := host.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}

	reopened, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost(reopen) = %v", err)
	}
	reopenedAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	if err := reopened.RegisterModel(t.Context(), reopenedAdapter, reopenedAdapter.Descriptor()); err != nil {
		t.Fatalf("RegisterModel(reopen) = %v", err)
	}
	if _, err := reopened.LoadModel(t.Context(), reopenedAdapter.Descriptor().ID); err != nil {
		t.Fatalf("LoadModel(reopen) = %v", err)
	}
	restoredSession, err := reopened.OpenSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenSession(reopen) = %v", err)
	}
	if err := restoredSession.Rollback(t.Context(), snapshot); err != nil {
		t.Fatalf("Rollback(snapshot) = %v", err)
	}
	restoredArtifact, err := restoredSession.GetArtifact(t.Context(), "goal")
	if err != nil || string(restoredArtifact.Value) != "persist" {
		t.Fatalf("GetArtifact(restored) = %+v, %v", restoredArtifact, err)
	}
	if len(restoredSession.ContextEntries()) != 1 {
		t.Fatalf("ContextEntries(restored) = %+v", restoredSession.ContextEntries())
	}
	restoredCheckpoint, err := restoredSession.LoadKVCheckpoint(t.Context(), checkpoint.ID)
	if err != nil || string(restoredCheckpoint.Data) != "kv-state" {
		t.Fatalf("LoadKVCheckpoint(restored) = %+v, %v", restoredCheckpoint, err)
	}
	metrics, err := restoredSession.Metrics(t.Context())
	if err != nil || metrics.StepCount != 1 || metrics.Outcomes["restarted"] != 1 {
		t.Fatalf("Metrics(restored) = %+v, %v", metrics, err)
	}
	other, err := reopened.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-other", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(other) = %v", err)
	}
	if _, err := other.GetArtifact(t.Context(), "goal"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GetArtifact(other) = %v, want isolated", err)
	}
}

func TestSessionAgentViewAndRollbackGuards(t *testing.T) {
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-view", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), artifact("agent-key", "agent-value")); err != nil {
		t.Fatalf("PutArtifact(agent) = %v", err)
	}
	evaluator := artifact("evaluator-key", "secret")
	evaluator.Visibility = runtime.MemoryVisibilityEvaluator
	if _, err := session.PutArtifact(t.Context(), evaluator); err != nil {
		t.Fatalf("PutArtifact(evaluator) = %v", err)
	}
	agentArtifacts, err := session.ListAgentArtifacts(t.Context())
	if err != nil || len(agentArtifacts) != 1 || agentArtifacts[0].Key != "agent-key" {
		t.Fatalf("ListAgentArtifacts() = %+v, %v", agentArtifacts, err)
	}
	if _, err := session.GetAgentArtifact(t.Context(), "evaluator-key"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GetAgentArtifact(evaluator) = %v, want not found", err)
	}
	if _, err := session.GetArtifact(t.Context(), "evaluator-key"); err != nil {
		t.Fatalf("GetArtifact(evaluator) = %v", err)
	}
	snapshot, err := session.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	if err := session.Quarantine(t.Context()); err != nil {
		t.Fatalf("Quarantine() = %v", err)
	}
	if err := session.Rollback(t.Context(), snapshot); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Rollback(clearing quarantine) = %v, want unavailable", err)
	}
	if err := session.Wipe(t.Context()); err != nil {
		t.Fatalf("Wipe() = %v", err)
	}
	if err := session.Rollback(t.Context(), snapshot); err != nil {
		t.Fatalf("Rollback(after wipe) = %v", err)
	}
	var emptyRef runtime.SessionSnapshot
	if err := session.Rollback(t.Context(), emptyRef); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("Rollback(empty ref) = %v, want invalid", err)
	}
}

type blockingStream struct {
	started chan struct{}
	unblock chan struct{}
	once    sync.Once
}

func (s *blockingStream) Next() (engine.StreamFrame, error) {
	s.once.Do(func() { close(s.started) })
	<-s.unblock
	return engine.StreamFrame{}, io.EOF
}

func (s *blockingStream) Close() error {
	select {
	case <-s.unblock:
	default:
		close(s.unblock)
	}
	return nil
}

func TestStreamCloseDoesNotDeadlockBlockingNext(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock))
	descriptor := base.Descriptor()
	blocking := &blockingStream{started: make(chan struct{}), unblock: make(chan struct{})}
	scripted := &testkit.Engine{
		Clock: fixedClock,
		StreamFn: func(context.Context, engine.GenerateRequest) (engine.Stream, error) {
			return blocking, nil
		},
	}
	host, handle := setupHost(t, scripted, descriptor)
	request := makeRequest(handle, "req-blocking")
	request.Session.SessionID = "session-blocking"
	request.Session.TurnID = ""
	stream, err := host.Stream(t.Context(), request)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	nextDone := make(chan error, 1)
	go func() {
		_, err := stream.Next()
		nextDone <- err
	}()
	select {
	case <-blocking.started:
	case <-time.After(2 * time.Second):
		t.Fatal("Next() did not start")
	}
	closeDone := make(chan error, 1)
	go func() { closeDone <- stream.Close() }()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("Close() = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close() deadlocked behind blocking Next()")
	}
	select {
	case <-nextDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Next() did not return after Close()")
	}
}

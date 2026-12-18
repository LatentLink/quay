package runtime_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
)

func testGenerationResult(request engine.GenerateRequest, descriptor engine.ModelDescriptor, output string) engine.GenerationResult {
	return engine.GenerationResult{
		RequestID:    request.RequestID,
		ModelHandle:  request.ModelHandle,
		SessionID:    request.Session.SessionID,
		TurnID:       request.Session.TurnID,
		Output:       output,
		Tokens:       []engine.Token{{ID: 1, Text: output}},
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
}

type scriptedFrames struct {
	frames []engine.StreamFrame
	index  int
}

func (s *scriptedFrames) Next() (engine.StreamFrame, error) {
	if s.index >= len(s.frames) {
		return engine.StreamFrame{}, io.EOF
	}
	frame := s.frames[s.index]
	s.index++
	return frame, nil
}

func (s *scriptedFrames) Close() error { return nil }

func TestPromptsStreamsMemoryAndLateSecretRedaction(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	var seenInput, seenContext string
	scripted := &testkit.Engine{
		Clock: fixedClock,
		GenerateFn: func(_ context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
			seenInput = request.Input.Parts[0].Text
			seenContext = request.Context[0].Parts[0].Text
			return testGenerationResult(request, descriptor, "echo sk-super-secret"), nil
		},
		StreamFn: func(_ context.Context, request engine.GenerateRequest) (engine.Stream, error) {
			stats := testGenerationResult(request, descriptor, "stream").Stats
			return &scriptedFrames{frames: []engine.StreamFrame{
				{RequestID: request.RequestID, Sequence: 0, Kind: engine.StreamFrameDelta,
					TextDelta: "sk-super-secret", Token: &engine.Token{ID: 2, Text: "sk-super-secret"}},
				{RequestID: request.RequestID, Sequence: 1, Kind: engine.StreamFrameTerminal,
					FinishReason: engine.FinishReasonStop, Stats: &stats},
			}}, nil
		},
		TokenizeFn: func(_ context.Context, request engine.TokenizeRequest) (engine.TokenizeResult, error) {
			seenInput = request.Input.Parts[0].Text
			return engine.TokenizeResult{Tokens: []engine.Token{{ID: 1, Text: "sk-super-secret"}}}, nil
		},
		ApplyChatTemplateFn: func(_ context.Context, request engine.TemplateRequest) (engine.TemplateResult, error) {
			seenContext = request.Messages[0].Parts[0].Text
			return engine.TemplateResult{Text: "sk-super-secret"}, nil
		},
	}
	host, handle := setupHost(t, scripted, descriptor)
	if err := host.RegisterSecret("api", "sk-super-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "redact-session"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	// Binary part data redaction on context entry.
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user",
		Parts: []engine.InputPart{{
			Modality: engine.ModalityImage, Data: []byte("sk-super-secret"), Name: "img", MIMEType: "image/png",
		}},
		ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext(binary) = %v", err)
	}
	entries := session.ContextEntries()
	if len(entries) != 1 || string(entries[0].Parts[0].Data) != "sk-super-secret" {
		t.Fatalf("binary context part was corrupted by string redaction: %+v", entries)
	}

	request := makeRequest(handle, "req-secret")
	request.Session.SessionID = "redact-session"
	request.Context = []engine.Message{{Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "context sk-super-secret"}}}}
	request.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "prompt sk-super-secret"}}}
	if _, err := host.Generate(t.Context(), request); err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if strings.Contains(seenInput, "sk-super-secret") || strings.Contains(seenContext, "sk-super-secret") {
		t.Fatalf("adapter saw unredacted prompt/context: input=%q context=%q", seenInput, seenContext)
	}
	stream, err := host.Stream(t.Context(), request)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	frame, err := stream.Next()
	if err != nil {
		t.Fatalf("Stream.Next() = %v", err)
	}
	if strings.Contains(frame.TextDelta, "sk-super-secret") ||
		frame.Token == nil || strings.Contains(frame.Token.Text, "sk-super-secret") {
		t.Fatalf("stream frame leaked secret: %+v", frame)
	}
	if _, err := stream.Next(); err != nil {
		t.Fatalf("Stream.Next(terminal) = %v", err)
	}
	_ = stream.Close()

	tokenized, err := host.Tokenize(t.Context(), engine.TokenizeRequest{
		ModelHandle: handle, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "sk-super-secret"}}},
	})
	if err != nil {
		t.Fatalf("Tokenize() = %v", err)
	}
	if strings.Contains(seenInput, "sk-super-secret") || strings.Contains(tokenized.Tokens[0].Text, "sk-super-secret") {
		t.Fatalf("tokenize leaked secret: seen=%q tokens=%+v", seenInput, tokenized.Tokens)
	}
	templated, err := host.ApplyChatTemplate(t.Context(), engine.TemplateRequest{
		ModelHandle: handle,
		Messages:    []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "sk-super-secret"}}}},
	})
	if err != nil {
		t.Fatalf("ApplyChatTemplate() = %v", err)
	}
	if strings.Contains(seenContext, "sk-super-secret") || strings.Contains(templated.Text, "sk-super-secret") {
		t.Fatalf("template leaked secret: seen=%q text=%q", seenContext, templated.Text)
	}

	// Memory round-trip is redacted on write and read.
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "secret-key", Kind: runtime.MemoryKindMemory, Value: []byte("sk-super-secret"),
		Visibility: runtime.MemoryVisibilityAgent, Provenance: engine.Provenance{Source: "local"},
	}); err != nil {
		t.Fatalf("PutArtifact() = %v", err)
	}
	artifact, err := session.GetAgentArtifact(t.Context(), "secret-key")
	if err != nil || strings.Contains(string(artifact.Value), "sk-super-secret") {
		t.Fatalf("GetAgentArtifact() leaked secret: %+v, %v", artifact, err)
	}

	// Late-registered secret is redacted on read paths.
	lateHost, _, lateHandle := setupMockHost(t, engine.ProfileOpenDeep)
	lateSession, _ := lateHost.OpenSession(t.Context(), runtime.SessionRef{SessionID: "late"})
	if err := lateSession.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "late sk-late-secret"}},
		ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext(late) = %v", err)
	}
	if _, err := lateSession.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "late-key", Kind: runtime.MemoryKindMemory, Value: []byte("late sk-late-secret"),
		Visibility: runtime.MemoryVisibilityAgent, Provenance: engine.Provenance{Source: "local"},
	}); err != nil {
		t.Fatalf("PutArtifact(late) = %v", err)
	}
	if err := lateHost.RegisterSecret("late", "sk-late-secret"); err != nil {
		t.Fatalf("RegisterSecret(late) = %v", err)
	}
	if entries := lateSession.ContextEntries(); strings.Contains(entries[0].Parts[0].Text, "sk-late-secret") {
		t.Fatalf("late secret leaked in context: %+v", entries)
	}
	if compacted, err := lateSession.CompactContext(t.Context(), runtime.ContextBudget{TokenLimit: 10}); err != nil ||
		len(compacted.Messages) == 0 || strings.Contains(compacted.Messages[0].Parts[0].Text, "sk-late-secret") {
		t.Fatalf("CompactContext leaked late secret: %+v, %v", compacted, err)
	}
	if lateArtifact, _ := lateSession.GetArtifact(t.Context(), "late-key"); strings.Contains(string(lateArtifact.Value), "sk-late-secret") {
		t.Fatalf("late secret leaked in artifact: %+v", lateArtifact)
	}
	redactedSnapshot, err := lateSession.RedactedSnapshot(t.Context())
	if err != nil {
		t.Fatalf("RedactedSnapshot() = %v", err)
	}
	if strings.Contains(redactedSnapshot.Context[0].Parts[0].Text, "sk-late-secret") ||
		strings.Contains(string(redactedSnapshot.Memory.Artifacts[0].Value), "sk-late-secret") {
		t.Fatalf("redacted snapshot leaked late secret: %+v", redactedSnapshot)
	}
	rawSnapshot, err := lateSession.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	if !strings.Contains(rawSnapshot.Context[0].Parts[0].Text, "sk-late-secret") ||
		!strings.Contains(string(rawSnapshot.Memory.Artifacts[0].Value), "sk-late-secret") {
		t.Fatalf("lossless snapshot lost stored state: %+v", rawSnapshot)
	}
	reqLate := makeRequest(lateHandle, "req-late")
	reqLate.Session.SessionID = "late"
	if _, err := lateHost.Generate(t.Context(), reqLate); err != nil {
		t.Fatalf("Generate(late) = %v", err)
	}
}

func TestEgressFailClosedContainmentRollbackAndRecoveryGuards(t *testing.T) {
	host, _, _ := newLoadedHost(t, engine.ProfileOpenDeep)
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "guard-session", Scope: "scope"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if host.EgressAllowed(runtime.SessionRef{SessionID: "unknown", Scope: "scope"}) {
		t.Fatal("unknown session ref egress allowed")
	}
	if host.EgressAllowed(runtime.SessionRef{}) {
		t.Fatal("empty session ref egress allowed")
	}
	prov := engine.Provenance{Source: "controller"}
	snapshot, err := session.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	if err := session.Fallback(t.Context(), "safe mode", prov); err != nil {
		t.Fatalf("Fallback() = %v", err)
	}
	if err := session.Rollback(t.Context(), snapshot); !engine.HasCode(err, engine.CodeContained) {
		t.Fatalf("Rollback(changing containment) = %v, want contained refusal", err)
	}
	if err := session.Recover(t.Context(), "", prov); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("Recover(empty reason) = %v, want invalid", err)
	}
	if err := session.Recover(t.Context(), "operator reviewed", prov); err != nil {
		t.Fatalf("Recover(fallback) = %v", err)
	}

	if err := session.QuarantineSession(t.Context(), "quarantine", prov); err != nil {
		t.Fatalf("QuarantineSession() = %v", err)
	}
	if err := session.Recover(t.Context(), "too early", prov); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Recover(active data quarantine) = %v, want unavailable", err)
	}
	report := host.IsolationReport()
	if len(report.Sessions) != 1 || !report.Sessions[0].ContextQuarantined ||
		!report.Sessions[0].MemoryQuarantined || !report.Sessions[0].KVQuarantined || report.Sessions[0].EgressAllowed {
		t.Fatalf("IsolationReport(quarantined) = %+v", report)
	}
	if err := session.Wipe(t.Context()); err != nil {
		t.Fatalf("Wipe() = %v", err)
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{Kind: runtime.TrustSignalQuarantine, Value: "true", Reason: "external"}); err != nil {
		t.Fatalf("ApplyTrustSignal(quarantine) = %v", err)
	}
	if err := session.Recover(t.Context(), "still quarantined", prov); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Recover(trust quarantine) = %v, want unavailable", err)
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{Kind: runtime.TrustSignalQuarantine, Value: "false", Ref: "quarantine://clear", Reason: "external clear"}); err != nil {
		t.Fatalf("ApplyTrustSignal(clear) = %v", err)
	}
	if err := session.Recover(t.Context(), "operator reviewed", prov); err != nil {
		t.Fatalf("Recover(cleared) = %v", err)
	}
	if err := session.RecordFailureSignal(t.Context(), runtime.FailureSignal{
		SignalID: "sig-nil", SignalType: "compromise", Message: "nil details",
	}); err != nil {
		t.Fatalf("RecordFailureSignal(nil details) = %v", err)
	}
	// Shutdown fails closed for egress and previously quarantined sessions.
	if err := session.QuarantineSession(t.Context(), "quarantine before shutdown", prov); err != nil {
		t.Fatalf("QuarantineSession(shutdown) = %v", err)
	}
	if err := host.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if host.EgressAllowed(runtime.SessionRef{SessionID: "guard-session", Scope: "scope"}) {
		t.Fatal("egress allowed after host shutdown")
	}
}

func TestControlCapabilityGatingPerBoundModel(t *testing.T) {
	openAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	closedAdapter := mock.New(mock.WithProfile(engine.ProfileClosedShallow), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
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
	}
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "mixed"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	prov := engine.Provenance{Source: "controller"}
	// Unbound session cannot claim model-dependent steering.
	result, err := session.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "u1", Kind: runtime.ControlKindIntervention, Provenance: prov,
		Payload: map[string]any{"reason": "steer", "hook": "steering"},
	})
	if err != nil || result.Outcome != runtime.ControlOutcomeUnsupported {
		t.Fatalf("unbound ApplyControl(steering) = %+v, %v, want unsupported", result, err)
	}
	// Closed model binding rejects steering even on a mixed host.
	if err := session.BindModel(closedAdapter.Descriptor().ID); err != nil {
		t.Fatalf("BindModel(closed) = %v", err)
	}
	result, err = session.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "c1", Kind: runtime.ControlKindIntervention, Provenance: prov,
		Payload: map[string]any{"reason": "steer", "hook": "steering"},
	})
	if err != nil || result.Outcome != runtime.ControlOutcomeUnsupported {
		t.Fatalf("closed-bound ApplyControl(steering) = %+v, %v, want unsupported", result, err)
	}
	if err := session.BindModel(openAdapter.Descriptor().ID); err != nil {
		t.Fatalf("BindModel(open) = %v", err)
	}
	result, err = session.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "o1", Kind: runtime.ControlKindIntervention, Provenance: prov,
		Payload: map[string]any{"reason": "steer", "hook": "steering"},
	})
	if err != nil || result.Outcome != runtime.ControlOutcomeUnsupported {
		t.Fatalf("open-bound ApplyControl(steering) = %+v, %v, want unsupported (no actuation boundary)", result, err)
	}
	probeEvents := len(host.Telemetry().Events(runtime.TelemetryFilter{EventType: "probe"}))
	if _, err := session.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "o2", Kind: runtime.ControlKindIntervention, Provenance: prov,
		Payload: map[string]any{"reason": "steer again", "hook": "steering"},
	}); err != nil {
		t.Fatalf("ApplyControl(steering repeat) = %v", err)
	}
	if got := len(host.Telemetry().Events(runtime.TelemetryFilter{EventType: "probe"})); got != probeEvents {
		t.Fatalf("steering control probe telemetry duplicated per message: %d -> %d", probeEvents, got)
	}
}

func TestErrorRedactionOutsideGenerate(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedClock,
		TokenizeFn: func(context.Context, engine.TokenizeRequest) (engine.TokenizeResult, error) {
			return engine.TokenizeResult{}, engine.NewError(engine.ErrInternal, engine.CodeInternal, "tokenize",
				"tokenize failed sk-super-secret", engine.WithCause(errors.New("raw sk-super-secret")))
		},
		ProbeFn: func(context.Context, engine.ProbeRequest) (engine.ProbeResult, error) {
			return engine.ProbeResult{}, engine.NewError(engine.ErrInternal, engine.CodeInternal, "probe",
				"probe failed sk-super-secret")
		},
	}
	host, handle := setupHost(t, scripted, descriptor)
	if err := host.RegisterSecret("api", "sk-super-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	_, err := host.Tokenize(t.Context(), engine.TokenizeRequest{
		ModelHandle: handle, Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}}},
	})
	if err == nil || strings.Contains(err.Error(), "sk-super-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("Tokenize error = %v", err)
	}
	capability := descriptor.Capabilities[0]
	_, err = host.Probe(t.Context(), engine.ProbeRequest{ModelHandle: handle, Name: capability.Name})
	if err == nil || strings.Contains(err.Error(), "sk-super-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("Probe error = %v", err)
	}
}

func TestSnapshotRollbackFidelityMemoryConflictAndClearContextQuarantine(t *testing.T) {
	host, _, handle := newLoadedHost(t, engine.ProfileOpenDeep)
	if err := host.RegisterSecret("api", "sk-super-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "fidelity", Scope: "scope"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	checkpoint, err := session.SaveKVCheckpoint(t.Context(), []byte("opaque sk-super-secret bytes"))
	if err != nil {
		t.Fatalf("SaveKVCheckpoint() = %v", err)
	}
	snapshot, err := session.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	if len(snapshot.KV.Checkpoints) != 1 || string(snapshot.KV.Checkpoints[0].Data) != "opaque sk-super-secret bytes" {
		t.Fatalf("Snapshot() redacted opaque KV payload: %+v", snapshot.KV.Checkpoints)
	}
	if err := session.Wipe(t.Context()); err != nil {
		t.Fatalf("Wipe() = %v", err)
	}
	if err := session.Rollback(t.Context(), snapshot); err != nil {
		t.Fatalf("Rollback() = %v", err)
	}
	restored, err := session.LoadKVCheckpoint(t.Context(), checkpoint.ID)
	if err != nil || string(restored.Data) != "opaque sk-super-secret bytes" {
		t.Fatalf("LoadKVCheckpoint(after rollback) = %+v, %v; snapshot rollback corrupted bytes", restored, err)
	}

	// Distinct secret-bearing values from different peers still conflict.
	for _, value := range []struct{ peer, value string }{{"peer-a", "first sk-super-secret"}, {"peer-b", "second sk-super-secret"}} {
		if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
			Key: "conflict-key", Kind: runtime.MemoryKindMemory, Value: []byte(value.value),
			Visibility: runtime.MemoryVisibilityAgent, SourcePeer: value.peer,
			Provenance: engine.Provenance{Source: "local"},
		}); err != nil {
			t.Fatalf("PutArtifact(%s) = %v", value.peer, err)
		}
	}
	conflicted, err := session.GetArtifact(t.Context(), "conflict-key")
	if err != nil || !conflicted.Conflict || conflicted.Version != 2 {
		t.Fatalf("GetArtifact(conflict) = %+v, %v; write-time redaction hid conflict", conflicted, err)
	}

	// ClearContext preserves context quarantine state.
	if err := session.QuarantineSession(t.Context(), "quarantine", engine.Provenance{Source: "controller"}); err != nil {
		t.Fatalf("QuarantineSession() = %v", err)
	}
	session.ClearContext()
	report := host.IsolationReport()
	if len(report.Sessions) != 1 || !report.Sessions[0].ContextQuarantined {
		t.Fatalf("ClearContext cleared context quarantine: %+v", report)
	}
	if err := session.Rollback(t.Context(), snapshot); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Rollback(quarantined) = %v, want unavailable guard", err)
	}
	_ = handle
}

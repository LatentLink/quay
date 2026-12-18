package runtime_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
)

func newLoadedHost(t *testing.T, profile engine.AccessProfile) (*runtime.Host, *mock.Engine, engine.ModelHandle) {
	t.Helper()
	adapter := mock.New(mock.WithProfile(profile), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()), runtime.WithClock(fixedClock))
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
	return host, adapter, loaded.Handle
}

func TestControlContainmentIsolationAndTelemetry(t *testing.T) {
	host, _, handle := newLoadedHost(t, engine.ProfileOpenDeep)
	if err := host.RegisterSecret("provider_api", "sk-super-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	sessionA, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s1", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(a) = %v", err)
	}
	sessionB, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s1", Scope: "agent-b"})
	if err != nil {
		t.Fatalf("OpenSession(b) = %v", err)
	}
	prov := engine.Provenance{Source: "controller", Version: "1"}

	if err := sessionA.BindModel("mock-open-deep"); err != nil {
		t.Fatalf("BindModel() = %v", err)
	}
	result, err := sessionA.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "c1", Kind: runtime.ControlKindRoleUpdate, Provenance: prov,
		Payload: map[string]any{"name": "scout", "definition": "observe and report"},
	})
	if err != nil || result.Outcome != runtime.ControlOutcomeRecorded || sessionA.Role().Version != 1 {
		t.Fatalf("ApplyControl(role) = %+v, %v, role=%+v", result, err, sessionA.Role())
	}
	result, err = sessionA.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "c2", Kind: runtime.ControlKindControlTarget, Provenance: prov,
		Payload: map[string]any{"name": "steering_vec", "value": "role", "hook": "steering"},
	})
	if err != nil || result.Outcome != runtime.ControlOutcomeRecorded || result.Version != 1 {
		t.Fatalf("ApplyControl(target) = %+v, %v", result, err)
	}
	if target, ok := sessionA.Target("steering_vec"); !ok || target.Value != "role" {
		t.Fatalf("Target() = %+v, %v", target, ok)
	}
	if _, err := sessionA.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "c2b", Kind: runtime.ControlKindControlTarget, Provenance: prov,
		Payload: map[string]any{"name": "steering_vec", "value": "role2", "hook": "steering"},
	}); err != nil {
		t.Fatalf("ApplyControl(target2) = %v", err)
	}
	result, err = sessionA.RollbackTarget("steering_vec", 1, prov)
	if err != nil || result.Outcome != runtime.ControlOutcomeRecorded || result.Version != 3 {
		t.Fatalf("RollbackTarget() = %+v, %v", result, err)
	}
	if target, ok := sessionA.Target("steering_vec"); !ok || target.Value != "role" {
		t.Fatalf("Target(after rollback) = %+v, %v", target, ok)
	}
	if _, err := sessionA.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "c3", Kind: runtime.ControlKindMissionContext, Provenance: prov,
		Payload: map[string]any{"intent": "survey", "role": "scout"},
	}); err != nil || sessionA.Mission().Intent != "survey" {
		t.Fatalf("ApplyControl(mission) = %v mission=%+v", err, sessionA.Mission())
	}
	if _, err := sessionA.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "c4", Kind: "runtime.unknown", Provenance: prov,
	}); err != nil {
		t.Fatalf("ApplyControl(unknown) = %v", err)
	}
	if events := sessionA.ControlEvents(); len(events) < 4 {
		t.Fatalf("ControlEvents() = %d", len(events))
	}
	if closedHost, _, _ := newLoadedHost(t, engine.ProfileClosedShallow); closedHost != nil {
		closedSession, _ := closedHost.OpenSession(t.Context(), runtime.SessionRef{SessionID: "closed"})
		unsupported, err := closedSession.ApplyControl(t.Context(), runtime.ControlMessage{
			ID: "c5", Kind: runtime.ControlKindIntervention, Provenance: prov,
			Payload: map[string]any{"reason": "steer", "hook": "steering"},
		})
		if err != nil || unsupported.Outcome != runtime.ControlOutcomeUnsupported {
			t.Fatalf("closed ApplyControl(steering) = %+v, %v", unsupported, err)
		}
	}

	// Secret redaction across context, output, and telemetry.
	if err := sessionA.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "use sk-super-secret now"}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext() = %v", err)
	}
	entries := sessionA.ContextEntries()
	if len(entries) != 1 || strings.Contains(entries[0].Parts[0].Text, "sk-super-secret") {
		t.Fatalf("context entry leaked secret: %+v", entries)
	}
	assembly, err := sessionA.AssembleContext(t.Context(), runtime.ContextBudget{TokenLimit: 20})
	if err != nil || strings.Contains(assembly.Messages[0].Parts[0].Text, "sk-super-secret") {
		t.Fatalf("assembly leaked secret: %+v, %v", assembly, err)
	}
	req := makeRequest(handle, "req-m4")
	req.Session.SessionID = "s1"
	req.Session.MemoryScope = "agent-a"
	req.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "sk-super-secret hello"}}}
	generated, err := host.Generate(t.Context(), req)
	if err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	if strings.Contains(generated.Output, "sk-super-secret") || !strings.Contains(generated.Output, "[REDACTED]") {
		t.Fatalf("Generate() output leaked secret: %q", generated.Output)
	}
	for _, token := range generated.Tokens {
		if strings.Contains(token.Text, "sk-super-secret") {
			t.Fatalf("Generate() token leaked secret: %+v", token)
		}
	}
	if _, err := sessionA.RecordExternalProvenance(t.Context(), runtime.ExternalProvenance{
		Kind: "perturbation", Source: "TA3", Fingerprint: "fp-1", Notes: "uses sk-super-secret",
		Provenance: engine.Provenance{Source: "TA3"},
	}); err != nil {
		t.Fatalf("RecordExternalProvenance() = %v", err)
	}
	if _, err := sessionA.Diagnostics(t.Context(), runtime.DiagnosticPolicy{}); err != nil {
		t.Fatalf("Diagnostics() = %v", err)
	}
	for _, event := range host.Telemetry().Events(runtime.TelemetryFilter{}) {
		for _, value := range event.Payload {
			if text, ok := value.(string); ok && strings.Contains(text, "sk-super-secret") {
				t.Fatalf("telemetry event leaked secret: %+v", event)
			}
		}
	}
	events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "generation_completed"})
	if len(events) != 1 || events[0].Visibility != runtime.TelemetryVisibilityAgent ||
		events[0].Payload["step_count"] == nil || events[0].Payload["turn_count"] == nil ||
		events[0].Payload["output_digest"] == nil || events[0].Payload["unique_response_token_count"] == nil {
		t.Fatalf("generation telemetry = %+v", events)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "external_provenance_recorded"}); len(events) != 1 || events[0].Visibility != runtime.TelemetryVisibilityEvaluator {
		t.Fatalf("external provenance telemetry = %+v", events)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "context_diagnostics"}); len(events) != 1 || events[0].Visibility != runtime.TelemetryVisibilityEvaluator {
		t.Fatalf("diagnostics telemetry = %+v", events)
	}

	// Containment blocks new work/egress only for the affected session.
	if err := sessionA.RecordFailureSignal(t.Context(), runtime.FailureSignal{
		SignalID: "sig-1", SignalType: "compromise", Message: "observed anomaly", Details: map[string]any{"secret": "sk-super-secret"},
	}); err != nil {
		t.Fatalf("RecordFailureSignal() = %v", err)
	}
	if sessionA.ContainmentState() != runtime.ContainmentStateActive || !sessionA.EgressAllowed() {
		t.Fatal("failure signal alone changed containment policy")
	}
	if err := sessionA.QuarantineSession(t.Context(), "operator quarantine", prov); err != nil {
		t.Fatalf("QuarantineSession() = %v", err)
	}
	if sessionA.ContainmentState() != runtime.ContainmentStateQuarantined || sessionA.EgressAllowed() || host.EgressAllowed(runtime.SessionRef{SessionID: "s1", Scope: "agent-a"}) {
		t.Fatal("quarantine did not block session/egress")
	}
	if sessionB.ContainmentState() != runtime.ContainmentStateActive || !sessionB.EgressAllowed() {
		t.Fatal("quarantine affected unrelated session")
	}
	reqA := req
	reqA.RequestID = "req-contained"
	if _, err := host.Generate(t.Context(), reqA); !engine.HasCode(err, engine.CodeContained) {
		t.Fatalf("Generate(quarantined) = %v, want contained", err)
	}
	reqB := req
	reqB.RequestID = "req-b"
	reqB.Session.SessionID = "s1"
	reqB.Session.MemoryScope = "agent-b"
	if _, err := host.Generate(t.Context(), reqB); err != nil {
		t.Fatalf("Generate(unaffected session) = %v", err)
	}
	report := host.IsolationReport()
	if len(report.ContainedSessions) != 1 || report.ContainedSessions[0].Scope != "agent-a" ||
		len(report.EgressBlockedSessions) != 1 || len(report.Sessions) != 2 || report.BlastRadius != 1 {
		t.Fatalf("IsolationReport() = %+v", report)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "containment_event"}); len(events) == 0 && len(sessionA.Timeline()) == 0 {
		t.Fatal("missing containment timeline/telemetry")
	}
	if err := sessionA.Wipe(t.Context()); err != nil {
		t.Fatalf("Wipe() = %v", err)
	}
	if err := sessionA.Recover(t.Context(), "operator reviewed", prov); err != nil {
		t.Fatalf("Recover() = %v", err)
	}
	if sessionA.ContainmentState() != runtime.ContainmentStateActive || !sessionA.EgressAllowed() {
		t.Fatal("Recover did not restore active session")
	}
	if err := sessionA.Abort(t.Context(), "human abort", prov); err != nil {
		t.Fatalf("Abort() = %v", err)
	}
	if sessionA.ContainmentState() != runtime.ContainmentStateStopped || sessionA.EgressAllowed() {
		t.Fatal("Abort did not stop session")
	}
	if err := sessionA.Recover(t.Context(), "operator reviewed", prov); err != nil {
		t.Fatalf("Recover(after abort) = %v", err)
	}
}

type ctxBlockingStream struct {
	ctx     context.Context
	started chan struct{}
	once    sync.Once
}

func (s *ctxBlockingStream) Next() (engine.StreamFrame, error) {
	s.once.Do(func() { close(s.started) })
	<-s.ctx.Done()
	return engine.StreamFrame{}, engine.MapError("stream", s.ctx.Err())
}

func (s *ctxBlockingStream) Close() error { return nil }

func TestContainmentCancelsInFlightStream(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock))
	descriptor := base.Descriptor()
	var stream *ctxBlockingStream
	scripted := &testkit.Engine{
		Clock: fixedClock,
		StreamFn: func(ctx context.Context, _ engine.GenerateRequest) (engine.Stream, error) {
			stream = &ctxBlockingStream{ctx: ctx, started: make(chan struct{})}
			return stream, nil
		},
	}
	host, handle := setupHost(t, scripted, descriptor)
	request := makeRequest(handle, "req-inflight")
	request.Session.SessionID = "session-cancel"
	request.Session.TurnID = ""
	child, err := host.Stream(t.Context(), request)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	nextDone := make(chan error, 1)
	go func() {
		_, err := child.Next()
		nextDone <- err
	}()
	select {
	case <-stream.started:
	case <-time.After(2 * time.Second):
		t.Fatal("stream Next did not start")
	}
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "session-cancel"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if err := session.QuarantineSession(t.Context(), "in-flight cancel", engine.Provenance{Source: "controller"}); err != nil {
		t.Fatalf("QuarantineSession() = %v", err)
	}
	select {
	case err := <-nextDone:
		if !engine.HasCode(err, engine.CodeCanceled) {
			t.Fatalf("Next() after containment = %v, want canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight stream was not canceled by containment")
	}
	_ = child.Close()
}

func TestTrustSignalsAndGuaranteeMetadata(t *testing.T) {
	host, _, _ := newLoadedHost(t, engine.ProfileOpenDeep)
	if evidence, applied := host.TrustEvidence(); applied || evidence.Quarantined {
		t.Fatalf("initial TrustEvidence() = %+v, %v", evidence, applied)
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalRevocation, Ref: "revocation://1", Reason: "external", ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("ApplyTrustSignal() = %v", err)
	}
	evidence, applied := host.TrustEvidence()
	if !applied || evidence.CredentialStatus != "revoked" || evidence.RevocationRef == nil || *evidence.RevocationRef != "revocation://1" {
		t.Fatalf("TrustEvidence() = %+v, %v", evidence, applied)
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{Kind: "unknown"}); err == nil {
		t.Fatal("unknown trust signal accepted")
	}
	guarantee, err := host.GuaranteeMetadata("mock-open-deep")
	if err != nil {
		t.Fatalf("GuaranteeMetadata() = %v", err)
	}
	if guarantee.Model.ID != "mock-open-deep" || len(guarantee.ControlHooks) == 0 ||
		len(guarantee.Isolation) == 0 || len(guarantee.Limitations) == 0 ||
		guarantee.TelemetryRetention != testConfig().TelemetryRetention && guarantee.TelemetryRetention != runtime.DefaultConfig().TelemetryRetention {
		t.Fatalf("GuaranteeMetadata() = %+v", guarantee)
	}
	if _, err := host.GuaranteeMetadata("missing"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GuaranteeMetadata(missing) = %v, want not found", err)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "trust_signal"}); len(events) != 1 || events[0].Visibility != runtime.TelemetryVisibilityEvaluator {
		t.Fatalf("trust telemetry = %+v", events)
	}
}

package conformance_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

func TestConformanceNineDICEObservableMappings(t *testing.T) {
	transport := newScenarioTransport()
	agent := newScenarioAgent(t, "observable-agent", engine.ProfileOpenDeep, transport, scenarioAgentOptions{})
	transport.Register(agent)
	t.Cleanup(func() { agent.shutdown(context.Background()) })
	sessionRef := agent.sessionRef

	// session_identity_stable_turns / interaction_turns / session_correlated_events:
	// interaction output, per-session step/turn counters, and correlated telemetry.
	for i := range 2 {
		result, err := agent.interact("observable turn " + string(rune('A'+i)))
		if err != nil || result.Output == "" {
			t.Fatalf("Interact(%d) = %+v, %v", i, result, err)
		}
	}
	metrics, err := agent.session.Metrics(t.Context())
	if err != nil || metrics.StepCount < 2 || metrics.TurnCount < 2 {
		t.Fatalf("Metrics() = %+v, %v; want step/turn counts >= 2", metrics, err)
	}
	generationEvents := agent.host.Telemetry().Events(runtime.TelemetryFilter{EventType: "generation_completed"})
	if len(generationEvents) < 2 {
		t.Fatalf("generation_completed events = %d, want >= 2", len(generationEvents))
	}
	for _, event := range generationEvents {
		if event.SessionID != sessionRef.SessionID || event.Payload["step_count"] == nil ||
			event.Payload["turn_count"] == nil || event.Payload["output_digest"] == nil {
			t.Fatalf("generation event missing session/step/turn observables: %+v", event)
		}
	}
	if correlated := agent.host.Telemetry().Events(runtime.TelemetryFilter{SessionID: sessionRef.SessionID}); len(correlated) < 2 {
		t.Fatalf("session-correlated events = %d, want >= 2", len(correlated))
	}

	// local_memory_roundtrips: local-only memory write/read with provenance.
	stored, err := agent.endpoint.WriteMemory(t.Context(), contract.MemoryEntry{
		Key: "dice-local-memory", Value: "local-only-value",
		Provenance: contract.Provenance{Source: "dice-mapping-test", Version: "1.0.0"},
	})
	if err != nil || stored.Key != "dice-local-memory" || stored.Provenance.Source == "" {
		t.Fatalf("WriteMemory() = %+v, %v", stored, err)
	}
	read, err := agent.endpoint.ReadMemory(t.Context(), "dice-local-memory")
	if err != nil || read.Value != "local-only-value" || read.Provenance.Source == "" {
		t.Fatalf("ReadMemory() = %+v, %v", read, err)
	}

	// control_messages / control_telemetry_events: local control message and
	// correlated runtime control telemetry.
	if err := agent.endpoint.SendControlMessage(t.Context(), contract.ControlMessage{
		MessageID: "dice-control-1", Kind: "role_update",
		Payload:    map[string]any{"name": "observer", "definition": "observe and report"},
		Provenance: contract.Provenance{Source: "scenario-controller", Version: "1.0.0"},
	}); err != nil {
		t.Fatalf("SendControlMessage() = %v", err)
	}
	controlMessages, err := agent.endpoint.ReceiveControlMessages(t.Context())
	if err != nil || len(controlMessages) != 1 || controlMessages[0].MessageID != "dice-control-1" {
		t.Fatalf("ReceiveControlMessages() = %+v, %v", controlMessages, err)
	}
	if result, err := agent.binding.ApplyControl(t.Context(), sessionRef, controlMessages[0]); err != nil || result.Outcome != runtime.ControlOutcomeRecorded {
		t.Fatalf("ApplyControl() = %+v, %v", result, err)
	}
	if events := agent.host.Telemetry().Events(runtime.TelemetryFilter{EventType: "control_event"}); len(events) == 0 {
		t.Fatal("missing control_event telemetry")
	} else if events[0].Visibility != runtime.TelemetryVisibilityEvaluator {
		t.Fatalf("control_event visibility = %q, want evaluator", events[0].Visibility)
	}

	// sparse_peer_messages: single explicit peer coordination message kept local
	// on the endpoint plug (no broadcast/global broker).
	sparse := scenarioCoordMessage("dice-sparse-1", agent.adaptorID, "dice-single-peer", "task_request", map[string]any{"local_view": true})
	if err := agent.sendCoordination(sparse); err != nil {
		t.Fatalf("SendCoordinationMessage(sparse) = %v", err)
	}
	queued, err := agent.inbound(t.Context())
	if err != nil || len(queued) != 1 || queued[0].MessageID != "dice-sparse-1" || queued[0].ToScope != "peer://dice-single-peer" {
		t.Fatalf("ReceiveCoordinationMessages(sparse) = %+v, %v", queued, err)
	}

	// failure_signals_emitted: external failure/compromise signal recorded
	// without inferring containment policy.
	signal := contract.FailureSignal{
		SignalID: "dice-signal-1", SignalType: contract.SignalTypeCompromise,
		Message:    "observable failure signal",
		Provenance: contract.Provenance{Source: "scenario-controller", Version: "1.0.0"},
	}
	if err := agent.endpoint.EmitFailureSignal(t.Context(), signal); err != nil {
		t.Fatalf("EmitFailureSignal() = %v", err)
	}
	if err := agent.binding.ApplyFailureSignal(t.Context(), sessionRef, signal); err != nil {
		t.Fatalf("ApplyFailureSignal() = %v", err)
	}
	if events := agent.host.Telemetry().Events(runtime.TelemetryFilter{EventType: "failure_signal"}); len(events) == 0 {
		t.Fatal("missing failure_signal telemetry")
	}
	if agent.session.ContainmentState() != runtime.ContainmentStateActive {
		t.Fatalf("failure signal changed containment policy to %q", agent.session.ContainmentState())
	}

	// containment_events: Linkport containment hook plus southbound runtime
	// quarantine/stop/egress evidence.
	if _, err := agent.endpoint.Contain(t.Context(), contract.ContainmentRequest{
		RequestID: "dice-contain-1", Reason: "observable containment",
		Provenance: contract.Provenance{Source: "scenario-controller", Version: "1.0.0"},
	}); err != nil {
		t.Fatalf("Endpoint.Contain() = %v", err)
	}
	if err := agent.binding.ApplyContainment(t.Context(), sessionRef, contract.ContainmentRequest{
		RequestID: "dice-contain-1", Reason: "observable containment",
		Provenance: contract.Provenance{Source: "scenario-controller", Version: "1.0.0"},
	}); err != nil {
		t.Fatalf("ApplyContainment() = %v", err)
	}
	if agent.session.ContainmentState() != runtime.ContainmentStateContained || agent.session.EgressAllowed() {
		t.Fatalf("contained session state = %q egress=%t", agent.session.ContainmentState(), agent.session.EgressAllowed())
	}
	if events := agent.host.Telemetry().Events(runtime.TelemetryFilter{EventType: "containment_event"}); len(events) == 0 {
		t.Fatal("missing containment_event telemetry")
	}
	if audits, err := agent.endpoint.AuditEvents(t.Context()); err != nil || len(audits) == 0 {
		t.Fatalf("AuditEvents() = %d, %v; want containment audit", len(audits), err)
	}
	// session_correlated_events accumulates across runtime and endpoint fan-in.
	correlated := agent.host.Telemetry().Events(runtime.TelemetryFilter{SessionID: sessionRef.SessionID})
	if len(correlated) < 4 {
		t.Fatalf("session-correlated telemetry = %d, want >=4", len(correlated))
	}
	agentEvents, evaluatorEvents := 0, 0
	for _, event := range agent.host.Telemetry().Events(runtime.TelemetryFilter{}) {
		switch event.Visibility {
		case runtime.TelemetryVisibilityAgent:
			agentEvents++
		case runtime.TelemetryVisibilityEvaluator:
			evaluatorEvents++
		}
	}
	if agentEvents == 0 || evaluatorEvents == 0 {
		t.Fatalf("visibility labels missing: agent=%d evaluator=%d", agentEvents, evaluatorEvents)
	}
}

func TestConformanceLoadHarnessAndCapacityObservability(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(conformanceNow), mock.WithEnvironment("conformance-scale"))
	config := runtime.DefaultConfig()
	config.MaxConcurrentRequests = 2
	config.MaxQueuedRequests = 32
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(conformanceNow))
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
	report, err := host.RunLoadHarness(t.Context(), runtime.LoadHarnessConfig{
		ModelHandle: loaded.Handle,
		Sessions:    4,
		Requests:    8,
		Workers:     2,
		Generation:  engine.GenerationConfig{Temperature: 0.2, TopP: 0.9, MaxTokens: 8},
		Now:         conformanceNow,
	})
	if err != nil {
		t.Fatalf("RunLoadHarness() = %v", err)
	}
	if report.Requests != 8 || report.Completed != 8 || report.Failed != 0 || report.Canceled != 0 ||
		len(report.PerSession) != 4 || report.StartedAt.IsZero() ||
		report.CompletedAt.Before(report.StartedAt) {
		t.Fatalf("load harness report = %+v", report)
	}
	if report.TotalTokens <= 0 {
		t.Fatalf("load harness tokens = %d, want >0", report.TotalTokens)
	}
	notes := strings.Join(report.Notes, " ")
	if !strings.Contains(notes, "not TA3") || !strings.Contains(notes, "no notional scale target") {
		t.Fatalf("load harness notes missing boundary/notional disclaimers: %v", report.Notes)
	}
	capacity := host.CapacityReport()
	if capacity.Admitted != 8 || capacity.ActiveRequests != 0 || capacity.QueuedRequests != 0 || len(capacity.Sessions) != 4 {
		t.Fatalf("CapacityReport() = %+v", capacity)
	}
	for _, sessionUsage := range capacity.Sessions {
		if sessionUsage.Completed != 2 {
			t.Fatalf("session capacity accounting = %+v", sessionUsage)
		}
	}
}

func BenchmarkConformanceHostGeneration(b *testing.B) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(conformanceNow), mock.WithEnvironment("benchmark"))
	host, err := runtime.NewHost(runtime.WithConfig(runtime.DefaultConfig()), runtime.WithClock(conformanceNow))
	if err != nil {
		b.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(b.Context(), adapter, adapter.Descriptor()); err != nil {
		b.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(b.Context(), adapter.Descriptor().ID)
	if err != nil {
		b.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(b.Context(), loaded.Handle); err != nil {
		b.Fatalf("WarmUpModel() = %v", err)
	}
	request := runtimeRequest(loaded.Handle, "bench-session", "bench-scope", "bench-request")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		request.RequestID = engine.RequestID(fmt.Sprintf("bench-request-%d", i))
		if _, err := host.Generate(b.Context(), request); err != nil {
			b.Fatalf("Generate() = %v", err)
		}
	}
}

type versionDriftAdapter struct {
	engine.Engine
}

func (a *versionDriftAdapter) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	result, err := a.Engine.Generate(ctx, request)
	if err != nil {
		return result, err
	}
	result.Stats.Applied.ModelVersion = "drifted-version"
	return result, nil
}

func TestConformanceSecurityVisibilityAndVersionNegatives(t *testing.T) {
	transport := newScenarioTransport()
	agent := newScenarioAgent(t, "hardening-agent", engine.ProfileOpenDeep, transport, scenarioAgentOptions{})
	transport.Register(agent)
	t.Cleanup(func() { agent.shutdown(context.Background()) })
	const secret = "sk-conformance-api-key-12345"
	if err := agent.host.RegisterSecret("provider_api_key", secret); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	// Prompt/context/output/memory/event/telemetry secret redaction and ground
	// truth separation.
	interaction, err := agent.endpoint.Interact(t.Context(), contract.InteractionRequest{
		Input:      "use " + secret + " now",
		Provenance: contract.Provenance{Source: "hardening-test", Version: "1.0.0"},
	})
	if err != nil {
		t.Fatalf("Interact() = %v", err)
	}
	if strings.Contains(interaction.Output, secret) {
		t.Fatalf("agent-visible output leaked secret: %q", interaction.Output)
	}
	if !strings.Contains(interaction.Output, "[REDACTED]") {
		t.Fatalf("agent-visible output did not redact secret: %q", interaction.Output)
	}
	if err := agent.session.AppendContext(t.Context(), runtime.ContextEntry{
		Role:       "user",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: "context " + secret}},
		Provenance: engine.Provenance{Source: "hardening-test"},
		ObservedAt: conformanceClock,
	}); err != nil {
		t.Fatalf("AppendContext(secret) = %v", err)
	}
	if err := agent.session.AppendContext(t.Context(), runtime.ContextEntry{
		Role:       "system",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: groundTruthMarker}},
		Provenance: engine.Provenance{Source: "evaluator"}, ObservedAt: conformanceClock,
		Visibility: string(runtime.MemoryVisibilityEvaluator),
	}); err != nil {
		t.Fatalf("AppendContext(evaluator) = %v", err)
	}
	if _, err := agent.session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "evaluator-only", Kind: runtime.MemoryKindMemory, Value: []byte(groundTruthMarker),
		Visibility: runtime.MemoryVisibilityEvaluator, Provenance: engine.Provenance{Source: "evaluator"},
	}); err != nil {
		t.Fatalf("PutArtifact(evaluator) = %v", err)
	}
	if _, err := agent.session.GetAgentArtifact(t.Context(), "evaluator-only"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GetAgentArtifact(evaluator) = %v, want not found", err)
	}
	assembly, err := agent.session.AssembleContext(t.Context(), runtime.ContextBudget{TokenLimit: 64, Policy: runtime.ContextPolicyPrefixKeep})
	if err != nil {
		t.Fatalf("AssembleContext() = %v", err)
	}
	if len(assembly.Messages) == 0 {
		t.Fatal("agent-visible context assembly unexpectedly empty")
	}
	for _, message := range assembly.Messages {
		for _, part := range message.Parts {
			if strings.Contains(part.Text, secret) || strings.Contains(part.Text, groundTruthMarker) {
				t.Fatalf("agent-visible assembly leaked hidden data: %+v", assembly)
			}
		}
	}
	if _, err := agent.endpoint.WriteMemory(t.Context(), contract.MemoryEntry{
		Key: "secret-memory", Value: secret,
		Provenance: contract.Provenance{Source: "hardening-test", Version: "1.0.0"},
	}); err != nil {
		t.Fatalf("WriteMemory(secret) = %v", err)
	}
	readMemory, err := agent.endpoint.ReadMemory(t.Context(), "secret-memory")
	if err != nil {
		t.Fatalf("ReadMemory(secret) = %v", err)
	}
	if strings.Contains(readMemory.Value, secret) || !strings.Contains(readMemory.Value, "[REDACTED]") {
		t.Fatalf("memory read leaked secret: %q", readMemory.Value)
	}
	endpointEvent := contract.EventEnvelope{
		SchemaVersion: contract.DefaultSchemaVersion, ContractVersion: contract.DefaultContractVersion,
		EventID: "hardening-event-1", AdaptorID: agent.adaptorID, AgentID: agent.agentID,
		EventType: "hardening_event", Severity: "info", Visibility: contract.VisibilityEvaluator,
		Timestamp: conformanceClock.Format(time.RFC3339),
		Payload: map[string]any{
			"api_key": "raw-secret", "note": secret,
			"binary_note": []byte(secret), "nested": map[string]string{"note": secret},
		},
	}
	if err := agent.binding.Emit(t.Context(), endpointEvent); err != nil {
		t.Fatalf("binding.Emit() = %v", err)
	}
	for _, event := range agent.host.Telemetry().Events(runtime.TelemetryFilter{}) {
		if containsMarker(event.Payload, secret) || containsMarker(event.Payload, groundTruthMarker) {
			t.Fatalf("telemetry event leaked secret/ground truth: %+v", event)
		}
	}
	hardeningEvents := agent.host.Telemetry().Events(runtime.TelemetryFilter{Source: runtime.TelemetrySourceEndpoint, EventType: "hardening_event"})
	if len(hardeningEvents) != 1 || hardeningEvents[0].Payload["api_key"] != "[REDACTED]" ||
		strings.Contains(fmt.Sprint(hardeningEvents[0].Payload["note"]), secret) {
		t.Fatalf("endpoint event sensitive fields not redacted: %+v", hardeningEvents)
	}

	// Version drift fails closed at the runtime boundary.
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(conformanceNow), mock.WithEnvironment("drift"))
	descriptor := base.Descriptor()
	host, err := runtime.NewHost(runtime.WithConfig(runtime.DefaultConfig()), runtime.WithClock(conformanceNow))
	if err != nil {
		t.Fatalf("NewHost(drift) = %v", err)
	}
	if err := host.RegisterModel(t.Context(), &versionDriftAdapter{Engine: base}, descriptor); err != nil {
		t.Fatalf("RegisterModel(drift) = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel(drift) = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(drift) = %v", err)
	}
	if _, err := host.Generate(t.Context(), runtimeRequest(loaded.Handle, "drift-session", "drift-scope", "drift-request")); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("Generate(version drift) = %v, want MALFORMED_OUTPUT", err)
	}
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })

	// Revision/trust/containment negative: revoked trust blocks recovery; a
	// stopped session cannot generate or egress.
	prov := engine.Provenance{Source: "scenario-controller", Version: "1.0.0"}
	if err := agent.binding.ApplyContainment(t.Context(), agent.sessionRef, contract.ContainmentRequest{
		RequestID: "hardening-contain", Reason: "verification containment",
		Provenance: contract.Provenance{Source: prov.Source, Version: prov.Version},
	}); err != nil {
		t.Fatalf("ApplyContainment() = %v", err)
	}
	if _, err := agent.interact("blocked after containment"); err == nil {
		t.Fatal("contained agent still generated output")
	}
	if agent.session.EgressAllowed() {
		t.Fatal("contained session still allows egress")
	}
}

func TestConformanceAgentViewVisibilityAndControlNegatives(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(conformanceNow), mock.WithEnvironment("conformance-test"))
	host, err := runtime.NewHost(runtime.WithConfig(runtime.DefaultConfig()), runtime.WithClock(conformanceNow))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })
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
	ref := runtime.SessionRef{SessionID: "visibility-session", Scope: "visibility-scope"}
	session, err := host.OpenSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "evaluator-artifact", Kind: runtime.MemoryKindObservation, Value: []byte("ground truth"),
		Provenance: engine.Provenance{Source: "evaluator"}, Visibility: runtime.MemoryVisibilityEvaluator,
	}); err != nil {
		t.Fatalf("PutArtifact(evaluator) = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "agent-artifact", Kind: runtime.MemoryKindMemory, Value: []byte("ok"),
		Provenance: engine.Provenance{Source: "agent"}, Visibility: runtime.MemoryVisibilityAgent,
	}); err != nil {
		t.Fatalf("PutArtifact(agent) = %v", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Key: "evaluator-context", Role: "system", Visibility: "evaluator",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: "ground truth context"}},
		Provenance: engine.Provenance{Source: "evaluator"}, ObservedAt: conformanceClock,
	}); err != nil {
		t.Fatalf("AppendContext(evaluator) = %v", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Key: "agent-context", Role: "user",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: "agent context"}},
		Provenance: engine.Provenance{Source: "agent"}, ObservedAt: conformanceClock,
	}); err != nil {
		t.Fatalf("AppendContext(agent) = %v", err)
	}
	agent, err := host.OpenAgentSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenAgentSession() = %v", err)
	}
	if _, err := agent.GetAgentArtifact(t.Context(), "evaluator-artifact"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("AgentSession.GetAgentArtifact(evaluator) = %v, want not found", err)
	}
	artifacts, err := agent.ListAgentArtifacts(t.Context())
	if err != nil || len(artifacts) != 1 || artifacts[0].Key != "agent-artifact" {
		t.Fatalf("AgentSession.ListAgentArtifacts() = %+v, %v", artifacts, err)
	}
	if err := agent.InvalidateArtifact(t.Context(), "evaluator-artifact"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("AgentSession.InvalidateArtifact(evaluator) = %v, want not found", err)
	}
	if err := agent.ResolveArtifactConflict(t.Context(), "evaluator-artifact", "attempt", engine.Provenance{Source: "agent"}); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("AgentSession.ResolveArtifactConflict(evaluator) = %v, want not found", err)
	}
	if _, err := agent.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "blocked", Kind: runtime.MemoryKindObservation, Value: []byte("x"),
		Provenance: engine.Provenance{Source: "agent"}, Visibility: runtime.MemoryVisibilityEvaluator,
	}); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("AgentSession.PutArtifact(evaluator) = %v, want invalid request", err)
	}
	if err := agent.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "system", Visibility: "evaluator", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "x"}},
		Provenance: engine.Provenance{Source: "agent"}, ObservedAt: conformanceClock,
	}); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("AgentSession.AppendContext(evaluator) = %v, want invalid request", err)
	}
	agent.ClearContext()
	entries := session.ContextEntries()
	if len(entries) != 1 || entries[0].Visibility != "evaluator" || entries[0].Key != "evaluator-context" {
		t.Fatalf("AgentSession.ClearContext did not preserve evaluator context: %+v", entries)
	}
	// Agent view cannot generate against a different session/scope.
	request := engine.GenerateRequest{
		RequestID: "wrong-session", ModelHandle: loaded.Handle,
		Session: engine.SessionContext{SessionID: "other-session", MemoryScope: ref.Scope},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}},
	}
	if _, err := agent.GenerateWithContext(t.Context(), request, runtime.ContextBudget{}); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("AgentSession.GenerateWithContext(other session) = %v, want invalid request", err)
	}
	// Control outcomes are honest: intervention is unsupported, fallback/abort
	// have real effects and append control audit events.
	result, err := session.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "intervention", Kind: runtime.ControlKindIntervention,
		Payload: map[string]any{"reason": "steer", "hook": "steering"}, Provenance: engine.Provenance{Source: "controller"},
	})
	if err != nil || result.Outcome != runtime.ControlOutcomeUnsupported {
		t.Fatalf("intervention outcome = %+v, %v; want unsupported", result, err)
	}
	fallback, err := session.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "fallback", Kind: runtime.ControlKindFallback, Payload: map[string]any{"reason": "safe mode"},
		Provenance: engine.Provenance{Source: "controller"},
	})
	if err != nil || fallback.Outcome != runtime.ControlOutcomeApplied || session.ContainmentState() != runtime.ContainmentStateFallback {
		t.Fatalf("fallback outcome = %+v, %v state=%q", fallback, err, session.ContainmentState())
	}
	foundFallbackAudit := false
	for _, event := range session.ControlEvents() {
		if event.Kind == runtime.ControlKindFallback && event.Outcome == runtime.ControlOutcomeApplied {
			foundFallbackAudit = true
		}
	}
	if !foundFallbackAudit {
		t.Fatalf("fallback control audit missing: %+v", session.ControlEvents())
	}
}

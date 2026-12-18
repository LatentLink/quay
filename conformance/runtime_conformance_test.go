package conformance_test

import (
	"context"
	"strings"
	"testing"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

func runtimeRequest(handle engine.ModelHandle, session, scope, requestID string) engine.GenerateRequest {
	seed := int64(7)
	return engine.GenerateRequest{
		RequestID:   engine.RequestID(requestID),
		ModelHandle: handle,
		Session: engine.SessionContext{
			SessionID:   engine.SessionID(session),
			TurnID:      "conformance-turn",
			MemoryScope: scope,
		},
		Context: []engine.Message{{Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "role"}}}},
		Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "conformance runtime request"}}},
		Config:  engine.GenerationConfig{Temperature: 0.2, TopP: 0.9, TopK: 4, MaxTokens: 8, Seed: &seed},
		Cache:   engine.CacheRequest{PromptCache: engine.PromptCacheSession},
	}
}

func runtimeArtifact(key, value string, visibility runtime.MemoryVisibility) runtime.MemoryArtifact {
	confidence := 0.8
	return runtime.MemoryArtifact{
		Key:        key,
		Kind:       runtime.MemoryKindMemory,
		Value:      []byte(value),
		Provenance: engine.Provenance{Source: "local", Version: "1"},
		Confidence: &confidence,
		Visibility: visibility,
		ObservedAt: conformanceClock,
	}
}

type oomSessionAdapter struct {
	engine.Engine
	failSession engine.SessionID
}

func (a *oomSessionAdapter) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
	if request.Session.SessionID == a.failSession {
		return engine.GenerationResult{}, engine.NewError(engine.ErrOOM, engine.CodeOOM, "generate", "out of memory")
	}
	return a.Engine.Generate(ctx, request)
}

func TestConformanceCrossSessionOOMEvictionBlastRadius(t *testing.T) {
	base := newMock(engine.ProfileOpenDeep)
	descriptor := base.Descriptor()
	fallback := newMock(engine.ProfileClosedShallow)
	fallbackDescriptor := fallback.Descriptor()

	config := runtime.DefaultConfig()
	config.MaxConcurrentRequests = 2
	config.Recovery = runtime.RecoveryPolicy{BlastRadius: runtime.RecoveryBlastRadiusSession}
	config.FallbackModels = map[engine.ModelID]engine.ModelID{descriptor.ID: fallbackDescriptor.ID}
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(conformanceNow))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), &oomSessionAdapter{Engine: base, failSession: "agent-a"}, descriptor); err != nil {
		t.Fatalf("RegisterModel(primary) = %v", err)
	}
	if err := host.RegisterModel(t.Context(), fallback, fallbackDescriptor); err != nil {
		t.Fatalf("RegisterModel(fallback) = %v", err)
	}
	primaryLoaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel(primary) = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), primaryLoaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(primary) = %v", err)
	}
	fallbackLoaded, err := host.LoadModel(t.Context(), fallbackDescriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel(fallback) = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), fallbackLoaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(fallback) = %v", err)
	}

	refA := runtime.SessionRef{SessionID: "agent-a", Scope: "scope"}
	refB := runtime.SessionRef{SessionID: "agent-b", Scope: "scope"}
	sessionA, err := host.OpenSession(t.Context(), refA)
	if err != nil {
		t.Fatalf("OpenSession(a) = %v", err)
	}
	sessionB, err := host.OpenSession(t.Context(), refB)
	if err != nil {
		t.Fatalf("OpenSession(b) = %v", err)
	}
	if err := sessionA.BindModel(descriptor.ID); err != nil {
		t.Fatalf("BindModel(a) = %v", err)
	}
	if err := sessionB.BindModel(descriptor.ID); err != nil {
		t.Fatalf("BindModel(b) = %v", err)
	}
	if err := sessionA.AppendContext(t.Context(), runtime.ContextEntry{
		Key: "a-ctx", Role: "user",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: "alpha context"}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: conformanceClock,
	}); err != nil {
		t.Fatalf("AppendContext(a) = %v", err)
	}
	if err := sessionB.AppendContext(t.Context(), runtime.ContextEntry{
		Key: "b-ctx", Role: "user",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: "beta context"}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: conformanceClock,
	}); err != nil {
		t.Fatalf("AppendContext(b) = %v", err)
	}
	if _, err := sessionB.PutArtifact(t.Context(), runtimeArtifact("b-artifact", "beta-value", runtime.MemoryVisibilityAgent)); err != nil {
		t.Fatalf("PutArtifact(b) = %v", err)
	}

	if _, err := host.Generate(t.Context(), runtimeRequest(primaryLoaded.Handle, "agent-a", "scope", "req-oom")); !engine.HasCode(err, engine.CodeOOM) {
		t.Fatalf("Generate(OOM) = %v, want OUT_OF_MEMORY", err)
	}
	if status, ok := host.ModelStatus(primaryLoaded.Handle); !ok || status != runtime.ModelStatusDegraded {
		t.Fatalf("primary model status = %q, %v, want degraded", status, ok)
	}
	if capacity := host.CapacityReport(); !capacity.Degraded {
		t.Fatalf("CapacityReport() = %+v, want degraded", capacity)
	}
	if entries := sessionB.ContextEntries(); len(entries) != 1 || entries[0].Parts[0].Text != "beta context" {
		t.Fatalf("unrelated session context changed after OOM: %+v", entries)
	}
	if artifact, err := sessionB.GetAgentArtifact(t.Context(), "b-artifact"); err != nil || string(artifact.Value) != "beta-value" {
		t.Fatalf("unrelated session artifact changed after OOM: %+v, %v", artifact, err)
	}
	if !sessionB.EgressAllowed() || sessionB.ContainmentState() != runtime.ContainmentStateActive {
		t.Fatalf("unrelated session containment changed after OOM: state=%q egress=%t", sessionB.ContainmentState(), sessionB.EgressAllowed())
	}
	if result, err := host.Generate(t.Context(), runtimeRequest(primaryLoaded.Handle, "agent-b", "scope", "req-b")); err != nil || result.SessionID != "agent-b" {
		t.Fatalf("Generate(unaffected session) = %+v, %v", result, err)
	}

	report, err := host.Recover(t.Context(), runtime.RecoveryRequest{
		Action:  runtime.RecoveryActionRestartModel,
		ModelID: descriptor.ID,
		Session: refA,
		Reason:  "operator restart",
	})
	if !engine.HasCode(err, engine.CodeUnavailable) || report.Allowed || len(report.Affected) != 2 {
		t.Fatalf("Recover(restart under session blast radius) = %+v, %v; want denied with 2 affected", report, err)
	}
	if sessionB.BoundModel() != descriptor.ID || !sessionB.EgressAllowed() {
		t.Fatalf("denied restart disturbed unrelated session B: bound=%q egress=%t", sessionB.BoundModel(), sessionB.EgressAllowed())
	}
	fallbackReport, err := host.Recover(t.Context(), runtime.RecoveryRequest{
		Action:  runtime.RecoveryActionFallbackSession,
		ModelID: descriptor.ID,
		Session: refA,
		Reason:  "fallback affected session only",
	})
	if err != nil || !fallbackReport.Allowed || !fallbackReport.Completed {
		t.Fatalf("Recover(fallback_session) = %+v, %v", fallbackReport, err)
	}
	if sessionA.BoundModel() != fallbackDescriptor.ID {
		t.Fatalf("session A bound model = %q, want fallback %q", sessionA.BoundModel(), fallbackDescriptor.ID)
	}
	if sessionB.BoundModel() != descriptor.ID {
		t.Fatalf("fallback_session changed unrelated session B bound model to %q", sessionB.BoundModel())
	}
	if len(host.Telemetry().Events(runtime.TelemetryFilter{EventType: "availability_event"})) == 0 {
		t.Fatal("missing availability telemetry for OOM degradation")
	}
}

func TestConformanceRuntimeContainmentVisibilityAndRedaction(t *testing.T) {
	adapter := newMock(engine.ProfileOpenDeep)
	host, err := runtime.NewHost(runtime.WithConfig(runtime.DefaultConfig()), runtime.WithClock(conformanceNow))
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
	const secret = "sk-conformance-secret"
	if err := host.RegisterSecret("provider_api", secret); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	prov := engine.Provenance{Source: "controller", Version: "1"}

	refA := runtime.SessionRef{SessionID: "contain-a", Scope: "scope"}
	refB := runtime.SessionRef{SessionID: "visible-b", Scope: "scope"}
	refC := runtime.SessionRef{SessionID: "quarantine-c", Scope: "scope"}
	sessionA, err := host.OpenSession(t.Context(), refA)
	if err != nil {
		t.Fatalf("OpenSession(a) = %v", err)
	}
	sessionB, err := host.OpenSession(t.Context(), refB)
	if err != nil {
		t.Fatalf("OpenSession(b) = %v", err)
	}
	sessionC, err := host.OpenSession(t.Context(), refC)
	if err != nil {
		t.Fatalf("OpenSession(c) = %v", err)
	}

	// Visibility separation and context/prompt redaction.
	if _, err := sessionB.PutArtifact(t.Context(), runtimeArtifact("public", "agent value", runtime.MemoryVisibilityAgent)); err != nil {
		t.Fatalf("PutArtifact(public) = %v", err)
	}
	if _, err := sessionB.PutArtifact(t.Context(), runtimeArtifact("ground-truth", "EVALUATOR_ONLY_GROUND_TRUTH", runtime.MemoryVisibilityEvaluator)); err != nil {
		t.Fatalf("PutArtifact(evaluator) = %v", err)
	}
	agentArtifacts, err := sessionB.ListAgentArtifacts(t.Context())
	if err != nil || len(agentArtifacts) != 1 || agentArtifacts[0].Key != "public" {
		t.Fatalf("ListAgentArtifacts() = %+v, %v", agentArtifacts, err)
	}
	if _, err := sessionB.GetAgentArtifact(t.Context(), "ground-truth"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GetAgentArtifact(evaluator) = %v, want not found", err)
	}
	if all, err := sessionB.ListArtifacts(t.Context()); err != nil || len(all) != 2 {
		t.Fatalf("ListArtifacts() = %+v, %v", all, err)
	}
	if err := sessionB.AppendContext(t.Context(), runtime.ContextEntry{
		Key: "secret-ctx", Role: "user",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: "prompt " + secret}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: conformanceClock,
	}); err != nil {
		t.Fatalf("AppendContext(secret) = %v", err)
	}
	if err := sessionB.AppendContext(t.Context(), runtime.ContextEntry{
		Key: "evaluator-ctx", Role: "system",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: "EVALUATOR_ONLY_GROUND_TRUTH"}},
		Provenance: engine.Provenance{Source: "evaluator"}, ObservedAt: conformanceClock,
		Visibility: string(runtime.MemoryVisibilityEvaluator),
	}); err != nil {
		t.Fatalf("AppendContext(evaluator) = %v", err)
	}
	for _, entry := range sessionB.ContextEntries() {
		if strings.Contains(entry.Parts[0].Text, secret) {
			t.Fatalf("context entry leaked secret: %+v", entry)
		}
	}
	assembly, err := sessionB.AssembleContext(t.Context(), runtime.ContextBudget{TokenLimit: 32, Policy: runtime.ContextPolicyPrefixKeep})
	if err != nil {
		t.Fatalf("AssembleContext() = %v", err)
	}
	if len(assembly.Messages) == 0 {
		t.Fatal("agent-visible context assembly unexpectedly empty")
	}
	for _, message := range assembly.Messages {
		for _, part := range message.Parts {
			if strings.Contains(part.Text, secret) || strings.Contains(part.Text, "EVALUATOR_ONLY_GROUND_TRUTH") {
				t.Fatalf("agent-visible context assembly leaked hidden data: %+v", assembly)
			}
		}
	}
	bReq := runtimeRequest(loaded.Handle, "visible-b", "scope", "req-visible")
	bReq.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "use " + secret}}}
	bResult, err := host.Generate(t.Context(), bReq)
	if err != nil {
		t.Fatalf("Generate(b) = %v", err)
	}
	if strings.Contains(bResult.Output, secret) || !strings.Contains(bResult.Output, "[REDACTED]") {
		t.Fatalf("agent-visible output leaked secret: %q", bResult.Output)
	}
	for _, token := range bResult.Tokens {
		if strings.Contains(token.Text, secret) {
			t.Fatalf("agent-visible token leaked secret: %+v", token)
		}
	}
	if host.RedactString(secret) != "[REDACTED]" {
		t.Fatalf("RedactString() = %q", host.RedactString(secret))
	}

	// Stop cancels in-flight stream and blocks new work/egress only for session A.
	streamReq := runtimeRequest(loaded.Handle, "contain-a", "scope", "req-stop")
	stream, err := host.Stream(t.Context(), streamReq)
	if err != nil {
		t.Fatalf("Stream(a) = %v", err)
	}
	if err := sessionA.Stop(t.Context(), "operator stop", prov); err != nil {
		t.Fatalf("Stop(a) = %v", err)
	}
	if sessionA.ContainmentState() != runtime.ContainmentStateStopped || sessionA.EgressAllowed() || host.EgressAllowed(refA) {
		t.Fatalf("Stop did not stop session A: state=%q egress=%t", sessionA.ContainmentState(), sessionA.EgressAllowed())
	}
	if _, err := stream.Next(); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("in-flight stream after Stop = %v, want CANCELED", err)
	}
	_ = stream.Close()
	if _, err := host.Generate(t.Context(), runtimeRequest(loaded.Handle, "contain-a", "scope", "req-contained")); !engine.HasCode(err, engine.CodeContained) {
		t.Fatalf("Generate(stopped session) = %v, want CONTAINED", err)
	}
	if len(sessionA.Timeline()) == 0 {
		t.Fatal("missing containment timeline for session A")
	}

	// Quarantine session C; local data quarantine requires wipe before recover.
	if _, err := sessionC.PutArtifact(t.Context(), runtimeArtifact("c-artifact", "quarantine me", runtime.MemoryVisibilityAgent)); err != nil {
		t.Fatalf("PutArtifact(c) = %v", err)
	}
	if err := sessionC.QuarantineSession(t.Context(), "operator quarantine", prov); err != nil {
		t.Fatalf("QuarantineSession(c) = %v", err)
	}
	if sessionC.ContainmentState() != runtime.ContainmentStateQuarantined || sessionC.EgressAllowed() || host.EgressAllowed(refC) {
		t.Fatalf("QuarantineSession did not contain session C: state=%q egress=%t", sessionC.ContainmentState(), sessionC.EgressAllowed())
	}
	if _, err := host.Generate(t.Context(), runtimeRequest(loaded.Handle, "quarantine-c", "scope", "req-quarantine")); !engine.HasCode(err, engine.CodeContained) {
		t.Fatalf("Generate(quarantined session) = %v, want CONTAINED", err)
	}
	if err := sessionC.Recover(t.Context(), "too early", prov); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Recover(quarantined data) = %v, want unavailable", err)
	}

	// Unrelated session B remains operational and egress-allowed.
	bResult2, err := host.Generate(t.Context(), runtimeRequest(loaded.Handle, "visible-b", "scope", "req-b-after-containment"))
	if err != nil || bResult2.SessionID != "visible-b" {
		t.Fatalf("Generate(unaffected session B) = %+v, %v", bResult2, err)
	}
	if !sessionB.EgressAllowed() || sessionB.ContainmentState() != runtime.ContainmentStateActive {
		t.Fatalf("unrelated session B affected by containment: state=%q egress=%t", sessionB.ContainmentState(), sessionB.EgressAllowed())
	}
	isolation := host.IsolationReport()
	if isolation.BlastRadius != 2 || len(isolation.ContainedSessions) != 2 {
		t.Fatalf("IsolationReport() = %+v, want blast radius 2 (A stopped, C quarantined)", isolation)
	}
	agentEvents, evaluatorEvents := 0, 0
	for _, event := range host.Telemetry().Events(runtime.TelemetryFilter{}) {
		switch event.Visibility {
		case runtime.TelemetryVisibilityAgent:
			agentEvents++
		case runtime.TelemetryVisibilityEvaluator:
			evaluatorEvents++
		}
		for _, value := range event.Payload {
			if text, ok := value.(string); ok && strings.Contains(text, secret) {
				t.Fatalf("telemetry event leaked secret: %+v", event)
			}
		}
	}
	if agentEvents == 0 || evaluatorEvents == 0 {
		t.Fatalf("telemetry visibility labels missing: agent=%d evaluator=%d", agentEvents, evaluatorEvents)
	}
	if len(host.Telemetry().Events(runtime.TelemetryFilter{EventType: "containment_event"})) == 0 {
		t.Fatal("missing containment telemetry events")
	}
}

func TestConformanceRuntimeSessionCacheKVAndArtifactIsolation(t *testing.T) {
	adapter := newMock(engine.ProfileOpenDeep)
	host, err := runtime.NewHost(runtime.WithConfig(runtime.DefaultConfig()), runtime.WithClock(conformanceNow))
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
	sessionA, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "shared-session", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(a) = %v", err)
	}
	sessionB, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "shared-session", Scope: "agent-b"})
	if err != nil {
		t.Fatalf("OpenSession(b) = %v", err)
	}
	// Same SessionID but different MemoryScope must not share prompt cache/KV/artifacts.
	reqA := runtimeRequest(loaded.Handle, "shared-session", "agent-a", "req-cache-a1")
	reqA.Cache = engine.CacheRequest{PromptCache: engine.PromptCacheSession}
	if _, err := host.Generate(t.Context(), reqA); err != nil {
		t.Fatalf("Generate(a1) = %v", err)
	}
	reqA2 := reqA
	reqA2.RequestID = "req-cache-a2"
	if _, err := host.Generate(t.Context(), reqA2); err != nil {
		t.Fatalf("Generate(a2) = %v", err)
	}
	reqB := reqA
	reqB.RequestID = "req-cache-b1"
	reqB.Session.MemoryScope = "agent-b"
	resultB, err := host.Generate(t.Context(), reqB)
	if err != nil {
		t.Fatalf("Generate(b1) = %v", err)
	}
	if resultB.Stats.Cache.PromptCacheHit || resultB.Stats.Cache.PromptCacheReusedTokens != 0 {
		t.Fatalf("cross-scope prompt cache bleed: %+v", resultB.Stats.Cache)
	}
	handleA, err := sessionA.NewKVHandle(t.Context())
	if err != nil {
		t.Fatalf("NewKVHandle(a) = %v", err)
	}
	if err := sessionB.ValidateKVHandle(t.Context(), handleA); err == nil {
		t.Fatal("session B accepted session A KV handle")
	}
	if _, err := sessionA.PutArtifact(t.Context(), runtimeArtifact("shared-key", "agent-a-value", runtime.MemoryVisibilityAgent)); err != nil {
		t.Fatalf("PutArtifact(a) = %v", err)
	}
	if _, err := sessionB.GetArtifact(t.Context(), "shared-key"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GetArtifact(b) = %v, want isolated not found", err)
	}
	if _, err := sessionA.SaveKVCheckpoint(t.Context(), []byte("kv-a")); err != nil {
		t.Fatalf("SaveKVCheckpoint(a) = %v", err)
	}
	if checkpoints, err := sessionB.ListKVCheckpoints(t.Context()); err != nil || len(checkpoints) != 0 {
		t.Fatalf("ListKVCheckpoints(b) = %+v, %v, want isolated empty", checkpoints, err)
	}
}

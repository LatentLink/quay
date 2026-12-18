package linkport_test

import (
	"testing"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	binding "github.com/LatentLink/quay/adapters/driving/linkport"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

func TestH2BindingDefaultContainmentTargetsAgentScope(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow), mock.WithEnvironment("test-env"))
	descriptor := adapter.Descriptor()
	host, handle := newHost(t, adapter, descriptor)
	bound, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test",
		SessionScope: "agent-scope", MemorySessionID: "memory",
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	memorySession, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "memory", Scope: "agent-scope"})
	if err != nil {
		t.Fatalf("OpenSession(memory) = %v", err)
	}
	if err := memorySession.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "memory-context"}},
		Provenance: engine.Provenance{Source: "test"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext(memory) = %v", err)
	}
	interactionSession, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "interaction-1", Scope: "agent-scope"})
	if err != nil {
		t.Fatalf("OpenSession(interaction) = %v", err)
	}
	if err := interactionSession.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "interaction-context"}},
		Provenance: engine.Provenance{Source: "test"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext(interaction) = %v", err)
	}
	if err := bound.ApplyContainment(t.Context(), runtime.SessionRef{}, contract.ContainmentRequest{
		RequestID: "scope-contain", Reason: "agent compromised",
		Provenance: contract.Provenance{Source: "controller"},
	}); err != nil {
		t.Fatalf("ApplyContainment(default scope) = %v", err)
	}
	for name, session := range map[string]*runtime.Session{"memory": memorySession, "interaction": interactionSession} {
		if session.ContainmentState() != runtime.ContainmentStateContained || session.EgressAllowed() {
			t.Fatalf("%s session state=%q egress=%t", name, session.ContainmentState(), session.EgressAllowed())
		}
	}
	if entries := memorySession.ContextEntries(); len(entries) != 1 || entries[0].Parts[0].Text != "memory-context" {
		t.Fatalf("reversible binding containment destroyed memory context: %+v", entries)
	}
	if _, err := bound.Interact(t.Context(), contract.InteractionRequest{
		SessionID: "interaction-1", Input: "blocked while contained",
	}); err == nil {
		t.Fatal("Interact succeeded while scope contained")
	}
	if err := host.ReleaseScope(t.Context(), "agent-scope", "operator release", engine.Provenance{Source: "controller"}); err != nil {
		t.Fatalf("ReleaseScope() = %v", err)
	}
	if entries := interactionSession.ContextEntries(); len(entries) != 1 || entries[0].Parts[0].Text != "interaction-context" {
		t.Fatalf("release destroyed interaction context: %+v", entries)
	}
}

func TestH2BindingInteractUsesAtomicContextAssembly(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow), mock.WithEnvironment("test-env"))
	descriptor := adapter.Descriptor()
	host, handle := newHost(t, adapter, descriptor)
	bound, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test",
		SessionScope: "agent-scope", MemorySessionID: "memory",
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "interaction-1", Scope: "agent-scope"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "remembered-context"}},
		Provenance: engine.Provenance{Source: "test"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext() = %v", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "evaluator-secret"}},
		Visibility: "evaluator", Provenance: engine.Provenance{Source: "evaluator"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext(evaluator) = %v", err)
	}
	result, err := bound.Interact(t.Context(), contract.InteractionRequest{
		SessionID: "interaction-1", Input: "hello",
	})
	if err != nil {
		t.Fatalf("Interact() = %v", err)
	}
	if result.Output == "" {
		t.Fatal("Interact() returned empty output")
	}
	events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "context_assembled"})
	if len(events) == 0 {
		t.Fatal("binding Interact did not use atomic context assembly path")
	}
	assembled := events[0]
	if messages, ok := assembled.Payload["message_count"].(int); !ok || messages != 1 {
		t.Fatalf("context_assembled message_count = %v, want 1 (evaluator excluded)", assembled.Payload["message_count"])
	}
}

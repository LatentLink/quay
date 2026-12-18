package linkport_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	binding "github.com/LatentLink/quay/adapters/driving/linkport"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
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
	// An explicit scope must match the adapter/target scope; cross-agent scope
	// containment is rejected without affecting another scope.
	other, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "other", Scope: "other-agent"})
	if err := bound.ApplyContainment(t.Context(), runtime.SessionRef{}, contract.ContainmentRequest{
		RequestID: "wrong-scope", Reason: "wrong scope target", Scope: "other-agent",
		Provenance: contract.Provenance{Source: "controller"},
	}); err == nil {
		t.Fatal("ApplyContainment accepted cross-agent scope")
	}
	if other.ContainmentState() != runtime.ContainmentStateActive || !other.EgressAllowed() {
		t.Fatalf("cross-agent scope containment affected other scope: state=%q egress=%t", other.ContainmentState(), other.EgressAllowed())
	}
	if err := bound.ApplyContainment(t.Context(), runtime.SessionRef{}, contract.ContainmentRequest{
		RequestID: "scope-contain", Reason: "agent compromised", Scope: "agent-scope",
		Provenance: contract.Provenance{Source: "controller"},
	}); err != nil {
		t.Fatalf("ApplyContainment(matching scope) = %v", err)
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
	// Empty session id defaults to the endpoint memory session ref.
	if _, err := bound.Interact(t.Context(), contract.InteractionRequest{Input: "default-session"}); err != nil {
		t.Fatalf("Interact(empty session id) = %v", err)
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

func TestH3BindingDefaultDeadlineAndPriority(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	captured := make(chan engine.GenerateRequest, 1)
	scripted := &testkit.Engine{
		Clock: fixedNow,
		GenerateFn: func(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
			select {
			case captured <- request:
			default:
			}
			<-ctx.Done()
			return engine.GenerationResult{}, engine.MapError("generate", ctx.Err())
		},
	}
	host, handle := newHost(t, scripted, descriptor)
	bound, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test",
		SessionScope: "agent-scope", DefaultDeadline: 40 * time.Millisecond, DefaultPriority: 7,
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	start := time.Now()
	_, err = bound.Interact(t.Context(), contract.InteractionRequest{SessionID: "s1", Input: "hello"})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("Interact with expired default deadline succeeded")
	}
	structured, ok := errors.AsType[*contract.StructuredError](err)
	if !ok || structured == nil || structured.Envelope.Category != contract.ErrorCategoryTimeout {
		t.Fatalf("Interact(default deadline) = %v, want structured timeout", err)
	}
	if elapsed > time.Second {
		t.Fatalf("Interact default deadline took %s, want bounded", elapsed)
	}
	select {
	case request := <-captured:
		if request.Priority != 7 || request.Deadline.IsZero() {
			t.Fatalf("generation request priority/deadline = %d/%v", request.Priority, request.Deadline)
		}
	case <-time.After(time.Second):
		t.Fatal("Generate was not invoked")
	}
	if _, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, SessionScope: "scope", DefaultDeadline: -time.Second,
	}); err == nil {
		t.Fatal("negative default deadline accepted")
	}
}

func TestH4BindingOptionalContainmentProviderHooks(t *testing.T) {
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
	req := contract.ContainmentRequest{
		RequestID: "hook-contain", Reason: "endpoint containment", Scope: "agent-scope",
		Provenance: contract.Provenance{Source: "controller"},
	}
	if err := bound.ContainContainment(t.Context(), req); err != nil {
		t.Fatalf("ContainContainment() = %v", err)
	}
	if !host.ScopeContained("agent-scope") {
		t.Fatal("ContainContainment did not contain adapter scope")
	}
	if err := bound.ReleaseContainment(t.Context(), contract.ContainmentRequest{
		RequestID: "hook-release", Reason: "operator release", Scope: "agent-scope",
		Provenance: contract.Provenance{Source: "controller"},
	}); err != nil {
		t.Fatalf("ReleaseContainment() = %v", err)
	}
	if host.ScopeContained("agent-scope") {
		t.Fatal("ReleaseContainment did not release adapter scope")
	}
	if err := bound.ContainContainment(t.Context(), contract.ContainmentRequest{
		RequestID: "cross-scope", Reason: "wrong scope", Scope: "other-agent",
	}); err == nil {
		t.Fatal("ContainContainment accepted cross-agent scope")
	}
	if err := bound.ReleaseContainment(t.Context(), contract.ContainmentRequest{
		RequestID: "cross-release", Reason: "wrong scope", Scope: "other-agent",
	}); err == nil {
		t.Fatal("ReleaseContainment accepted cross-agent scope")
	}
}

func TestH5BindingHelpersRejectForeignSessionScope(t *testing.T) {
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
	foreign := runtime.SessionRef{SessionID: "x", Scope: "other-agent"}
	if err := bound.ApplyContainment(t.Context(), foreign, contract.ContainmentRequest{
		RequestID: "foreign-contain", Reason: "wrong agent",
	}); err == nil {
		t.Fatal("ApplyContainment accepted foreign session scope")
	}
	if _, err := bound.ApplyControl(t.Context(), foreign, contract.ControlMessage{
		MessageID: "foreign-control", Kind: "role_update",
		Payload: map[string]any{"name": "scout", "definition": "observe"},
	}); err == nil {
		t.Fatal("ApplyControl accepted foreign session scope")
	}
	if err := bound.ApplyFallback(t.Context(), foreign, contract.FallbackRequest{RequestID: "f", Reason: "x"}); err == nil {
		t.Fatal("ApplyFallback accepted foreign session scope")
	}
	if err := bound.ApplyFailureSignal(t.Context(), foreign, contract.FailureSignal{
		SignalID: "s", SignalType: contract.SignalTypeCompromise, Message: "x",
	}); err == nil {
		t.Fatal("ApplyFailureSignal accepted foreign session scope")
	}
	if host.ScopeContained("other-agent") {
		t.Fatal("foreign session scope was contained")
	}
}

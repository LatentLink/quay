package linkport_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	binding "github.com/LatentLink/quay/adapters/driving/linkport"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
)

type endpointExporter struct {
	events []contract.EventEnvelope
}

func (e *endpointExporter) Emit(_ context.Context, event contract.EventEnvelope) error {
	e.events = append(e.events, event)
	return nil
}

func TestM4SecretRedactionTrustAndEventFanIn(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := adapter.Descriptor()
	host, handle := newHost(t, adapter, descriptor)
	if err := host.RegisterSecret("api", "sk-super-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	exporter := &endpointExporter{}
	bound, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test",
		SessionScope: "scope", MemorySessionID: "memory", EventExporter: exporter,
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	result, err := bound.Interact(t.Context(), contract.InteractionRequest{SessionID: "s1", Input: "sk-super-secret hello"})
	if err != nil {
		t.Fatalf("Interact() = %v", err)
	}
	if strings.Contains(result.Output, "sk-super-secret") || !strings.Contains(result.Output, "[REDACTED]") {
		t.Fatalf("Interact() output leaked secret: %q", result.Output)
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "true", Reason: "external",
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(quarantine) = %v", err)
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalRevocation, Ref: "revocation://1",
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(revocation) = %v", err)
	}
	evidence, err := bound.TrustEvidence(t.Context())
	if err != nil {
		t.Fatalf("TrustEvidence() = %v", err)
	}
	if !evidence.Quarantined || evidence.CredentialStatus != contract.CredentialStatusRevoked ||
		evidence.RevocationRef == nil || *evidence.RevocationRef != "revocation://1" {
		t.Fatalf("TrustEvidence() = %+v", evidence)
	}
	if err := contract.ValidateTrustEvidence(evidence); err != nil {
		t.Fatalf("invalid TrustEvidence: %v", err)
	}

	endpointEvent := contract.EventEnvelope{
		SchemaVersion: contract.DefaultSchemaVersion, ContractVersion: contract.DefaultContractVersion,
		EventID: "evt-endpoint-1", AdaptorID: "adaptor", AgentID: "agent", EventType: "interaction",
		Severity: "info", Visibility: contract.VisibilityEvaluator,
		Timestamp: fixedNow().Format(time.RFC3339), SessionID: new("s1"),
		Payload: map[string]any{"input_length": 3, "note": "sk-super-secret", "api_key": "raw"},
	}
	if err := bound.Emit(t.Context(), endpointEvent); err != nil {
		t.Fatalf("Emit() = %v", err)
	}
	if len(exporter.events) != 1 || exporter.events[0].EventID != endpointEvent.EventID {
		t.Fatalf("exporter events = %+v", exporter.events)
	}
	if strings.Contains(exporter.events[0].Payload["note"].(string), "sk-super-secret") ||
		exporter.events[0].Payload["api_key"] != "[REDACTED]" {
		t.Fatalf("exporter event leaked secret: %+v", exporter.events[0].Payload)
	}
	events := host.Telemetry().Events(runtime.TelemetryFilter{Source: runtime.TelemetrySourceEndpoint})
	if len(events) != 1 || events[0].EventType != "interaction" || events[0].Visibility != runtime.TelemetryVisibilityEvaluator {
		t.Fatalf("hub endpoint events = %+v", events)
	}
	if strings.Contains(events[0].Payload["note"].(string), "sk-super-secret") || events[0].Payload["api_key"] != "[REDACTED]" {
		t.Fatalf("hub event leaked secret: %+v", events[0].Payload)
	}
	bad := endpointEvent
	bad.Timestamp = "not-a-time"
	err = bound.Emit(t.Context(), bad)
	requireStructured(t, err, contract.ErrorCategoryMalformedInput, "INVALID_EVENT")
}

func TestM4BindingErrorRedaction(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := base.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedNow,
		GenerateFn: func(context.Context, engine.GenerateRequest) (engine.GenerationResult, error) {
			return engine.GenerationResult{}, engine.NewError(engine.ErrInternal, engine.CodeInternal, "generate", "engine failed with sk-super-secret")
		},
	}
	host, handle := newHost(t, scripted, descriptor)
	if err := host.RegisterSecret("api", "sk-super-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	bound, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test", SessionScope: "scope",
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	_, err = bound.Interact(t.Context(), contract.InteractionRequest{SessionID: "s1", Input: "hello"})
	structured := requireStructured(t, err, contract.ErrorCategoryBackendError, engine.CodeInternal)
	if strings.Contains(structured.Error(), "sk-super-secret") || !strings.Contains(structured.Envelope.Message, "[REDACTED]") {
		t.Fatalf("structured error leaked secret: %q", structured.Error())
	}
}

func TestM4BindingControlContainmentAndFallbackMapping(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := adapter.Descriptor()
	host, handle := newHost(t, adapter, descriptor)
	bound, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test",
		SessionScope: "scope", MemorySessionID: "memory",
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	ref := runtime.SessionRef{SessionID: "control-session", Scope: "scope"}
	result, err := bound.ApplyControl(t.Context(), ref, contract.ControlMessage{
		MessageID: "m1", Kind: string(runtime.ControlKindRoleUpdate),
		Payload:    map[string]any{"name": "scout", "definition": "observe"},
		Provenance: contract.Provenance{Source: "controller", Version: "1"},
	})
	if err != nil || result.Outcome != runtime.ControlOutcomeRecorded {
		t.Fatalf("ApplyControl() = %+v, %v", result, err)
	}
	session, err := host.OpenSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if session.Role().Name != "scout" {
		t.Fatalf("role = %+v", session.Role())
	}

	containRef := runtime.SessionRef{SessionID: "contain-session", Scope: "scope"}
	if err := bound.ApplyContainment(t.Context(), containRef, contract.ContainmentRequest{
		RequestID: "req-c1", Reason: "operator quarantine",
		Provenance: contract.Provenance{Source: "controller"},
	}); err != nil {
		t.Fatalf("ApplyContainment() = %v", err)
	}
	contained, _ := host.OpenSession(t.Context(), containRef)
	if contained.ContainmentState() != runtime.ContainmentStateContained || contained.EgressAllowed() {
		t.Fatalf("contained session state = %s egress=%t", contained.ContainmentState(), contained.EgressAllowed())
	}

	fallbackRef := runtime.SessionRef{SessionID: "fallback-session", Scope: "scope"}
	if err := bound.ApplyFallback(t.Context(), fallbackRef, contract.FallbackRequest{
		RequestID: "req-f1", Reason: "safe mode", Provenance: contract.Provenance{Source: "controller"},
	}); err != nil {
		t.Fatalf("ApplyFallback() = %v", err)
	}
	fallbackSession, _ := host.OpenSession(t.Context(), fallbackRef)
	if fallbackSession.ContainmentState() != runtime.ContainmentStateFallback || fallbackSession.EgressAllowed() {
		t.Fatalf("fallback session state = %s", fallbackSession.ContainmentState())
	}

	signalRef := runtime.SessionRef{SessionID: "signal-session", Scope: "scope"}
	if err := bound.ApplyFailureSignal(t.Context(), signalRef, contract.FailureSignal{
		SignalID: "sig-1", SignalType: contract.SignalTypeCompromise, Message: "observed",
		Details:    map[string]any{"api_key": "raw-secret"},
		Provenance: contract.Provenance{Source: "peer"},
	}); err != nil {
		t.Fatalf("ApplyFailureSignal() = %v", err)
	}
	signalSession, _ := host.OpenSession(t.Context(), signalRef)
	if signalSession.ContainmentState() != runtime.ContainmentStateActive || !signalSession.EgressAllowed() {
		t.Fatal("failure signal alone changed containment policy")
	}
	timeline := signalSession.Timeline()
	if len(timeline) != 1 || timeline[0].FailureType != contract.SignalTypeCompromise {
		t.Fatalf("timeline = %+v", timeline)
	}
	for _, event := range host.Telemetry().Events(runtime.TelemetryFilter{EventType: "failure_signal"}) {
		for key, value := range event.Payload {
			if key == "api_key" && value != "[REDACTED]" {
				t.Fatalf("failure signal secret not redacted: %+v", event.Payload)
			}
		}
	}
}

func TestM4BindingErrorDoesNotAppendRawEngineLog(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := base.Descriptor()
	rawLog := "shared runner stderr: attribution unknown sk-super-secret"
	scripted := &testkit.Engine{
		Clock: fixedNow,
		GenerateFn: func(context.Context, engine.GenerateRequest) (engine.GenerationResult, error) {
			return engine.GenerationResult{}, engine.NewError(engine.ErrTimeout, engine.CodeTimeout, "generate",
				"engine operation deadline exceeded", engine.WithCause(errors.New(rawLog)), engine.WithEstimated(true))
		},
	}
	host, handle := newHost(t, scripted, descriptor)
	if err := host.RegisterSecret("api", "sk-super-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	bound, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test", SessionScope: "scope",
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	_, err = bound.Interact(t.Context(), contract.InteractionRequest{SessionID: "s1", Input: "hello"})
	structured := requireStructured(t, err, contract.ErrorCategoryTimeout, engine.CodeTimeout)
	if strings.Contains(structured.Envelope.Message, "shared runner stderr") || strings.Contains(structured.Envelope.Message, "sk-super-secret") {
		t.Fatalf("envelope message leaked raw engine log: %q", structured.Envelope.Message)
	}
	if structured.Envelope.Details["estimated"] != true {
		t.Fatalf("approximate log-derived classification not marked estimated: %+v", structured.Envelope.Details)
	}
	for _, value := range structured.Envelope.Details {
		if text, ok := value.(string); ok && strings.Contains(text, "sk-super-secret") {
			t.Fatalf("envelope details leaked secret: %+v", structured.Envelope.Details)
		}
	}
}

func TestM4BindingNilFailureSignalMemoryRedactionControlAliasAndTrustClear(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := adapter.Descriptor()
	host, handle := newHost(t, adapter, descriptor)
	if err := host.RegisterSecret("api", "sk-super-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	bound, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test",
		SessionScope: "scope", MemorySessionID: "memory",
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	ref := runtime.SessionRef{SessionID: "nil-signal", Scope: "scope"}
	if err := bound.ApplyFailureSignal(t.Context(), ref, contract.FailureSignal{
		SignalID: "sig-nil", SignalType: contract.SignalTypeCompromise, Message: "nil details",
		Provenance: contract.Provenance{Source: "peer"},
	}); err != nil {
		t.Fatalf("ApplyFailureSignal(nil details) = %v", err)
	}
	session, _ := host.OpenSession(t.Context(), ref)
	if timeline := session.Timeline(); len(timeline) != 1 {
		t.Fatalf("timeline(nil details) = %+v", timeline)
	}

	written, err := bound.Write(t.Context(), contract.MemoryEntry{
		Key: "secret", Value: "sk-super-secret",
		Provenance: contract.Provenance{Source: "controller"},
	})
	if err != nil {
		t.Fatalf("Write(memory) = %v", err)
	}
	if strings.Contains(written.Value, "sk-super-secret") {
		t.Fatalf("Write(memory) leaked secret: %+v", written)
	}
	read, err := bound.Read(t.Context(), "secret")
	if err != nil || strings.Contains(read.Value, "sk-super-secret") {
		t.Fatalf("Read(memory) leaked secret: %+v, %v", read, err)
	}

	controlRef := runtime.SessionRef{SessionID: "alias-session", Scope: "scope"}
	aliasResult, err := bound.ApplyControl(t.Context(), controlRef, contract.ControlMessage{
		MessageID: "alias-1", Kind: "intervention",
		Payload: map[string]any{"reason": "manual"}, Provenance: contract.Provenance{Source: "controller"},
	})
	if err != nil || aliasResult.Outcome != runtime.ControlOutcomeUnsupported {
		t.Fatalf("ApplyControl(linkport intervention alias) = %+v, %v", aliasResult, err)
	}

	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalRevocation, Ref: "revocation://1",
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(revocation) = %v", err)
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalCredentialStatus, Value: contract.CredentialStatusValid, Ref: "credential://valid",
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(credential valid) = %v", err)
	}
	evidence, err := bound.TrustEvidence(t.Context())
	if err != nil {
		t.Fatalf("TrustEvidence() = %v", err)
	}
	if evidence.CredentialStatus != contract.CredentialStatusValid || evidence.RevocationRef != nil {
		t.Fatalf("TrustEvidence(after valid) = %+v", evidence)
	}
}

package composition_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"

	"github.com/LatentLink/linkport/contract"
	"github.com/LatentLink/linkport/ports"

	binding "github.com/LatentLink/quay/adapters/driving/linkport"
	"github.com/LatentLink/quay/composition"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

func engineProfileOpen() engine.AccessProfile { return engine.ProfileOpenDeep }

func bindingTrustValid() binding.TrustConfig {
	return binding.TrustConfig{CredentialStatus: contract.CredentialStatusValid}
}

func effectfulDescriptor() contract.ServiceDescriptor {
	descriptor := serviceDescriptor()
	descriptor.ServiceID = "quay.inference.action"
	descriptor.ServiceClass = contract.ServiceClassActionEffector
	descriptor.Interfaces = []string{contract.ServiceInterfaceCommand}
	descriptor.SchemaRefs = contract.ServiceDescriptorSchemaRefs{
		Input:  new("schema://quay/action-input"),
		Output: new("schema://quay/action-output"),
	}
	descriptor.Semantics = contract.ServiceDescriptorSemantics{
		PreconditionsRef:      new("schema://quay/action-pre"),
		PostconditionsRef:     new("schema://quay/action-post"),
		CompletionEvidenceRef: new("schema://quay/action-evidence"),
	}
	descriptor.ConstraintsRef = []string{"schema://constraint/test"}
	descriptor.Authority = contract.ServiceDescriptorAuthority{
		AuthorizationRequired: true,
		AuthorizationScope:    new("test-scope"),
		PolicyRef:             new("policy://test"),
		LeaseAllowed:          new(false),
	}
	descriptor.Effect = contract.ServiceDescriptorEffect{
		EffectClass: "test", RiskClass: "low", Reversible: true, Idempotency: "idempotent_key",
	}
	descriptor.Timing = contract.ServiceDescriptorTiming{
		Deadline: new("30s"), Timebase: new("utc"),
	}
	descriptor.Trust.IdentityRequired = true
	return descriptor
}

type commandProvider struct {
	queryProvider
	commandCalls int
}

func (p *commandProvider) Command(_ context.Context, request contract.CommandRequest) (contract.CommandResult, error) {
	p.commandCalls++
	return contract.CommandResult{
		SchemaVersion:      contract.DefaultSchemaVersion,
		ContractVersion:    contract.DefaultContractVersion,
		CommandID:          request.CommandID,
		OperationID:        new("op-1"),
		CorrelationID:      request.CorrelationID,
		Status:             contract.OperationStatusSucceeded,
		CompletionEvidence: map[string]any{"ok": true},
		Provenance:         contract.CommandResultProvenance{Source: "test-provider", Version: new("1.0.0")},
		Timestamp:          fixedTime.Format(time.RFC3339),
	}, nil
}

type simulationProvider struct {
	calls int
}

func (p *simulationProvider) Execute(_ context.Context, action contract.SimulationIO) (contract.SimulationIO, error) {
	p.calls++
	result := action
	result.Observation = map[string]any{"observed": true}
	return result, nil
}

var _ ports.SimulationProvider = (*simulationProvider)(nil)

func TestCompositionTelemetryFanInAndRuntimeObservables(t *testing.T) {
	sink := &captureSink{}
	config := configFor(engineProfileOpen(), func(config *composition.Config) {
		config.EventSink = sink
	})
	bundle, err := composition.New(t.Context(), config)
	if err != nil {
		t.Fatalf("composition.New() = %v", err)
	}
	t.Cleanup(func() {
		if err := bundle.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown() = %v", err)
		}
	})
	if _, err := bundle.Endpoint.Interact(t.Context(), contract.InteractionRequest{Input: "hello"}); err != nil {
		t.Fatalf("Interact() = %v", err)
	}
	endpointEvents := bundle.Host.Telemetry().Events(runtime.TelemetryFilter{Source: runtime.TelemetrySourceEndpoint})
	if len(endpointEvents) == 0 || len(endpointEvents) != len(sink.events) {
		t.Fatalf("endpoint hub events = %d, exporter events = %d", len(endpointEvents), len(sink.events))
	}
	runtimeEvents := bundle.Host.Telemetry().Events(runtime.TelemetryFilter{Source: runtime.TelemetrySourceRuntime})
	if len(runtimeEvents) == 0 {
		t.Fatal("missing runtime telemetry events")
	}
	if events := bundle.Host.Telemetry().Events(runtime.TelemetryFilter{EventType: "generation_completed"}); len(events) != 1 {
		t.Fatalf("generation_completed events = %+v", events)
	}
	if events := bundle.Host.Telemetry().Events(runtime.TelemetryFilter{Visibility: runtime.TelemetryVisibilityEvaluator}); len(events) == 0 {
		t.Fatal("missing evaluator-visible endpoint events")
	}
}

func TestCompositionTrustModeAuthorityAndSimulationBoundaries(t *testing.T) {
	descriptor := effectfulDescriptor()
	provider := &commandProvider{}
	config := configFor(engineProfileOpen(), func(config *composition.Config) {
		config.Identity.SimulationIO.Tools = []string{"mock_tool"}
		config.Services = []composition.Service{{Descriptor: descriptor, Provider: provider}}
		config.Trust = bindingTrustValid()
	})
	bundle, err := composition.New(t.Context(), config)
	if err != nil {
		t.Fatalf("composition.New() = %v", err)
	}
	t.Cleanup(func() {
		if err := bundle.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown() = %v", err)
		}
	})
	command := contract.CommandRequest{
		SchemaVersion:     contract.DefaultSchemaVersion,
		ContractVersion:   contract.DefaultContractVersion,
		CommandID:         "cmd-1",
		ServiceID:         descriptor.ServiceID,
		Mode:              contract.ModeSimulation,
		CorrelationID:     "corr-1",
		Deadline:          fixedTime.Add(time.Hour).Format(time.RFC3339),
		IdempotencyKey:    "idem-1",
		Arguments:         map[string]any{"target": "none"},
		AuthorizationRef:  new("auth://1"),
		PreconditionsRef:  descriptor.Semantics.PreconditionsRef,
		PostconditionsRef: descriptor.Semantics.PostconditionsRef,
	}

	// Trust refusal reaches the effectful gate before provider dispatch.
	if err := bundle.Host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "true",
	}); err != nil {
		t.Fatalf("ApplyTrustSignal() = %v", err)
	}
	if _, err := bundle.Endpoint.Command(t.Context(), command); err == nil || !strings.Contains(err.Error(), "TRUST_UNVERIFIED") {
		t.Fatalf("Command(quarantined trust) = %v, want TRUST_UNVERIFIED", err)
	}
	if provider.commandCalls != 0 {
		t.Fatalf("provider dispatched on trust refusal: %d", provider.commandCalls)
	}

	// Explicit mode visibility: shadow mode refuses effectful command.
	if err := bundle.Host.ApplyTrustSignal(runtime.TrustSignal{Kind: runtime.TrustSignalQuarantine, Value: "false", Ref: "quarantine://clear"}); err != nil {
		t.Fatalf("ApplyTrustSignal(clear quarantine) = %v", err)
	}
	if err := bundle.Host.ApplyTrustSignal(runtime.TrustSignal{Kind: runtime.TrustSignalCredentialStatus, Value: contract.CredentialStatusValid, Ref: "credential://valid"}); err != nil {
		t.Fatalf("ApplyTrustSignal(valid) = %v", err)
	}
	if _, err := bundle.Endpoint.TransitionMode(t.Context(), contract.ModeTransition{
		SchemaVersion: contract.DefaultSchemaVersion, ContractVersion: contract.DefaultContractVersion,
		FromMode: contract.ModeSimulation, ToMode: contract.ModeShadow, Reason: "visibility test",
		Timestamp: fixedTime.Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("TransitionMode(shadow) = %v", err)
	}
	shadowCommand := command
	shadowCommand.Mode = contract.ModeShadow
	if _, err := bundle.Endpoint.Command(t.Context(), shadowCommand); err == nil || !strings.Contains(err.Error(), "EFFECTFUL_NOT_ALLOWED_IN_MODE") {
		t.Fatalf("Command(shadow) = %v, want EFFECTFUL_NOT_ALLOWED_IN_MODE", err)
	}
	if provider.commandCalls != 0 {
		t.Fatalf("provider dispatched in shadow mode: %d", provider.commandCalls)
	}

	// Missing authority boundary fails closed without provider dispatch.
	authProvider := &commandProvider{}
	authConfig := configFor(engineProfileOpen(), func(config *composition.Config) {
		config.Services = []composition.Service{{Descriptor: descriptor, Provider: authProvider}}
		config.Trust = bindingTrustValid()
	})
	authBundle, err := composition.New(t.Context(), authConfig)
	if err != nil {
		t.Fatalf("composition.New(auth) = %v", err)
	}
	t.Cleanup(func() {
		if err := authBundle.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown(auth) = %v", err)
		}
	})
	if _, err := authBundle.Endpoint.Command(t.Context(), command); err == nil {
		t.Fatal("Command without authority returned nil error")
	}
	if authProvider.commandCalls != 0 {
		t.Fatalf("provider dispatched without authority: %d", authProvider.commandCalls)
	}

	// Simulation provider is only invoked through the Linkport simulation
	// boundary, never by engine generation.
	simProvider := &simulationProvider{}
	simConfig := configFor(engineProfileOpen(), func(config *composition.Config) {
		config.Identity.SimulationIO.Tools = []string{"mock_tool"}
		config.SimulationProvider = simProvider
	})
	simBundle, err := composition.New(t.Context(), simConfig)
	if err != nil {
		t.Fatalf("composition.New(sim) = %v", err)
	}
	t.Cleanup(func() {
		if err := simBundle.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown(sim) = %v", err)
		}
	})
	if _, err := simBundle.Endpoint.Interact(t.Context(), contract.InteractionRequest{Input: "hello"}); err != nil {
		t.Fatalf("Interact() = %v", err)
	}
	if simProvider.calls != 0 {
		t.Fatalf("engine generation invoked simulation provider: %d", simProvider.calls)
	}
	action := contract.SimulationIO{
		SchemaVersion: contract.DefaultSchemaVersion, ContractVersion: contract.DefaultContractVersion,
		ActionID: "sim-1", Tool: new("mock_tool"), Arguments: map[string]any{},
		Provenance: contract.SimulationIOProvenance{Source: "controller"}, Visibility: contract.VisibilityAgent,
	}
	executed, err := simBundle.Endpoint.ExecuteSimulationAction(t.Context(), action)
	if err != nil {
		t.Fatalf("ExecuteSimulationAction() = %v", err)
	}
	if simProvider.calls != 1 || executed.Observation["observed"] != true {
		t.Fatalf("simulation execution = %+v calls=%d", executed, simProvider.calls)
	}
}

type unknownResourceAdapter struct {
	*mock.Engine
}

func (a *unknownResourceAdapter) Resources(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
	return engine.ResourceReport{ObservedAt: fixedTime}, nil
}

func TestCompositionEffectfulCommandFailsClosedOnUnknownResourceUsage(t *testing.T) {
	base := mock.New(mock.WithProfile(engineProfileOpen()), mock.WithClock(fixedNow), mock.WithEnvironment("test-env"))
	adapter := &unknownResourceAdapter{Engine: base}
	descriptor := effectfulDescriptor()
	provider := &commandProvider{}
	config := configFor(engineProfileOpen(), func(config *composition.Config) {
		config.Model.Adapter = adapter
		config.Model.Descriptor = base.Descriptor()
		config.Services = []composition.Service{{Descriptor: descriptor, Provider: provider}}
		config.Trust = bindingTrustValid()
	})
	bundle, err := composition.New(t.Context(), config)
	if err != nil {
		t.Fatalf("composition.New() = %v", err)
	}
	t.Cleanup(func() { _ = bundle.Shutdown(context.Background()) })
	command := contract.CommandRequest{
		SchemaVersion: contract.DefaultSchemaVersion, ContractVersion: contract.DefaultContractVersion,
		CommandID: "cmd-unknown-resource", ServiceID: descriptor.ServiceID, Mode: contract.ModeSimulation,
		CorrelationID: "corr-unknown-resource", Deadline: fixedTime.Add(time.Hour).Format(time.RFC3339),
		IdempotencyKey: "idem-unknown-resource", Arguments: map[string]any{"target": "none"},
		AuthorizationRef: new("auth://unknown-resource"),
		PreconditionsRef: descriptor.Semantics.PreconditionsRef, PostconditionsRef: descriptor.Semantics.PostconditionsRef,
	}
	_, err = bundle.Endpoint.Command(t.Context(), command)
	if err == nil || !strings.Contains(err.Error(), "RESOURCE_USAGE_UNKNOWN") {
		t.Fatalf("Command(unknown resource) = %v, want RESOURCE_USAGE_UNKNOWN", err)
	}
	if provider.commandCalls != 0 {
		t.Fatalf("provider dispatched with unknown resource usage: %d", provider.commandCalls)
	}
}

func TestCompositionEndpointContainmentPropagatesToRuntimeScope(t *testing.T) {
	bundle, err := composition.New(t.Context(), configFor(engine.ProfileOpenDeep))
	if err != nil {
		t.Fatalf("composition.New() = %v", err)
	}
	t.Cleanup(func() {
		if err := bundle.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown() = %v", err)
		}
	})
	scope := bundle.Manifest.AdaptorID
	ref := runtime.SessionRef{SessionID: "s1", Scope: scope}
	session, err := bundle.Host.OpenSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if _, err := bundle.Endpoint.Contain(t.Context(), contract.ContainmentRequest{
		RequestID: "contain-1", Reason: "test endpoint containment",
		Provenance: contract.Provenance{Source: "controller"},
	}); err != nil {
		t.Fatalf("Endpoint.Contain() = %v", err)
	}
	if !bundle.Host.ScopeContained(scope) || bundle.Host.EgressAllowed(ref) || session.ContainmentState() != runtime.ContainmentStateContained {
		t.Fatalf("endpoint containment did not propagate to runtime scope: contained=%t egress=%t state=%q",
			bundle.Host.ScopeContained(scope), bundle.Host.EgressAllowed(ref), session.ContainmentState())
	}
	if _, err := bundle.Endpoint.ReleaseContainment(t.Context(), contract.ContainmentRequest{
		RequestID: "release-1", Reason: "test endpoint release",
		Provenance: contract.Provenance{Source: "controller"},
	}); err != nil {
		t.Fatalf("Endpoint.ReleaseContainment() = %v", err)
	}
	if bundle.Host.ScopeContained(scope) || !bundle.Host.EgressAllowed(ref) {
		t.Fatalf("endpoint release did not release runtime scope: contained=%t egress=%t",
			bundle.Host.ScopeContained(scope), bundle.Host.EgressAllowed(ref))
	}
}

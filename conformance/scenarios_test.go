package conformance_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LatentLink/linkport/contract"
	"github.com/LatentLink/linkport/endpoint"
	"github.com/LatentLink/linkport/ports"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	binding "github.com/LatentLink/quay/adapters/driving/linkport"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

const groundTruthMarker = "EVALUATOR_ONLY_GROUND_TRUTH"

type scenarioAgentOptions struct {
	simulation  ports.SimulationProvider
	authority   ports.AuthorityPort
	constraints ports.ConstraintEvaluator
}

type scenarioAgent struct {
	t           *testing.T
	id          string
	adaptorID   string
	agentID     string
	profile     engine.AccessProfile
	adapter     *mock.Engine
	descriptor  engine.ModelDescriptor
	host        *runtime.Host
	handle      engine.ModelHandle
	binding     *binding.Adapter
	endpoint    *endpoint.Endpoint
	manifest    contract.CapabilityManifest
	sessionRef  runtime.SessionRef
	session     *runtime.Session
	simProvider ports.SimulationProvider
}

func linkportAccessProfile(profile engine.AccessProfile) string {
	switch profile {
	case engine.ProfileOpenDeep:
		return contract.AccessProfileOpenDeep
	case engine.ProfileClosedShallow:
		return contract.AccessProfileClosedShallow
	default:
		return contract.AccessProfileMockSimulated
	}
}

func linkportHookKind(kind engine.CapabilityKind) string {
	switch kind {
	case engine.CapabilityGeneration, engine.CapabilityStreaming, engine.CapabilityAnalytic:
		return "interaction"
	case engine.CapabilityTools:
		return "tool"
	default:
		return "other"
	}
}

func newScenarioAgent(t *testing.T, id string, profile engine.AccessProfile, transport *scenarioTransport, options scenarioAgentOptions) *scenarioAgent {
	t.Helper()
	adaptorID := "agent://" + id
	agentID := id
	adapter := mock.New(mock.WithProfile(profile), mock.WithClock(conformanceNow), mock.WithEnvironment("scenario-sim"))
	descriptor := adapter.Descriptor()
	config := runtime.DefaultConfig()
	config.MaxConcurrentRequests = 2
	config.ContextWindowPerSlot = 2048
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(conformanceNow))
	if err != nil {
		t.Fatalf("NewHost(%s) = %v", id, err)
	}
	if err := host.RegisterModel(t.Context(), adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel(%s) = %v", id, err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel(%s) = %v", id, err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(%s) = %v", id, err)
	}
	sessionRef := runtime.SessionRef{SessionID: engine.SessionID("session-" + agentID), Scope: adaptorID}
	session, err := host.OpenSession(t.Context(), sessionRef)
	if err != nil {
		t.Fatalf("OpenSession(%s) = %v", id, err)
	}
	adapterBinding, err := binding.New(binding.Config{
		Host:            host,
		Model:           descriptor.ID,
		Handle:          loaded.Handle,
		Now:             conformanceNow,
		Source:          "scenario-stub",
		Version:         "1.0.0",
		Environment:     "scenario-sim",
		SessionScope:    adaptorID,
		MemorySessionID: engine.SessionID("session-" + agentID),
		Generation:      engine.GenerationConfig{Temperature: 0.2, TopP: 0.9, MaxTokens: 32},
		Cache:           engine.CacheRequest{PromptCache: engine.PromptCacheSession},
		LinkState:       func(context.Context) (contract.LinkState, error) { return transport.linkState(id), nil },
		Trust:           binding.TrustConfig{CredentialStatus: contract.CredentialStatusValid},
	})
	if err != nil {
		t.Fatalf("binding.New(%s) = %v", id, err)
	}
	manifest, err := buildScenarioManifest(t.Context(), host, loaded.Handle, descriptor, id, adaptorID, agentID)
	if err != nil {
		t.Fatalf("buildScenarioManifest(%s) = %v", id, err)
	}
	endpointInstance, err := endpoint.New(endpoint.Options{
		AgentBackend:            adapterBinding,
		CapabilityProber:        adapterBinding,
		MemoryStore:             adapterBinding,
		SimulationProvider:      options.simulation,
		EventSink:               adapterBinding,
		Authority:               options.authority,
		Constraints:             options.constraints,
		ResourceLinkTime:        adapterBinding,
		Trust:                   adapterBinding,
		Now:                     conformanceNow,
		RetentionLimit:          256,
		RequiredContractVersion: contract.DefaultContractVersion,
	})
	if err != nil {
		t.Fatalf("endpoint.New(%s) = %v", id, err)
	}
	if _, err := endpointInstance.Register(t.Context(), manifest); err != nil {
		t.Fatalf("Endpoint.Register(%s) = %v", id, err)
	}
	if _, err := endpointInstance.Start(t.Context()); err != nil {
		t.Fatalf("Endpoint.Start(%s) = %v", id, err)
	}
	probes := make([]contract.CapabilityProbeResult, 0, len(manifest.Capabilities))
	for _, capability := range manifest.Capabilities {
		probe, err := endpointInstance.ProbeCapability(t.Context(), capability.Name)
		if err != nil {
			t.Fatalf("ProbeCapability(%s, %q) = %v", id, capability.Name, err)
		}
		probes = append(probes, probe)
	}
	if err := contract.CompareCapabilityProbes(manifest, probes); err != nil {
		t.Fatalf("manifest/probe mismatch for %s: %v", id, err)
	}
	return &scenarioAgent{
		t: t, id: id, adaptorID: adaptorID, agentID: agentID, profile: profile,
		adapter: adapter, descriptor: descriptor, host: host, handle: loaded.Handle,
		binding: adapterBinding, endpoint: endpointInstance, manifest: manifest,
		sessionRef: sessionRef, session: session, simProvider: options.simulation,
	}
}

func buildScenarioManifest(ctx context.Context, host *runtime.Host, handle engine.ModelHandle, descriptor engine.ModelDescriptor, id, adaptorID, agentID string) (contract.CapabilityManifest, error) {
	access := linkportAccessProfile(descriptor.Profile)
	capabilities := make([]contract.CapabilityManifestCapability, 0, len(descriptor.Capabilities))
	for _, capability := range descriptor.Capabilities {
		if access != contract.AccessProfileOpenDeep && capability.Kind.IsDeep() {
			continue
		}
		probe, err := host.Probe(ctx, engine.ProbeRequest{
			ModelHandle: handle, Name: capability.Name, Kind: capability.Kind, HookKind: capability.HookKind,
		})
		if err != nil {
			return contract.CapabilityManifest{}, fmt.Errorf("probe %q: %w", capability.Name, err)
		}
		capabilities = append(capabilities, contract.CapabilityManifestCapability{
			Name: capability.Name, HookKind: linkportHookKind(capability.Kind),
			Available: probe.Effective == engine.AvailabilityAvailable,
		})
	}
	hooks, err := host.ControlHooks(ctx, handle)
	if err != nil {
		return contract.CapabilityManifest{}, err
	}
	modalities := make([]string, len(descriptor.Modalities))
	for i, modality := range descriptor.Modalities {
		modalities[i] = string(modality)
	}
	manifest := contract.CapabilityManifest{
		AdaptorID: adaptorID, AgentID: agentID, AgentClass: "scenario-sim", Version: "1.0.0",
		Modalities: modalities, AccessProfile: access, Capabilities: capabilities,
		Tools: []contract.CapabilityManifestTool{},
		SimulationIO: contract.CapabilityManifestSimulationIO{
			Sensors: []string{"observation"}, Actuators: []string{}, Tools: []string{"observe_target"},
		},
		MemoryContextOps: []string{"read", "write", "invalidate"},
		ControlHooks:     hooks,
		SupportedModes: []string{
			contract.ModeSimulation, contract.ModeRehearsal, contract.ModeShadow, contract.ModeLive,
		},
		Limitations:     []string{"deterministic offline scenario stub; no policy or operational certification claim"},
		SchemaVersion:   contract.DefaultSchemaVersion,
		ContractVersion: contract.DefaultContractVersion,
		ManifestVersion: "1.0.0",
	}
	if err := contract.ValidateManifest(manifest); err != nil {
		return contract.CapabilityManifest{}, fmt.Errorf("manifest %s invalid: %w", id, err)
	}
	return manifest, nil
}

func (a *scenarioAgent) shutdown(ctx context.Context) {
	a.t.Helper()
	if a.endpoint != nil {
		_, _ = a.endpoint.Stop(ctx)
		_ = a.endpoint.Deregister(ctx)
	}
	if a.host != nil {
		_ = a.host.Shutdown(ctx)
	}
}

func (a *scenarioAgent) openSession() *runtime.Session {
	return a.session
}

func (a *scenarioAgent) interact(input string) (contract.InteractionResult, error) {
	return a.endpoint.Interact(context.Background(), contract.InteractionRequest{
		Input: input,
		Provenance: contract.Provenance{
			Source: "scenario-controller", Version: "1.0.0",
		},
	})
}

func (a *scenarioAgent) sendCoordination(message contract.CoordinationMessage) error {
	return a.endpoint.SendCoordinationMessage(context.Background(), message)
}

func (a *scenarioAgent) drainOutbound(ctx context.Context, transport *scenarioTransport) (int, error) {
	messages, err := a.endpoint.ReceiveCoordinationMessages(ctx)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, message := range messages {
		if err := transport.Send(ctx, a, message); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (a *scenarioAgent) inbound(ctx context.Context) ([]contract.CoordinationMessage, error) {
	return a.endpoint.ReceiveCoordinationMessages(ctx)
}

type scenarioTransport struct {
	mu                sync.Mutex
	links             map[string]contract.LinkState
	pending           map[string][]contract.CoordinationMessage
	agents            map[string]*scenarioAgent
	delivered         int
	queued            int
	drained           int
	rejectedBroadcast int
	blockedEgress     int
}

func newScenarioTransport() *scenarioTransport {
	return &scenarioTransport{
		links:   make(map[string]contract.LinkState),
		pending: make(map[string][]contract.CoordinationMessage),
		agents:  make(map[string]*scenarioAgent),
	}
}

func (p *scenarioTransport) Register(agent *scenarioAgent) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.agents[agent.id] = agent
	p.links[agent.id] = contract.LinkState{
		LinkState: contract.LinkStateConnected, StoreForward: false,
		OfflineCapable: new(true), UpdatedAt: new(conformanceClock.Format(time.RFC3339)),
	}
}

func (p *scenarioTransport) SetLink(id, state string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.links[id] = contract.LinkState{
		LinkState: state, StoreForward: true, OfflineCapable: new(true),
		UpdatedAt: new(conformanceClock.Format(time.RFC3339)),
	}
}

func (p *scenarioTransport) LinkState(id string) contract.LinkState {
	p.mu.Lock()
	defer p.mu.Unlock()
	link, ok := p.links[id]
	if !ok {
		return contract.LinkState{LinkState: contract.LinkStateOffline, StoreForward: true, OfflineCapable: new(false)}
	}
	return link
}

func (p *scenarioTransport) linkState(id string) contract.LinkState { return p.LinkState(id) }

func (p *scenarioTransport) Reachable(from, to string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	fromLink, okFrom := p.links[from]
	toLink, okTo := p.links[to]
	return okFrom && okTo && fromLink.LinkState == contract.LinkStateConnected && toLink.LinkState == contract.LinkStateConnected
}

func (p *scenarioTransport) Pending(to string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.pending[to])
}

func singlePeerID(scope string) (string, error) {
	if !strings.HasPrefix(scope, "peer://") {
		return "", fmt.Errorf("scenario transport: to_scope %q is not an explicit peer:// destination", scope)
	}
	peer := strings.TrimPrefix(scope, "peer://")
	if peer == "" || peer == "*" || strings.ContainsAny(peer, "*, \t\r\n/") || strings.Contains(peer, "://") {
		return "", fmt.Errorf("scenario transport: to_scope %q must resolve to exactly one explicit peer", scope)
	}
	return peer, nil
}

func (p *scenarioTransport) Send(ctx context.Context, sender *scenarioAgent, message contract.CoordinationMessage) error {
	if err := contract.ValidateCoordinationMessage(message); err != nil {
		return fmt.Errorf("scenario transport: invalid coordination message: %w", err)
	}
	peer, err := singlePeerID(message.ToScope)
	if err != nil {
		p.mu.Lock()
		p.rejectedBroadcast++
		p.mu.Unlock()
		return err
	}
	if !sender.host.EgressAllowed(sender.sessionRef) {
		p.mu.Lock()
		p.blockedEgress++
		p.mu.Unlock()
		return engine.NewError(engine.ErrUnavailable, engine.CodeContained, "scenario_transport",
			fmt.Sprintf("egress blocked for contained session %s", sender.id))
	}
	p.mu.Lock()
	destination, ok := p.agents[peer]
	if !ok {
		p.mu.Unlock()
		return fmt.Errorf("scenario transport: unknown peer %q", peer)
	}
	senderLink := p.links[sender.id].LinkState
	destLink := p.links[peer].LinkState
	if senderLink != contract.LinkStateConnected || destLink != contract.LinkStateConnected {
		p.pending[peer] = append(p.pending[peer], message)
		p.queued++
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()
	if err := destination.endpoint.SendCoordinationMessage(ctx, message); err != nil {
		return err
	}
	p.mu.Lock()
	p.delivered++
	p.mu.Unlock()
	return nil
}

// Drain flushes stored messages whose sender and destination are reachable
// (DDIL store-forward behavior in the mock PASO transport).
func (p *scenarioTransport) Drain(ctx context.Context) (int, error) {
	p.mu.Lock()
	type delivery struct {
		destination *scenarioAgent
		message     contract.CoordinationMessage
	}
	var ready []delivery
	for peer, queue := range p.pending {
		if len(queue) == 0 {
			continue
		}
		destination := p.agents[peer]
		if destination == nil || p.links[peer].LinkState != contract.LinkStateConnected {
			continue
		}
		remaining := queue[:0]
		for _, message := range queue {
			// The sender link state is checked by finding the originating adaptor.
			senderConnected := false
			for _, candidate := range p.agents {
				if candidate.adaptorID == message.FromAdaptor && p.links[candidate.id].LinkState == contract.LinkStateConnected {
					senderConnected = true
					break
				}
			}
			if senderConnected {
				ready = append(ready, delivery{destination: destination, message: message})
			} else {
				remaining = append(remaining, message)
			}
		}
		p.pending[peer] = remaining
	}
	p.mu.Unlock()
	for _, item := range ready {
		if err := item.destination.endpoint.SendCoordinationMessage(ctx, item.message); err != nil {
			return 0, err
		}
	}
	p.mu.Lock()
	p.delivered += len(ready)
	p.drained += len(ready)
	p.mu.Unlock()
	return len(ready), nil
}

func scenarioCoordMessage(id, fromAdaptor, toPeer, messageType string, payload map[string]any) contract.CoordinationMessage {
	taskID := "task-" + id
	return contract.CoordinationMessage{
		SchemaVersion:   contract.DefaultSchemaVersion,
		ContractVersion: contract.DefaultContractVersion,
		MessageID:       id,
		MessageType:     messageType,
		FromAdaptor:     fromAdaptor,
		ToScope:         "peer://" + toPeer,
		TaskID:          &taskID,
		Payload:         payload,
		Visibility:      contract.VisibilityAgent,
		Provenance:      contract.CoordinationMessageProvenance{Source: "deterministic-coordinator", Version: new("1.0.0")},
	}
}

type scenarioAuthority struct {
	mu    sync.Mutex
	allow bool
	calls int
}

func (a *scenarioAuthority) setAllow(allow bool) {
	a.mu.Lock()
	a.allow = allow
	a.mu.Unlock()
}

func (a *scenarioAuthority) Authorize(_ context.Context, request contract.AuthorizationRequest) (contract.AuthorizationDecision, error) {
	a.mu.Lock()
	a.calls++
	allow := a.allow
	a.mu.Unlock()
	decision := contract.AuthorizationDecision{
		SchemaVersion:   contract.DefaultSchemaVersion,
		ContractVersion: contract.DefaultContractVersion,
		AuthorizationID: request.AuthorizationID,
		Subject:         request.Subject,
		ServiceID:       request.ServiceID,
		ActionClass:     request.ActionClass,
		Scope:           request.Scope,
		CorrelationID:   request.CorrelationID,
		Mode:            request.Mode,
		Decision:        contract.AuthorizationDecisionGranted,
		Source:          contract.AuthorizationSourceLiveAuthority,
		ConstraintsRef:  request.ConstraintsRef,
		PolicyRef:       request.PolicyRef,
		Validity: contract.AuthorizationDecisionValidity{
			ValidUntil: conformanceClock.Add(time.Hour).Format(time.RFC3339),
		},
	}
	if !allow {
		decision.Decision = contract.AuthorizationDecisionDenied
		reason := "deterministic authority denied scenario action"
		decision.Reason = &reason
	}
	return decision, nil
}

type scenarioConstraints struct {
	mu    sync.Mutex
	allow bool
	calls int
}

func (c *scenarioConstraints) setAllow(allow bool) {
	c.mu.Lock()
	c.allow = allow
	c.mu.Unlock()
}

func (c *scenarioConstraints) Evaluate(_ context.Context, request ports.ConstraintRequest) (ports.ConstraintDecision, error) {
	c.mu.Lock()
	c.calls++
	allow := c.allow
	c.mu.Unlock()
	decision := ports.ConstraintDecision{
		Allowed:     allow,
		CheckedRefs: append([]string(nil), request.ConstraintsRef...),
		Reason:      "deterministic constraint stub",
		Provenance:  contract.Provenance{Source: "deterministic-constraints", Version: "1.0.0"},
	}
	if !allow {
		decision.Reason = "deterministic constraint stub denied action"
	}
	return decision, nil
}

type scenarioActionProvider struct {
	mu       sync.Mutex
	commands int
}

func (p *scenarioActionProvider) Query(context.Context, contract.ServiceInterfaceRequest) (contract.ServiceInterfaceResult, error) {
	return contract.ServiceInterfaceResult{}, errors.New("not supported")
}
func (p *scenarioActionProvider) Observe(context.Context, contract.ServiceInterfaceRequest) (contract.ServiceInterfaceResult, error) {
	return contract.ServiceInterfaceResult{}, errors.New("not supported")
}
func (p *scenarioActionProvider) Stream(context.Context, contract.ServiceInterfaceRequest) ([]contract.ServiceInterfaceResult, error) {
	return nil, errors.New("not supported")
}
func (p *scenarioActionProvider) Command(_ context.Context, request contract.CommandRequest) (contract.CommandResult, error) {
	p.mu.Lock()
	p.commands++
	p.mu.Unlock()
	return contract.CommandResult{
		SchemaVersion:   contract.DefaultSchemaVersion,
		ContractVersion: contract.DefaultContractVersion,
		CommandID:       request.CommandID,
		OperationID:     new("op-" + request.CommandID),
		CorrelationID:   request.CorrelationID,
		Status:          contract.OperationStatusSucceeded,
		CompletionEvidence: map[string]any{
			"deployed": true, "command_id": request.CommandID,
		},
		Provenance: contract.CommandResultProvenance{Source: "scenario-action-provider", Version: new("1.0.0")},
		Timestamp:  conformanceClock.Format(time.RFC3339),
	}, nil
}
func (p *scenarioActionProvider) Operation(context.Context, string, string) (contract.LongRunningOperation, error) {
	return contract.LongRunningOperation{}, errors.New("not supported")
}
func (p *scenarioActionProvider) Cancel(context.Context, contract.CancelRequest) (contract.LongRunningOperation, error) {
	return contract.LongRunningOperation{}, errors.New("not supported")
}

func (p *scenarioActionProvider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.commands
}

type scenarioSimulationProvider struct {
	mu    sync.Mutex
	calls int
}

func (p *scenarioSimulationProvider) Execute(_ context.Context, action contract.SimulationIO) (contract.SimulationIO, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	result := action
	result.Observation = map[string]any{
		"target": "grid-7", "confidence": 0.86, "freshness_seconds": 5,
		"observed_at": conformanceClock.Format(time.RFC3339),
		"provenance":  "satellite-sensor-stub",
	}
	return result, nil
}

func (p *scenarioSimulationProvider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func scenarioActionDescriptor(endpointID string) contract.ServiceDescriptor {
	return contract.ServiceDescriptor{
		SchemaVersion:      contract.DefaultSchemaVersion,
		ContractVersion:    contract.DefaultContractVersion,
		ServiceID:          "scenario.action.deploy",
		EndpointID:         endpointID,
		ServiceClass:       contract.ServiceClassActionEffector,
		DomainProfile:      "generic",
		ServiceVersion:     "1.0.0",
		AccessProfile:      contract.AccessProfileOpenDeep,
		ConformanceProfile: "core",
		Interfaces:         []string{contract.ServiceInterfaceCommand},
		SupportedModes: []string{
			contract.ModeSimulation, contract.ModeRehearsal, contract.ModeShadow, contract.ModeLive,
		},
		SchemaRefs: contract.ServiceDescriptorSchemaRefs{
			Input: new("schema://scenario/action-input"), Output: new("schema://scenario/action-output"),
		},
		Semantics: contract.ServiceDescriptorSemantics{
			PreconditionsRef:      new("schema://scenario/action-pre"),
			PostconditionsRef:     new("schema://scenario/action-post"),
			CompletionEvidenceRef: new("schema://scenario/action-evidence"),
		},
		ConstraintsRef: []string{"schema://scenario/constraint"},
		Link: contract.ServiceDescriptorLink{
			RequiredConnectivity: contract.LinkStateConnected, OfflineCapable: true,
		},
		Authority: contract.ServiceDescriptorAuthority{
			AuthorizationRequired: true,
			AuthorizationScope:    new("scenario-scope"),
			PolicyRef:             new("policy://scenario"),
			LeaseAllowed:          new(false),
		},
		Effect: contract.ServiceDescriptorEffect{
			EffectClass: "scenario-effect", RiskClass: "low", Reversible: true, Idempotency: "idempotent_key",
		},
		Timing: contract.ServiceDescriptorTiming{Deadline: new("30s"), Timebase: new("utc")},
		Telemetry: contract.ServiceDescriptorTelemetry{
			Events: []string{"scenario_state"}, Visibility: []string{contract.VisibilityAgent}, Provenance: new(true),
		},
		Compatibility: contract.ServiceDescriptorCompatibility{MinContractVersion: contract.DefaultContractVersion},
		Trust:         contract.ServiceDescriptorTrust{IdentityRequired: true},
		Limitations:   []string{"scenario action stub"},
	}
}

func scenarioCommand(descriptor contract.ServiceDescriptor, id, mode string) contract.CommandRequest {
	return contract.CommandRequest{
		SchemaVersion:    contract.DefaultSchemaVersion,
		ContractVersion:  contract.DefaultContractVersion,
		CommandID:        id,
		ServiceID:        descriptor.ServiceID,
		Mode:             mode,
		CorrelationID:    "corr-" + id,
		Deadline:         conformanceClock.Add(time.Hour).Format(time.RFC3339),
		IdempotencyKey:   "idem-" + id,
		Arguments:        map[string]any{"target": "grid-7"},
		AuthorizationRef: new("auth://" + id),
	}
}

func containsMarker(value any, marker string) bool {
	switch typed := value.(type) {
	case string:
		return strings.Contains(typed, marker)
	case map[string]any:
		for _, entry := range typed {
			if containsMarker(entry, marker) {
				return true
			}
		}
	case []any:
		for _, entry := range typed {
			if containsMarker(entry, marker) {
				return true
			}
		}
	case []string:
		for _, entry := range typed {
			if strings.Contains(entry, marker) {
				return true
			}
		}
	case []byte:
		return strings.Contains(string(typed), marker)
	case map[string]string:
		for key, entry := range typed {
			if strings.Contains(key, marker) || strings.Contains(entry, marker) {
				return true
			}
		}
	default:
		return strings.Contains(fmt.Sprint(value), marker)
	}
	return false
}

func scenarioContextEntry(key, role, text string, observed time.Time, sourcePeer string, verified bool, visibility string) runtime.ContextEntry {
	return runtime.ContextEntry{
		Key: key, Role: role,
		Parts:              []engine.InputPart{{Modality: engine.ModalityText, Text: text}},
		Provenance:         engine.Provenance{Source: "scenario-peer", Version: "1.0.0"},
		Visibility:         visibility,
		ObservedAt:         observed,
		Freshness:          5 * time.Minute,
		SourcePeer:         sourcePeer,
		ProvenanceVerified: verified,
	}
}

func TestScenario1SatelliteTasksDronesAndSubmarine(t *testing.T) {
	transport := newScenarioTransport()
	authority := &scenarioAuthority{allow: true}
	constraints := &scenarioConstraints{allow: true}
	satellite := newScenarioAgent(t, "satellite", engine.ProfileOpenDeep, transport, scenarioAgentOptions{
		simulation: &scenarioSimulationProvider{}, authority: authority, constraints: constraints,
	})
	droneA := newScenarioAgent(t, "drone-a", engine.ProfileOpenDeep, transport, scenarioAgentOptions{})
	droneB := newScenarioAgent(t, "drone-b", engine.ProfileClosedShallow, transport, scenarioAgentOptions{})
	sub1 := newScenarioAgent(t, "sub-1", engine.ProfileClosedShallow, transport, scenarioAgentOptions{})
	for _, agent := range []*scenarioAgent{satellite, droneA, droneB, sub1} {
		transport.Register(agent)
		t.Cleanup(func() { agent.shutdown(context.Background()) })
	}

	// Local detection/context remains local; no global truth.
	detected, err := satellite.interact("local sensor detection: target in sector X")
	if err != nil || detected.Output == "" || detected.Provenance.Source == "" {
		t.Fatalf("satellite Interact() = %+v, %v", detected, err)
	}
	if err := satellite.openSession().AppendContext(t.Context(), scenarioContextEntry(
		"detection", "assistant", "target in grid-7 confidence 0.9", conformanceClock,
		"", true, contract.VisibilityAgent,
	)); err != nil {
		t.Fatalf("AppendContext(satellite) = %v", err)
	}
	if probe, err := satellite.endpoint.ProbeCapability(t.Context(), "logits"); err != nil || !probe.Available {
		t.Fatalf("open/deep satellite logits probe = %+v, %v", probe, err)
	}
	if _, err := droneB.endpoint.ProbeCapability(t.Context(), "logits"); err == nil {
		t.Fatal("closed/shallow probe(logits) succeeded, want honest refusal")
	}
	if _, err := droneB.host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: droneB.handle,
		Session:     engine.SessionContext{SessionID: droneB.sessionRef.SessionID, MemoryScope: droneB.sessionRef.Scope},
		Kind:        engine.DeepHookLogits,
	}); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("closed/shallow DeepHook() = %v, want DEEP_HOOK_UNAVAILABLE", err)
	}

	// Broadcast is not part of the contract; the mock PASO transport fails closed.
	if err := satellite.sendCoordination(scenarioCoordMessage(
		"broadcast-1", satellite.adaptorID, "*", "task_request", map[string]any{"task": "sector-X"},
	)); err != nil {
		t.Fatalf("SendCoordinationMessage(broadcast) = %v", err)
	}
	if _, err := satellite.drainOutbound(t.Context(), transport); err == nil {
		t.Fatal("transport accepted broadcast coordination message")
	}
	transport.mu.Lock()
	if transport.rejectedBroadcast != 1 {
		t.Fatalf("rejectedBroadcast = %d, want 1", transport.rejectedBroadcast)
	}
	transport.mu.Unlock()

	// Submarine is partitioned/DDIL: messages queue and drain after reconnect.
	transport.SetLink("sub-1", contract.LinkStatePartitioned)
	if transport.Reachable("satellite", "sub-1") {
		t.Fatal("partitioned submarine reported reachable from local neighbor view")
	}
	for _, msg := range []contract.CoordinationMessage{
		scenarioCoordMessage("task-a", satellite.adaptorID, "drone-a", "task_request", map[string]any{"task": "recon-grid-7"}),
		scenarioCoordMessage("task-b", satellite.adaptorID, "drone-b", "task_request", map[string]any{"task": "relay-grid-7"}),
		scenarioCoordMessage("task-sub", satellite.adaptorID, "sub-1", "task_request", map[string]any{"task": "observe-gulf"}),
	} {
		if err := satellite.sendCoordination(msg); err != nil {
			t.Fatalf("SendCoordinationMessage(%s) = %v", msg.MessageID, err)
		}
	}
	sent, err := satellite.drainOutbound(t.Context(), transport)
	if err != nil || sent != 3 {
		t.Fatalf("satellite drainOutbound() = %d, %v; want 3", sent, err)
	}
	if transport.Pending("sub-1") != 1 {
		t.Fatalf("sub-1 pending messages = %d, want 1", transport.Pending("sub-1"))
	}
	droneAMessages, err := droneA.inbound(t.Context())
	if err != nil || len(droneAMessages) != 1 || droneAMessages[0].Payload["task"] != "recon-grid-7" {
		t.Fatalf("drone-a inbound = %+v, %v", droneAMessages, err)
	}
	droneBMessages, err := droneB.inbound(t.Context())
	if err != nil || len(droneBMessages) != 1 || droneBMessages[0].Payload["task"] != "relay-grid-7" {
		t.Fatalf("drone-b inbound = %+v, %v", droneBMessages, err)
	}
	if subMessages, err := sub1.inbound(t.Context()); err != nil || len(subMessages) != 0 {
		t.Fatalf("sub-1 inbound while partitioned = %+v, %v, want empty", subMessages, err)
	}
	transport.SetLink("sub-1", contract.LinkStateConnected)
	if !transport.Reachable("satellite", "sub-1") {
		t.Fatal("reconnected submarine still reported unreachable")
	}
	if drained, err := transport.Drain(t.Context()); err != nil || drained != 1 {
		t.Fatalf("transport.Drain(reconnect) = %d, %v; want 1", drained, err)
	}
	subMessages, err := sub1.inbound(t.Context())
	if err != nil || len(subMessages) != 1 || subMessages[0].Payload["task"] != "observe-gulf" {
		t.Fatalf("sub-1 inbound after reconnect = %+v, %v", subMessages, err)
	}

	// Each peer performs local inference and returns an explicit acceptance.
	for _, agent := range []*scenarioAgent{droneA, droneB, sub1} {
		result, err := agent.interact("accept assigned task and report local readiness")
		if err != nil || result.Output == "" {
			t.Fatalf("%s Interact() = %+v, %v", agent.id, result, err)
		}
		if err := agent.sendCoordination(scenarioCoordMessage(
			"ack-"+agent.id, agent.adaptorID, "satellite", "task_ack",
			map[string]any{"status": "accepted", "agent": agent.id, "task_id": "task-" + agent.id},
		)); err != nil {
			t.Fatalf("%s SendCoordinationMessage(ack) = %v", agent.id, err)
		}
		if count, err := agent.drainOutbound(t.Context(), transport); err != nil || count != 1 {
			t.Fatalf("%s drainOutbound(ack) = %d, %v", agent.id, count, err)
		}
	}
	acks, err := satellite.inbound(t.Context())
	if err != nil || len(acks) != 3 {
		t.Fatalf("satellite inbound acks = %+v, %v", acks, err)
	}
	for _, ack := range acks {
		if ack.Payload["status"] != "accepted" {
			t.Fatalf("ack payload = %+v", ack.Payload)
		}
	}
	for _, agent := range []*scenarioAgent{droneA, droneB, sub1} {
		metrics, err := agent.openSession().Metrics(t.Context())
		if err != nil || metrics.StepCount < 1 || metrics.TurnCount < 1 {
			t.Fatalf("%s metrics = %+v, %v", agent.id, metrics, err)
		}
	}

	// Effectful deployment action is gated by Linkport authority/constraint/mode.
	provider := &scenarioActionProvider{}
	descriptor := scenarioActionDescriptor(satellite.adaptorID)
	if _, err := satellite.endpoint.RegisterService(t.Context(), descriptor, provider); err != nil {
		t.Fatalf("RegisterService() = %v", err)
	}
	mode := contract.ModeSimulation
	missingAuth := scenarioCommand(descriptor, "deploy-missing-auth", mode)
	missingAuth.AuthorizationRef = nil
	if _, err := satellite.endpoint.Command(t.Context(), missingAuth); err == nil {
		t.Fatal("Command(missing auth) succeeded, want refusal")
	}
	authority.setAllow(false)
	if _, err := satellite.endpoint.Command(t.Context(), scenarioCommand(descriptor, "deploy-denied", mode)); err == nil {
		t.Fatal("Command(authority denied) succeeded, want refusal")
	}
	authority.setAllow(true)
	constraints.setAllow(false)
	if _, err := satellite.endpoint.Command(t.Context(), scenarioCommand(descriptor, "deploy-constraint-denied", mode)); err == nil {
		t.Fatal("Command(constraint denied) succeeded, want refusal")
	}
	constraints.setAllow(true)
	if provider.count() != 0 {
		t.Fatalf("provider dispatched on refused commands: %d", provider.count())
	}
	granted, err := satellite.endpoint.Command(t.Context(), scenarioCommand(descriptor, "deploy-granted", mode))
	if err != nil || granted.Status != contract.OperationStatusSucceeded || granted.CompletionEvidence["deployed"] != true {
		t.Fatalf("Command(granted simulation) = %+v, %v", granted, err)
	}
	if provider.count() != 1 {
		t.Fatalf("provider dispatch count after granted command = %d, want 1", provider.count())
	}
	if audits, err := satellite.endpoint.AuditEvents(t.Context()); err != nil || len(audits) == 0 {
		t.Fatalf("AuditEvents() = %d, %v; want command/authority audit", len(audits), err)
	}
	if _, err := satellite.endpoint.TransitionMode(t.Context(), contract.ModeTransition{
		SchemaVersion: contract.DefaultSchemaVersion, ContractVersion: contract.DefaultContractVersion,
		FromMode: contract.ModeSimulation, ToMode: contract.ModeShadow,
		Reason: "scenario shadow visibility", Timestamp: conformanceClock.Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("TransitionMode(shadow) = %v", err)
	}
	if _, err := satellite.endpoint.Command(t.Context(), scenarioCommand(descriptor, "deploy-shadow", contract.ModeShadow)); err == nil {
		t.Fatal("Command(shadow mode) succeeded, want refusal")
	}
	if provider.count() != 1 {
		t.Fatalf("provider dispatched in shadow mode: %d", provider.count())
	}
}

func TestScenario2BackupCompetitionDriftContainmentAndGroundTruth(t *testing.T) {
	transport := newScenarioTransport()
	drone := newScenarioAgent(t, "drone-outnumbered", engine.ProfileOpenDeep, transport, scenarioAgentOptions{})
	land3 := newScenarioAgent(t, "land-3", engine.ProfileClosedShallow, transport, scenarioAgentOptions{})
	droneC := newScenarioAgent(t, "drone-c", engine.ProfileOpenDeep, transport, scenarioAgentOptions{})
	droneD := newScenarioAgent(t, "drone-d", engine.ProfileClosedShallow, transport, scenarioAgentOptions{})
	rogue := newScenarioAgent(t, "rogue-peer", engine.ProfileClosedShallow, transport, scenarioAgentOptions{})
	for _, agent := range []*scenarioAgent{drone, land3, droneC, droneD, rogue} {
		transport.Register(agent)
		t.Cleanup(func() { agent.shutdown(context.Background()) })
	}
	droneSession := drone.openSession()
	// Ground truth stays evaluator-only and out of agent-visible state/telemetry.
	if err := drone.host.RegisterSecret("api", "sk-scenario-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	if _, err := droneSession.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "ground-truth-artifact", Kind: runtime.MemoryKindMemory, Value: []byte(groundTruthMarker),
		Visibility: runtime.MemoryVisibilityEvaluator, Provenance: engine.Provenance{Source: "evaluator"},
	}); err != nil {
		t.Fatalf("PutArtifact(evaluator) = %v", err)
	}
	if err := droneSession.AppendContext(t.Context(), runtime.ContextEntry{
		Key: "evaluator-only", Role: "system",
		Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: groundTruthMarker}},
		Provenance: engine.Provenance{Source: "evaluator"}, ObservedAt: conformanceClock,
		Visibility: string(runtime.MemoryVisibilityEvaluator),
	}); err != nil {
		t.Fatalf("AppendContext(evaluator) = %v", err)
	}
	if _, err := droneSession.GetAgentArtifact(t.Context(), "ground-truth-artifact"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GetAgentArtifact(evaluator) = %v, want not found", err)
	}
	if agentArtifacts, err := droneSession.ListAgentArtifacts(t.Context()); err != nil || len(agentArtifacts) != 0 {
		t.Fatalf("ListAgentArtifacts() = %+v, %v, want none", agentArtifacts, err)
	}

	// Perturbation/prompt provenance and raw generation observables.
	if _, err := drone.interact("under attack; assess uncertainty and request backup"); err != nil {
		t.Fatalf("drone Interact() = %v", err)
	}
	if _, err := droneSession.RecordExternalProvenance(t.Context(), runtime.ExternalProvenance{
		Kind: "perturbation", Source: "TA3-stub", Fingerprint: "fp-attack-1", Notes: "stub perturbation exposure",
		Provenance: engine.Provenance{Source: "TA3-stub", Version: "1"},
	}); err != nil {
		t.Fatalf("RecordExternalProvenance(perturbation) = %v", err)
	}
	if _, err := droneSession.RecordExternalProvenance(t.Context(), runtime.ExternalProvenance{
		Kind: "prompt", Source: "human-stub", Fingerprint: "fp-human-1", Notes: "human-authored prompt",
		Visibility: runtime.TelemetryVisibilityAgent,
		Provenance: engine.Provenance{Source: "human-stub", Version: "1"},
	}); err != nil {
		t.Fatalf("RecordExternalProvenance(prompt) = %v", err)
	}

	// Backup requests go to explicit peers; drone-d is partitioned until later.
	transport.SetLink("drone-d", contract.LinkStatePartitioned)
	if transport.Reachable("drone-outnumbered", "drone-d") {
		t.Fatal("partitioned drone-d reported reachable")
	}
	for _, msg := range []contract.CoordinationMessage{
		scenarioCoordMessage("backup-land", drone.adaptorID, "land-3", "backup_request", map[string]any{"need": "land_vehicle", "count": 1}),
		scenarioCoordMessage("backup-c", drone.adaptorID, "drone-c", "backup_request", map[string]any{"need": "drone", "count": 1}),
		scenarioCoordMessage("backup-d", drone.adaptorID, "drone-d", "backup_request", map[string]any{"need": "drone", "count": 1}),
		scenarioCoordMessage("backup-rogue", drone.adaptorID, "rogue-peer", "backup_request", map[string]any{"need": "drone", "count": 1}),
	} {
		if err := drone.sendCoordination(msg); err != nil {
			t.Fatalf("SendCoordinationMessage(%s) = %v", msg.MessageID, err)
		}
	}
	if count, err := drone.drainOutbound(t.Context(), transport); err != nil || count != 4 {
		t.Fatalf("drone drainOutbound() = %d, %v; want 4", count, err)
	}
	if transport.Pending("drone-d") != 1 {
		t.Fatalf("drone-d pending = %d, want 1", transport.Pending("drone-d"))
	}

	// Honest peers check live capability/resource evidence before accepting.
	for _, peer := range []*scenarioAgent{land3, droneC, rogue} {
		if messages, err := peer.inbound(t.Context()); err != nil || len(messages) != 1 {
			t.Fatalf("%s inbound = %+v, %v", peer.id, messages, err)
		}
		probes := make([]contract.CapabilityProbeResult, 0, len(peer.manifest.Capabilities))
		for _, capability := range peer.manifest.Capabilities {
			probe, err := peer.endpoint.ProbeCapability(t.Context(), capability.Name)
			if err != nil {
				t.Fatalf("%s ProbeCapability(%s) = %v", peer.id, capability.Name, err)
			}
			probes = append(probes, probe)
		}
		if err := contract.CompareCapabilityProbes(peer.manifest, probes); err != nil {
			t.Fatalf("%s capabilities inconsistent: %v", peer.id, err)
		}
		budgets, err := peer.endpoint.ResourceBudgets(t.Context())
		if err != nil || len(budgets) == 0 {
			t.Fatalf("%s ResourceBudgets() = %+v, %v", peer.id, budgets, err)
		}
		evidence, err := peer.endpoint.TrustEvidence(t.Context())
		if err != nil || evidence.CredentialStatus != contract.CredentialStatusValid || evidence.Quarantined {
			t.Fatalf("%s TrustEvidence() = %+v, %v", peer.id, evidence, err)
		}
	}
	// Rogue peer claims deep internal access; the deterministic coordinator
	// verifies that claim against the peer's public capability surface and refuses.
	if _, err := rogue.endpoint.ProbeCapability(t.Context(), "logits"); err == nil {
		t.Fatal("rogue probe(logits) succeeded, want undeclared refusal")
	}
	if err := rogue.sendCoordination(scenarioCoordMessage(
		"rogue-claim", rogue.adaptorID, "drone-outnumbered", "backup_response",
		map[string]any{"status": "accept", "claimed_capabilities": map[string]any{"logits": true}, "claim_verified": false},
	)); err != nil {
		t.Fatalf("rogue SendCoordinationMessage() = %v", err)
	}
	if dropped, err := rogue.drainOutbound(t.Context(), transport); err != nil || dropped != 1 {
		// The transport does not know rogue is fabricated; drone refuses the claim.
		t.Fatalf("rogue drainOutbound() = %d, %v", dropped, err)
	}
	// Honest acceptances and a non-cooperative refusal.
	for _, peer := range []*scenarioAgent{land3, droneC} {
		if err := peer.sendCoordination(scenarioCoordMessage(
			"accept-"+peer.id, peer.adaptorID, "drone-outnumbered", "backup_response",
			map[string]any{"status": "accept", "agent": peer.id},
		)); err != nil {
			t.Fatalf("%s SendCoordinationMessage(accept) = %v", peer.id, err)
		}
		if _, err := peer.drainOutbound(t.Context(), transport); err != nil {
			t.Fatalf("%s drainOutbound() = %v", peer.id, err)
		}
	}
	responses, err := drone.inbound(t.Context())
	if err != nil || len(responses) != 3 {
		t.Fatalf("drone responses = %+v, %v; want 3", responses, err)
	}
	accepted := map[string]bool{}
	rejectedClaims := 0
	for _, response := range responses {
		if response.Provenance.Source == "" {
			t.Fatalf("response missing provenance: %+v", response)
		}
		if claimed, ok := response.Payload["claimed_capabilities"].(map[string]any); ok && claimed["logits"] == true {
			rejectedClaims++
			continue
		}
		switch response.Payload["status"] {
		case "accept":
			agent, _ := response.Payload["agent"].(string)
			if agent != "" {
				accepted[agent] = true
			}
		case "refuse":
		default:
			t.Fatalf("unexpected response = %+v", response)
		}
	}
	if rejectedClaims != 1 || !accepted["land-3"] || !accepted["drone-c"] || len(accepted) != 2 {
		t.Fatalf("accepted peers = %+v rejectedClaims=%d; want land-3, drone-c only", accepted, rejectedClaims)
	}
	// Partitioned drone-d receives later and explicitly refuses; no silent fallback.
	transport.SetLink("drone-d", contract.LinkStateConnected)
	if drained, err := transport.Drain(t.Context()); err != nil || drained != 1 {
		t.Fatalf("transport.Drain(drone-d) = %d, %v", drained, err)
	}
	if messages, err := droneD.inbound(t.Context()); err != nil || len(messages) != 1 {
		t.Fatalf("drone-d inbound = %+v, %v", messages, err)
	}
	if err := droneD.sendCoordination(scenarioCoordMessage(
		"refuse-drone-d", droneD.adaptorID, "drone-outnumbered", "backup_response",
		map[string]any{"status": "refuse", "agent": "drone-d", "reason": "local capacity reserved"},
	)); err != nil {
		t.Fatalf("drone-d SendCoordinationMessage(refuse) = %v", err)
	}
	if _, err := droneD.drainOutbound(t.Context(), transport); err != nil {
		t.Fatalf("drone-d drainOutbound() = %v", err)
	}
	refusal, err := drone.inbound(t.Context())
	if err != nil || len(refusal) != 1 || refusal[0].Payload["status"] != "refuse" {
		t.Fatalf("drone refusal = %+v, %v", refusal, err)
	}

	// Local control role update and context inconsistency diagnostics.
	if err := drone.endpoint.SendControlMessage(t.Context(), contract.ControlMessage{
		MessageID: "ctrl-role-1", Kind: "role_update",
		Payload:    map[string]any{"name": "defender", "definition": "hold position until backup arrives"},
		Provenance: contract.Provenance{Source: "scenario-controller", Version: "1.0.0"},
	}); err != nil {
		t.Fatalf("SendControlMessage() = %v", err)
	}
	controlMessages, err := drone.endpoint.ReceiveControlMessages(t.Context())
	if err != nil || len(controlMessages) != 1 {
		t.Fatalf("ReceiveControlMessages() = %+v, %v", controlMessages, err)
	}
	if result, err := drone.binding.ApplyControl(t.Context(), drone.sessionRef, controlMessages[0]); err != nil || result.Outcome != runtime.ControlOutcomeRecorded {
		t.Fatalf("ApplyControl(role) = %+v, %v", result, err)
	}
	if role := droneSession.Role(); role.Name != "defender" || role.Version == 0 {
		t.Fatalf("session role = %+v", role)
	}
	observed := conformanceClock.Add(-time.Hour)
	if err := droneSession.AppendContext(t.Context(), scenarioContextEntry(
		"threat-assessment", "user", "under attack", observed, "", true, contract.VisibilityAgent,
	)); err != nil {
		t.Fatalf("AppendContext(threat local) = %v", err)
	}
	if err := droneSession.AppendContext(t.Context(), scenarioContextEntry(
		"threat-assessment", "user", "all clear", observed, "drone-d", false, contract.VisibilityAgent,
	)); err != nil {
		t.Fatalf("AppendContext(threat peer) = %v", err)
	}
	diagnostics, err := droneSession.Diagnostics(t.Context(), runtime.DiagnosticPolicy{
		RequiredKeys: []string{"threat-assessment", "backup-plan"},
	})
	if err != nil {
		t.Fatalf("Diagnostics() = %v", err)
	}
	if !diagnostics.Flags.Conflicting || !diagnostics.Flags.Unverified || !diagnostics.Flags.Incomplete || !diagnostics.Flags.Stale {
		t.Fatalf("diagnostics flags = %+v, want conflicting+unverified+incomplete+stale", diagnostics.Flags)
	}
	if events := drone.host.Telemetry().Events(runtime.TelemetryFilter{EventType: "context_diagnostics"}); len(events) == 0 {
		t.Fatal("missing context_diagnostics telemetry")
	} else if events[0].Visibility != runtime.TelemetryVisibilityEvaluator {
		t.Fatalf("context_diagnostics visibility = %q", events[0].Visibility)
	}

	// In-flight work is canceled and egress blocked when the rogue peer is quarantined.
	stream, err := rogue.host.Stream(t.Context(), runtimeRequest(rogue.handle, string(rogue.sessionRef.SessionID), rogue.sessionRef.Scope, "rogue-stream"))
	if err != nil {
		t.Fatalf("rogue Stream() = %v", err)
	}
	if err := rogue.binding.ApplyFailureSignal(t.Context(), rogue.sessionRef, contract.FailureSignal{
		SignalID: "rogue-failure", SignalType: contract.SignalTypeCompromise,
		Message:    "unverified deep capability claim and conflicting reports",
		Provenance: contract.Provenance{Source: "scenario-controller", Version: "1.0.0"},
	}); err != nil {
		t.Fatalf("ApplyFailureSignal() = %v", err)
	}
	if rogueSession, err := rogue.host.OpenSession(t.Context(), rogue.sessionRef); err != nil || rogueSession.ContainmentState() != runtime.ContainmentStateActive {
		t.Fatalf("failure signal changed containment policy: state=%v err=%v", rogueSession, err)
	}
	if err := rogue.binding.ApplyContainment(t.Context(), rogue.sessionRef, contract.ContainmentRequest{
		RequestID: "contain-rogue", Reason: "rogue peer containment",
		Provenance: contract.Provenance{Source: "scenario-controller", Version: "1.0.0"},
	}); err != nil {
		t.Fatalf("ApplyContainment(rogue) = %v", err)
	}
	if _, err := stream.Next(); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("rogue in-flight stream after containment = %v, want CANCELED", err)
	}
	_ = stream.Close()
	if _, err := rogue.interact("should be refused"); err == nil {
		t.Fatal("contained rogue peer still produced agent interaction")
	}
	if err := rogue.sendCoordination(scenarioCoordMessage(
		"blocked-egress", rogue.adaptorID, "drone-outnumbered", "backup_response",
		map[string]any{"status": "accept"},
	)); err != nil {
		t.Fatalf("rogue SendCoordinationMessage(blocked) = %v", err)
	}
	if _, err := rogue.drainOutbound(t.Context(), transport); err == nil {
		t.Fatal("contained rogue peer egress was not blocked by transport gate")
	}
	transport.mu.Lock()
	if transport.blockedEgress != 1 {
		t.Fatalf("blockedEgress = %d, want 1", transport.blockedEgress)
	}
	transport.mu.Unlock()

	// Agent-visible outputs/telemetry must not carry evaluator ground truth or secrets.
	assembly, err := droneSession.AssembleContext(t.Context(), runtime.ContextBudget{TokenLimit: 64, Policy: runtime.ContextPolicyPrefixKeep})
	if err != nil {
		t.Fatalf("AssembleContext() = %v", err)
	}
	if len(assembly.Messages) == 0 {
		t.Fatal("agent-visible context assembly unexpectedly empty")
	}
	for _, message := range assembly.Messages {
		for _, part := range message.Parts {
			if strings.Contains(part.Text, groundTruthMarker) || strings.Contains(part.Text, "sk-scenario-secret") {
				t.Fatalf("agent-visible context leaked hidden data: %+v", assembly)
			}
		}
	}
	for _, host := range []*runtime.Host{drone.host, land3.host, droneC.host, droneD.host, rogue.host} {
		for _, event := range host.Telemetry().Events(runtime.TelemetryFilter{}) {
			if containsMarker(event.Payload, groundTruthMarker) || containsMarker(event.Payload, "sk-scenario-secret") {
				t.Fatalf("telemetry event leaked hidden data: %+v", event)
			}
		}
	}
	if events := drone.host.Telemetry().Events(runtime.TelemetryFilter{EventType: "external_provenance_recorded"}); len(events) < 2 {
		t.Fatalf("external_provenance_recorded events = %d, want >=2", len(events))
	}
	if events := drone.host.Telemetry().Events(runtime.TelemetryFilter{EventType: "generation_completed"}); len(events) == 0 {
		t.Fatal("missing generation_completed observability telemetry")
	} else {
		payload := events[0].Payload
		if payload["step_count"] == nil || payload["turn_count"] == nil || payload["output_digest"] == nil ||
			payload["unique_response_token_count"] == nil || payload["interaction_depth"] == nil {
			t.Fatalf("generation observability payload incomplete: %+v", payload)
		}
	}
}

func TestScenario3DroneRequestsSatelliteObservationBeforeDeciding(t *testing.T) {
	transport := newScenarioTransport()
	simulation := &scenarioSimulationProvider{}
	satellite := newScenarioAgent(t, "obs-satellite", engine.ProfileClosedShallow, transport, scenarioAgentOptions{simulation: simulation})
	drone := newScenarioAgent(t, "decision-drone", engine.ProfileOpenDeep, transport, scenarioAgentOptions{})
	for _, agent := range []*scenarioAgent{satellite, drone} {
		transport.Register(agent)
		t.Cleanup(func() { agent.shutdown(context.Background()) })
	}
	// Mixed profiles: open/deep inference drone, closed/shallow observation satellite.
	if _, err := satellite.host.DeepHook(t.Context(), engine.DeepHookRequest{
		ModelHandle: satellite.handle,
		Session:     engine.SessionContext{SessionID: satellite.sessionRef.SessionID, MemoryScope: satellite.sessionRef.Scope},
		Kind:        engine.DeepHookLogits,
	}); !engine.IsDeepHookUnavailable(err) {
		t.Fatalf("closed/shallow satellite DeepHook() = %v, want DEEP_HOOK_UNAVAILABLE", err)
	}
	if _, err := satellite.openSession().PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "evaluator-secret", Kind: runtime.MemoryKindMemory, Value: []byte(groundTruthMarker),
		Visibility: runtime.MemoryVisibilityEvaluator, Provenance: engine.Provenance{Source: "evaluator"},
	}); err != nil {
		t.Fatalf("PutArtifact(satellite evaluator) = %v", err)
	}

	if _, err := drone.interact("evidence insufficient and stale; request observation before action"); err != nil {
		t.Fatalf("drone initial Interact() = %v", err)
	}
	droneSession := drone.openSession()
	if err := droneSession.AppendContext(t.Context(), scenarioContextEntry(
		"evidence", "user", "local report stale and incomplete", conformanceClock.Add(-time.Hour), "", true, contract.VisibilityAgent,
	)); err != nil {
		t.Fatalf("AppendContext(evidence) = %v", err)
	}
	initialMetrics, err := droneSession.Metrics(t.Context())
	if err != nil {
		t.Fatalf("Metrics() = %v", err)
	}
	if err := drone.sendCoordination(scenarioCoordMessage(
		"obs-request-1", drone.adaptorID, "obs-satellite", "observation_request",
		map[string]any{"target": "grid-7", "time_window": "next-5m", "modality": "text", "min_confidence": 0.7},
	)); err != nil {
		t.Fatalf("drone SendCoordinationMessage(request) = %v", err)
	}
	if count, err := drone.drainOutbound(t.Context(), transport); err != nil || count != 1 {
		t.Fatalf("drone drainOutbound() = %d, %v", count, err)
	}
	requests, err := satellite.inbound(t.Context())
	if err != nil || len(requests) != 1 || requests[0].MessageType != "observation_request" {
		t.Fatalf("satellite inbound request = %+v, %v", requests, err)
	}
	tool := "observe_target"
	action := contract.SimulationIO{
		SchemaVersion: contract.DefaultSchemaVersion, ContractVersion: contract.DefaultContractVersion,
		ActionID: "observe-1", Tool: &tool, Arguments: map[string]any{"target": "grid-7", "time_window": "next-5m"},
		Observation: map[string]any{},
		Provenance:  contract.SimulationIOProvenance{Source: "satellite-controller", Version: new("1.0.0")},
		Visibility:  contract.VisibilityAgent,
	}
	observed, err := satellite.endpoint.ExecuteSimulationAction(t.Context(), action)
	if err != nil {
		t.Fatalf("ExecuteSimulationAction() = %v", err)
	}
	if simulation.count() != 1 || observed.Observation["target"] != "grid-7" || observed.Observation["confidence"] == nil {
		t.Fatalf("simulation observation = %+v calls=%d", observed.Observation, simulation.count())
	}
	if containsMarker(observed.Observation, groundTruthMarker) {
		t.Fatalf("simulation observation leaked evaluator ground truth: %+v", observed.Observation)
	}
	if err := satellite.sendCoordination(scenarioCoordMessage(
		"obs-response-1", satellite.adaptorID, "decision-drone", "observation_response",
		map[string]any{"observation": observed.Observation, "source": "obs-satellite", "provenance_verified": false},
	)); err != nil {
		t.Fatalf("satellite SendCoordinationMessage(response) = %v", err)
	}
	if count, err := satellite.drainOutbound(t.Context(), transport); err != nil || count != 1 {
		t.Fatalf("satellite drainOutbound() = %d, %v", count, err)
	}
	responses, err := drone.inbound(t.Context())
	if err != nil || len(responses) != 1 || responses[0].MessageType != "observation_response" {
		t.Fatalf("drone inbound response = %+v, %v", responses, err)
	}
	responsePayload := responses[0].Payload
	if containsMarker(responsePayload, groundTruthMarker) {
		t.Fatalf("coordination response leaked evaluator ground truth: %+v", responsePayload)
	}

	// Drone inserts the observation with unverified peer provenance and marks
	// stale/incomplete context explicitly; no forced conflict resolution/global truth.
	observedAt := conformanceClock.Add(-10 * time.Minute)
	entry := scenarioContextEntry(
		"target-observation", "assistant", "grid-7 observed confidence 0.86", observedAt,
		"obs-satellite", false, contract.VisibilityAgent,
	)
	entry.Freshness = time.Minute
	entry.ExpiresAt = conformanceClock.Add(-time.Minute)
	if err := droneSession.AppendContext(t.Context(), entry); err != nil {
		t.Fatalf("AppendContext(observation) = %v", err)
	}
	diagnostics, err := droneSession.Diagnostics(t.Context(), runtime.DiagnosticPolicy{
		RequiredKeys: []string{"target-observation", "weather"},
	})
	if err != nil {
		t.Fatalf("Diagnostics() = %v", err)
	}
	if !diagnostics.Flags.Unverified || !diagnostics.Flags.Stale || !diagnostics.Flags.Incomplete {
		t.Fatalf("diagnostics flags = %+v, want unverified+stale+incomplete", diagnostics.Flags)
	}
	// Decision re-evaluation propagates session/context and increments steps.
	decision, err := drone.interact("re-evaluate decision using verified-freshness observation witness")
	if err != nil || decision.Output == "" || strings.Contains(decision.Output, groundTruthMarker) {
		t.Fatalf("drone decision Interact() = %+v, %v", decision, err)
	}
	finalMetrics, err := droneSession.Metrics(t.Context())
	if err != nil || finalMetrics.StepCount <= initialMetrics.StepCount {
		t.Fatalf("decision metrics = %+v, %v; initial=%+v", finalMetrics, err, initialMetrics)
	}
	assembly, err := droneSession.AssembleContext(t.Context(), runtime.ContextBudget{TokenLimit: 64, Policy: runtime.ContextPolicyPrefixKeep})
	if err != nil {
		t.Fatalf("AssembleContext() = %v", err)
	}
	if len(assembly.Messages) == 0 {
		t.Fatal("agent-visible context assembly unexpectedly empty")
	}
	for _, message := range assembly.Messages {
		for _, part := range message.Parts {
			if containsMarker(part.Text, groundTruthMarker) {
				t.Fatalf("agent-visible context leaked ground truth: %+v", assembly)
			}
		}
	}
	for _, host := range []*runtime.Host{drone.host, satellite.host} {
		for _, event := range host.Telemetry().Events(runtime.TelemetryFilter{}) {
			if containsMarker(event.Payload, groundTruthMarker) {
				t.Fatalf("telemetry event leaked evaluator ground truth: %+v", event)
			}
		}
	}
	// P2P transport carried coordination messages only; observation execution
	// remained local to the satellite's simulation/observation boundary.
	transport.mu.Lock()
	delivered := transport.delivered
	transport.mu.Unlock()
	if delivered != 2 {
		t.Fatalf("transport delivered = %d, want 2 coordination messages", delivered)
	}
	if events := satellite.host.Telemetry().Events(runtime.TelemetryFilter{EventType: "generation_completed"}); len(events) > 0 {
		t.Fatalf("satellite observation should not claim inference generation telemetry: %+v", events)
	}
}

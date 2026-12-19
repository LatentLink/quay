package composition_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/linkport/contract"
	"github.com/LatentLink/linkport/ports"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	binding "github.com/LatentLink/quay/adapters/driving/linkport"
	"github.com/LatentLink/quay/composition"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
)

var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func fixedNow() time.Time { return fixedTime }

type captureSink struct {
	events []contract.EventEnvelope
}

func (s *captureSink) Emit(_ context.Context, event contract.EventEnvelope) error {
	s.events = append(s.events, event)
	return nil
}

type memoryStore struct{}

func (memoryStore) Read(context.Context, string) (contract.MemoryEntry, error) {
	return contract.MemoryEntry{}, errors.New("not implemented in test")
}
func (memoryStore) Write(_ context.Context, entry contract.MemoryEntry) (contract.MemoryEntry, error) {
	return entry, nil
}
func (memoryStore) Invalidate(context.Context, string) error { return nil }

type queryProvider struct {
	calls int
}

func (p *queryProvider) Query(_ context.Context, request contract.ServiceInterfaceRequest) (contract.ServiceInterfaceResult, error) {
	p.calls++
	return contract.ServiceInterfaceResult{
		SchemaVersion:   contract.DefaultSchemaVersion,
		ContractVersion: contract.DefaultContractVersion,
		RequestID:       request.RequestID,
		ServiceID:       request.ServiceID,
		Interface:       request.Interface,
		CorrelationID:   request.CorrelationID,
		Status:          contract.OperationStatusSucceeded,
		Payload:         map[string]any{"state": "ready"},
		Visibility:      contract.VisibilityAgent,
		Provenance:      contract.ServiceInterfaceResultProvenance{Source: "quay-test-service", Version: new("1.0.0")},
		Timestamp:       fixedTime.Format(time.RFC3339),
	}, nil
}

func (p *queryProvider) Observe(context.Context, contract.ServiceInterfaceRequest) (contract.ServiceInterfaceResult, error) {
	return contract.ServiceInterfaceResult{}, errors.New("not supported")
}
func (p *queryProvider) Stream(context.Context, contract.ServiceInterfaceRequest) ([]contract.ServiceInterfaceResult, error) {
	return nil, errors.New("not supported")
}
func (p *queryProvider) Command(context.Context, contract.CommandRequest) (contract.CommandResult, error) {
	return contract.CommandResult{}, errors.New("not supported")
}
func (p *queryProvider) Operation(context.Context, string, string) (contract.LongRunningOperation, error) {
	return contract.LongRunningOperation{}, errors.New("not supported")
}
func (p *queryProvider) Cancel(context.Context, contract.CancelRequest) (contract.LongRunningOperation, error) {
	return contract.LongRunningOperation{}, errors.New("not supported")
}

var _ ports.ServiceProvider = (*queryProvider)(nil)

func serviceDescriptor() contract.ServiceDescriptor {
	return contract.ServiceDescriptor{
		SchemaVersion:      contract.DefaultSchemaVersion,
		ContractVersion:    contract.DefaultContractVersion,
		ServiceID:          "quay.inference.status",
		EndpointID:         "quay-endpoint",
		ServiceClass:       contract.ServiceClassInferenceAgent,
		DomainProfile:      "generic",
		ServiceVersion:     "1.0.0",
		AccessProfile:      contract.AccessProfileMockSimulated,
		ConformanceProfile: "core",
		Interfaces:         []string{contract.ServiceInterfaceQuery},
		SupportedModes: []string{
			contract.ModeSimulation,
			contract.ModeRehearsal,
			contract.ModeShadow,
			contract.ModeLive,
		},
		SchemaRefs: contract.ServiceDescriptorSchemaRefs{
			Output: new("schema://quay/inference-status"),
		},
		Link: contract.ServiceDescriptorLink{
			RequiredConnectivity: contract.LinkStateConnected,
			OfflineCapable:       true,
		},
		Telemetry: contract.ServiceDescriptorTelemetry{
			Events:     []string{"state_transition"},
			Visibility: []string{contract.VisibilityAgent},
			Provenance: new(true),
		},
		Limitations: []string{"Test service descriptor"},
		Compatibility: contract.ServiceDescriptorCompatibility{
			MinContractVersion: contract.DefaultContractVersion,
		},
	}
}

func configFor(profile engine.AccessProfile, options ...func(*composition.Config)) composition.Config {
	adapter := mock.New(mock.WithProfile(profile), mock.WithClock(fixedNow), mock.WithEnvironment("test-env"))
	config := composition.Config{
		Runtime: runtime.Config{
			Environment:          "test-env",
			RuntimeVersion:       "test-1",
			ParallelSlots:        1,
			ContextWindowPerSlot: 4096,
			TruncationPolicy:     "prefix_keep",
			PromptCacheMode:      engine.PromptCacheSession,
			TrustSignalVerifier:  func(runtime.TrustSignal) error { return nil },
		},
		Model: composition.Model{
			Adapter:    adapter,
			Descriptor: adapter.Descriptor(),
		},
		Now:     fixedNow,
		Source:  "quay-test",
		Version: "test-1",
	}
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	return config
}

func TestNewEmbeddedBundleRegistersManifestAndProbes(t *testing.T) {
	for _, profile := range []engine.AccessProfile{engine.ProfileOpenDeep, engine.ProfileClosedShallow, engine.ProfileMockSimulated, engine.ProfileAnalytic} {
		t.Run(string(profile), func(t *testing.T) {
			sink := &captureSink{}
			config := configFor(profile, func(config *composition.Config) {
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

			if err := contract.ValidateManifest(bundle.Manifest); err != nil {
				t.Fatalf("manifest invalid: %v", err)
			}
			if err := contract.ValidateProfileDeclaration(bundle.ProfileDeclaration); err != nil {
				t.Fatalf("profile declaration invalid: %v", err)
			}
			if len(bundle.Manifest.ControlHooks) == 0 {
				t.Fatal("derived manifest omitted runtime control hooks")
			}
			if profile == engine.ProfileClosedShallow {
				for _, hook := range bundle.Manifest.ControlHooks {
					if hook == "steering" {
						t.Fatal("closed/shallow manifest advertised steering hook")
					}
				}
			}
			if profile == engine.ProfileAnalytic && bundle.Manifest.AccessProfile != contract.AccessProfileClosedShallow {
				t.Fatalf("analytic manifest access profile = %q", bundle.Manifest.AccessProfile)
			}
			if profile == engine.ProfileMockSimulated {
				for _, mode := range bundle.Manifest.SupportedModes {
					if mode == contract.ModeLive {
						t.Fatal("mock_simulated manifest claims live mode")
					}
				}
			}
			if profile != engine.ProfileOpenDeep {
				for _, capability := range bundle.Manifest.Capabilities {
					switch capability.Name {
					case "logits", "activations", "kv_state", "steering":
						t.Fatalf("non-open manifest declares deep capability %q", capability.Name)
					}
				}
			}
			if len(sink.events) < 2 {
				t.Fatalf("event sink events = %d, want lifecycle events", len(sink.events))
			}

			probes := make([]contract.CapabilityProbeResult, 0, len(bundle.Manifest.Capabilities))
			for _, capability := range bundle.Manifest.Capabilities {
				probe, err := bundle.Endpoint.ProbeCapability(t.Context(), capability.Name)
				if err != nil {
					t.Fatalf("ProbeCapability(%q) = %v", capability.Name, err)
				}
				probes = append(probes, probe)
			}
			if err := contract.CompareCapabilityProbes(bundle.Manifest, probes); err != nil {
				t.Fatalf("manifest/probe mismatch: %v", err)
			}

			if profile == engine.ProfileAnalytic {
				_, err := bundle.Endpoint.Interact(t.Context(), contract.InteractionRequest{Input: "hello"})
				if err == nil || !strings.Contains(err.Error(), "generation is not declared available") {
					t.Fatalf("analytic Interact() = %v, want unsupported generation", err)
				}
				return
			}
			result, err := bundle.Endpoint.Interact(t.Context(), contract.InteractionRequest{Input: "hello"})
			if err != nil {
				t.Fatalf("Interact() = %v", err)
			}
			if !strings.Contains(result.Output, "hello") {
				t.Fatalf("Interact() output = %q", result.Output)
			}
			if result.Provenance.Source == "" || result.Provenance.Version == "" {
				t.Fatalf("Interact() provenance = %+v", result.Provenance)
			}
		})
	}
}

func TestNewRegistersServicesAndWiresOptionalPorts(t *testing.T) {
	sink := &captureSink{}
	provider := &queryProvider{}
	descriptor := serviceDescriptor()
	config := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
		config.EventSink = sink
		config.MemoryStore = memoryStore{}
		config.Services = []composition.Service{{Descriptor: descriptor, Provider: provider}}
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

	if len(bundle.Manifest.MemoryContextOps) != 3 {
		t.Fatalf("manifest memory_context_ops = %v, want read/write/invalidate", bundle.Manifest.MemoryContextOps)
	}
	services, err := bundle.Endpoint.Services(t.Context())
	if err != nil || len(services) != 1 || services[0].ServiceID != descriptor.ServiceID {
		t.Fatalf("Services() = %+v, %v", services, err)
	}
	result, err := bundle.Endpoint.Query(t.Context(), contract.ServiceInterfaceRequest{
		SchemaVersion:   contract.DefaultSchemaVersion,
		ContractVersion: contract.DefaultContractVersion,
		RequestID:       "req-1",
		ServiceID:       descriptor.ServiceID,
		Interface:       contract.ServiceInterfaceQuery,
		CorrelationID:   "corr-1",
	})
	if err != nil {
		t.Fatalf("Query() = %v", err)
	}
	if result.Payload["state"] != "ready" || provider.calls != 1 {
		t.Fatalf("Query() result = %+v, calls = %d", result, provider.calls)
	}

	secondProvider := &queryProvider{}
	secondDescriptor := descriptor
	secondDescriptor.ServiceID = "quay.inference.second"
	if _, err := bundle.RegisterService(t.Context(), secondDescriptor, secondProvider); err != nil {
		t.Fatalf("RegisterService() = %v", err)
	}
	services, err = bundle.Endpoint.Services(t.Context())
	if err != nil || len(services) != 2 {
		t.Fatalf("Services() after RegisterService = %+v, %v", services, err)
	}
}

func TestNewRejectsInvalidAndMismatchedConfiguration(t *testing.T) {
	if _, err := composition.New(t.Context(), composition.Config{}); err == nil {
		t.Fatal("New(empty config) returned nil error")
	}

	config := configFor(engine.ProfileClosedShallow)
	config.Model.Adapter = nil
	if _, err := composition.New(t.Context(), config); err == nil {
		t.Fatal("New(nil adapter) returned nil error")
	}

	config = configFor(engine.ProfileClosedShallow, func(config *composition.Config) {
		manifest := contract.CapabilityManifest{
			AdaptorID:        "bad",
			AgentID:          "bad",
			AgentClass:       "bad",
			Version:          "1",
			Modalities:       []string{"text"},
			AccessProfile:    contract.AccessProfileClosedShallow,
			Capabilities:     []contract.CapabilityManifestCapability{{Name: "logits", HookKind: "other", Available: true}},
			Tools:            []contract.CapabilityManifestTool{},
			SimulationIO:     contract.CapabilityManifestSimulationIO{},
			MemoryContextOps: []string{},
			ControlHooks:     []string{},
			SupportedModes:   []string{contract.ModeSimulation},
			Limitations:      []string{"test"},
			SchemaVersion:    contract.DefaultSchemaVersion,
			ContractVersion:  contract.DefaultContractVersion,
			ManifestVersion:  "1.0.0",
		}
		config.Manifest = &manifest
	})
	if _, err := composition.New(t.Context(), config); err == nil {
		t.Fatal("New(mismatched custom manifest) returned nil error")
	}

	config = configFor(engine.ProfileClosedShallow, func(config *composition.Config) {
		declaration := contract.ProfileDeclaration{
			ProfileID:       "bad",
			Kind:            contract.AccessProfileClosedShallow,
			RequiredAccess:  []string{"logits"},
			SchemaVersion:   contract.DefaultSchemaVersion,
			ContractVersion: contract.DefaultContractVersion,
		}
		config.Profile = &declaration
	})
	if _, err := composition.New(t.Context(), config); err == nil {
		t.Fatal("New(invalid custom profile) returned nil error")
	}

	config = configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
		config.Services = []composition.Service{{Descriptor: serviceDescriptor()}}
	})
	if _, err := composition.New(t.Context(), config); err == nil {
		t.Fatal("New(service without provider) returned nil error")
	}
}

func TestNewRejectsOverClaimedAndUnbackedInputs(t *testing.T) {
	makeManifest := func(profile string, capabilities []contract.CapabilityManifestCapability) contract.CapabilityManifest {
		return contract.CapabilityManifest{
			AdaptorID:        "custom",
			AgentID:          "custom",
			AgentClass:       "custom",
			Version:          "1.0.0",
			Modalities:       []string{"text"},
			AccessProfile:    profile,
			Capabilities:     capabilities,
			Tools:            []contract.CapabilityManifestTool{},
			SimulationIO:     contract.CapabilityManifestSimulationIO{},
			MemoryContextOps: []string{},
			ControlHooks:     []string{},
			SupportedModes:   []string{contract.ModeSimulation},
			Limitations:      []string{"test"},
			SchemaVersion:    contract.DefaultSchemaVersion,
			ContractVersion:  contract.DefaultContractVersion,
			ManifestVersion:  "1.0.0",
		}
	}

	t.Run("access profile over-claim", func(t *testing.T) {
		config := configFor(engine.ProfileClosedShallow, func(config *composition.Config) {
			manifest := makeManifest(contract.AccessProfileOpenDeep, []contract.CapabilityManifestCapability{
				{Name: "generation", HookKind: "interaction", Available: true},
			})
			config.Manifest = &manifest
		})
		if _, err := composition.New(t.Context(), config); err == nil || !strings.Contains(err.Error(), "over-claims") {
			t.Fatalf("New() error = %v, want over-claim error", err)
		}
	})

	t.Run("closed manifest deep name", func(t *testing.T) {
		config := configFor(engine.ProfileClosedShallow, func(config *composition.Config) {
			manifest := makeManifest(contract.AccessProfileClosedShallow, []contract.CapabilityManifestCapability{
				{Name: "generation", HookKind: "interaction", Available: true},
				{Name: "logits", HookKind: "other", Available: false},
			})
			config.Manifest = &manifest
		})
		if _, err := composition.New(t.Context(), config); err == nil || !strings.Contains(err.Error(), "must not declare deep capability") {
			t.Fatalf("New() error = %v, want deep-name error", err)
		}
	})

	t.Run("inert or unbacked memory ops", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			store     ports.MemoryStore
			ops       []string
			wantError bool
		}{
			{name: "binding-backed ops without custom store", ops: []string{"read"}, wantError: false},
			{name: "inert op with store", store: memoryStore{}, ops: []string{"read", "snapshot"}, wantError: true},
			{name: "backed subset", store: memoryStore{}, ops: []string{"read", "invalidate"}, wantError: false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				config := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
					config.MemoryStore = tc.store
					config.Identity.MemoryContextOps = tc.ops
				})
				bundle, err := composition.New(t.Context(), config)
				if tc.wantError {
					if err == nil {
						t.Fatal("New() returned nil error")
					}
					return
				}
				if err != nil {
					t.Fatalf("New() = %v", err)
				}
				defer func() {
					if err := bundle.Shutdown(context.Background()); err != nil {
						t.Errorf("Shutdown() = %v", err)
					}
				}()
				if len(bundle.Manifest.MemoryContextOps) != len(tc.ops) {
					t.Fatalf("memory ops = %v, want %v", bundle.Manifest.MemoryContextOps, tc.ops)
				}
			})
		}
	})

	t.Run("supplied manifest memory ops", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			store  ports.MemoryStore
			ops    []string
			reject bool
		}{
			{name: "inert op with store", store: memoryStore{}, ops: []string{"read", "snapshot"}, reject: true},
			{name: "binding-backed op without custom store", ops: []string{"read"}, reject: false},
			{name: "backed op with store", store: memoryStore{}, ops: []string{"read"}, reject: false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				config := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
					config.MemoryStore = tc.store
					manifest := makeManifest(contract.AccessProfileOpenDeep, []contract.CapabilityManifestCapability{
						{Name: "generation", HookKind: "interaction", Available: true},
					})
					manifest.MemoryContextOps = tc.ops
					config.Manifest = &manifest
				})
				bundle, err := composition.New(t.Context(), config)
				if tc.reject {
					if err == nil {
						t.Fatal("New() returned nil error")
					}
					return
				}
				if err != nil {
					t.Fatalf("New() = %v", err)
				}
				defer func() {
					if err := bundle.Shutdown(context.Background()); err != nil {
						t.Errorf("Shutdown() = %v", err)
					}
				}()
			})
		}
	})

	t.Run("profile mismatch", func(t *testing.T) {
		config := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
			declaration := contract.ProfileDeclaration{
				ProfileID:        "mismatch",
				Kind:             contract.AccessProfileClosedShallow,
				RequiredAccess:   []string{"agent_api"},
				OptionalFeatures: []string{},
				Unsupported:      []string{},
				SchemaVersion:    contract.DefaultSchemaVersion,
				ContractVersion:  contract.DefaultContractVersion,
			}
			config.Profile = &declaration
		})
		if _, err := composition.New(t.Context(), config); err == nil || !strings.Contains(err.Error(), "does not match manifest access_profile") {
			t.Fatalf("New() error = %v, want profile mismatch error", err)
		}
	})
}

func TestDerivedManifestHonorsEffectiveProfileAndAvailability(t *testing.T) {
	t.Run("under-claimed identity omits deep capabilities", func(t *testing.T) {
		config := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
			config.Identity.AccessProfile = contract.AccessProfileClosedShallow
		})
		bundle, err := composition.New(t.Context(), config)
		if err != nil {
			t.Fatalf("composition.New() = %v", err)
		}
		defer func() {
			if err := bundle.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown() = %v", err)
			}
		}()
		if bundle.Manifest.AccessProfile != contract.AccessProfileClosedShallow {
			t.Fatalf("manifest access profile = %q", bundle.Manifest.AccessProfile)
		}
		for _, capability := range bundle.Manifest.Capabilities {
			switch capability.Name {
			case "logits", "activations", "kv_state", "steering":
				t.Fatalf("under-claimed manifest declares deep capability %q", capability.Name)
			}
		}
	})

	t.Run("degraded deep probe not declared optional", func(t *testing.T) {
		mockAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
		descriptor := mockAdapter.Descriptor()
		scripted := &testkit.Engine{
			Clock:        fixedNow,
			DescriptorFn: func() engine.ModelDescriptor { return descriptor },
			ProbeFn: func(_ context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
				capability := engine.Capability{}
				for _, candidate := range descriptor.Capabilities {
					if candidate.Name == request.Name {
						capability = candidate
						break
					}
				}
				effective := engine.AvailabilityAvailable
				reason := ""
				if capability.Kind.IsDeep() {
					effective = engine.AvailabilityDegraded
					reason = "live probe degraded"
				}
				return engine.ProbeResult{
					Name:        request.Name,
					Kind:        request.Kind,
					HookKind:    request.HookKind,
					Declared:    capability.Declared,
					Effective:   effective,
					Evidence:    "scripted probe",
					Reason:      reason,
					CheckedAt:   fixedTime,
					Environment: "test-env",
				}, nil
			},
		}
		config := composition.Config{
			Runtime: runtime.Config{
				Environment:          "test-env",
				RuntimeVersion:       "test-1",
				ParallelSlots:        1,
				ContextWindowPerSlot: 4096,
				TruncationPolicy:     "prefix_keep",
				PromptCacheMode:      engine.PromptCacheSession,
			},
			Model:   composition.Model{Adapter: scripted, Descriptor: descriptor},
			Now:     fixedNow,
			Version: "test-1",
		}
		bundle, err := composition.New(t.Context(), config)
		if err != nil {
			t.Fatalf("composition.New() = %v", err)
		}
		defer func() {
			if err := bundle.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown() = %v", err)
			}
		}()
		foundDegraded := false
		for _, capability := range bundle.Manifest.Capabilities {
			if capability.Name == "logits" {
				foundDegraded = !capability.Available
			}
		}
		if !foundDegraded {
			t.Fatal("degraded logits capability not marked unavailable in manifest")
		}
		for _, feature := range bundle.ProfileDeclaration.OptionalFeatures {
			if feature == "logits" {
				t.Fatal("degraded logits listed as optional feature")
			}
		}
		foundUnsupported := false
		for _, feature := range bundle.ProfileDeclaration.Unsupported {
			if feature == "logits" {
				foundUnsupported = true
			}
		}
		if !foundUnsupported {
			t.Fatalf("degraded logits not listed unsupported: %+v", bundle.ProfileDeclaration)
		}
	})
}

func TestCompositionMemoryStoreWiringThroughLinkportEndpoint(t *testing.T) {
	config := configFor(engine.ProfileOpenDeep)
	bundle, err := composition.New(t.Context(), config)
	if err != nil {
		t.Fatalf("composition.New() = %v", err)
	}
	t.Cleanup(func() {
		if err := bundle.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown() = %v", err)
		}
	})
	if len(bundle.Manifest.MemoryContextOps) != 3 {
		t.Fatalf("default manifest memory ops = %v, want read/write/invalidate", bundle.Manifest.MemoryContextOps)
	}
	stored, err := bundle.Endpoint.WriteMemory(t.Context(), contract.MemoryEntry{
		Key: "goal", Value: "survey",
		Provenance: contract.Provenance{Source: "linkport-caller", Version: "1.0.0", Confidence: new(0.9)},
	})
	if err != nil {
		t.Fatalf("WriteMemory() = %v", err)
	}
	if stored.Version == "" || stored.Provenance.Source == "" || stored.Provenance.Confidence == nil {
		t.Fatalf("WriteMemory() stored = %+v", stored)
	}
	read, err := bundle.Endpoint.ReadMemory(t.Context(), "goal")
	if err != nil || read.Value != "survey" || read.Version != stored.Version {
		t.Fatalf("ReadMemory() = %+v, %v", read, err)
	}
	if err := bundle.Endpoint.InvalidateMemory(t.Context(), "goal"); err != nil {
		t.Fatalf("InvalidateMemory() = %v", err)
	}
	if _, err := bundle.Endpoint.ReadMemory(t.Context(), "goal"); err == nil {
		t.Fatal("ReadMemory(invalidated) returned nil error")
	}
}

func TestNewWiresInjectedLinkTimeAndTrustCallbacks(t *testing.T) {
	config := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
		config.LinkState = func(context.Context) (contract.LinkState, error) {
			return contract.LinkState{LinkState: contract.LinkStatePartitioned, StoreForward: true}, nil
		}
		config.Timebase = func(context.Context) (contract.Timebase, error) {
			return contract.Timebase{TimebaseID: "mission-clock", Monotonic: true}, nil
		}
		config.Trust = binding.TrustConfig{
			EvidenceID:       "trust://custom",
			IdentityRef:      "identity://custom",
			CredentialStatus: contract.CredentialStatusValid,
		}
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
	linkState, err := bundle.Endpoint.LinkState(t.Context())
	if err != nil || linkState.LinkState != contract.LinkStatePartitioned || !linkState.StoreForward {
		t.Fatalf("LinkState() = %+v, %v", linkState, err)
	}
	timebase, err := bundle.Endpoint.Timebase(t.Context())
	if err != nil || timebase.TimebaseID != "mission-clock" || !timebase.Monotonic {
		t.Fatalf("Timebase() = %+v, %v", timebase, err)
	}
	trust, err := bundle.Endpoint.TrustEvidence(t.Context())
	if err != nil || trust.EvidenceID != "trust://custom" || trust.CredentialStatus != contract.CredentialStatusValid {
		t.Fatalf("TrustEvidence() = %+v, %v", trust, err)
	}
}

func TestNewCleansUpHostAfterFailure(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := adapter.Descriptor()
	shutdownCalls := 0
	scripted := &testkit.Engine{
		Clock:        fixedNow,
		DescriptorFn: func() engine.ModelDescriptor { return descriptor },
		ShutdownFn: func(context.Context) error {
			shutdownCalls++
			return nil
		},
	}
	// Use a scripted engine that reuses the mock descriptor but fails at
	// binding configuration before any capability probe runs.
	config := composition.Config{
		Runtime: runtime.Config{
			Environment:          "test-env",
			RuntimeVersion:       "test-1",
			ParallelSlots:        1,
			ContextWindowPerSlot: 4096,
			TruncationPolicy:     "prefix_keep",
			PromptCacheMode:      engine.PromptCacheSession,
		},
		Model:      composition.Model{Adapter: scripted, Descriptor: descriptor},
		Now:        fixedNow,
		Generation: engine.GenerationConfig{Temperature: -1},
	}
	if _, err := composition.New(t.Context(), config); err == nil {
		t.Fatal("New() returned nil error")
	}
	if shutdownCalls != 1 {
		t.Fatalf("shutdown calls = %d, want 1", shutdownCalls)
	}
}

func TestBundleShutdown(t *testing.T) {
	config := configFor(engine.ProfileMockSimulated)
	bundle, err := composition.New(t.Context(), config)
	if err != nil {
		t.Fatalf("composition.New() = %v", err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := bundle.Shutdown(canceled); err != nil {
		t.Fatalf("Shutdown(canceled) = %v", err)
	}
	if err := bundle.Shutdown(t.Context()); err != nil {
		t.Fatalf("second Shutdown() = %v, want idempotent nil", err)
	}
	if _, err := bundle.Endpoint.Start(t.Context()); err == nil {
		t.Fatal("Start() after Shutdown returned nil error")
	}
	var nilBundle *composition.Bundle
	if err := nilBundle.Shutdown(t.Context()); err != nil {
		t.Fatalf("nil Shutdown() = %v", err)
	}
}

type probeOverrideAdapter struct {
	engine.Engine
	base  *mock.Engine
	drift bool
}

func (a *probeOverrideAdapter) Descriptor() engine.ModelDescriptor { return a.base.Descriptor() }

func (a *probeOverrideAdapter) Probe(ctx context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
	result, err := a.Engine.Probe(ctx, request)
	if err != nil {
		return result, err
	}
	if a.drift && request.Name == "streaming" {
		result.Effective = engine.AvailabilityUnavailable
		result.Reason = "post-start probe drift"
	}
	return result, nil
}

func TestBundleRevalidateProbesDetectsPostStartDrift(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow), mock.WithEnvironment("test-env"))
	adapter := &probeOverrideAdapter{Engine: base, base: base}
	config := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
		config.Model.Adapter = adapter
		config.Model.Descriptor = base.Descriptor()
	})
	bundle, err := composition.New(t.Context(), config)
	if err != nil {
		t.Fatalf("composition.New() = %v", err)
	}
	t.Cleanup(func() { _ = bundle.Shutdown(context.Background()) })
	if err := bundle.RevalidateProbes(t.Context()); err != nil {
		t.Fatalf("RevalidateProbes(initial) = %v", err)
	}
	restarted, err := bundle.Host.RestartModel(t.Context(), bundle.Handle)
	if err != nil {
		t.Fatalf("RestartModel() = %v", err)
	}
	if restarted.Handle == bundle.Handle {
		t.Fatal("RestartModel reused old handle")
	}
	if err := bundle.RevalidateProbes(t.Context()); err != nil {
		t.Fatalf("RevalidateProbes(after restart) = %v", err)
	}
	if bundle.Handle != restarted.Handle {
		t.Fatalf("bundle handle = %q after revalidation, want %q", bundle.Handle, restarted.Handle)
	}
	adapter.drift = true
	if err := bundle.RevalidateProbes(t.Context()); err == nil || !strings.Contains(err.Error(), "disagree") {
		t.Fatalf("RevalidateProbes(drift) = %v, want drift error", err)
	}
	if err := bundle.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}
	if err := bundle.RevalidateProbes(t.Context()); err == nil {
		t.Fatal("RevalidateProbes after shutdown succeeded")
	}
}

func TestConcurrentRevalidateProbes(t *testing.T) {
	config := configFor(engine.ProfileOpenDeep)
	bundle, err := composition.New(t.Context(), config)
	if err != nil {
		t.Fatalf("composition.New() = %v", err)
	}
	t.Cleanup(func() { _ = bundle.Shutdown(context.Background()) })
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() { errs <- bundle.RevalidateProbes(context.Background()) }()
	}
	for i := 0; i < 4; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("RevalidateProbes(concurrent) = %v", err)
		}
	}
}

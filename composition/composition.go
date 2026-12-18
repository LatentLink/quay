package composition

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/LatentLink/linkport/contract"
	"github.com/LatentLink/linkport/endpoint"
	"github.com/LatentLink/linkport/ports"

	binding "github.com/LatentLink/quay/adapters/driving/linkport"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

// Bundle owns one explicitly wired runtime host and Linkport endpoint. It has
// no global state; callers own its lifecycle through Shutdown.
type Bundle struct {
	Endpoint           *endpoint.Endpoint
	Host               *runtime.Host
	Adapter            *binding.Adapter
	Handle             engine.ModelHandle
	Manifest           contract.CapabilityManifest
	ProfileDeclaration contract.ProfileDeclaration

	mu          sync.Mutex
	closed      bool
	shutdownErr error
}

// New constructs an embedded Quay runtime host, loads and warms the model,
// builds the Linkport driving adapter and endpoint, validates/registers the
// capability manifest and profile declaration, registers any configured
// Quay-backed services, and starts the endpoint.
func New(ctx context.Context, config Config) (*Bundle, error) {
	if config.Model.Adapter == nil {
		return nil, errors.New("composition: model adapter is required")
	}
	if provider, ok := config.Model.Adapter.(interface{ Descriptor() engine.ModelDescriptor }); ok {
		advertised := provider.Descriptor()
		descriptor := config.Model.Descriptor
		if advertised.ID != descriptor.ID || advertised.Version != descriptor.Version || advertised.Profile != descriptor.Profile {
			return nil, fmt.Errorf("composition: supplied model descriptor (%s/%s/%s) does not match adapter descriptor (%s/%s/%s)",
				descriptor.ID, descriptor.Version, descriptor.Profile, advertised.ID, advertised.Version, advertised.Profile)
		}
	}
	host, err := runtime.NewHost(runtime.WithConfig(config.Runtime))
	if err != nil {
		return nil, fmt.Errorf("composition: create runtime host: %w", err)
	}
	cleanup := func(cause error) (*Bundle, error) {
		if shutdownErr := host.Shutdown(context.WithoutCancel(ctx)); shutdownErr != nil {
			return nil, errors.Join(cause, fmt.Errorf("composition: cleanup host shutdown: %w", shutdownErr))
		}
		return nil, cause
	}
	if err := host.RegisterModel(ctx, config.Model.Adapter, config.Model.Descriptor); err != nil {
		return cleanup(fmt.Errorf("composition: register model: %w", err))
	}
	loaded, err := host.LoadModel(ctx, config.Model.Descriptor.ID)
	if err != nil {
		return cleanup(fmt.Errorf("composition: load model: %w", err))
	}
	if err := host.WarmUpModel(ctx, loaded.Handle); err != nil {
		return cleanup(fmt.Errorf("composition: warm up model: %w", err))
	}

	manifest, err := buildManifest(ctx, host, loaded.Handle, config.Model.Descriptor, config)
	if err != nil {
		return cleanup(err)
	}
	adapter, err := binding.New(binding.Config{
		Host:            host,
		Model:           config.Model.Descriptor.ID,
		Handle:          loaded.Handle,
		Now:             config.Now,
		Source:          config.Source,
		Version:         config.Version,
		Environment:     config.Environment,
		SessionScope:    manifest.AdaptorID,
		MemorySessionID: engine.SessionID("session-" + manifest.AgentID),
		Generation:      config.Generation,
		Cache:           config.Cache,
		LinkState:       config.LinkState,
		Timebase:        config.Timebase,
		Trust:           config.Trust,
		EventExporter:   config.EventSink,
	})
	if err != nil {
		return cleanup(fmt.Errorf("composition: create Linkport binding: %w", err))
	}
	if err := verifyManifestProbes(ctx, adapter, manifest); err != nil {
		return cleanup(err)
	}
	declaration, err := buildProfileDeclaration(manifest, config.Model.Descriptor, config)
	if err != nil {
		return cleanup(err)
	}
	memoryStore := config.MemoryStore
	if memoryStore == nil {
		memoryStore = adapter
	}

	ep, err := endpoint.New(endpoint.Options{
		RequiredContractVersion: config.RequiredContractVersion,
		AgentBackend:            adapter,
		CapabilityProber:        adapter,
		MemoryStore:             memoryStore,
		SimulationProvider:      config.SimulationProvider,
		EventSink:               adapter,
		Authority:               config.Authority,
		Constraints:             config.Constraints,
		ResourceLinkTime:        adapter,
		Trust:                   adapter,
		Now:                     config.Now,
		RetentionLimit:          config.RetentionLimit,
	})
	if err != nil {
		return cleanup(fmt.Errorf("composition: create Linkport endpoint: %w", err))
	}
	if _, err := ep.Register(ctx, manifest); err != nil {
		return cleanup(fmt.Errorf("composition: register capability manifest: %w", err))
	}
	bundle := &Bundle{
		Endpoint:           ep,
		Host:               host,
		Adapter:            adapter,
		Handle:             loaded.Handle,
		Manifest:           manifest,
		ProfileDeclaration: declaration,
	}
	for i, service := range config.Services {
		if _, err := bundle.RegisterService(ctx, service.Descriptor, service.Provider); err != nil {
			cause := fmt.Errorf("composition: register service %d (%q): %w", i, service.Descriptor.ServiceID, err)
			if deregErr := ep.Deregister(context.WithoutCancel(ctx)); deregErr != nil {
				cause = errors.Join(cause, fmt.Errorf("composition: deregister endpoint after service failure: %w", deregErr))
			}
			return cleanup(cause)
		}
	}
	if _, err := ep.Start(ctx); err != nil {
		cause := fmt.Errorf("composition: start Linkport endpoint: %w", err)
		if deregErr := ep.Deregister(context.WithoutCancel(ctx)); deregErr != nil {
			cause = errors.Join(cause, fmt.Errorf("composition: deregister endpoint after start failure: %w", deregErr))
		}
		return cleanup(cause)
	}
	return bundle, nil
}

// RevalidateProbes re-runs the live capability probes and compares them with
// the registered manifest. Composition roots/controllers should invoke it after
// model reload/restart, health degradation, or on a configured periodic
// trigger; drift is returned as an explicit error without mutating state.
func (b *Bundle) RevalidateProbes(ctx context.Context) error {
	if b == nil {
		return errors.New("composition: nil bundle")
	}
	b.mu.Lock()
	closed := b.closed
	b.mu.Unlock()
	if closed {
		return errors.New("composition: bundle is shut down")
	}
	return verifyManifestProbes(ctx, b.Adapter, b.Manifest)
}

// RegisterService validates and registers one Quay-backed service port via
// Linkport's ServiceRegistryPort. The composition root remains the only owner
// of service registration.
func (b *Bundle) RegisterService(ctx context.Context, descriptor contract.ServiceDescriptor, provider ports.ServiceProvider) (contract.ServiceDescriptor, error) {
	return b.Endpoint.RegisterService(ctx, descriptor, provider)
}

// Shutdown stops and deregisters the Linkport endpoint, then shuts down the
// runtime host. Cleanup uses a context that is not canceled by the caller so a
// canceled operation context cannot prevent teardown. All failures are
// reported together.
func (b *Bundle) Shutdown(ctx context.Context) error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return b.shutdownErr
	}
	b.closed = true
	cleanupCtx := context.WithoutCancel(ctx)
	var errs []error
	if _, err := b.Endpoint.Stop(cleanupCtx); err != nil {
		errs = append(errs, fmt.Errorf("composition: stop endpoint: %w", err))
	}
	if err := b.Endpoint.Deregister(cleanupCtx); err != nil {
		errs = append(errs, fmt.Errorf("composition: deregister endpoint: %w", err))
	}
	if err := b.Host.Shutdown(cleanupCtx); err != nil {
		errs = append(errs, fmt.Errorf("composition: shutdown runtime host: %w", err))
	}
	b.shutdownErr = errors.Join(errs...)
	return b.shutdownErr
}

func verifyManifestProbes(ctx context.Context, adapter *binding.Adapter, manifest contract.CapabilityManifest) error {
	probes := make([]contract.CapabilityProbeResult, 0, len(manifest.Capabilities))
	for _, capability := range manifest.Capabilities {
		probe, err := adapter.ProbeCapability(ctx, capability.Name)
		if err != nil {
			return fmt.Errorf("composition: probe declared capability %q: %w", capability.Name, err)
		}
		probes = append(probes, probe)
	}
	if err := contract.CompareCapabilityProbes(manifest, probes); err != nil {
		return fmt.Errorf("composition: manifest and live capability probes disagree: %w", err)
	}
	return nil
}

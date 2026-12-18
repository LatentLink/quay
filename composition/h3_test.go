package composition_test

import (
	"context"
	"testing"

	"github.com/LatentLink/linkport/contract"

	"github.com/LatentLink/quay/composition"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

func TestH3SharedHostCompositionAndScopedTrustIsolation(t *testing.T) {
	base := configFor(engine.ProfileOpenDeep)
	host, err := runtime.NewHost(runtime.WithConfig(base.Runtime), runtime.WithClock(fixedNow))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), base.Model.Adapter, base.Model.Descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), base.Model.Descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })

	cfgA := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
		config.Host = host
		config.Handle = loaded.Handle
		config.Identity.AdaptorID = "agent-a"
		config.Identity.AgentID = "agent-a"
	})
	cfgB := configFor(engine.ProfileOpenDeep, func(config *composition.Config) {
		config.Host = host
		config.Identity.AdaptorID = "agent-b"
		config.Identity.AgentID = "agent-b"
		// No explicit Handle: shared host reuses its current loaded handle.
	})
	bundleA, err := composition.New(t.Context(), cfgA)
	if err != nil {
		t.Fatalf("composition.New(A) = %v", err)
	}
	bundleB, err := composition.New(t.Context(), cfgB)
	if err != nil {
		t.Fatalf("composition.New(B) = %v", err)
	}
	if bundleA.Host != host || bundleB.Host != host {
		t.Fatal("bundles do not share the supplied host")
	}
	if bundleB.Handle != loaded.Handle {
		t.Fatalf("bundleB handle = %q, want reused %q", bundleB.Handle, loaded.Handle)
	}
	if _, err := bundleA.Endpoint.Interact(t.Context(), interaction("hello-a")); err != nil {
		t.Fatalf("A Interact() = %v", err)
	}
	if _, err := bundleB.Endpoint.Interact(t.Context(), interaction("hello-b")); err != nil {
		t.Fatalf("B Interact() = %v", err)
	}
	if err := host.ApplyTrustSignalForScope("agent-a", runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "true", Ref: "quarantine://a",
	}); err != nil {
		t.Fatalf("ApplyTrustSignalForScope(a) = %v", err)
	}
	evidenceA, err := bundleA.Adapter.TrustEvidence(t.Context())
	if err != nil || !evidenceA.Quarantined {
		t.Fatalf("A TrustEvidence() = %+v, %v; want quarantined", evidenceA, err)
	}
	evidenceB, err := bundleB.Adapter.TrustEvidence(t.Context())
	if err != nil || evidenceB.Quarantined {
		t.Fatalf("B TrustEvidence() = %+v, %v; want isolated from A", evidenceB, err)
	}
	if err := bundleA.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown(A) = %v", err)
	}
	if _, err := bundleB.Endpoint.Interact(t.Context(), interaction("after-a-shutdown")); err != nil {
		t.Fatalf("B Interact after A shutdown = %v", err)
	}
	if err := bundleB.Shutdown(t.Context()); err != nil {
		t.Fatalf("Shutdown(B) = %v", err)
	}
	if _, ok := host.LoadedHandle(base.Model.Descriptor.ID); !ok {
		t.Fatal("shutting down a shared-host bundle unloaded the shared model")
	}
}

func interaction(input string) contract.InteractionRequest {
	return contract.InteractionRequest{Input: input}
}

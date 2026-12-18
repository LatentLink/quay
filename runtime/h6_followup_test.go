package runtime_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

type followupBlockingAdapter struct {
	*mock.Engine
	started chan struct{}
}

func (a *followupBlockingAdapter) Generate(ctx context.Context, _ engine.GenerateRequest) (engine.GenerationResult, error) {
	select {
	case a.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return engine.GenerationResult{}, engine.MapError("generate", ctx.Err())
}

func (a *followupBlockingAdapter) Cancel(ctx context.Context, _ engine.CancelRequest) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestH6PerScopeSessionQuotaPreventsCrossScopeStarvation(t *testing.T) {
	now := fixedTime
	clock := func() time.Time { return now }
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(clock), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(func() runtime.Config {
		config := testConfig()
		config.MaxSessions = 4
		config.MaxSessionsPerScope = 2
		return config
	}()), runtime.WithClock(clock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, adapter.Descriptor()); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}

	prov := engine.Provenance{Source: "controller"}
	for _, id := range []engine.SessionID{"a1", "a2"} {
		session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: id, Scope: "agent-a"})
		if err != nil {
			t.Fatalf("OpenSession(%s) = %v", id, err)
		}
		if err := session.QuarantineSession(t.Context(), "quarantine", prov); err != nil {
			t.Fatalf("QuarantineSession(%s) = %v", id, err)
		}
	}
	// Scope capacity is reached with non-evictable quarantined sessions even
	// though host-wide capacity remains available.
	_, err = host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "a3", Scope: "agent-a"})
	if !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("OpenSession(a3 at per-scope cap) = %v, want capacity", err)
	}
	// Another scope can still open sessions because agent-a cannot consume the
	// host-wide session budget.
	for _, id := range []engine.SessionID{"b1", "b2"} {
		now = now.Add(time.Minute)
		if _, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: id, Scope: "agent-b"}); err != nil {
			t.Fatalf("OpenSession(%s in other scope) = %v", id, err)
		}
	}
	if host.SessionCount() != 4 {
		t.Fatalf("SessionCount = %d, want 4", host.SessionCount())
	}
}

func TestH6WipeScopeClearsEvictedSnapshots(t *testing.T) {
	now := fixedTime.Add(time.Hour)
	clock := func() time.Time { return now }
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(clock), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(func() runtime.Config {
		config := testConfig()
		config.MaxSessions = 4
		config.MaxSessionsPerScope = 2
		config.MaxEvictedSnapshots = 4
		return config
	}()), runtime.WithClock(clock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, adapter.Descriptor()); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	open := func(scope string, ids ...engine.SessionID) {
		t.Helper()
		for _, id := range ids {
			now = now.Add(time.Minute)
			if _, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: id, Scope: scope}); err != nil {
				t.Fatalf("OpenSession(%s/%s) = %v", scope, id, err)
			}
		}
	}
	// Each scope evicts its own oldest idle session at its two-session cap.
	open("agent-a", "a1", "a2", "a3")
	open("agent-b", "b1", "b2", "b3")
	if err := host.WipeScope(t.Context(), "agent-a", "wipe scope", engine.Provenance{Source: "controller"}); err != nil {
		t.Fatalf("WipeScope() = %v", err)
	}
	if _, ok := host.TakeEvictedSnapshot(runtime.SessionRef{SessionID: "a1", Scope: "agent-a"}); ok {
		t.Fatal("WipeScope left evicted snapshot for agent-a")
	}
	if _, ok := host.TakeEvictedSnapshot(runtime.SessionRef{SessionID: "b1", Scope: "agent-b"}); !ok {
		t.Fatal("WipeScope removed another scope's evicted snapshot")
	}
}

func TestH6AdapterCancelTimeoutDoesNotStallContainment(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	adapter := &followupBlockingAdapter{Engine: base, started: make(chan struct{}, 1)}
	config := testConfig()
	config.AdapterCancelTimeout = 20 * time.Millisecond
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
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
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s", Scope: "agent"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	genDone := make(chan error, 1)
	go func() {
		_, err := host.Generate(t.Context(), engine.GenerateRequest{
			RequestID: "req-block", ModelHandle: loaded.Handle,
			Session: engine.SessionContext{SessionID: "s", MemoryScope: "agent"},
			Input:   engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}},
		})
		genDone <- err
	}()
	select {
	case <-adapter.started:
	case <-time.After(time.Second):
		t.Fatal("generation did not reach blocking adapter")
	}
	start := time.Now()
	containErr := session.Contain(t.Context(), "contain with slow cancel", engine.Provenance{Source: "controller"})
	elapsed := time.Since(start)
	if containErr == nil || !strings.Contains(containErr.Error(), "adapter cancel did not complete") {
		t.Fatalf("Contain() = %v, want adapter cancel timeout error", containErr)
	}
	if elapsed > time.Second {
		t.Fatalf("Contain() took %s, adapter cancel timeout did not bound containment", elapsed)
	}
	if session.ContainmentState() != runtime.ContainmentStateContained {
		t.Fatalf("ContainmentState() = %q, want contained", session.ContainmentState())
	}
	select {
	case <-genDone:
	case <-time.After(time.Second):
		t.Fatal("blocked generation did not unblock after containment")
	}
}

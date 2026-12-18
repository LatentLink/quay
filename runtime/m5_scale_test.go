package runtime_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

func TestM5ConcurrentScaleIsolationAndCapacityEvidence(t *testing.T) {
	config := testConfig()
	config.MaxConcurrentRequests = 4
	config.MaxQueuedRequests = 32
	config.PerSessionMaxConcurrent = 1
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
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
	handle := loaded.Handle
	if err := host.RegisterSecret("scale_api", "sk-scale-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	const sessions = 8
	const requestsPerSession = 2
	refs := make([]runtime.SessionRef, sessions)
	for i := range sessions {
		ref := runtime.SessionRef{SessionID: engine.SessionID(fmt.Sprintf("scale-session-%d", i)), Scope: "scale-scope"}
		refs[i] = ref
		session, err := host.OpenSession(t.Context(), ref)
		if err != nil {
			t.Fatalf("OpenSession(%d) = %v", i, err)
		}
		text := fmt.Sprintf("session-%d context", i)
		if i == 0 {
			text = "sk-scale-secret session-0"
		}
		entry := runtime.ContextEntry{
			Role:       "user",
			Parts:      []engine.InputPart{{Modality: engine.ModalityText, Text: text}},
			ObservedAt: fixedTime,
		}
		if err := session.AppendContext(t.Context(), entry); err != nil {
			t.Fatalf("AppendContext(%d) = %v", i, err)
		}
		if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
			Key: fmt.Sprintf("key-%d", i), Kind: runtime.MemoryKindMemory,
			Value: []byte(fmt.Sprintf("value-%d", i)), Visibility: runtime.MemoryVisibilityAgent,
			Provenance: engine.Provenance{Source: "scale-test"},
		}); err != nil {
			t.Fatalf("PutArtifact(%d) = %v", i, err)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, sessions*requestsPerSession)
	for i := range sessions {
		for j := range requestsPerSession {
			wg.Go(func() {
				request := makeRequest(handle, engine.RequestID(fmt.Sprintf("scale-req-%d-%d", i, j)))
				request.Session.SessionID = refs[i].SessionID
				request.Session.MemoryScope = refs[i].Scope
				request.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: fmt.Sprintf("hello session %d request %d", i, j)}}}
				if _, err := host.Generate(t.Context(), request); err != nil {
					errs <- err
				}
			})
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Generate() = %v", err)
	}
	capacity := host.CapacityReport()
	if capacity.Admitted != sessions*requestsPerSession || capacity.RejectedQueueFull != 0 || capacity.RejectedQuota != 0 ||
		capacity.ActiveRequests != 0 || capacity.QueuedRequests != 0 || len(capacity.Sessions) != sessions {
		t.Fatalf("CapacityReport(scale) = %+v", capacity)
	}
	for _, sessionUsage := range capacity.Sessions {
		if sessionUsage.Completed != requestsPerSession || sessionUsage.Active != 0 || sessionUsage.Queued != 0 {
			t.Fatalf("session accounting = %+v", sessionUsage)
		}
	}
	// Per-session context/memory isolation remains distinct under concurrency.
	for i := range sessions {
		session, err := host.OpenSession(t.Context(), refs[i])
		if err != nil {
			t.Fatalf("OpenSession(reopen %d) = %v", i, err)
		}
		entries := session.ContextEntries()
		if len(entries) != 1 {
			t.Fatalf("session %d context entries = %d", i, len(entries))
		}
		if i == 0 {
			if entries[0].Parts[0].Text != "[REDACTED] session-0" {
				t.Fatalf("session 0 secret context = %q", entries[0].Parts[0].Text)
			}
		} else if entries[0].Parts[0].Text != fmt.Sprintf("session-%d context", i) {
			t.Fatalf("session %d context leaked/corrupted: %q", i, entries[0].Parts[0].Text)
		}
		artifact, err := session.GetAgentArtifact(t.Context(), fmt.Sprintf("key-%d", i))
		if err != nil || string(artifact.Value) != fmt.Sprintf("value-%d", i) {
			t.Fatalf("session %d artifact = %+v, %v", i, artifact, err)
		}
		otherKey := (i + 1) % sessions
		if _, err := session.GetAgentArtifact(t.Context(), fmt.Sprintf("key-%d", otherKey)); !engine.HasCode(err, engine.CodeNotFound) {
			t.Fatalf("session %d read cross-session artifact: %v", i, err)
		}
	}
	report := host.IsolationReport()
	if report.BlastRadius != 0 || len(report.ContainedSessions) != 0 || len(report.EgressBlockedSessions) != 0 {
		t.Fatalf("IsolationReport(scale) = %+v", report)
	}
	if !host.EgressAllowed(refs[0]) {
		t.Fatal("active session lost egress")
	}
}

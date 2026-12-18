package runtime_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/runtime/security"
	"github.com/LatentLink/quay/runtime/telemetry"
)

func TestH3TrustScopedIsolationSkewRefusalAndCredentialRecovery(t *testing.T) {
	host, _, _ := newM4Host(t, engine.ProfileOpenDeep)
	prov := engine.Provenance{Source: "external"}
	if err := host.ApplyTrustSignalForScope("agent-a", runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "true", Ref: "quarantine://a", Provenance: prov,
	}); err != nil {
		t.Fatalf("ApplyTrustSignalForScope(a) = %v", err)
	}
	evidenceA, appliedA := host.TrustEvidenceForScope("agent-a")
	evidenceB, appliedB := host.TrustEvidenceForScope("agent-b")
	hostEvidence, hostApplied := host.TrustEvidence()
	if !appliedA || !evidenceA.Quarantined || appliedB || evidenceB.Quarantined || hostApplied || hostEvidence.Quarantined {
		t.Fatalf("scoped trust not isolated: a=%+v/%t b=%+v/%t host=%+v/%t", evidenceA, appliedA, evidenceB, appliedB, hostEvidence, hostApplied)
	}

	// Future-dated signal is refused and emits refusal telemetry.
	future := runtime.TrustSignal{
		Kind: runtime.TrustSignalCredentialStatus, Value: "expired", Ref: "credential://expired",
		ObservedAt: fixedTime.Add(time.Hour), Provenance: prov,
	}
	if err := host.ApplyTrustSignalForScope("agent-a", future); err == nil {
		t.Fatal("future-dated trust signal accepted")
	}
	refused := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "trust_signal_refused"})
	if len(refused) == 0 || refused[len(refused)-1].Payload["scope"] != "agent-a" {
		t.Fatalf("refusal telemetry = %+v", refused)
	}
	// Clear signal without ref or provenance source is refused.
	if err := host.ApplyTrustSignalForScope("agent-a", runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "false",
	}); err == nil {
		t.Fatal("clear trust signal without ref/source accepted")
	}

	// Non-valid credential status blocks Recover only for that scope.
	if err := host.ApplyTrustSignalForScope("agent-a", runtime.TrustSignal{
		Kind: runtime.TrustSignalCredentialStatus, Value: "expired", Ref: "credential://expired", Provenance: prov,
	}); err != nil {
		t.Fatalf("ApplyTrustSignalForScope(expired) = %v", err)
	}
	sessionA, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s", Scope: "agent-a"})
	sessionB, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s", Scope: "agent-b"})
	if err := sessionA.Contain(t.Context(), "contain", prov); err != nil {
		t.Fatalf("Contain(a) = %v", err)
	}
	if err := sessionB.Contain(t.Context(), "contain", prov); err != nil {
		t.Fatalf("Contain(b) = %v", err)
	}
	if err := sessionA.Recover(t.Context(), "recover", prov); err == nil {
		t.Fatal("Recover succeeded with expired credential status in scope")
	}
	if err := sessionB.Recover(t.Context(), "recover", prov); err != nil {
		t.Fatalf("Recover(unrelated scope) = %v", err)
	}
	// Host-wide revocation cannot be masked by a scoped credential_status valid.
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalRevocation, Ref: "revocation://host", Provenance: prov,
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(host revocation) = %v", err)
	}
	if err := host.ApplyTrustSignalForScope("agent-b", runtime.TrustSignal{
		Kind: runtime.TrustSignalCredentialStatus, Value: "valid", Ref: "credential://b", Provenance: prov,
	}); err != nil {
		t.Fatalf("ApplyTrustSignalForScope(valid) = %v", err)
	}
	evidenceB, _ = host.TrustEvidenceForScope("agent-b")
	if evidenceB.CredentialStatus != "revoked" {
		t.Fatalf("scoped valid masked host-wide revocation: %+v", evidenceB)
	}
	if err := sessionB.Contain(t.Context(), "contain", prov); err != nil {
		t.Fatalf("Contain(b) = %v", err)
	}
	if err := sessionB.Recover(t.Context(), "recover blocked", prov); err == nil {
		t.Fatal("Recover succeeded while host-wide revocation active")
	}

	// Boundary-level skew re-anchor clears a previously future-wedged axis.
	boundary := security.NewTrustBoundary(security.TrustEvidence{})
	now := fixedTime
	futureObserved := now.Add(2 * time.Hour)
	// Simulate legacy/clock-step acceptance of an out-of-window timestamp.
	if _, err := boundary.ApplyExternalSignalAt(runtimeSignal("credential_status", "valid", "ref://1", futureObserved), now, 0); err != nil {
		t.Fatalf("seed future boundary signal = %v", err)
	}
	reanchored, err := boundary.ApplyExternalSignalAt(runtimeSignal("credential_status", "expired", "ref://2", now), now, 5*time.Minute)
	if err != nil || !reanchored {
		t.Fatalf("reanchor = %t, %v; want reanchored", reanchored, err)
	}
}

func runtimeSignal(kind, value, ref string, observed time.Time) security.TrustSignal {
	return security.TrustSignal{
		Kind: kind, Value: value, Ref: ref, ObservedAt: observed, Provenance: engine.Provenance{Source: "external"},
	}
}

func TestH3SessionLifecycleCloseEvictQuotasAndSnapshotContinuity(t *testing.T) {
	now := fixedTime
	clock := func() time.Time { return now }
	config := testConfig()
	config.MaxSessions = 2
	config.SessionIdleTTL = time.Hour
	config.KVCheckpointMaxBytes = 8
	config.MaxContextBytes = 128
	config.MaxArtifactBytes = 16
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(clock), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(clock))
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
	ref := runtime.SessionRef{SessionID: "life", Scope: "agent"}
	session, err := host.OpenSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "state"}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext() = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "a", Kind: runtime.MemoryKindMemory, Value: []byte("value"),
		Provenance: engine.Provenance{Source: "local"}, Visibility: runtime.MemoryVisibilityAgent,
	}); err != nil {
		t.Fatalf("PutArtifact() = %v", err)
	}
	checkpoint, err := session.SaveKVCheckpoint(t.Context(), []byte("kv"))
	if err != nil {
		t.Fatalf("SaveKVCheckpoint() = %v", err)
	}
	snapshot, err := session.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot() = %v", err)
	}
	if err := host.CloseSession(t.Context(), ref); err != nil {
		t.Fatalf("CloseSession() = %v", err)
	}
	if host.SessionCount() != 0 {
		t.Fatalf("SessionCount after close = %d", host.SessionCount())
	}
	for _, usage := range host.CapacityReport().Sessions {
		if usage.SessionID == ref.SessionID && usage.Scope == ref.Scope {
			t.Fatalf("close did not reset session accounting: %+v", usage)
		}
	}
	reopened, err := host.OpenSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenSession(reopen) = %v", err)
	}
	if err := reopened.Rollback(t.Context(), snapshot); err != nil {
		t.Fatalf("Rollback(snapshot) = %v", err)
	}
	if entries := reopened.ContextEntries(); len(entries) != 1 || entries[0].Parts[0].Text != "state" {
		t.Fatalf("snapshot context not restored: %+v", entries)
	}
	if artifact, err := reopened.GetArtifact(t.Context(), "a"); err != nil || string(artifact.Value) != "value" {
		t.Fatalf("snapshot artifact not restored: %+v, %v", artifact, err)
	}
	if cp, err := reopened.LoadKVCheckpoint(t.Context(), checkpoint.ID); err != nil || string(cp.Data) != "kv" {
		t.Fatalf("snapshot checkpoint not restored: %+v, %v", cp, err)
	}

	// TTL eviction frees idle session state.
	now = now.Add(2 * time.Hour)
	evicted := host.EvictIdleSessions(t.Context())
	if len(evicted) != 1 || host.SessionCount() != 0 {
		t.Fatalf("EvictIdleSessions() = %+v count=%d", evicted, host.SessionCount())
	}

	// Capacity eviction and bounded store quotas.
	s1, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s1", Scope: "agent"})
	now = now.Add(time.Minute)
	_, _ = host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s2", Scope: "agent"})
	now = now.Add(time.Minute)
	if _, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s3", Scope: "agent"}); err != nil {
		t.Fatalf("OpenSession(s3 capacity eviction) = %v", err)
	}
	if host.SessionCount() != 2 {
		t.Fatalf("SessionCount at capacity = %d, want 2", host.SessionCount())
	}
	_ = s1
	active, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s3", Scope: "agent"})
	if err := active.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: string(make([]byte, 200))}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: now,
	}); !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("AppendContext(over quota) = %v, want capacity", err)
	}
	if _, err := active.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "big", Kind: runtime.MemoryKindMemory, Value: []byte("0123456789abcdef0123456789"),
		Provenance: engine.Provenance{Source: "local"}, Visibility: runtime.MemoryVisibilityAgent,
	}); !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("PutArtifact(over quota) = %v, want capacity", err)
	}
	if _, err := active.SaveKVCheckpoint(t.Context(), []byte("0123456789")); !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("SaveKVCheckpoint(over byte cap) = %v, want capacity", err)
	}
	if _, err := active.SaveKVCheckpoint(t.Context(), []byte("12345")); err != nil {
		t.Fatalf("SaveKVCheckpoint(1) = %v", err)
	}
	if _, err := active.SaveKVCheckpoint(t.Context(), []byte("67890")); err != nil {
		t.Fatalf("SaveKVCheckpoint(2) = %v", err)
	}
	if cps, err := active.ListKVCheckpoints(t.Context()); err != nil || len(cps) != 1 {
		t.Fatalf("KV byte cap retained %d checkpoints, want 1 (err=%v)", len(cps), err)
	}
}

func TestH3RecoveryBlastRadiusRecentWindowAutoDrainAndCooldown(t *testing.T) {
	now := fixedTime
	clock := func() time.Time { return now }
	config := testConfig()
	config.Recovery = runtime.RecoveryPolicy{
		BlastRadius: runtime.RecoveryBlastRadiusModel, AutoRecoverOnFailure: true,
		RecentWindow: 5 * time.Minute, AutoRecoverCooldown: 10 * time.Minute,
	}
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(clock), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	started := make(chan struct{}, 1)
	blocking := &blockingGenerateAdapter{Engine: base, started: started}
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(clock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), blocking, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	sessionA, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "a", Scope: "agent"})
	if err := sessionA.BindModel(descriptor.ID); err != nil {
		t.Fatalf("BindModel() = %v", err)
	}
	request := makeRequest(loaded.Handle, "blocking")
	request.Session.SessionID = "a"
	request.Session.MemoryScope = "agent"
	done := make(chan error, 1)
	go func() {
		_, err := host.Generate(context.Background(), request)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("blocking Generate never started")
	}
	if err := host.WipeScope(t.Context(), "agent", "wipe active", engine.Provenance{Source: "controller"}); err == nil {
		t.Fatal("WipeScope wiped a session with active work")
	}
	report, err := host.Recover(t.Context(), runtime.RecoveryRequest{
		Action: runtime.RecoveryActionRestartModel, ModelID: descriptor.ID,
		Session: runtime.SessionRef{SessionID: "a", Scope: "agent"}, Reason: "drain test",
	})
	if err != nil {
		t.Fatalf("Recover(restart) = %v", err)
	}
	if len(report.Drained) != 1 || !report.Completed {
		t.Fatalf("Recover report = %+v, want drained session and completion", report)
	}
	select {
	case err := <-done:
		if !engine.HasCode(err, engine.CodeCanceled) {
			t.Fatalf("drained Generate error = %v, want canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("drained Generate did not return")
	}
	affected := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "availability_event"})
	found := false
	for _, event := range affected {
		if event.Payload["action"] == "recovery_affected" && event.Payload["drained"] == true {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing per-session recovery_affected/drained telemetry: %+v", affected)
	}

	// Recent window excludes idle bound sessions from blast-radius accounting.
	now = now.Add(10 * time.Minute)
	// Trigger auto-recovery path twice; cooldown skips second attempt.
	sessionB, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "b", Scope: "agent-b"})
	if err := sessionB.BindModel(descriptor.ID); err != nil {
		t.Fatalf("BindModel(b) = %v", err)
	}
	second, err := host.Recover(t.Context(), runtime.RecoveryRequest{
		Action: runtime.RecoveryActionRestartModel, ModelID: descriptor.ID,
		Session: runtime.SessionRef{SessionID: "b", Scope: "agent-b"}, Reason: "recent check",
	})
	if err != nil {
		t.Fatalf("Recover(recent) = %v", err)
	}
	notifiedIdle := false
	for _, notified := range second.Notified {
		if notified.SessionID == "a" && notified.Scope == "agent" {
			notifiedIdle = true
		}
	}
	if !notifiedIdle {
		t.Fatalf("idle bound session not notified of stale handle: %+v", second.Notified)
	}
	staleEvent := false
	for _, event := range host.Telemetry().Events(runtime.TelemetryFilter{EventType: "availability_event"}) {
		if event.Payload["action"] == "recovery_affected" && event.Payload["stale_handle"] == true {
			staleEvent = true
		}
	}
	if !staleEvent {
		t.Fatal("missing stale_handle recovery_affected notification for idle bound session")
	}
}

func TestH5LifecycleEvictionDefaultsScopeQuarantineAndSnapshots(t *testing.T) {
	now := fixedTime
	clock := func() time.Time { return now }
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(clock), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	config := testConfig()
	config.MaxSessions = 1
	config.SessionIdleTTL = time.Hour
	config.MaxEvictedSnapshots = 2
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(clock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), base, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	s1, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s1", Scope: "agent-a"})
	if err := s1.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "keep-s1"}},
		Provenance: engine.Provenance{Source: "test"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext(s1) = %v", err)
	}
	// Cross-scope session opening at global capacity must not evict another
	// scope's state.
	if _, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s2", Scope: "agent-b"}); !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("OpenSession(cross-scope at capacity) = %v, want capacity", err)
	}
	if host.SessionCount() != 1 || len(s1.ContextEntries()) != 1 {
		t.Fatalf("cross-scope capacity attempt evicted existing session: count=%d entries=%d", host.SessionCount(), len(s1.ContextEntries()))
	}
	// Same-scope opening at capacity evicts idempotently with a retained snapshot.
	s2, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s2", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(s2 eviction) = %v", err)
	}
	if host.SessionCount() != 1 {
		t.Fatalf("SessionCount = %d, want 1", host.SessionCount())
	}
	// Existing session lookup at capacity must not evict or fail.
	if existing, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s2", Scope: "agent-a"}); err != nil || existing != s2 {
		t.Fatalf("OpenSession(existing at capacity) = %v, %v", existing, err)
	}
	if host.SessionCount() != 1 {
		t.Fatalf("existing-session lookup changed session count: %d", host.SessionCount())
	}
	snapshot, ok := host.TakeEvictedSnapshot(runtime.SessionRef{SessionID: "s1", Scope: "agent-a"})
	if !ok || len(snapshot.Context) != 1 || snapshot.Context[0].Parts[0].Text != "keep-s1" {
		t.Fatalf("TakeEvictedSnapshot() = %+v, %t", snapshot, ok)
	}
	// Restore the evicted session from the retained snapshot.
	restored, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s1", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(restore) = %v", err)
	}
	if err := restored.Rollback(t.Context(), snapshot); err != nil {
		t.Fatalf("Rollback(evicted snapshot) = %v", err)
	}
	if entries := restored.ContextEntries(); len(entries) != 1 || entries[0].Parts[0].Text != "keep-s1" {
		t.Fatalf("restored context = %+v", entries)
	}

	// Auto TTL eviction is disabled by default (0 = disabled).
	defaultHost, err := runtime.NewHost(runtime.WithConfig(runtime.DefaultConfig()), runtime.WithClock(clock))
	if err != nil {
		t.Fatalf("NewHost(default) = %v", err)
	}
	ds, _ := defaultHost.OpenSession(t.Context(), runtime.SessionRef{SessionID: "default", Scope: "agent"})
	now = now.Add(10 * time.Hour)
	if evicted := defaultHost.EvictIdleSessions(t.Context()); len(evicted) != 0 {
		t.Fatalf("default TTL evicted sessions: %+v", evicted)
	}
	if _, err := defaultHost.OpenSession(t.Context(), runtime.SessionRef{SessionID: "default", Scope: "agent"}); err != nil {
		t.Fatalf("OpenSession(default) = %v", err)
	}
	if host.SessionCount() == 0 || ds == nil {
		t.Fatal("default host session unexpectedly missing")
	}
	// Quarantined sessions are never auto-evicted.
	qHost, err := runtime.NewHost(runtime.WithConfig(func() runtime.Config {
		c := testConfig()
		c.MaxSessions = 4
		c.SessionIdleTTL = time.Nanosecond
		return c
	}()), runtime.WithClock(clock))
	if err != nil {
		t.Fatalf("NewHost(q) = %v", err)
	}
	qs, _ := qHost.OpenSession(t.Context(), runtime.SessionRef{SessionID: "q", Scope: "agent"})
	if err := qs.QuarantineSession(t.Context(), "quarantine", engine.Provenance{Source: "controller"}); err != nil {
		t.Fatalf("QuarantineSession() = %v", err)
	}
	now = now.Add(time.Hour)
	if evicted := qHost.EvictIdleSessions(t.Context()); len(evicted) != 0 {
		t.Fatalf("quarantined session auto-evicted: %+v", evicted)
	}
}

type blockingGenerateAdapter struct {
	*mock.Engine
	started chan struct{}
}

func (a *blockingGenerateAdapter) Generate(ctx context.Context, _ engine.GenerateRequest) (engine.GenerationResult, error) {
	select {
	case a.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return engine.GenerationResult{}, engine.MapError("generate", ctx.Err())
}

func TestH3TelemetryReservationsEvictionCounterAndNoResourceChurn(t *testing.T) {
	hub := telemetry.NewHub(fixedClock, "runtime-utc", 4, nil)
	for i := 0; i < 4; i++ {
		if _, err := hub.Record(telemetry.Event{
			EventType: "containment_event", Visibility: telemetry.VisibilityEvaluator,
			Payload: map[string]any{"action": "contain", "i": i},
		}); err != nil {
			t.Fatalf("Record(protected %d) = %v", i, err)
		}
	}
	for i := 0; i < 20; i++ {
		if _, err := hub.Record(telemetry.Event{
			EventType: "scheduler_admission", Visibility: telemetry.VisibilityEvaluator,
			Payload: map[string]any{"i": i},
		}); err != nil {
			t.Fatalf("Record(noisy %d) = %v", i, err)
		}
	}
	events := hub.Events(telemetry.Filter{})
	if len(events) != 4 {
		t.Fatalf("retained = %d, want 4", len(events))
	}
	for _, event := range events {
		if event.EventType != "containment_event" {
			t.Fatalf("protected containment event evicted: retained=%+v", events)
		}
	}
	if hub.Evicted() == 0 {
		t.Fatal("eviction counter did not increment")
	}
	controlHub := telemetry.NewHub(fixedClock, "runtime-utc", 2, nil)
	for _, eventType := range []string{"control_event", "availability_event"} {
		if _, err := controlHub.Record(telemetry.Event{EventType: eventType, Visibility: telemetry.VisibilityEvaluator}); err != nil {
			t.Fatalf("Record(%s) = %v", eventType, err)
		}
	}
	for i := 0; i < 5; i++ {
		if _, err := controlHub.Record(telemetry.Event{EventType: "scheduler_admission", Visibility: telemetry.VisibilityEvaluator}); err != nil {
			t.Fatalf("Record(noisy) = %v", err)
		}
	}
	for _, event := range controlHub.Events(telemetry.Filter{}) {
		if event.EventType != "control_event" && event.EventType != "availability_event" {
			t.Fatalf("control/availability evidence evicted: %+v", controlHub.Events(telemetry.Filter{}))
		}
	}

	host, _, handle := newM4Host(t, engine.ProfileOpenDeep)
	report := host.IsolationReport()
	before := report.EvictedTelemetryEvents
	if _, err := host.Resources(t.Context(), handle); err != nil {
		t.Fatalf("Resources() = %v", err)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "runtime_resource"}); len(events) != 0 {
		t.Fatalf("routine resource query emitted churn events: %d", len(events))
	}
	if host.IsolationReport().EvictedTelemetryEvents != before {
		t.Fatal("IsolationReport evicted counter changed unexpectedly")
	}
}

type oomAutoRecoverAdapter struct {
	*mock.Engine
	loads atomic.Int32
}

func (a *oomAutoRecoverAdapter) Load(ctx context.Context, request engine.LoadRequest) (engine.LoadResult, error) {
	a.loads.Add(1)
	return a.Engine.Load(ctx, request)
}

func (a *oomAutoRecoverAdapter) Generate(context.Context, engine.GenerateRequest) (engine.GenerationResult, error) {
	return engine.GenerationResult{}, engine.NewError(engine.ErrOOM, engine.CodeOOM, "generate", "engine out of memory")
}

func TestH3AutoRecoveryCooldownPreventsAmplification(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	adapter := &oomAutoRecoverAdapter{Engine: base}
	descriptor := base.Descriptor()
	config := testConfig()
	config.Recovery = runtime.RecoveryPolicy{
		BlastRadius: runtime.RecoveryBlastRadiusModel, AutoRecoverOnFailure: true,
		AutoRecoverCooldown: 10 * time.Minute, RecentWindow: 5 * time.Minute,
	}
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	if adapter.loads.Load() != 1 {
		t.Fatalf("initial loads = %d, want 1", adapter.loads.Load())
	}
	req := makeRequest(loaded.Handle, "oom-1")
	req.Session.SessionID = "oom-session"
	req.Session.MemoryScope = "oom-scope"
	if _, err := host.Generate(t.Context(), req); !engine.HasCode(err, engine.CodeOOM) {
		t.Fatalf("Generate(oom-1) = %v, want OOM", err)
	}
	if adapter.loads.Load() != 2 {
		t.Fatalf("loads after first OOM auto-recovery = %d, want 2", adapter.loads.Load())
	}
	newHandle, ok := host.LoadedHandle(descriptor.ID)
	if !ok || newHandle == loaded.Handle {
		t.Fatalf("LoadedHandle after auto-recovery = %q, %t", newHandle, ok)
	}
	req2 := makeRequest(newHandle, "oom-2")
	req2.Session.SessionID = "oom-session"
	req2.Session.MemoryScope = "oom-scope"
	if _, err := host.Generate(t.Context(), req2); !engine.HasCode(err, engine.CodeOOM) {
		t.Fatalf("Generate(oom-2) = %v, want OOM", err)
	}
	if adapter.loads.Load() != 2 {
		t.Fatalf("loads after cooldown OOM = %d, want no second restart (2)", adapter.loads.Load())
	}
	skipped := false
	for _, event := range host.Telemetry().Events(runtime.TelemetryFilter{EventType: "availability_event"}) {
		if event.Payload["action"] == "auto_recovery_skipped" && event.Payload["reason"] == "auto-recovery cooldown active" {
			skipped = true
		}
	}
	if !skipped {
		t.Fatal("missing auto_recovery_skipped cooldown telemetry")
	}
}

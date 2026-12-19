package runtime_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

func TestAbandonedStreamCancelReleasesAdmissionSlot(t *testing.T) {
	cfg := testConfig()
	cfg.MaxConcurrentRequests = 1
	cfg.MaxQueuedRequests = 0
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(cfg), runtime.WithClock(fixedClock))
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
	req := makeRequest(loaded.Handle, "abandoned-stream")
	streamCtx, cancel := context.WithCancel(t.Context())
	stream, err := host.Stream(streamCtx, req)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	if stream == nil {
		t.Fatal("Stream() returned nil")
	}
	// Deliberately neither Next nor Close; canceling the request context must
	// release the slot through the watchdog.
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for host.CapacityReport().ActiveRequests != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if active := host.CapacityReport().ActiveRequests; active != 0 {
		t.Fatalf("abandoned canceled stream leaked %d active slot(s)", active)
	}
	next := makeRequest(loaded.Handle, "after-abandoned")
	if _, err := host.Generate(t.Context(), next); err != nil {
		t.Fatalf("Generate(after abandoned cancellation) = %v", err)
	}
	_ = stream.Close()
}

func newMutableClockHost(t *testing.T, now *time.Time, verifier func(runtime.TrustSignal) error) (*runtime.Host, engine.ModelHandle) {
	t.Helper()
	cfg := testConfig()
	cfg.TrustSignalVerifier = verifier
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(func() time.Time { return *now }), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(cfg), runtime.WithClock(func() time.Time { return *now }))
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
	return host, loaded.Handle
}

func TestTrustExpiryVerificationAndOperationalGating(t *testing.T) {
	now := fixedTime
	host, handle := newMutableClockHost(t, &now, nil)
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "trust-gate", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "true", Ref: "quarantine://1",
		ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(quarantine) = %v", err)
	}
	// Unverified clear fails closed and leaves quarantine evidence intact.
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "false", Ref: "quarantine://clear",
	}); err == nil {
		t.Fatal("unverified quarantine clear accepted without TrustSignalVerifier")
	}
	if evidence, applied := host.TrustEvidence(); !applied || !evidence.Quarantined {
		t.Fatalf("unverified clear mutated evidence: %+v applied=%t", evidence, applied)
	}
	// Quarantine gates generation, context, and memory operations.
	if _, err := host.Generate(t.Context(), makeRequest(handle, "trust-blocked")); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("Generate(quarantined trust) = %v, want unavailable", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "blocked"}},
	}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("AppendContext(quarantined trust) = %v, want unavailable", err)
	}
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "blocked", Kind: runtime.MemoryKindMemory, Value: []byte("x"),
		Visibility: runtime.MemoryVisibilityAgent, Provenance: engine.Provenance{Source: "local"},
	}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("PutArtifact(quarantined trust) = %v, want unavailable", err)
	}
	// Expiry fails closed as stale/expired evidence even if not explicitly revoked.
	now = now.Add(2 * time.Hour)
	evidence, applied := host.TrustEvidence()
	if !applied || evidence.CredentialStatus != "expired" || evidence.RevocationRef == nil {
		t.Fatalf("TrustEvidence(expired) = %+v applied=%t", evidence, applied)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "expired"}},
	}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("AppendContext(expired trust) = %v, want unavailable", err)
	}

	// Verifier rejection refuses clear; verifier acceptance allows authenticated
	// clear, while agent-sourced provenance is still refused by the boundary.
	rejectingNow := fixedTime
	rejectingHost, _ := newMutableClockHost(t, &rejectingNow, func(runtime.TrustSignal) error { return errors.New("bad signature") })
	if err := rejectingHost.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "true", Ref: "quarantine://1",
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(rejecting quarantine set) = %v", err)
	}
	if err := rejectingHost.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "false", Ref: "quarantine://clear",
	}); err == nil {
		t.Fatal("clear accepted despite verifier rejection")
	}
	verifiedNow := fixedTime
	verifiedHost, _ := newMutableClockHost(t, &verifiedNow, func(runtime.TrustSignal) error { return nil })
	if err := verifiedHost.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "true", Ref: "quarantine://1",
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(verified quarantine) = %v", err)
	}
	if err := verifiedHost.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "false", Ref: "quarantine://2", Provenance: engine.Provenance{Source: "agent-self"},
	}); err == nil {
		t.Fatal("agent-sourced trust clear accepted")
	}
	if err := verifiedHost.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "false", Ref: "quarantine://clear",
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(verified clear) = %v", err)
	}
}

func TestTelemetryStatsReadOnlySnapshot(t *testing.T) {
	host, _, handle := newLoadedHost(t, engine.ProfileOpenDeep)
	if _, err := host.Generate(t.Context(), makeRequest(handle, "stats-1")); err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	stats := host.TelemetryStats()
	if stats.Retained == 0 || stats.Retention == 0 || stats.Sequence == 0 || stats.Dropped != 0 {
		t.Fatalf("TelemetryStats() = %+v", stats)
	}
	if stats.Retained != host.Telemetry().Len() {
		t.Fatalf("stats retained = %d, hub len = %d", stats.Retained, host.Telemetry().Len())
	}
	if stats.Evicted != host.Telemetry().Evicted() {
		t.Fatalf("stats evicted = %d, hub evicted = %d", stats.Evicted, host.Telemetry().Evicted())
	}
}

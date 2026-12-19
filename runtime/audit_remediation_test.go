package runtime_test

import (
	"context"
	"errors"
	"io"
	goruntime "runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/runtime/security"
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

type trackingStream struct {
	closed atomic.Bool
}

func (s *trackingStream) Next() (engine.StreamFrame, error) { return engine.StreamFrame{}, io.EOF }
func (s *trackingStream) Close() error {
	s.closed.Store(true)
	return nil
}

func TestAbandonedStreamClosesInnerAndFinalizerReleasesSlot(t *testing.T) {
	cfg := testConfig()
	cfg.MaxConcurrentRequests = 1
	cfg.MaxQueuedRequests = 0
	tracked := &trackingStream{}
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	adapter := &streamTrackingAdapter{Engine: base, stream: tracked}
	host, err := runtime.NewHost(runtime.WithConfig(cfg), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, base.Descriptor()); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), base.Descriptor().ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	req := makeRequest(loaded.Handle, "watchdog-stream")
	streamCtx, cancel := context.WithCancel(t.Context())
	stream, err := host.Stream(streamCtx, req)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	cancel()
	deadline := time.Now().Add(2 * time.Second)
	for host.CapacityReport().ActiveRequests != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	deadline = time.Now().Add(2 * time.Second)
	for !tracked.closed.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !tracked.closed.Load() {
		t.Fatal("abandoned canceled stream did not close inner engine stream")
	}
	if _, err := stream.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next() after watchdog finish = %v, want EOF", err)
	}

	// Finalizer backstop releases a stream abandoned with a never-canceled context.
	finalizerReq := makeRequest(loaded.Handle, "finalizer-stream")
	func() {
		stream2, err := host.Stream(context.Background(), finalizerReq)
		if err != nil {
			t.Fatalf("Stream(finalizer) = %v", err)
		}
		_ = stream2
	}()
	deadline = time.Now().Add(3 * time.Second)
	for host.CapacityReport().ActiveRequests != 0 && time.Now().Before(deadline) {
		goruntime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	if active := host.CapacityReport().ActiveRequests; active != 0 {
		t.Fatalf("finalizer did not release abandoned stream slot: active=%d", active)
	}
}

type streamTrackingAdapter struct {
	*mock.Engine
	stream *trackingStream
}

func (a *streamTrackingAdapter) Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error) {
	if _, err := a.Engine.Stream(ctx, request); err != nil {
		return nil, err
	}
	return a.stream, nil
}

func TestExpiredTrustDoesNotDowngradeRevocation(t *testing.T) {
	now := fixedTime
	host, _ := newMutableClockHost(t, &now, nil)
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalRevocation, Ref: "revocation://1",
		ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(revocation) = %v", err)
	}
	now = now.Add(2 * time.Hour)
	evidence, applied := host.TrustEvidence()
	if !applied || evidence.CredentialStatus != "revoked" {
		t.Fatalf("expired revocation downgraded: %+v applied=%t", evidence, applied)
	}
}

func TestStaleIdentityDoesNotExtendTrustExpiry(t *testing.T) {
	boundary := security.NewTrustBoundary(security.TrustEvidence{})
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if _, err := boundary.ApplyExternalSignalAt(security.TrustSignal{
		Kind: security.TrustSignalQuarantine, Value: "true", Ref: "quarantine://1",
		ObservedAt: now, ExpiresAt: now.Add(time.Hour),
	}, now, 5*time.Minute); err != nil {
		t.Fatalf("quarantine = %v", err)
	}
	if _, err := boundary.ApplyExternalSignalAt(security.TrustSignal{
		Kind: security.TrustSignalIdentity, Value: "identity://2",
		ObservedAt: now.Add(-time.Hour), ExpiresAt: now.Add(100 * time.Hour),
	}, now, 5*time.Minute); err != nil {
		t.Fatalf("identity = %v", err)
	}
	evidence, _ := boundary.Evidence()
	if !evidence.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("ExpiresAt extended by stale identity signal: %s", evidence.ExpiresAt)
	}
}

func TestScopedExpiredTrustIsNotMaskedByHostExpiry(t *testing.T) {
	now := fixedTime
	host, _ := newMutableClockHost(t, &now, func(runtime.TrustSignal) error { return nil })
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalCredentialStatus, Value: "valid", Ref: "credential://host",
		ExpiresAt: now.Add(5 * time.Hour),
	}); err != nil {
		t.Fatalf("ApplyTrustSignal(host valid) = %v", err)
	}
	if err := host.ApplyTrustSignalForScope("agent-a", runtime.TrustSignal{
		Kind: runtime.TrustSignalCredentialStatus, Value: "valid", Ref: "credential://a",
		ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("ApplyTrustSignalForScope(a valid) = %v", err)
	}
	now = now.Add(2 * time.Hour)
	evidence, applied := host.TrustEvidenceForScope("agent-a")
	if !applied || evidence.CredentialStatus == "valid" {
		t.Fatalf("expired scoped credential masked by host expiry: %+v applied=%t", evidence, applied)
	}
	if evidence.CredentialStatus != "expired" {
		t.Fatalf("scoped expired credential status = %q, want expired", evidence.CredentialStatus)
	}
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "scoped-expiry", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "blocked"}},
	}); !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("AppendContext(scoped expired trust) = %v, want unavailable", err)
	}
}

func TestPerAxisNewerSignalUpdatesExpiry(t *testing.T) {
	boundary := security.NewTrustBoundary(security.TrustEvidence{})
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	now := base.Add(10 * time.Hour)
	if _, err := boundary.ApplyExternalSignalAt(security.TrustSignal{
		Kind: security.TrustSignalCredentialStatus, Value: "valid", Ref: "credential://1",
		ObservedAt: base, ExpiresAt: base.Add(5 * time.Hour),
	}, now, 0); err != nil {
		t.Fatalf("credential initial = %v", err)
	}
	if _, err := boundary.ApplyExternalSignalAt(security.TrustSignal{
		Kind: security.TrustSignalQuarantine, Value: "true", Ref: "quarantine://1",
		ObservedAt: base.Add(5 * time.Minute), ExpiresAt: base.Add(20 * time.Hour),
	}, now, 0); err != nil {
		t.Fatalf("quarantine = %v", err)
	}
	// Newer on its own credential axis but older than the quarantine axis's
	// global UpdatedAt: a tighter expiry must still take effect.
	if _, err := boundary.ApplyExternalSignalAt(security.TrustSignal{
		Kind: security.TrustSignalCredentialStatus, Value: "valid", Ref: "credential://2",
		ObservedAt: base.Add(2 * time.Minute), ExpiresAt: base.Add(2 * time.Hour),
	}, now, 0); err != nil {
		t.Fatalf("credential update = %v", err)
	}
	evidence, _ := boundary.Evidence()
	if !evidence.ExpiresAt.Equal(base.Add(2 * time.Hour)) {
		t.Fatalf("ExpiresAt = %s, want tighter per-axis expiry %s", evidence.ExpiresAt, base.Add(2*time.Hour))
	}
}

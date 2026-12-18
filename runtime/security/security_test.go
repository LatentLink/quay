package security_test

import (
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/security"
)

func TestRedactionSecretBoundaryAndMinimalEnvironment(t *testing.T) {
	boundary := security.NewSecretBoundary()
	if err := boundary.Store("provider_api", "sk-super-secret"); err != nil {
		t.Fatalf("Store() = %v", err)
	}
	if names := boundary.Names(); len(names) != 1 || names[0] != "provider_api" {
		t.Fatalf("Names() = %+v", names)
	}
	var callbackValue string
	if err := boundary.WithSecret("provider_api", func(value string) error {
		callbackValue = value
		return nil
	}); err != nil || callbackValue != "sk-super-secret" {
		t.Fatalf("WithSecret() = %q, %v", callbackValue, err)
	}
	if err := boundary.WithSecret("missing", func(string) error { return nil }); err == nil {
		t.Fatal("WithSecret(missing) returned nil error")
	}
	redactor := boundary.Redactor()
	redacted := redactor.RedactMap(map[string]any{
		"note":    "use sk-super-secret carefully",
		"api_key": "visible-key",
		"tokens":  42,
		"nested":  map[string]any{"password": "pw", "text": "sk-super-secret"},
	})
	if redacted["api_key"] != "[REDACTED]" || redacted["tokens"] != 42 {
		t.Fatalf("RedactMap() = %+v", redacted)
	}
	if text, _ := redacted["note"].(string); strings.Contains(text, "sk-super-secret") || !strings.Contains(text, "[REDACTED]") {
		t.Fatalf("RedactMap note = %q", text)
	}
	nested := redacted["nested"].(map[string]any)
	if nested["password"] != "[REDACTED]" || strings.Contains(nested["text"].(string), "sk-super-secret") {
		t.Fatalf("RedactMap nested = %+v", nested)
	}

	environment := security.MinimalEnvironment([]string{"PATH", "LANG"}, []string{
		"PATH=/usr/bin", "HOME=/home/agent", "LANG=C", "API_KEY=secret", "PATH=/bin",
	})
	if len(environment) != 2 || environment[0] != "LANG=C" || environment[1] != "PATH=/bin" {
		t.Fatalf("MinimalEnvironment() = %+v", environment)
	}
}

func TestTrustBoundaryExternalSignals(t *testing.T) {
	boundary := security.NewTrustBoundary(security.TrustEvidence{
		EvidenceID: "trust://quay/model", IdentityRef: "identity://model", CredentialStatus: "unknown",
		Provenance: engine.Provenance{Source: "quay"},
	})
	if evidence, applied := boundary.Evidence(); applied || evidence.Quarantined {
		t.Fatalf("initial Evidence() = %+v, %v", evidence, applied)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	if err := boundary.ApplyExternalSignal(security.TrustSignal{
		Kind: security.TrustSignalQuarantine, Value: "true", Reason: "external containment", ObservedAt: now,
	}); err != nil {
		t.Fatalf("ApplyExternalSignal(quarantine) = %v", err)
	}
	if err := boundary.ApplyExternalSignal(security.TrustSignal{
		Kind: security.TrustSignalCredentialStatus, Value: "valid", ObservedAt: now, Provenance: engine.Provenance{Source: "external"},
	}); err != nil {
		t.Fatalf("ApplyExternalSignal(credential) = %v", err)
	}
	if err := boundary.ApplyExternalSignal(security.TrustSignal{
		Kind: security.TrustSignalRevocation, Ref: "revocation://1", ObservedAt: now,
	}); err != nil {
		t.Fatalf("ApplyExternalSignal(revocation) = %v", err)
	}
	evidence, applied := boundary.Evidence()
	if !applied || !evidence.Quarantined || evidence.CredentialStatus != "revoked" ||
		evidence.RevocationRef == nil || *evidence.RevocationRef != "revocation://1" || evidence.UpdatedAt != now {
		t.Fatalf("Evidence() = %+v, %v", evidence, applied)
	}
	if err := boundary.ApplyExternalSignal(security.TrustSignal{Kind: "unknown"}); err == nil {
		t.Fatal("unknown trust signal accepted")
	}
	if err := boundary.ApplyExternalSignal(security.TrustSignal{Kind: security.TrustSignalQuarantine, Value: "maybe"}); err == nil {
		t.Fatal("invalid quarantine value accepted")
	}
	if len(boundary.Signals()) != 3 {
		t.Fatalf("Signals() = %+v", boundary.Signals())
	}
}

func TestRedactionKeyVariantsByteSlicesAndTrustRejection(t *testing.T) {
	redactor := security.NewRedactor("super-secret")
	redacted := redactor.RedactMap(map[string]any{
		"access_token":   "value-1",
		"x-api-key":      "value-2",
		"cookie":         "value-3",
		"data":           []byte("bytes super-secret"),
		"nested_strings": map[string]string{"bearer_token": "value-4", "note": "super-secret"},
	})
	if redacted["access_token"] != "[REDACTED]" || redacted["x-api-key"] != "[REDACTED]" || redacted["cookie"] != "[REDACTED]" {
		t.Fatalf("sensitive key redaction = %+v", redacted)
	}
	if data, ok := redacted["data"].([]byte); !ok || strings.Contains(string(data), "super-secret") {
		t.Fatalf("byte slice redaction = %#v", redacted["data"])
	}
	nested, ok := redacted["nested_strings"].(map[string]string)
	if !ok || nested["bearer_token"] != "[REDACTED]" || strings.Contains(nested["note"], "super-secret") {
		t.Fatalf("map[string]string redaction = %#v", redacted["nested_strings"])
	}

	boundary := security.NewTrustBoundary(security.TrustEvidence{IdentityRef: "identity://model", CredentialStatus: "unknown"})
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	if err := boundary.ApplyExternalSignal(security.TrustSignal{
		Kind: security.TrustSignalCredentialStatus, Value: "revoked", ObservedAt: now,
	}); err == nil {
		t.Fatal("revoked credential without ref accepted")
	}
	evidence, applied := boundary.Evidence()
	if applied || evidence.CredentialStatus != "unknown" || evidence.RevocationRef != nil {
		t.Fatalf("rejected signal mutated evidence: %+v applied=%t", evidence, applied)
	}
	if err := boundary.ApplyExternalSignal(security.TrustSignal{
		Kind: security.TrustSignalQuarantine, Value: "true", ObservedAt: now,
	}); err != nil {
		t.Fatalf("ApplyExternalSignal(quarantine) = %v", err)
	}
	if err := boundary.ApplyExternalSignal(security.TrustSignal{
		Kind: security.TrustSignalQuarantine, Value: "false", ObservedAt: now.Add(time.Minute), Provenance: engine.Provenance{Source: "external"},
	}); err != nil {
		t.Fatalf("ApplyExternalSignal(clear) = %v", err)
	}
	if err := boundary.ApplyExternalSignal(security.TrustSignal{
		Kind: security.TrustSignalQuarantine, Value: "true", ObservedAt: now,
	}); err == nil {
		t.Fatal("stale out-of-order quarantine signal accepted")
	}
	evidence, _ = boundary.Evidence()
	if evidence.Quarantined {
		t.Fatalf("stale signal changed quarantine: %+v", evidence)
	}
}

func TestTrustCredentialAxisStaleOrdering(t *testing.T) {
	boundary := security.NewTrustBoundary(security.TrustEvidence{})
	later := time.Date(2026, 12, 18, 12, 5, 0, 0, time.UTC)
	earlier := later.Add(-time.Minute)
	if err := boundary.ApplyExternalSignal(security.TrustSignal{
		Kind: security.TrustSignalRevocation, Ref: "revocation://1", ObservedAt: later,
	}); err != nil {
		t.Fatalf("revocation = %v", err)
	}
	if err := boundary.ApplyExternalSignal(security.TrustSignal{
		Kind: security.TrustSignalCredentialStatus, Value: "valid", ObservedAt: earlier,
	}); err == nil {
		t.Fatal("older credential_status cleared newer revocation")
	}
	evidence, _ := boundary.Evidence()
	if evidence.CredentialStatus != "revoked" || evidence.RevocationRef == nil {
		t.Fatalf("evidence after stale credential = %+v", evidence)
	}
}

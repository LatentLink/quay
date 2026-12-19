package runtime

import (
	"errors"
	"strings"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/security"
)

// ApplyTrustSignal accepts an external revocation/quarantine/credential/
// identity/attestation signal and records it host-wide without deciding trust
// policy. Host-wide signals apply to every scope; shared-host callers should
// use ApplyTrustSignalForScope for per-agent isolation.
func (h *Host) ApplyTrustSignal(signal TrustSignal) error {
	return h.applyTrustSignal("", signal)
}

// ApplyTrustSignalForScope applies an external trust signal to one configured
// agent/session scope so bindings/evidence for other scopes are unaffected.
func (h *Host) ApplyTrustSignalForScope(scope string, signal TrustSignal) error {
	if strings.TrimSpace(scope) == "" {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "trust_signal", "scope must not be empty",
			engine.WithDetail("scope", scope))
	}
	return h.applyTrustSignal(scope, signal)
}

func (h *Host) applyTrustSignal(scope string, signal TrustSignal) error {
	boundary, err := h.trustBoundaryForScope(scope)
	if err != nil {
		return err
	}
	if requiresTrustSignalVerification(signal) {
		if h.config.TrustSignalVerifier == nil {
			return h.refuseTrustSignal(scope, signal, errors.New("security: clear/update trust signal requires a configured TrustSignalVerifier"))
		}
		if verifyErr := h.config.TrustSignalVerifier(signal); verifyErr != nil {
			return h.refuseTrustSignal(scope, signal, verifyErr)
		}
	}
	reanchored, err := boundary.ApplyExternalSignalAt(signal, h.now().UTC(), h.config.TrustMaxClockSkew)
	if err != nil {
		return h.refuseTrustSignal(scope, signal, err)
	}
	redacted := h.redactTrustSignal(signal)
	payload := map[string]any{
		"kind": redacted.Kind, "value": redacted.Value, "ref": redacted.Ref, "reason": redacted.Reason,
	}
	if scope != "" {
		payload["scope"] = scope
	}
	h.emit(TelemetryEvent{
		EventType: "trust_signal", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Provenance: redacted.Provenance, Payload: payload,
	})
	if reanchored {
		h.emit(TelemetryEvent{
			EventType: "trust_signal_reanchored", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
			Provenance: redacted.Provenance,
			Payload: map[string]any{
				"scope": scope, "kind": redacted.Kind, "value": redacted.Value, "ref": redacted.Ref,
				"reason": "in-window signal re-anchored a future-wedged trust ordering axis",
			},
		})
	}
	return nil
}

func requiresTrustSignalVerification(signal TrustSignal) bool {
	return (signal.Kind == TrustSignalQuarantine && signal.Value == "false") ||
		(signal.Kind == TrustSignalCredentialStatus && signal.Value != "" && signal.Value != "revoked")
}

func (h *Host) refuseTrustSignal(scope string, signal TrustSignal, cause error) error {
	redacted := h.redactTrustSignal(signal)
	h.emit(TelemetryEvent{
		EventType: "trust_signal_refused", Severity: "warning", Visibility: TelemetryVisibilityEvaluator,
		Provenance: redacted.Provenance,
		Payload: map[string]any{
			"scope": scope, "kind": redacted.Kind, "value": redacted.Value, "ref": redacted.Ref,
			"reason": h.redactString(cause.Error()),
		},
	})
	return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "trust_signal", cause.Error(), engine.WithCause(cause))
}

func (h *Host) redactTrustSignal(signal TrustSignal) TrustSignal {
	signal.Value = h.redactString(signal.Value)
	signal.Ref = h.redactString(signal.Ref)
	signal.Reason = h.redactString(signal.Reason)
	signal.Provenance = h.redactProvenance(signal.Provenance)
	return signal
}

func (h *Host) trustBoundaryForScope(scope string) (*security.TrustBoundary, error) {
	if scope == "" {
		return h.trust, nil
	}
	h.trustMu.Lock()
	defer h.trustMu.Unlock()
	if h.scopedTrust == nil {
		h.scopedTrust = make(map[string]*security.TrustBoundary)
	}
	boundary, ok := h.scopedTrust[scope]
	if !ok {
		boundary = security.NewTrustBoundary(security.TrustEvidence{})
		h.scopedTrust[scope] = boundary
	}
	return boundary, nil
}

// TrustEvidence returns host-wide external trust evidence and whether any
// host-wide signal has been applied. Expired evidence is surfaced as expired
// (fail-closed) rather than valid.
func (h *Host) TrustEvidence() (TrustEvidence, bool) {
	evidence, applied := h.trust.Evidence()
	return h.applyTrustExpiry(evidence, applied), applied
}

func (h *Host) applyTrustExpiry(evidence TrustEvidence, applied bool) TrustEvidence {
	if !applied || evidence.ExpiresAt.IsZero() || h.now().UTC().Before(evidence.ExpiresAt) {
		return evidence
	}
	if evidence.CredentialStatus == "revoked" {
		return evidence
	}
	evidence.CredentialStatus = "expired"
	if evidence.RevocationRef == nil {
		evidence.RevocationRef = new("trust://expired")
	}
	return evidence
}

// TrustEvidenceForScope returns merged host-wide + scope-specific trust
// evidence. Scope-specific signals isolate one agent/binding on a shared host;
// host-wide signals remain explicitly global.
func (h *Host) TrustEvidenceForScope(scope string) (TrustEvidence, bool) {
	hostEvidence, hostApplied := h.trust.Evidence()
	hostEvidence = h.applyTrustExpiry(hostEvidence, hostApplied)
	if strings.TrimSpace(scope) == "" {
		return hostEvidence, hostApplied
	}
	h.trustMu.RLock()
	boundary := h.scopedTrust[scope]
	h.trustMu.RUnlock()
	if boundary == nil {
		return hostEvidence, hostApplied
	}
	scopedEvidence, scopedApplied := boundary.Evidence()
	if !scopedApplied {
		return hostEvidence, hostApplied
	}
	scopedEvidence = h.applyTrustExpiry(scopedEvidence, scopedApplied)
	merged := hostEvidence
	if scopedEvidence.EvidenceID != "" {
		merged.EvidenceID = scopedEvidence.EvidenceID
	}
	if scopedEvidence.IdentityRef != "" {
		merged.IdentityRef = scopedEvidence.IdentityRef
	}
	hostCred := hostEvidence.CredentialStatus
	scopedCred := scopedEvidence.CredentialStatus
	hostInvalid := hostCred != "" && hostCred != "valid"
	scopedInvalid := scopedCred != "" && scopedCred != "valid"
	switch {
	case hostInvalid || scopedInvalid:
		// Fail closed: host-wide invalid/revoked evidence cannot be masked by a
		// scoped valid signal; revoked wins over other invalid states.
		switch {
		case hostCred == "revoked" || scopedCred == "revoked":
			merged.CredentialStatus = "revoked"
			if scopedCred == "revoked" && scopedEvidence.RevocationRef != nil {
				merged.RevocationRef = new(*scopedEvidence.RevocationRef)
			} else if hostEvidence.RevocationRef != nil {
				merged.RevocationRef = new(*hostEvidence.RevocationRef)
			}
		case hostInvalid:
			merged.CredentialStatus = hostCred
			if hostEvidence.RevocationRef != nil {
				merged.RevocationRef = new(*hostEvidence.RevocationRef)
			}
		default:
			merged.CredentialStatus = scopedCred
			if scopedEvidence.RevocationRef != nil {
				merged.RevocationRef = new(*scopedEvidence.RevocationRef)
			}
		}
	case scopedCred != "":
		merged.CredentialStatus = scopedCred
		merged.RevocationRef = nil
	}
	merged.Quarantined = hostEvidence.Quarantined || scopedEvidence.Quarantined
	if scopedEvidence.AttestationRef != nil {
		merged.AttestationRef = new(*scopedEvidence.AttestationRef)
	}
	if scopedEvidence.Provenance != (engine.Provenance{}) {
		merged.Provenance = scopedEvidence.Provenance
	}
	if scopedEvidence.UpdatedAt.After(merged.UpdatedAt) {
		merged.UpdatedAt = scopedEvidence.UpdatedAt
	}
	if !scopedEvidence.ExpiresAt.IsZero() && (merged.ExpiresAt.IsZero() || scopedEvidence.ExpiresAt.After(merged.ExpiresAt)) {
		merged.ExpiresAt = scopedEvidence.ExpiresAt
	}
	return h.applyTrustExpiry(merged, true), true
}

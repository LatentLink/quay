package linkport

import (
	"context"
	"fmt"

	"github.com/LatentLink/linkport/contract"
)

// TrustEvidence exposes configured runtime/model identity, credential,
// quarantine, and revocation evidence through Linkport's TrustProvider. It does
// not decide trust or revocation policy.
func (a *Adapter) TrustEvidence(ctx context.Context) (contract.TrustEvidence, error) {
	if err := ctx.Err(); err != nil {
		return contract.TrustEvidence{}, a.mapCallbackError("trust", "TRUST_EVIDENCE_ERROR", err)
	}
	evidence, err := a.buildTrustEvidence()
	if err != nil {
		return contract.TrustEvidence{}, a.newError(
			contract.ErrorCategoryBackendError,
			"INVALID_TRUST_EVIDENCE",
			err.Error(),
			"trust",
			false,
			err,
		)
	}
	return evidence, nil
}

func (a *Adapter) buildTrustEvidence() (contract.TrustEvidence, error) {
	evidenceID := a.trust.EvidenceID
	if evidenceID == "" {
		evidenceID = fmt.Sprintf("trust://quay/model/%s/%s", a.model, a.descriptor.Version)
	}
	identityRef := a.trust.IdentityRef
	if identityRef == "" {
		identityRef = fmt.Sprintf("quay://model/%s@%s", a.model, a.descriptor.Version)
	}
	credentialStatus := a.trust.CredentialStatus
	if credentialStatus == "" {
		credentialStatus = contract.CredentialStatusUnknown
	}
	quarantined := a.trust.Quarantined
	attestationRef := cloneString(a.trust.AttestationRef)
	revocationRef := cloneString(a.trust.RevocationRef)
	if runtimeEvidence, applied := a.host.TrustEvidenceForScope(a.sessionScope); applied {
		if runtimeEvidence.EvidenceID != "" {
			evidenceID = runtimeEvidence.EvidenceID
		}
		if runtimeEvidence.IdentityRef != "" {
			identityRef = runtimeEvidence.IdentityRef
		}
		if runtimeEvidence.CredentialStatus != "" {
			credentialStatus = runtimeEvidence.CredentialStatus
			if runtimeEvidence.RevocationRef != nil {
				revocationRef = cloneString(runtimeEvidence.RevocationRef)
			} else if credentialStatus != contract.CredentialStatusRevoked {
				revocationRef = nil
			}
		}
		quarantined = quarantined || runtimeEvidence.Quarantined
		if runtimeEvidence.AttestationRef != nil {
			attestationRef = cloneString(runtimeEvidence.AttestationRef)
		}
	}
	evidence := contract.TrustEvidence{
		SchemaVersion:    contract.DefaultSchemaVersion,
		ContractVersion:  contract.DefaultContractVersion,
		EvidenceID:       evidenceID,
		IdentityRef:      identityRef,
		CredentialStatus: credentialStatus,
		Quarantined:      quarantined,
		AttestationRef:   attestationRef,
		RevocationRef:    revocationRef,
		Provenance: contract.TrustEvidenceProvenance{
			Source:  a.source,
			Version: new(a.version),
		},
	}
	if err := contract.ValidateTrustEvidence(evidence); err != nil {
		return contract.TrustEvidence{}, err
	}
	return evidence, nil
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	return new(*value)
}

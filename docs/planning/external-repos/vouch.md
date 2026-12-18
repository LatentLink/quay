---
title: Vouch — Trust, Revocation, Quarantine, and Recovery Evidence
status: seed
tags: [latentlink, vouch, seed, dice, trust, revocation, quarantine, attestation]
---

# Vouch — Trust, Revocation, Quarantine, and Recovery Evidence

**Suggested repo:** `LatentLink/vouch` · **standalone entrypoint:** `cmd/vouch`  
**Tagline:** Trust lineage, revocation/quarantine evidence, recovery validation, and optional remote-attestation integration for DICE agents and edge devices.

> Seed doc to move into `vouch/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

`06` (resilience/trust) with `09` provenance/audit; interacts with `01` peer identity, `03` provenance, `04` model/agent identity, `08` oversight.

## Mission

- Provide external trust/identity/revocation/quarantine evidence service and protocol, trust lineage/recoverability rules, and optional attestation module.
- Supply scoped trust evidence/signals to Linkport/Quay that record atomically, fail closed, enforce skew bounds, and block recovery/release while revoked/quarantined.
- Keep policy/BAA-dependent trust decisions outside Quay/Linkport core.

## Non-goals / boundaries

- No containment mechanics in Vouch (Quay/Linkport enforce), no policy/ROE (Mandate), no coordination/control, no runtime hosting.
- Remote attestation is optional/BAA-dependent (Q49 is boilerplate-only/open), not a DICE base requirement; purpose-rights records belong to Drydock/Mandate/deployment policy.

## Integration points

- Linkport `TrustProvider`/`TrustEvidence`; Quay `runtime/security.TrustBoundary`, external trust signals, scoped evidence, refusal telemetry, recovery/release guards; Linkport effectful trust gates; PASO peer identity may correlate; Beacon audit.
- `cmd/vouch` standalone; trust/attestation packages reusable.

## Concerns

- Trust lineage, revocation/quarantine, recoverability, stale evidence under partitions, scoped evidence per agent/binding, credential-status matrix (valid/expired/invalid/revoked/unknown), unreliable/misaligned agents, attestation hardware roots, offline verification, BAA/policy gaps.

## Standalone / prosumer reuse

- Homelab device trust/revocation, local PKI/device identity, self-hosted attestation for personal devices/IoT, trust dashboards.

## Initial repo layout

- `cmd/vouch/`; `evidence/`, `revocation/`, `identity/`, `protocol/`, `attest/` (optional), `adapters/linkport/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define trust evidence/revocation/quarantine/recovery protocol and Linkport TrustProvider adapter.
- Implement local trust store/revocation list with timestamps/skew/scoping and tests for refusal/refusal telemetry/recovery blocking.
- Add optional attestation verification interface with pluggable verifier; integrate with Mandate policy and PASO/Beacon.
- Test disconnected/stale evidence behavior.

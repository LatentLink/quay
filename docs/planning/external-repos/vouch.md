---
title: Vouch — Trust, Revocation, Quarantine, and Recovery Evidence
status: seed
tags: [latentlink, vouch, seed, dice, trust, revocation, quarantine, attestation]
---

# Vouch — Trust, Revocation, Quarantine, and Recovery Evidence

**Suggested repo:** `LatentLink/vouch` · **standalone entrypoint:** `cmd/vouch`  
**Tagline:** Trust lineage, revocation/quarantine evidence, recovery validation, and optional remote-attestation integration for DICE agents and edge devices.

**DICE relationship:** DICE `06`/`09` external responsibility (trust lineage/revocation/quarantine evidence); remote attestation is optional/BAA-dependent extra. Atomicity/fail-closed/skew/recovery-blocking guarantees are enforced by Quay public trust-signal/evidence methods, not by Vouch.

> Seed doc to move into `vouch/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

`06` (resilience/trust) with `09` provenance/audit; interacts with `01` peer identity, `03` provenance, `04` model/agent identity, `08` oversight.

## Mission

- Provide external trust/identity/revocation/quarantine evidence service/protocol, trust lineage/recoverability rules, and optional attestation module.
- Push structured trust/quarantine/revocation signals into Quay `Host.ApplyTrustSignal`/`ApplyTrustSignalForScope` when embedded; Quay performs atomic validation, fail-closed merge, skew bounds/refusal telemetry, and recovery/release guards. Linkport `TrustProvider` is already satisfied by Quay's binding emitting `TrustEvidence` northbound; Vouch does not replace that binding.
- Keep policy/BAA-dependent trust decisions outside Quay/Linkport core; remote trust-administration API is host-local/not a remote protocol yet (Order-0 decision before sidecar/remote).

## Non-goals / boundaries

- No containment mechanics in Vouch (Quay/Linkport enforce), no policy/ROE (Mandate), no coordination/control, no runtime hosting.
- Remote attestation is optional/BAA-dependent (Q49 is boilerplate-only/open), not a DICE base requirement; purpose-rights records belong to Mandate/Chart/deployment policy.

## Integration points

- Direction: external Vouch service → pushes trust signals into Quay `Host.ApplyTrustSignalForScope` (embedded v1) / supplies configured trust evidence; Quay binding emits northbound `TrustProvider`/`TrustEvidence`; Linkport effectful trust gates consume it. Quay enforces atomicity/skew/refusal/recovery guards.
- PASO peer identity may correlate after v0; Beacon audit; sidecar/remote trust protocol deferred pending Order-0 decision.
- `cmd/vouch` standalone; trust/attestation packages reusable.

## Concerns

- Trust lineage, revocation/quarantine, recoverability, stale evidence under partitions, scoped evidence per agent/binding, credential-status matrix (valid/expired/invalid/revoked/unknown), unreliable/misaligned agents, attestation hardware roots, offline verification, BAA/policy gaps.

## Standalone / prosumer reuse

- Homelab device trust/revocation, local PKI/device identity, self-hosted attestation for personal devices/IoT, trust dashboards.

## Initial repo layout

- `cmd/vouch/`; `evidence/`, `revocation/`, `identity/`, `protocol/`, `attest/` (optional), `adapters/linkport/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define trust evidence/revocation/quarantine/recovery protocol and embedded signal-push/Quay binding TrustProvider direction (Vouch does not replace Quay binding TrustProvider).
- Implement local trust store/revocation list with timestamps/scoping; test signal validation/refusal/telemetry/recovery blocking through Quay runtime guarantees.
- Add optional attestation verification interface with pluggable verifier; integrate with Mandate policy and PASO/Beacon.
- Test disconnected/stale evidence behavior.

---
title: Mandate — Authority, Policy, ROE, Constraints, and Leases
status: seed
tags: [latentlink, mandate, seed, dice, authority, policy, roe, mode, leases]
---

# Mandate — Authority, Policy, ROE, Constraints, and Leases

**Suggested repo:** `LatentLink/mandate` · **standalone entrypoint:** `cmd/mandate`  
**Tagline:** External authority/policy/constraint/mode decisions and authorization leases for effectful actions in disconnected or connected deployments.

**DICE relationship:** DICE `08`/`06` external responsibility (human mission/authority/policy/ROE/constraints/modes/leases). v1 is embedded/in-process through Linkport ports; remote/sidecar provider mode requires a versioned provider protocol decision.

> Seed doc to move into `mandate/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

`08` (human mission/authority/oversight), with `06` resilience/policy enforcement; gates `04`/`05`/`02` effectful operations through Linkport ports.

## Mission

- Implement external policy/ROE/authority/constraint/mode engine and authorization lease issuance/validation for effectful commands, mode transitions, and high-level mission constraints.
- Support offline/pre-authorized leases, shadow/live separation, explicit denial/refusal, constraint evaluation, and auditable decisions.
- Keep policy/ROE decisions entirely out of Quay/Linkport core.

## Non-goals / boundaries

- No inference/runtime hosting, no coordination/control algorithms, no trust evidence/attestation service (Vouch), no human UI implementation (Bridge; Mandate exposes APIs).
- No fixed universal ROE; deployments supply policies/constraints.

## Integration points

- Linkport `AuthorityPort`, `AuthorityGatePort`, `ConstraintEvaluator`, `ModePort` and endpoint gates (in-process Go interfaces); composition wiring; Quay never decides policy; Bridge console can submit/query missions/overrides; Vouch supplies trust evidence; PASO carries leases/decisions when disconnected (after PASO v0/bridge decisions).
- `cmd/mandate` standalone; reusable policy/lease packages; v1 embedded adapter; sidecar/remote deferred until provider protocol decision.

## Concerns

- Human mission intent and authority chains, ROE constraints/targeting policy, delegation, shadow/live modes, offline leases and expiry, fail-closed when authority unavailable, override/abort/break-glass authority, auditability, no central planner.

## Standalone / prosumer reuse

- Local permission/policy gateway for home automation and self-hosted agents, tool/action authorization, guest/parental policies, offline capability leases, approval workflows (with Bridge).

## Initial repo layout

- `cmd/mandate/`; `policy/`, `constraints/`, `lease/`, `mode/`, `audit/`, `adapters/linkport/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define policy/lease/constraint/mode schemas and Linkport adapter; implement local file/static policy provider + offline lease validation/expiry.
- Add effectful gate integration tests (authorized/unauthorized/expired/out-of-scope/mode mismatch/shadow) with Linkport endpoint.
- Add signed/portable lease format and audit events; test offline renewal/denial and fail-closed behavior.
- Integrate with Vouch trust and Bridge oversight.

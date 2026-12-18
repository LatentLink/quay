---
title: Keyring — Per-Agent Credential Broker and Secret Injection
status: seed
tags: [latentlink, keyring, seed, secrets, credentials, deployment, security]
---

# Keyring — Per-Agent Credential Broker and Secret Injection

**Suggested repo:** `LatentLink/keyring` · **standalone entrypoint:** `cmd/keyring`  
**Tagline:** Deployment secret manager/credential broker supplying per-agent credentials and references beyond the host secret boundary.

> Seed doc to move into `keyring/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

`06` security with `04`/`09` deployment; integrates with Quay secret boundary/engine minimal env and Linkport trust/authority.

## Mission

- Provide per-agent credential storage/injection/rotation/provider adapters (external secret managers/HSM/device keys) and secret refs for Convoy configs.
- Ensure agents on a shared host do not receive each other’s credentials; integrate redaction/audit and offline/edge credential availability.

## Non-goals / boundaries

- No model runtime, no trust policy/revocation decisions (Vouch), no policy/ROE (Mandate), no telemetry sink.
- Do not store secrets in Quay core code/config plaintext; no prompt/secret logging.

## Integration points

- Quay `runtime/security.SecretBoundary`/Redact and engine minimal-env launch; Convoy `secret_ref` resolution; Drydock HF token/credential provider; closed-provider adapter keys; Beacon audit (names/refs only).
- `cmd/keyring` standalone broker/service and reusable client/adapter packages.

## Concerns

- Least privilege, per-agent/scope isolation, rotation/expiry, offline availability/cache, HSM/device key integration, auditability, no secret leakage into logs/telemetry/prompts, emergency revocation/containment.

## Standalone / prosumer reuse

- Multi-agent homelab credential broker, per-service secret injection/rotation, API-key isolation for local AI stacks.

## Initial repo layout

- `cmd/keyring/`; `store/`, `provider/`, `inject/`, `ref/`, `adapters/quay/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define secret-ref URI and local provider interface; implement file/OS keychain/env/HSM-stub providers with rotation and audit.
- Add per-agent lease/injection semantics and integration with Quay/engine launch/config references.
- Test no secret leakage in errors/logs/telemetry and offline fail-closed behavior.

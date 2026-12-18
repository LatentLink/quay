---
title: Keyring — Credential Broker and Secret References
status: seed
tags: [latentlink, keyring, seed, secrets, credentials, deployment, security]
---

# Keyring — Credential Broker and Secret References

**Suggested repo:** `LatentLink/keyring` · **standalone entrypoint:** `cmd/keyring`  
**Tagline:** Deployment secret manager/credential broker supplying host-level secrets and scoped references for Convoy configs and engine launch (per-agent isolation requires a future Quay seam).

**DICE relationship:** Deployment/operator responsibility (secret storage/rotation/injection); not a DICE core runtime function. v1 narrowed to host-level secrets/references: Quay `SecretBoundary` is host-wide and engine minimal env is process-wide; per-agent credential isolation requires a new Quay scope-scoped credential seam (not implemented today).

> Seed doc to move into `keyring/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

`06` security with `04`/`09` deployment; integrates with Quay secret boundary/engine minimal env and Linkport trust/authority.

## Mission

- Provide credential storage/injection/rotation/provider adapters (external secret managers/HSM/device keys) and secret refs for Convoy configs.
- v1: host-level secrets/references integrated with engine `LaunchConfig.EnvAllowlist`/host redaction; no per-agent env injection claim until Quay adds a scope-scoped credential seam. Coordinate with Vouch: Keyring stores/rotates/injects secrets; Vouch owns trust/credential-status/revocation evidence, not secret storage.

## Non-goals / boundaries

- No model runtime, no trust policy/credential-status/revocation decisions (Vouch), no policy/ROE (Mandate), no telemetry sink; no per-agent isolation claim in v1 without Quay seam.
- Do not store secrets in Quay core code/config plaintext; no prompt/secret logging.

## Integration points

- Quay public facade `runtime.SecretBoundary`/Host.RegisterSecret/Redact and engine `LaunchConfig.EnvAllowlist`/MinimalEnvironment (no facade alias for MinimalEnvironment); Convoy `secret_ref` resolution; Drydock HF token/credential provider; closed-provider adapter keys; Beacon audit (names/refs only).
- `cmd/keyring` standalone broker/service and reusable client/adapter packages; per-agent credential injection deferred to a Quay seam decision.

## Concerns

- Least privilege, per-agent/scope isolation, rotation/expiry, offline availability/cache, HSM/device key integration, auditability, no secret leakage into logs/telemetry/prompts, emergency revocation/containment.

## Standalone / prosumer reuse

- Homelab credential broker, per-service secret injection/rotation, API-key references for local AI stacks (per-agent isolation depends on future Quay scope seam).

## Initial repo layout

- `cmd/keyring/`; `store/`, `provider/`, `inject/`, `ref/`, `adapters/quay/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define secret-ref URI and local provider interface; implement file/OS keychain/env/HSM-stub providers with rotation and audit.
- Add host-level secret reference integration with Convoy/Quay engine launch; document/queue per-agent credential scope seam decision.
- Test no secret leakage in errors/logs/telemetry and offline fail-closed behavior; avoid duplicating Vouch credential-status/trust roles.

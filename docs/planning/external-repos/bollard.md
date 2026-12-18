---
title: Bollard — Optional Node Service and Supervisor Wrapper
status: seed
tags: [latentlink, bollard, seed, deployment, service, ipc, auth, supervision]
---

# Bollard — Optional Node Service and Supervisor Wrapper

**Suggested repo:** `LatentLink/bollard` · **standalone entrypoint:** `cmd/bollard`  
**Tagline:** Optional deployment/service wrapper around Quay composition for headless edge nodes: lifecycle, local IPC/auth, supervision, and operational hardening.

> Seed doc to move into `bollard/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

Deployment/composition root around `00`/`06`/`09`; not a DICE stack core function.

## Mission

- Provide optional long-running node service/supervisor wrapper around Quay/Linkport/PASO composition(s) with local IPC/Unix socket/loopback security, config loading, auth, lifecycle/restart, health, log redaction/rotation, and process supervision.
- Be usable standalone or launched by Convoy; keep business logic/algorithms in other components.

## Non-goals / boundaries

- No policy/coordination/control algorithms, no inference engine implementation, no model registry, no human UI, no network-bound service without separate security plan/ADR.
- Quay `cmd/quay` stays a thin no-listener CLI; Bollard is optional deployment hardening.

## Integration points

- Quay `composition`/`cmd/quay`/runtime public facade; Linkport endpoint; PASO daemon; Convoy provider `mode: sidecar`; Keyring/Keel/Governor; Beacon logs/metrics; Mandate auth maybe.
- `cmd/bollard` standalone service wrapper; reusable supervisor/IPC/server packages.

## Concerns

- Headless startup/shutdown/restart, local transport/auth (Unix socket/loopback), origin/CORS/pprof/prompt-body logging/rotation if applicable, resource limits, config reload boundaries, crash containment, service supervision, no third-party transport leakage into core.

## Standalone / prosumer reuse

- Self-hosted node agent/service for home servers and edge boxes, service supervisor for local AI stacks, secure local IPC for desktop/laptop apps.

## Initial repo layout

- `cmd/bollard/`; `service/`, `ipc/`, `supervisor/`, `config/`, `logging/`, `adapters/quay/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Decide local IPC/transport/auth policy and write security plan/ADR before network exposure.
- Implement config load/validate, process/service lifecycle, health, signal/shutdown, and loopback/Unix socket API around Quay composition.
- Add log redaction/rotation, resource limits, crash restart policy, and Convoy sidecar integration tests.

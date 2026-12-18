---
title: Governor — Device Resource, Thermal, and Eviction Policy
status: seed
tags: [latentlink, governor, seed, dice, resources, thermal, vram, edge]
---

# Governor — Device Resource, Thermal, and Eviction Policy

**Suggested repo:** `LatentLink/governor` · **standalone entrypoint:** `cmd/governor`  
**Tagline:** Deployment/engine-specific resource policy adapter for keep-alive, prewarm, eviction, thermal, power, and capacity management around Quay.

**DICE relationship:** Deployment/operator responsibility (device thermal/power/VRAM/eviction policy); not a DICE core runtime function. Quay runtime config is immutable after `NewHost`; v1 Governor acts via resource/health reports plus lifecycle calls (`Load`/`WarmUp`/`Unload`/`RestartModel`/`Recover`) and containment, not config mutation/hot reload.

> Seed doc to move into `governor/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

`00` compute/runtime with `04`; deployment/engine-specific policy integration; consumes Quay resource/health/recovery reports.

## Mission

- Implement configurable device resource manager/policy adapter that decides keep-alive, prewarm, eviction, model selection constraints, and degraded modes from Quay/engine resource reports.
- Operate without a global planner or hard-coded notional thresholds; expose explicit policy config and truthful degraded behavior for constrained devices.

## Non-goals / boundaries

- No global scheduler/central planner, no inference runtime/engine, no policy/ROE/authority decisions, no cross-device orchestration (Muster), no transport (PASO).
- No fixed notional DICE thresholds or hardware-specific magic baked into Quay core.

## Integration points

- Quay public facade equivalents (`Health`, `Resources`, `CapacityReport`, `Load`/`WarmUp`/`Unload`/`RestartModel`, `SelectModel`, `Recover`, `EffectiveConfig`) and engine resource reports; Convoy config; Beacon telemetry; Mandate constraints for mission priorities; Linkport health/status reporting.
- `cmd/governor` standalone service/sidecar or reusable policy library; v1 embedded/policy library or polling sidecar via facade; runtime config immutable after NewHost (restart to change config).

## Concerns

- SWaP/battery/thermal limits, VRAM/RAM/CPU/GPU/NPU usage, multi-model load/cold-start, OOM/device-loss recovery, fairness across agents, hysteresis/oscillation, no hard-coded thresholds, offline edge operation.

## Standalone / prosumer reuse

- GPU/CPU/VRAM/thermal/battery manager for local AI rigs/laptops/edge boxes, automatic unload/prewarm/keep-alive for personal local inference servers.

## Initial repo layout

- `cmd/governor/`; `policy/`, `device/`, `metrics/`, `adapters/quay/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define policy config/schema and Quay adapter interface; implement CPU/GPU/VRAM/thermal metric ingestion with explicit unknown handling.
- Implement baseline keep-alive/prewarm/evict state machine with hysteresis, OOM/device-loss triggers, and audit/test traces.
- Validate on laptop/drone-class configs (simulated metrics + live opts) and integrate Convoy sidecar/embedded mode.

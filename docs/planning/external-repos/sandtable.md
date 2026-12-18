---
title: Sandtable — TA3 Simulation, Evaluation, and Ground Truth
status: seed
tags: [latentlink, sandtable, seed, dice, ta3, simulation, evaluation, metrics]
---

# Sandtable — TA3 Simulation, Evaluation, and Ground Truth

**Suggested repo:** `LatentLink/sandtable` · **standalone entrypoint:** `cmd/sandtable`  
**Tagline:** Scalable simulation, scenario and perturbation harness, ground-truth isolation, metric collection, and reproducible evaluation for DICE collectives.

> Seed doc to move into `sandtable/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

`07` (TA3), with `00` compute, `01`/PASO transport simulation, `03` state, `04` simulation I/O, `05` control, `06` failure/adversary injection, `08` use cases, `09` telemetry/repro.

## Mission

- Provide simulation environment, scenario packs, adversarial/failure/perturbation injection, experiment runners, metric collection (MSR/recovery/role coherence/mission complexity), baselines, and open-evaluation/reproducible reports.
- Keep ground truth and evaluator-only signals isolated from agent-visible paths; support optional dedicated evaluator channel implementation (Curtain) where needed.
- Support DoW-relevant open/deep scenarios and scalable simulations without claiming operational certification or DICE program validation.

## Non-goals / boundaries

- No production coordination/control/policy algorithms, no inference runtime hosting (Quay), no transport (PASO), no claim that local conformance is DICE program simulation validation (`LP-CON-004`).
- Simulation-only scope; physical platforms/real-world experiments/hardware not in scope.

## Integration points

- Linkport `SimulationProvider`/simulation I/O, telemetry and audit ports; Quay simulation boundary, repro bundles, load harness; PASO deterministic fault-injection transport; Beacon export; Bridge/CLI reports.
- `cmd/sandtable` standalone; reusable scenario/benchmark packages; integration adapters use Linkport/PASO public APIs.

## Concerns

- Scale (500→5K→100K agents notional/TA3-revisable), determinism/reproducibility, ambiguous/conflicting evidence, collaboration/competition/collusion, ground-truth leakage, metric definitions and ownership, notional targets, open evaluation/leaderboards, multi-domain packs.

## Standalone / prosumer reuse

- Local/self-hosted agent and model benchmark harness, reproducible experiment bundles, robotics/drone/game-AI simulation sandboxes, local evaluation dashboards.

## Initial repo layout

- `cmd/sandtable/`; `sim/`, `scenarios/`, `metrics/`, `evaluator/`, `groundtruth/`, `repro/`, `adapters/linkport/`, `adapters/paso/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define scenario/evaluator/metric/ground-truth schemas and deterministic clock/run manifests.
- Implement core experiments 1–3, fault/compromise/attack injection, and a local mock/reference run over Linkport + Quay.
- Add reproducible report bundles, negative tests for ground-truth leakage/visibility, and scale/load harness integration.
- Integrate PASO network simulation and Beacon telemetry collection.

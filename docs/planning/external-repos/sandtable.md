---
title: Sandtable — TA3 Simulation, Evaluation, and Ground Truth
status: seed
tags: [latentlink, sandtable, seed, dice, ta3, simulation, evaluation, metrics]
---

# Sandtable — TA3 Simulation, Evaluation, and Ground Truth

**Suggested repo:** `LatentLink/sandtable` · **standalone entrypoint:** `cmd/sandtable`  
**Tagline:** Scalable simulation, scenario and perturbation harness, ground-truth isolation, metric collection, and reproducible evaluation for DICE collectives.

**DICE relationship:** DICE `07` (TA3) external responsibility (simulation, evaluation, ground truth, metrics, adversarial injection); includes scalable simulation runtime/testbed role.

> Seed doc to move into `sandtable/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

DICE `07` (TA3), with `00` compute, `01`/PASO transport simulation, `03` state, `04` simulation I/O, `05` control, `06` failure/adversary injection, `08` use cases, `09` telemetry/repro. Owns scalable simulation runtime/worker pool, sparse-transport testbed, scale benchmark, metric definitions, and ground truth. Teaming note: TA3 is excluded from TA1/TA2 proposals (Q9/Q59/Q63/Q68/Q71) and the common simulation environment is TA3-provided (Q5/Q91).

## Mission

- Provide simulation environment, scenario packs, adversarial/failure/perturbation injection, experiment runners, metric collection (MSR/recovery/role coherence/mission complexity), baselines, and open-evaluation/reproducible reports.
- Keep ground truth and evaluator-only signals isolated from agent-visible paths; support optional dedicated evaluator channel implementation (Curtain) where needed.
- Support DoW-relevant open/deep scenarios and scalable simulations without claiming operational certification or DICE program validation; horizons are measured in inference steps (Q50), not clock time.
- Own scale simulation runtime/worker pool/sparse-transport testbed (DICE `00` scale substrate; Quay load harness is single-host).

## Non-goals / boundaries

- No production coordination/control/policy algorithms, no inference runtime hosting (Quay), no transport (PASO), no claim that local conformance is DICE program simulation validation (`LP-CON-004`).
- Simulation-only scope; physical platforms/real-world experiments/hardware not in scope.

## Integration points

- Linkport `SimulationProvider`/simulation I/O, telemetry and audit ports; Quay simulation boundary, repro bundles, load harness; PASO v0 deterministic fault-injection transport after bridge decisions; Beacon export/collection (metric definitions stay here); Bridge/CLI reports.
- `cmd/sandtable` standalone; reusable scenario/benchmark/scale packages; integration adapters use Linkport/PASO public APIs; simulations/PASO remote tests deferred until PASO v0 exists.

## Concerns

- Scale (500→5K→100K agents notional/TA3-revisable), determinism/reproducibility, ambiguous/conflicting evidence, collaboration/competition/collusion, ground-truth leakage, metric definitions and ownership, notional targets, open evaluation/leaderboards, multi-domain packs.

## Standalone / prosumer reuse

- Local/self-hosted agent and model benchmark harness, reproducible experiment bundles, robotics/drone/game-AI simulation sandboxes, local evaluation dashboards.

## Initial repo layout

- `cmd/sandtable/`; `sim/`, `scale/` (worker pool/scheduler/sparse transport testbed), `scenarios/`, `metrics/`, `evaluator/`, `groundtruth/`, `repro/`, `adapters/linkport/`, `adapters/paso/`; `docs/` seeded from this doc. Reproducibility limits: per-generation applied/degradation records are not yet in repro bundles; llama.cpp nondeterminism is declared, not eliminated; no frozen telemetry/repro schema yet — acceptance must include `runtime.CompareReproBundles` audits and explicit non-determinism caveats.

## Initial work items / acceptance

- Define scenario/evaluator/metric/ground-truth schemas and deterministic clock/run manifests.
- Implement core experiments 1–3, fault/compromise/attack injection, and a local mock/reference run over Linkport + Quay (embedded v1).
- Add reproducible report bundles with `runtime.CompareReproBundles` audits, Q50 inference-step horizon handling, negative tests for ground-truth leakage/visibility, and scalable simulation runtime/worker pool/benchmark package.
- Integrate Beacon telemetry collection; defer PASO network simulation until PASO v0/bridge gaps exist.

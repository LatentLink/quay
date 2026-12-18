---
title: Muster — Coordination, Planning, and Consensus
status: seed
tags: [latentlink, muster, seed, dice, ta1, coordination, planning, consensus]
---

# Muster — Coordination, Planning, and Consensus

**Suggested repo:** `LatentLink/muster` · **standalone entrypoint:** `cmd/muster`  
**Tagline:** TA1 coordination, distributed planning, task decomposition, role/task negotiation, and conflict-tolerant capability/context fusion.

**DICE relationship:** DICE `02` (TA1) external responsibility (coordination, planning, conflict-tolerant consensus/fusion).

> Seed doc to move into `muster/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

DICE `02` (TA1), with `01` transport boundary; consumes `03` state/context, informs `04`/`05`, receives mission intent from `08`, emits telemetry to `07`/`09`. Owns shared-plan/context schema and cross-node consistency/invalidation semantics (with Linkport/Quay local state); supports analytic/hybrid non-ML local-rule substrates (Q10/Q7/Q113).

## Mission

- Implement DICE TA1 distributed coordination/planning/consensus under sparse peer interaction and partial observability.
- Provide pluggable candidate mechanisms (auction/contract-net, distributed task graphs, conflict-fusion/Byzantine-tolerant consensus, MARL/mechanism-design experiments) without mandating one.
- Emit role/task expectations, invariants, and guarantee-contract updates for Helm/TA2 controllers (guarantee-contract schema owned by Helm `guarantee/`).

## Non-goals / boundaries

- No Quay/Linkport core algorithms, no global planner/global truth/central registry, no P2P transport implementation (PASO), no policy/ROE (Mandate), no simulation/evaluator (Sandtable).
- Not token/blockchain consensus; consensus means fault-tolerant coordination/fusion under conflict.

## Integration points

- Linkport `CoordinationPort`/endpoint coordination queue/mediation bridge; **Muster consumes the Linkport endpoint CoordinationPort and never bypasses the bridge/evaluator-only refusal**; Linkport bridge + PASO v0 own the wire/identity/egress gate; Quay local session memory/shared-plan artifacts; Helm for control expectations/guarantees. **Single serialized drainer loop is owned by Convoy/composition**, not Muster; Muster must not create a second drainer.
- Provide standalone `cmd/muster` plus integration package(s) for Linkport public ports; do not require Quay/Linkport core to import Muster. Shared-plan/context sync schema must be compatible with Linkport MemoryStore limits and a future contract extension.

## Concerns

- Partial views, partitions/replanning, coordination overhead and message budgets, corrupted/Byzantine information, competition vs mission alignment, scalability O(N log N)/O(N), mission complexity diagnostics, no central planner.

## Standalone / prosumer reuse

- Local multi-agent/home-lab planning, distributed task auctions among personal devices, offline mesh coordination, local workflow-free agent collectives.

## Initial repo layout

- `cmd/muster/` standalone binary; `coord/`, `plan/`, `fusion/`, `contextsync/`, `linkportadapter/` reusable packages; no direct PASO transport package (PASO wire via Linkport bridge); `docs/` Obsidian vault seeded from this doc.

## Initial work items / acceptance

- Define message/plan/role/expectation contracts, shared-plan/context sync/invalidation schema, and Linkport CoordinationPort adapter; define single-drainer integration with Convoy.
- Implement an auction/contract-net baseline plus a local decision/replanning policy with test harnesses and fake peers; start embedded/in-process only.
- Add conflict-fusion/consensus candidate interface (integrating Lookout conflict signals where available), simulation harness hooks (Sandtable), and Linkport CoordinationPort adapter.
- Defer multi-node planning with partition/rejoin until PASO v0 + Linkport bridge gaps (identity binding, single drainer, egress gate) are resolved; then integrate through the bridge, not direct PASO.

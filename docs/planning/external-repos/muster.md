---
title: Muster — Coordination, Planning, and Consensus
status: seed
tags: [latentlink, muster, seed, dice, ta1, coordination, planning, consensus]
---

# Muster — Coordination, Planning, and Consensus

**Suggested repo:** `LatentLink/muster` · **standalone entrypoint:** `cmd/muster`  
**Tagline:** TA1 coordination, distributed planning, task decomposition, role/task negotiation, and conflict-tolerant capability/context fusion.

> Seed doc to move into `muster/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

`02` (TA1), with `01` transport boundary; consumes `03` state/context, informs `04`/`05`, receives mission intent from `08`, emits telemetry to `07`/`09`.

## Mission

- Implement DICE TA1 distributed coordination/planning/consensus under sparse peer interaction and partial observability.
- Provide pluggable candidate mechanisms (auction/contract-net, distributed task graphs, conflict-fusion/Byzantine-tolerant consensus, MARL/mechanism-design experiments) without mandating one.
- Emit role/task expectations, invariants, and guarantee-contract updates for Helm/TA2 controllers.

## Non-goals / boundaries

- No Quay/Linkport core algorithms, no global planner/global truth/central registry, no P2P transport implementation (PASO), no policy/ROE (Mandate), no simulation/evaluator (Sandtable).
- Not token/blockchain consensus; consensus means fault-tolerant coordination/fusion under conflict.

## Integration points

- Linkport `CoordinationPort`/endpoint coordination queue and mediation/P2P bridge; PASO opaque transport; Quay local session memory/shared-plan partial artifacts; Helm for control expectations/guarantees.
- Provide standalone `cmd/muster` plus integration package(s) for Linkport/PASO; do not require Quay/Linkport core to import Muster.

## Concerns

- Partial views, partitions/replanning, coordination overhead and message budgets, corrupted/Byzantine information, competition vs mission alignment, scalability O(N log N)/O(N), mission complexity diagnostics, no central planner.

## Standalone / prosumer reuse

- Local multi-agent/home-lab planning, distributed task auctions among personal devices, offline mesh coordination, local workflow-free agent collectives.

## Initial repo layout

- `cmd/muster/` standalone binary; `coord/`, `plan/`, `fusion/`, `transport/pasoadapter/`, `linkportadapter/` reusable packages; `docs/` Obsidian vault seeded from this doc.

## Initial work items / acceptance

- Define message/plan/role/expectation contracts and PASO adapter boundary.
- Implement an auction/contract-net baseline plus a local decision/replanning policy with test harnesses and fake peers.
- Add conflict-fusion/consensus candidate interface, simulation harness hooks (Sandtable), and Linkport CoordinationPort adapter.
- Demonstrate multi-node planning with partition/rejoin using PASO test transport.

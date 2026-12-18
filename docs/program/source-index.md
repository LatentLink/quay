---
title: Source Index
status: draft
tags: [quay, program, sources, dice, linkport]
---

# Source Index

Reference sources used to derive Quay’s runtime/engine requirements and architecture. Upstream repositories: <https://github.com/LatentLink/latentlink-dice>, <https://github.com/LatentLink/linkport>, <https://github.com/LatentLink/paso>.

- DICE stack (in `latentlink-dice`): `docs/stack/Home.md`, layers `00`–`09`, `docs/stack/Coverage Matrix.md`, `docs/stack/Missing Layers.md`, `docs/stack/Q&A Disposition.md`.
- DICE sections (in `latentlink-dice/dice-vault/DICE/`): `§03` (properties/failure model), `§04` (heterogeneous roles/modalities), `§05` (scalability/adaptability/resilience limits and bottlenecks), `§06` (controlled emergence/drift/entropy), `§07` (local adaptor, coordination + local control), `§08`–`§09` (TA1 planning/consensus), `§10`–`§11` (TA2 role coherence/control levers), `§12` (TA1-TA2 guarantee contract), `§13`–`§15` (TA3 metrics, evaluation, scale), `§16` (program framing).
- DICE Q&A (in `latentlink-dice/dice-vault/DICE/Q&A Clarifications.md`): `Q3`/`Q90` (human mission intent); `Q4`/`Q11` (controlled emergence); `Q5`/`Q8`/`Q17`/`Q32`/`Q91`/`Q99`/`Q108`/`Q114` (simulation/TA3 ownership/fidelity); `Q7`/`Q10`/`Q24`/`Q25`/`Q39`/`Q47`/`Q65`/`Q69`/`Q75`/`Q79`/`Q85`/`Q95`/`Q107`/`Q113` (heterogeneous agents/access/modalities); `Q42`/`Q56`/`Q77`/`Q89`/`Q96`/`Q106` (compute/scale/deprecation); `Q50` (inference-step horizon); `Q53`/`Q15`/`Q28`/`Q80`/`Q66` (adversary/attack/closed-model rights); `Q72`/`Q73`/`Q76`/`Q87`/`Q97` (sparse/partial/degraded comms/message size/encoding/channel occupancy/architecture independence); `Q13`/`Q29`/`Q37`/`Q38`/`Q98` (policy-level routing, open centralized/hybrid coordination, self-selected subteams).
- Linkport: `ports/driving.go`, `ports/driven.go`, `ports/services.go`, `ports/authority.go`, `ports/constraints.go`, `ports/resource_trust_audit.go`, `contract/operations.go`, `contract/records.go`, `contract/types.go`, `contract/schema/types_gen.go`, `schemas/resource-budget.schema.json`, `adapters/driven/inference/opendeep/adapter.go`, `adapters/driven/inference/closedshallow/adapter.go`, `adapters/driving/p2p/bridge.go`, `endpoint/{endpoint,plugs,failure,interaction,memory,service,authority}.go`, `conformance/harnessports/ports.go`, `conformance/dice/run.go`, `docs/core/decisions/ADR-0001-ports-and-adapters.md`, `docs/core/decisions/ADR-0003-entry-points-and-transport-boundaries.md`, `docs/core/architecture/separation-of-responsibilities.md`, `docs/core/architecture/access-profiles.md`, `docs/core/architecture/runtime-wrapper-vs-conformance.md`, `docs/core/reference/bindings.md`, `docs/core/requirements/requirements.md` (including `LP-REQ-004`/`006`/`008`/`009`/`013`/`019`/`021`/`024`/`029`; `LP-CON-001`/`002`/`003`/`004`/`005`).
- PASO P2P/overlay docs: <https://github.com/LatentLink/paso> (`docs/architecture/`, `docs/requirements/`, `docs/scenarios/`, `docs/program/`, `docs/planning/`).

## Related notes

- [DICE alignment](dice-alignment.md)
- [Linkport mapping and gaps](../reference/linkport-mapping.md)

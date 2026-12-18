---
title: Source Index
status: draft
tags: [quay, program, sources, dice, linkport]
---

# Source Index

Reference sources used to derive Quay’s runtime/engine requirements and architecture. Upstream repositories: <https://github.com/LatentLink/latentlink-dice>, <https://github.com/LatentLink/linkport>, <https://github.com/LatentLink/paso>.

- DICE stack (in `latentlink-dice`): `docs/stack/Home.md`, layers `00`–`09`, `docs/stack/Coverage Matrix.md`, `docs/stack/Missing Layers.md`, `docs/stack/Q&A Disposition.md`.
- DICE sections (in `latentlink-dice/dice-vault/DICE/`): `§01`–`§02` (mission/problem context and program objective), `§03` (properties/failure model), `§04` (heterogeneous roles/modalities), `§05` (scalability/adaptability/resilience limits and bottlenecks), `§06` (controlled emergence/drift/entropy), `§07` (local adaptor, coordination + local control), `§08`–`§09` (TA1 planning/consensus), `§10`–`§11` (TA2 role coherence/control levers), `§12` (TA1-TA2 guarantee contract), `§13`–`§15` (TA3 metrics, evaluation, scale), `§16` (program framing).
- DICE Q&A (in `latentlink-dice/dice-vault/DICE/Q&A Clarifications.md`; full 114-question disposition in `docs/stack/Q&A Disposition.md`): `Q3`/`Q6`/`Q90` (human mission intent/assurance); `Q4`/`Q11`/`Q28` (controlled emergence and attack assumptions); `Q5`/`Q8`/`Q17`/`Q32`/`Q36`/`Q55`/`Q91`/`Q99`/`Q108`/`Q114` (simulation/TA3 ownership/fidelity/use cases); `Q7`/`Q10`/`Q24`/`Q25`/`Q39`/`Q47`/`Q65`/`Q67`/`Q69`/`Q75`/`Q79`/`Q82`/`Q85`/`Q92`/`Q94`/`Q95`/`Q107`/`Q111`/`Q113` (heterogeneous agents/access/modalities/portability); `Q42`/`Q43`/`Q56`/`Q77`/`Q89`/`Q96`/`Q106` (compute/scale/deprecation); `Q50` (inference-step horizon); `Q53`/`Q15`/`Q27`/`Q49`/`Q66`/`Q80`/`Q93` (adversary/attack/trust/attestation/closed-model rights); `Q72`/`Q73`/`Q76`/`Q87`/`Q97` (sparse/partial/degraded comms/message size/encoding/channel occupancy/architecture independence); `Q13`/`Q14`/`Q29`/`Q31`/`Q37`/`Q38`/`Q98` (policy-level routing, open centralized/hybrid coordination, capability fusion, self-selected subteams); `Q9`/`Q18`/`Q26`/`Q30`/`Q61`/`Q62`/`Q64` (program/teaming/phase/software-source context).
- Linkport: `AGENTS.md` (Ports and adapters dependency rules; Hexagonal build-from-core-outwards guide; patterns/anti-patterns), `ports/driving.go`, `ports/driven.go`, `ports/services.go`, `ports/authority.go`, `ports/constraints.go`, `ports/resource_trust_audit.go`, `contract/operations.go`, `contract/records.go`, `contract/types.go`, `contract/manifest.go`, `contract/schema/types_gen.go`, `schemas/resource-budget.schema.json`, `adapters/driven/inference/opendeep/adapter.go`, `adapters/driven/inference/closedshallow/adapter.go`, `adapters/driving/p2p/bridge.go`, `endpoint/{endpoint,plugs,failure,interaction,memory,service,authority,enforcement,resource_trust_audit,lifecycle}.go`, `conformance/harnessports/ports.go`, `conformance/dice/run.go`, `docs/core/decisions/ADR-0001-ports-and-adapters.md`, `docs/core/decisions/ADR-0003-entry-points-and-transport-boundaries.md`, `docs/core/architecture/separation-of-responsibilities.md`, `docs/core/architecture/access-profiles.md`, `docs/core/architecture/runtime-wrapper-vs-conformance.md`, `docs/core/reference/bindings.md`, `docs/core/requirements/requirements.md` (including `LP-REQ-004`/`006`/`008`/`009`/`013`/`019`/`021`/`024`/`029`; `LP-CON-001`/`002`/`003`/`004`/`005`).
- PASO P2P/overlay docs: <https://github.com/LatentLink/paso> (`docs/architecture/`, `docs/requirements/`, `docs/scenarios/`, `docs/program/`, `docs/planning/`).
- Ollama pattern exploration (external reference, not a requirement source): <https://github.com/ollama/ollama> observed at `f15458bf6` (`v0.40.24-rc2`); see [Ollama Engineering Exploration](../reference/ollama-exploration.md).

## Related notes

- [DICE alignment](dice-alignment.md)
- [Linkport mapping and gaps](../reference/linkport-mapping.md)

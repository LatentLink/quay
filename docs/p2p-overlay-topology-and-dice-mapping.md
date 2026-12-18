---
title: P2P Overlay Topology and DICE Stack Mapping
status: draft
date: 2026-12-18
tags: [quay, linkport, p2p, overlay, topology, dice, architecture]
---

# P2P Overlay Topology and DICE Stack Mapping

This document defines the recommended external P2P overlay topology and functionality requirements needed for an open/deep DICE-aligned agent network, and maps responsibilities to the DICE stack layers (`00`–`09`). It is engineering synthesis informed by the DICE program material and Linkport boundaries; DICE does not mandate a specific overlay protocol, topology, or product.

## 1. Optimal path (summary)

The optimal path is a **partition-aware sparse peer overlay outside Linkport and Quay**, composed from these layers:

1. **Local sparse direct communication** — explicit single-peer coordination messages between reachable peers; no broadcast/all-peers API.
2. **Local identity/capability/neighbor state** — peer identity, reachability, capability/availability summaries, provenance/freshness, and link health maintained locally and partially; no global registry or global truth.
3. **Partition-aware forwarding** — multi-homed peers/gateways, scoped relays, and store-forward/DTN delivery across disconnected networks or comms-degraded environments.
4. **Resilience and containment** — TTL/deduplication/loop prevention, bounded queues, link failure/degraded reporting, malformed/compromised relay handling, and fail-closed visibility/provenance checks.
5. **Optional coordination liaisons** — ordinary peer roles selected by external coordination algorithms or mission assignment for a scoped subteam; never a hard-coded master node, global planner, or source of truth.
6. **No direct P2P service-port routing by default** — scenario tasking/observation uses coordination request/response; add an explicit service-frame binding only if a concrete future requirement justifies it.
7. **Simulation/testability** — deterministic in-memory transport with partition, drop, duplicate, reorder, delay, and fault injection for DICE evaluation and conformance.

This keeps Linkport as the semantic contract/bridge, Quay as the local inference runtime, and coordination/control algorithms external, while satisfying DICE’s sparse, partial, resilient, no-central-planner, and no-shared-truth constraints.

## 2. Why this is the optimal DICE-aligned topology

| DICE requirement/property | Design consequence for overlay | Source |
|---|---|---|
| Sparse communication; agents do not talk to everyone; partial observability; bandwidth limits; no shared world model/truth | Local sparse peer tables and explicit single-peer messaging; no broadcast/all-peers primitive; no central registry/global view | `§03`; `§07`; `Q72`; `Q73`; stack `01`/`03` |
| Only peer-to-peer interaction for TA1; no central planner assumed | Routing/relaying is transport forwarding only; no master planner; coordination algorithms external and decentralized | `§08` slide 10; stack `02`; `Q31`; `Q37`/`Q38` open |
| Failure, compromise, rogue, broken link, conflicting information; resilience at policy/substrate/instrumentation levels | Link failure/degraded state, partition handling, bounded queues/store-forward, provenance/taint/conflict metadata, malformed/compromised relay handling, audit/telemetry | `§03`; `§05`; `§06`; `Q13`; `Q53`; `Q80`; stack `06` |
| Unreliable/comms-limited/comms-denied operation | Store-forward/DTN, retry/duplicate/TTL/loop prevention, offline-capable queues, explicit link state | `Q72`; `Q97`; stack `01`/`06` |
| Scale O(N²) → O(N log N) → O(N); sparse/targeted interactions | Sparse neighbor/route state, avoid all-to-all fanout, bounded per-peer queues, no global routing table, local forwarding/aggregation | `§14` transcript; stack `00`/`01`/`02` |
| Agent architecture independent of inter-agent communication constraints | Overlay carries opaque frames/codec; maintains Linkport `Transport`/`Codec` boundary; does not impose model/engine architecture | `Q76`; stack `01`/`04`; Linkport `LP-REQ-018` |
| Coordination ↔ control coupling; guarantee contracts | Overlay delivers coordination/control messages faithfully with correlation/provenance; does not implement controller/guarantee policy | `§12`; stack `02`/`05` |
| Human mission intent and authority; no continuous intervention | Overlay does not decide mission/policy/authority; preserves provenance/visibility on task/observation messages | `§02`; `Q3`; `Q90`; stack `08` |
| Evaluation/ground-truth separation, reproducibility, metrics | Deterministic test transport, visible/inspectable metrics, provenance/visibility labels, no evaluator-only peer data | `§13`–`§15`; `Q4`; `Q5`; `Q77`; `Q91`; Linkport `LP-REQ-011` synthesis; stack `07`/`09` |
| No centralized/global truth or trustless token economics | No master node/global registry/global ledger; trust/identity/authorization policy external; peer capability claims are not trust assertions | stack `Home`/`Missing Layers`; `§03`; `Q53`; Linkport `LP-CON-003` |

### Topology recommendation

**Recommended default topology:** sparse local mesh with **multi-homed gateway/relay peers and store-forward**, plus optional **scoped coordination liaisons** as ordinary peer roles.

- **Multi-homed peers/gateways** forward frames across network partitions (for example drones in one network, land vehicles in another). They are transport relays, not planners or truth sources.
- **Scoped relays** enforce local forwarding/authorization/visibility boundaries; routing state is local/partial.
- **Store-forward/DTN** queues messages during disconnection; expiry/staleness/dedup/TTL are explicit.
- **Coordination liaisons** are optional ordinary peers selected by external coordination logic or mission config for a bounded subtask; they do not become masters or global authorities.
- **No master nodes** in Linkport or Quay; no hard-coded central coordinator. DICE’s `Q29`/`Q37`/`Q38` are open/boilerplate, and TA1 states peer-to-peer interaction with no central planner assumed.
- **No global registry/global routing table**; peer discovery/capability state is sparse, local, freshness-labeled, and non-authoritative.

## 3. Overlay functionality requirements

These are **synthesis** requirements derived from DICE properties and Linkport boundaries. IDs are draft traceability anchors for future overlay implementation.

### 3.1 Identity, addressing, and state

| ID | Requirement | DICE trace | Notes / status |
|---|---|---|---|
| **P2P-01** | Provide stable peer identity/addressing so agents can send to explicit single peers (`peer://<id>` or an external resolver mapping). | `§03`; `§08`; `Q65`; stack `01`/`09` | Linkport bridge accepts explicit single-peer resolver; overlay owns addressing/routing state. **Gap** (overlay). |
| **P2P-02** | Maintain sparse local neighbor/reachability state and capability/availability summaries with provenance, confidence, and freshness; never assume a global registry or full collective knowledge. | `§03`; `§07`; `Q31`; `Q72`; `Q73`; stack `01`/`02`/`03` | Capability-state discovery/fusion is external coordination/overlay work; Linkport bridge does not do discovery. **Gap**. |
| **P2P-03** | Support local views of shared plan/context/task artifacts as partial, freshness-labeled, non-authoritative; no authoritative global team-view memory. | `§03`; `§07`; `Q31`; `Q72`/`Q73`; stack `03` | Linkport contract carries coordination messages/provenance; storage/fusion external/coordination/Quay-local. **Proposed**. |
| **P2P-04** | Preserve message/task identity and correlation fields (`message_id`, `task_id`, provenance, visibility, confidence) across forwarding/queuing; support request/reply correlation when needed. | `§08`; `§10`; `§12`; stack `03`/`09` | Linkport `CoordinationMessage` has `message_id`, `task_id`, provenance, visibility; no explicit reply-to field — payload convention or small future extension needed. **Partial/Gap**. |
| **P2P-05** | Track explicit link/degraded/partition state and report it to local coordination/control, without assuming network-infrastructure attack detection. | `§03`; `§05`–`§06`; `Q53`; `Q97`; stack `01`/`06` | Linkport link-state/resource contracts current; overlay detection/state **Gap/External**. |

### 3.2 Direct messaging and routing

| ID | Requirement | DICE trace | Notes / status |
|---|---|---|---|
| **P2P-06** | Send coordination messages to exactly one peer per outbound message; no broadcast/group/all-peers primitive hidden behind the transport. | `§03`; `§07`; `§08`; `Q72`; stack `01` | Linkport P2P bridge enforces single-peer resolver and rejects broadcast scopes **current**; overlay must preserve this, not add broadcast. |
| **P2P-07** | Support multi-homed peer/gateway forwarding across network partitions with scoped forwarding policy; forwarding must not imply planning, global truth, or implicit trust. | `§03`; `§06`; `§08`; `Q53`; `Q97`; stack `01`/`06` | **Gap/Proposed**; external overlay. |
| **P2P-08** | Support store-forward/DTN for disconnected/comms-degraded peers with bounded queues, expiry/staleness, retry/backoff, duplicate suppression, TTL/hop limits, and loop prevention. | `§03`; `§06`; `Q72`; `Q97`; stack `01`/`06` | **Gap/Proposed**; external overlay. |
| **P2P-09** | Enforce bounded resource/backpressure/message-budget behavior per peer/link/queue; avoid unbounded fanout or queue growth and support sparse scaling. | `§05`; `§14`; stack `00`/`01`/`02` | **Gap/Proposed**; external overlay. |
| **P2P-10** | Preserve frame/message validation and structured error handling at the boundary; malformed/unsupported/visibility-violating frames fail closed with no enqueue/send. | `§06`; `§09`; Linkport `LP-REQ-022`; stack `06`/`09` | Linkport bridge decode/validation/evaluator-only refusal/structured errors **current**; overlay must preserve errors/audit. |
| **P2P-11** | Do not add direct service-port (`Query`/`Observe`/`Command`/etc.) or Quay inference-call routing to P2P by default; use coordination request/response for scenario tasking/observation unless an explicit future service-frame binding is approved. | `Q76`; Linkport `LP-REQ-017`/`018`; stack `01`/`04` | Linkport bridge currently has no service-frame route **gap/future**; current scenarios use coordination request/response. |

### 3.3 Visibility, provenance, and security

| ID | Requirement | DICE trace | Notes / status |
|---|---|---|---|
| **P2P-12** | Preserve provenance/source/confidence and tamper/conflict indicators through forward/store-forward; do not treat messages or capability claims as global truth or trust assertions. | `§03`; `§06`; `Q53`; Linkport `LP-CON-003`; stack `03`/`06`/`09` | Linkport contract message provenance/visibility **current**; relay/overlay provenance enforcement **proposed**. |
| **P2P-13** | Refuse evaluator-only frames/visibility on peer links; never leak ground truth/evaluator-only data into agent-visible contexts or peer messages. | `§13`; `Q5`; Linkport `LP-REQ-011` synthesis; stack `07`/`09` | Linkport P2P bridge rejects evaluator-only frames **current**; visibility enum `agent|evaluator`; dedicated evaluator-only channel not modeled. |
| **P2P-14** | Enforce local scope/authorization/trust boundaries for relays and cross-network forwarding; trust/identity/policy decisions remain external and explicit; compromised relays fail closed/are containable and audited. | `§03`; `§06`; `Q13`; `Q53`; `Q80`; stack `06`/`09` | **Gap/Proposed**; external overlay + Linkport trust/failure/audit integration. |
| **P2P-15** | Keep inter-agent mediation inbound-only as today unless an explicit future contract/bridge decision adds an outbound inter-agent port; do not assume peer wire responses from mediation. | `§03`; `§07`; stack `01`/`04`; Linkport ADR-0003 `§5` | Linkport bridge inbound mediation only **current**; Codec has no `EncodeInterAgent`. |

### 3.4 Resilience, operations, and observability

| ID | Requirement | DICE trace | Notes / status |
|---|---|---|---|
| **P2P-16** | Expose local structured telemetry/audit for messages sent/received/dropped/queued/forwarded, hop/latency/link state, failure/compromise/containment, and route/partition events, with correlation/provenance and no ground truth. | `§06`; `§09`; `§10`; `§13`–`§15`; Linkport `LP-REQ-010`/`011`/`034`; stack `06`/`07`/`09` | Linkport event/audit contracts **current**; overlay metrics/telemetry **proposed**. |
| **P2P-17** | Support failure/containment/fallback signals and quarantine behavior for links/peers/relays; no silent success or undeclared drop; rogue represented explicitly or via compromise+details until a dedicated signal is added. | `§03`; `§05`–`§06`; `Q13`; Linkport failure/containment contracts **current**; stack `06` | Rogue signal type **gap** (compromise+details mapping documented); southbound containment propagation **gap**. |
| **P2P-18** | Support deterministic simulation/test interference: in-memory transport, partitions, link delay/drop/duplicate/reorder, clock/resources, and fault injection for DICE/TA3 scenarios and conformance. | `§13`–`§15`; `Q5`; `Q77`; `Q91`; stack `07`/`09` | Linkport has mocks/testkit/validation harness **current**; overlay test harness **proposed**. |
| **P2P-19** | Support sparse scaling: local routing/neighbor state, no global route table, bounded peer/queue state, efficient fanout-free operation toward 500→5K→100K agents (notional). | `§14`; `§05`; stack `00`/`01`/`02` | **Gap/Proposed**; overlay design requirement. |
| **P2P-20** | Allow optional scoped coordination liaison roles as ordinary peers, selected by external coordination logic/mission assignment; no hard-coded master node/global coordinator; all liaison actions auditable and non-authoritative. | `§07`–`§08`; `§12`; `Q29`/`Q37`/`Q38` open; stack `02`/`06`/`08` | **Gap/Decision**; coordination algorithms external; do not put in Linkport/Quay core. |

## 4. DICE stack responsibility mapping

Legend: **Overlay** = external P2P overlay/transport; **Linkport** = contract/ports/endpoint/bridge; **Quay** = local runtime/engine wrapper; **External** = coordination/control/policy/simulation services; **Gap** = not implemented yet.

| DICE layer | DICE responsibility/property | Overlay | Linkport | Quay | External / gap |
|---|---|---|---|---|---|
| **`00` Compute & scale runtime** | Scale targets 500→5K→100K agents; interaction complexity O(N²)→O(N log N)→O(N); sparse messaging; no central broker | Sparse bounded queues/routes; backpressure; no global table; simulation transport scale | Resource/time/link contracts; mock/validation harness | Host-local runtime resources/session scale | TA3 scale/benchmark harness **gap**; model/compute runtime external |
| **`01` P2P / communication** | Sparse peer messaging; partial observability; degraded/comms-denied; broken links; message size/encoding/channel occupancy; no network-infrastructure attack assumption | Peer identity/addressing, neighbors, routing, multi-homed relay/gateway, store-forward/DTN, TTL/dedup, link state, bounded queues | `Transport`/`Codec`/`Frame`/`PeerResolver`; single-peer P2P bridge; coordinator inbox/outbox; evaluator-only refusal; structured errors | No routing/P2P; local runtime only | Discovery/capability exchange **external coord/overlay**; overlay implementation **gap** |
| **`02` Coordination / agreement (TA1)** | Peer-to-peer distributed mission decomposition/planning; robust fusion/consensus; capability-state discovery; no central planner | Message delivery/forwarding with correlation/provenance; no consensus/planning algorithm | `CoordinationPort` queue; coordination message schema; outbound local-owned pump | No coordination algorithms | TA1 planning/consensus/mechanism algorithms **external/gap**; `Q31` capability fusion external |
| **`03` State / context / memory** | Partial/partially synchronized world models; shared plan/context; provenance/confidence; no shared truth; context invalidation | Deliver/freshness/provenance-labeled shared-plan messages; no global store | Coordination payload/provenance; memory API surface; endpoint session/audit | Local per-agent context/KV/memory mechanics; no global truth; partial projections | Shared-plan sync/invalidation policy **external/coord**; rich memory contract/API **proposed/gap** |
| **`04` Agent execution / inference** | Heterogeneous LLM/VLM/VLA/open/closed agents; vendor-agnostic; fixed models + adaptor memory; Q76 comms independence | Transport-agnostic opaque frames; no engine coupling; peer capability delivery only | Contract/ports; P2P driving bridge; agent interaction/mediation; conformance harness | Local engine adapters, session/context, capability probes, resource/session isolation | Model/engine implementations external or Quay adapters; Quay **proposed** |
| **`05` Local control / alignment (TA2)** | Role coherence/mission alignment; control levers; guarantee contract; coordinate↔control coupling; candidate steering/memory/UQ levers | Deliver control/coordination messages; no controller algorithm | `LocalControlPort` queue; control message contract; authority/audit hooks | Control-hook mechanics/session memory/context/KV/steering interfaces; no controller algorithm | TA2 controller/UQ/guarantee-contract algorithms **external/gap**; multi-turn validation open |
| **`06` Resilience / trust / controlled emergence** | Failure/compromise/rogue/conflict; containment/fallback; resilience at policy/substrate/instrumentation; no compromise cascade; honest capability/identity | Link/relay failure/quarantine; bounded queues; provenance/taint; compromised relay handling; no implicit trust | Failure signals/containment hooks/audit; visibility checks; trust/failure contract; structured errors | Local containment stop/quarantine hooks; secret isolation; runtime failure mapping | Trust/authority/revocation policy external; `rogue` signal type **gap**; southbound containment bridge **gap** |
| **`07` Evaluation / Digital Society (TA3)** | Scalable simulation; scenarios; perturbation/failure/attack injection; metrics; reproducibility; ground-truth separation | Deterministic test transport with partition/delay/drop/duplicate/order fault injection; observable network metrics | Validation harness, report classification, no ground-truth exposure; visibility enum | Runtime/ml observables (context/role/control/resource) | TA3 simulator/scenarios/metrics/ground truth **external**; dedicated evaluator-only channel **gap** |
| **`08` Mission / application** | Human high-level mission intent/oversight; authority boundaries; no continuous intervention; hybrid workflow/decentralized use cases | Carries mission/coordination messages faithfully with provenance; no policy decisions | Authority/override/abort/mode hooks + audit; no policy/ROE logic | Accepts mission/role/control context; exposes override/abort hooks; no policy/ROE | Mission/policy/ROE/authority services **external**; human intent representation **open/proposed** |
| **`09` Observability / audit / interoperability** | Telemetry/metrics; audit/provenance; capability/agent registry; interface/schema conformance; reproducibility | Overlay metrics/events (send/receive/drop/queue/hop/latency/link/partition), correlation/provenance, local capability summaries | Event/audit contracts; P2P bridge telemetry; conformance harness; schema validation | Local runtime telemetry/capability probes/visibility labels | Cross-vendor/global registry outside; reproducibility/eval artifact ownership external |

## 5. Boundary rules (do not leak responsibilities)

- **P2P overlay** owns transport/addressing/neighbor state/routing/forwarding/store-forward/DTN/link failure telemetry and deterministic network test harness. It must not implement coordination/consensus/planning, policy/ROE, trust assertion, simulation semantics, or Quay inference.
- **Linkport** owns semantic contract, northbound/driving and southbound/driven ports, endpoint gates/audit/telemetry, single-peer P2P bridge semantics, and conformance. It must not implement a transport/wire format, discovery/routing/overlay, coordination/control algorithms, or policy.
- **Quay** owns local model/session lifecycle, engine adapters, local context/KV/memory mechanics, scheduling/resources/isolation, control hooks, containment stop paths, and local telemetry. It must not own P2P routing, coordination/consensus, policy/ROE, or global truth.
- **External coordination/control** owns task decomposition/planning, consensus/fusion, capability-state discovery/fusion, role/alignment control algorithms, guarantee contracts, and optional liaison role selection. It has no global truth and no hard-coded central master.
- **External policy/authority** owns authorization/constraint/ROE/override decisions; Linkport enforces gates; Quay/overlay never decide policy.
- **External TA3/simulation** owns scenarios, environment semantics, ground truth, perturbation design, and evaluation metrics; Linkport/Quay/overlay preserve visibility/separation and emit observables.

## 6. Current vs proposed implementation status

| Area | Current | Proposed/needed |
|---|---|---|
| Linkport P2P bridge | Single-peer coordination outbound (`PumpOutbound`), inbound coordination inbox, inbound inter-agent mediation, evaluator-only/malformed refusal, structured errors **current** | Overlay implementation for transport/routing/addressing |
| P2P discovery/neighbor/capability state | None in Linkport | External overlay + coordination capability-state exchange (`Q31`) |
| Routing/multi-homed relay/store-forward | None coded | External partition-aware sparse overlay, DTN, TTL/dedup/loop prevention |
| Request/reply correlation | `message_id`/`task_id` available | Reply-to convention/payload convention or small schema extension |
| Direct service-port P2P route | Not present | Explicit future service-frame binding only if justified; coordination request/response is current path |
| Master/global coordinator | Rejected by DICE no-central-planner/no-global-truth | Optional external coordination liaison only; never Linkport/Quay core |
| Quay runtime Linkport binding | Quay requirements only | Quay southbound adapter + session/context/control/telemetry implementation |
| Linkport endpoint/contracts | Implemented (core/adapters/mocks/validation) | Quay integration; review any optional port extensions for context/control/streaming |
| P2P tests/scenarios | Linkport bridge unit tests current | Overlay deterministic simulator + end-to-end scenario tests (partition/relay/backup/observation) |
| Linkport/Quay/overlay docs | Requirements + composition/scenario docs current in Quay | Overlay spec/repo or module plan; architecture decision records |

## 7. Open decisions

1. **Overlay location/ownership:** separate repo/module (recommended; Linkport/Quay stay free of transport/topology) vs external system service.
2. **Addressing/routing model:** peer ID namespace and multi-homed relay route advertisement without a global registry.
3. **Relay security/trust:** authorization/provenance/visibility rules for gateways/relays; external trust policy and fail-closed containment.
4. **Request/reply correlation:** payload convention vs minimal contract extension.
5. **Liaison role representation:** purely external coordination convention vs minimal Linkport message convention.
6. **Direct service-port routing:** keep deferred; define only if real use case demands it.
7. **DA/DTN policy:** queue bounds, retention/expiry, dedup/TTL, and partition-healing behavior.
8. **Simulation/test harness:** deterministic network fault injection and scenario acceptance suite for scenarios 1–3.

## 8. Source basis

- DICE stack: `latentlink-dice/docs/stack/Home.md`, layers `00`–`09`, `Coverage Matrix.md`, `Missing Layers.md`, `Q&A Disposition.md`.
- DICE sections/Q&A: `§03`, `§05`–`§08`, `§10`, `§12`–`§15`, `Q3`, `Q4`, `Q5`, `Q13`, `Q29`, `Q31`, `Q37`, `Q38`, `Q53`, `Q65`, `Q72`, `Q73`, `Q76`, `Q77`, `Q80`, `Q90`, `Q91`, `Q97`, `Q98`.
- Linkport: `adapters/driving/p2p/bridge.go`, `ports/driving.go`, `ports/driven.go`, `contract/operations.go`, `contract/schema/types_gen.go`, `docs/core/decisions/ADR-0003-entry-points-and-transport-boundaries.md`, `docs/usage/p2p-integration.md`, `docs/core/architecture/separation-of-responsibilities.md`.
- Quay: `docs/dice-inference-runtime-and-engine.md`, `docs/composition-pattern-and-scenario-validation.md`.

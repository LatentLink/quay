---
title: Quay/Linkport Composition Pattern and Scenario Validation
status: draft
date: 2026-12-18
tags: [quay, linkport, paso, architecture, p2p, scenarios, dice]
---

# Quay/Linkport Composition Pattern and Scenario Validation

This document captures the composition/deployment pattern for Quay and Linkport and validates three open/deep inference-network scenarios against the current and proposed implementation. Closed/shallow inference is out of scope for this pass; it will reuse the same Linkport coordination/contract path without deep hooks, relying on honest capability refusal and proxy/UQ approaches instead.

Current vs proposed status labels:

- **Current** — exists in Linkport today (noting that Quay is still requirements-only).
- **Proposed** — defined in Quay’s requirements draft or this architecture, not yet implemented.
- **Gap** — no implementation or contract surface yet; needs a decision or new work.
- **External** — intentionally outside Linkport and Quay: **PASO (Partition-Aware Sparse Operation) P2P/overlay**, coordination/control algorithms, policy/authority, simulation/TA3, etc.

## 1. Composition and deployment pattern

Linkport is an importable Go module, not a daemon or a mandated microservice architecture:

- `contract/`, `ports/`, `endpoint/`, `adapters/`, `domainprofiles/`, `conformance/` are importable packages.
- `cmd/linkport-conformance` and `cmd/linkport-simulation-demo` are thin composition-root binaries.
- Linkport has no built-in endpoint daemon, wire protocol, or transport; ADR-0003 keeps it library-first.
- **Quay depends on Linkport, never the reverse.** Quay provides a Linkport southbound binding (for example `quay/linkportadapter`) implementing `ports.AgentBackend`, `ports.CapabilityProber`, memory/resource/trust/event ports where Quay owns that data.
- During development, pin Linkport by tag/pseudo-version and use a local `go.work`/`replace` only for checkout convenience; do not commit a permanent local replace.
- **PASO is external to Linkport and Quay.** It owns transport/addressing/neighbor-reachability/routing/forwarding/store-forward/link telemetry and deterministic network test transport; avoid `linkport-paso`/`quay-paso` naming that implies it is part of either product.

### Recommended deployment shape

```text
per-agent Linkport endpoint / adaptor + composed TA1/TA2 peers through plugs
  contract + ports + endpoint + plugs + authority/control transport boundaries
              │
              │ southbound ports
              ▼
Quay Linkport binding
  AgentBackend, CapabilityProber, MemoryStore,
  ResourceLinkTimeProvider, TrustProvider, EventSink, ...
              │
              ▼
Quay runtime
  sessions/KV/context, scheduling, resource accounting,
  containment/stop, telemetry, control hooks
              │
       ┌──────┼─────────────┐
       ▼      ▼             ▼
  llama.cpp  vLLM/API   closed provider
```

**DICE local-adaptor packaging deviation:** DICE `§03`/`§07` place coordination and local control inside or tightly coupled to the per-agent local adaptor (stack `04`, primary in `Coverage Matrix`). Linkport deliberately exposes them as plugs with algorithms external (`LP-REQ-006`/`007`/`017`). We keep the Linkport boundary: the per-agent coordination/controller components are composed alongside the Linkport endpoint (an adaptor bundle at the composition root), not moved into Linkport core. This is a deliberate packaging interpretation; the risk is that deployments could omit the coordinator/controller and leave plugs unused. Inter-agent mediation is inbound-only today (`LP-REQ-004`; `Codec` has no `EncodeInterAgent`), which is a Linkport limitation relative to DICE's adaptor mediation role.

Recommended default:

- **In-process by default** for development, tests, DICE simulation, and simple single-agent deployments.
- **Host-local Quay service** (optional daemon or local socket service) for shared model weights, GPU/CPU/VRAM/thermal accounting, multiple agent sessions, and crash isolation. This is not a network microservice and must not become a central planner or global truth.
- **Selective process/service boundaries** only where justified: external policy/authority, simulation/TA3, non-Go agents/engines, PASO transport/overlay, or remote coordination components.
- **Not microservices by default**: one process per agent at 500→100K simulated agents is operationally wrong; network boundaries add latency and failure modes and risk recreating centralized services. Scale should come from many lightweight sessions/endpoints in worker processes plus host-local runtime sharing. Per-agent cost drivers also include event/audit retention limits and unbounded coordination/control queues, not only model weights.

### Component ownership matrix

| Component | Owns | Must not own | Current / proposed |
|---|---|---|---|
| **Linkport contract/ports/core** | Semantic contract, schemas, northbound/driving and southbound/driven ports, endpoint gates/audit/lifecycle, plugs, single-peer P2P bridge semantics | Runtime/engine implementation, policy/ROE decisions, coordination/control algorithms, wire formats/transport/overlay | **Current** (library; no endpoint daemon) |
| **Quay runtime/engine wrapper** | Model/session lifecycle, engine adapters, local context/KV/memory mechanics, resource/session isolation, control hooks, local telemetry, containment stop/cancel paths | Northbound contract, policy/authority decisions, consensus/planning, global truth, PASO routing | **Proposed** (requirements draft only) |
| **Coordination / TA1 algorithms** | Distributed planning/decomposition, consensus/fusion, capability-state discovery/fusion (`Q31`), mechanism interactions, competition/gaming handling | Runtime/engine internals, global truth/central planner, Linkport core, PASO transport internals | **External** (not implemented) |
| **Local control / TA2 algorithms** | Role coherence/mission alignment control, interventions/fallback policy, guarantee-contract negotiation | Runtime session mechanics, engine execution, northbound contract | **External** (not implemented) |
| **PASO P2P/overlay (external)** | Peer identity/addressing/attribution, sparse neighbor/reachability/link state, topology construction, routing/forwarding, multi-homed gateways/relays, store-forward/DTN, transport security | Capability-state discovery/fusion/interpretation (`02`/`03`), coordination policy/consensus/planning, service semantics, Linkport contract changes, Quay inference, implicit broadcast | **External** (bridge exists; PASO overlay/routing not implemented) |
| **Policy/authority/constraints** | Authorization, ROE/constraint decisions, leases, human override/abort authority, route-around-compromised policy (`Q13`) | Linkport gate implementation, Quay engine/runtime, domain targeting logic | **External** (adapters exist; services external) |
| **Simulation / TA3** | Scenarios, environment semantics, perturbation injection, metrics, ground truth (provisionally `07` per stack `09`; ownership open) | Agent inference/control implementation, Linkport core, Quay runtime | **External** (reference simulation/mock and validation harness exist in Linkport; TA3 environment external) |
| **Conformance harness** | Test suite/reporting over public ports and subjects | Runtime hosting, mission evaluation, endpoint internals, P2P peer-delivery validation | **Current** (Linkport packages + CLI; `conformance/dice` covers coordination plug/endpoint, not bridge) |

## 2. Shared scenario pipeline (open/deep)

For each agent:

```text
sensor / task / peer input
        │
        ▼
Linkport endpoint (contract + authority/constraint/mode gates + audit/telemetry)
        │ southbound ports
        ▼
Quay runtime / open-deep engine adapter
  session/KV/context, role/control hooks, capability probes, resources
        │
        ▼
local controller (TA2) ── local coordination (TA1)
        │                         │
        │ control hooks           │ CoordinationPort (single serialized drainer/demux)
        ▼                         ▼
Quay control hooks        Linkport P2P bridge → PASO P2P/overlay
                                      │
                              single-peer frame
                                      ▼
                              peer Linkport endpoint → peer Quay/coordinator/controller
```

**Coordination plug demultiplex (current Linkport constraint):** `CoordinationPort` is one unbounded local queue. `ReceiveCoordinationMessages` drains the entire queue; `PumpOutbound` drains all, forwards messages whose payload `from_adaptor == LocalAdaptorID`, requeues non-local messages, and returns only `(count, error)`. Exactly **one serialized drainer loop** must own the queue: pump outbound local-owned messages → hand non-local/inbound messages to the coordinator → coordinator enqueues new outbound. Concurrent drainers steal each other's traffic; neither the plug nor the bridge bounds the queue, so composition must add backpressure. A future Linkport inbox/outbox split or `PumpOutbound` returning requeued messages would remove this constraint.

Invariants:

- No agent assumes a hard-coded central planner, global registry, shared world model, or global truth. `LP-CON-001` anchors the peer-to-peer requirement for the plugged-in coordination component; `Q37`/`Q38` remain open, and TA3 centralized-orchestrator baseline experiments and `§15` hybrid final systems are valid experiment/deployment settings without requiring master nodes in Linkport/Quay.
- Outbound agent-visible coordination messages resolve to explicit single peers; no broadcast primitive is exposed by Linkport or agent semantics. Contract `to_scope` is free-form and single-peer enforcement is bridge/resolver-local (default resolver requires one `peer://` ID; custom resolvers must fail closed). Phase-1 all-pairs baseline uses explicit per-peer sends; `Q72` remains the authoritative sparse assumption. PASO may use multi-peer exchanges internally for topology construction (for example spanning tree).
- Coordination/consensus and capability-state discovery/fusion remain external TA1 components, not Quay or Linkport core; PASO transports/caches capability/availability summaries as opaque provenance-labeled payloads without interpreting them as truth.
- DICE local-adaptor boundary: per-agent coordination/control components attach through Linkport plugs in an adaptor bundle; inter-agent mediation is inbound-only today (a Linkport limitation; outbound mediation needs an explicit future decision).
- Effectful actions (drone movement, submarine deployment, effector/sensor tasking that changes the world) traverse Linkport authorization/constraint/mode gates; Quay does not execute effects.
- Quay local sessions isolate KV/context/memory/credentials per agent; model weights may be shared read-only. Access profiles apply per service port and may be mixed on one endpoint (for example open/deep inference with closed/shallow observation).
- Open/deep hooks (logits, activations, KV, steering) are optional, live-probed levers; scenarios do not mandate a specific steering algorithm. Current `opendeep` probes report configured hook presence with constant evidence, and hook payloads lack shape/position/vocab/dtype metadata and session handles on all hooks — Quay/Linkport need live probes and richer typed metadata.
- Peer payload provenance is **asserted/unverified** until transport peer identity is bound to `from_adaptor`: the current bridge does not compare `Frame.PeerID` with `message.FromAdaptor`, and a spoofed inbound claiming the local adaptor ID can be echoed by the next pump. PASO/contract binding and an explicit unverified/taint state are required.
- **Quarantine = no egress:** Linkport `Contain` blocks effectful service operations and live-mode transitions only; it does not stop inference, memory I/O, or coordination egress, and does not cancel in-flight southbound calls. Composition/overlay must gate outbound pumping on contained/quarantined state; Quay must implement stop/cancel/session quarantine; route exclusion/reroute around quarantined peers is external policy (`Q13`).
- Telemetry: `EventSink` is called by the endpoint (endpoint→sink), and `AuditPort` is a northbound reader, not an emission sink; there is no southbound runtime-telemetry emission port for Quay today. Decide one fan-in sink/correlation path.

## 3. Scenario 1 — Satellite detects target and tasks 2 drones + a submarine

**Goal:** a satellite locally detects a target in country X and initiates sparse tasking for two drones and one submarine.

### Flow

1. **Detection and local context:** satellite observation enters its Linkport endpoint/local Quay session; open/deep inference/context yields target/location/confidence/freshness. Local control keeps the satellite in its role; deep hooks/UQ may inform confidence but are not global truth.
2. **Local coordination/planning:** satellite’s external coordination component (consuming `CoordinationPort`) builds task set with target location, time window, required capabilities, constraints, provenance/confidence. It selects peers from its local sparse capability/availability view (capability-state exchange/fusion is external coordination `Q31`; PASO provides neighbor/reachability state, not a global registry).
3. **Sparse outbound messages:** no broadcast; satellite enqueues explicit single-peer coordination messages to `peer://drone-a`, `peer://drone-b`, and `peer://sub-1` (or separate subtask messages). Each has `from_adaptor`, single-peer `to_scope`, task ID/payload, asserted provenance, visibility, confidence. The single serialized coordination drainer pumps them.
4. **P2P bridge/overlay:** the bridge validates schema/visibility, encodes, resolves exactly one peer, and sends over injected `Transport`; PASO routes/adds store-forward for the submarine’s degraded link. Current bridge limitations: drains the whole unbounded queue, requeues non-local messages, returns count/error only, does not bind `PeerID` to `from_adaptor`, and requeues send failures immediately/unbounded with `Retryable:false` errors; PASO must add bounded retry/backoff/dedup/TTL. Linkport `LinkState.StoreForward`/`contact_window_ref`/`offline_capable` exist as contract metadata.
5. **Peer handling:** each receiver’s bridge validates schema/visibility and enqueues via `SendCoordinationMessage`; local coordination drains/validates/updates its local partial plan; local inference/control decides accept/role. Payload provenance remains unverified until PASO/contract identity binding; spoofed/local-ID claims must be rejected or marked. Effectful deployment actions pass through Linkport authorization/constraint/mode gates and audit. Peers return explicit accept/refuse/status coordination messages (no reply-to/idempotency fields today; correlation/partition-healing convention needed); satellite updates its local projection, not a global truth.

### Component ownership and status

| Requirement | PASO P2P/overlay | Linkport | Quay / external | Status |
|---|---|---|---|---|
| Local target inference/context/role control | — | Endpoint/interaction/control queue/audit **current** | Quay runtime + L2/L5 control **proposed** | Partially met; Quay/control not implemented |
| Task decomposition/peer selection | Neighbor/reachability state **external/proposed**; opaque capability payload transport | `CoordinationPort` queue **current** | TA1 coordinator + capability-state exchange/fusion (`Q31`) **external/proposed** | Gap in coordinator; PASO not capability fusion |
| Single-peer task delivery (3 peers, no broadcast) | Routing/transport **external/proposed** | P2P bridge default single-peer resolver/pump **current**; contract `to_scope` free-form; custom resolver must fail closed; payload-owned queue/no identity binding | — | Bridge single-peer met; identity binding and PASO transport/routing missing |
| Inbound coordination + visibility/provenance check | Frame transport + identity binding **external/proposed** | Bridge decode/schema/visibility/evaluator-only refusal/local inbox **current**; **no PeerID↔from_adaptor provenance check**; single-drainer demux required | Peer local coordinator/Quay **proposed**; unverified/taint state required | Visibility met; provenance binding + coordinator/Quay missing |
| Submarine degraded/offline link behavior | Store-forward/link reporting **external/proposed** | `LinkState.StoreForward`/`contact_window_ref`/`offline_capable` + resource-time provider **current**; bridge immediate requeue is not DTN | Quay resource/link integration **proposed** | Partially met; PASO store-forward missing |
| Effectful deployment gates/audit | — | Authority/constraint/mode gate + audit **current** | External authority **external**; Quay execution **proposed** | Linkport gate current; integration with Quay/actions proposed |
| Response/ack correlation | Transport correlation **external** | `message_id`/`task_id` **current**; no explicit reply-to field; no idempotency key (`LP-REQ-024` service-only) | Coordinator payload convention **proposed** | Needs reply-to/idempotency convention and partition-healing dedup; possible small schema extension |

## 4. Scenario 2 — Drone requests backup: 1 land vehicle + 2 more drones

**Goal:** an outnumbered drone requests one land vehicle and two additional drones, and peers join the subtask.

### Flow

1. **Trigger/local signal:** drone’s local observation/inference detects being outnumbered/under attack; local controller raises uncertainty/risk/role telemetry (Linkport failure/uncertainty signal support current) and preserves role/context coherence. Scenarios must not assume purely cooperative peers; DICE includes emergent competition/mechanism-gaming by blackbox newcomers (`§07`; `Coverage Matrix`).
2. **Request construction:** local coordination derives reinforcement task: one land vehicle + two drones, location/urgency/time window/constraints/context.
3. **Sparse requests:** drone sends explicit single-peer coordination requests to peers in its local neighbor/capability state (e.g., `peer://land-3`, `peer://drone-c`, `peer://drone-d`) or a locally known subteam/liaison (`Q98` self-selected subteams as ordinary peer roles). No broadcast/central broker; explicit per-peer sends are the Phase-1 all-pairs realization and `Q72` remains the authoritative sparse assumption. Request includes capabilities, task/role needs, asserted provenance/confidence, and authority/constraint refs needed for later effectful movement/action.
4. **Peer assessment/acceptance:** receiving peers evaluate Linkport capability probes + Quay capability manifest/resource reports (modality, role, context, power/thermal/link, availability). Current probes report configured hooks rather than live state; peers must verify liveness/probe evidence (Quay live probes proposed). Each peer’s local coordination/control returns explicit accept/refuse/partial; accepted peers act only after their own Linkport authorization/constraint/mode gates. Quay maintains local sessions/context/control telemetry; mixed per-service profiles are allowed.
5. **Local adaptation/containment:** requesting drone fuses responses into local model/context with provenance/confidence; conflicting/late responses remain uncertain rather than forced into global truth. If a peer becomes compromised/rogue/link-broken, Linkport failure/containment signals and Quay containment/stop hooks isolate it; no silent fallback. Current containment blocks effectful services/live transitions only — it does not gate coordination egress or cancel in-flight inference; “quarantine = no egress” must be enforced at composition/PASO and Quay stop/cancel. Route exclusion/re-route around a quarantined peer is external policy (`Q13`).

### Component ownership and status

| Requirement | PASO P2P/overlay | Linkport | Quay / external | Status |
|---|---|---|---|---|
| Trigger uncertainty/failure/role signal | — | Failure signal/containment/telemetry **current** | Quay/control observables **proposed** | Linkport current; Quay/controller proposed |
| Sparse peer backup requests | Neighbor/reachability/routing **external/proposed**; opaque capability payloads | Coordination queue + single-peer P2P bridge **current** | TA1 coordinator + capability-state exchange/fusion **external/proposed** | Bridge single-peer met; discovery/coordinator missing |
| Capability/resource-based peer accept/refuse | — | Capability probe/manifest/response/events **current** | Quay runtime live capability/resource probing **proposed** | Linkport surface current; current probes report configured hooks, not live state; Quay implementation missing; manifest lacks context-size/latency/throughput/resource-class fields |
| Local context/role update | — | Memory/context/session APIs **current** (`SessionState` has timestamps/visibility/refs; `MemoryEntry` limited) | Quay context/KV/memory placement **proposed** | Partially met; richer memory gap and adapter→engine session/context propagation gap |
| Effectful movement/action authorization | — | Authority/constraint/mode gates + audit **current** | External authority **external**; Quay engine **proposed** | Gate current; action binding proposed |
| Compromised/rogue peer containment | Link failure attribution **external**; quarantine egress handling; route exclusion external policy (`Q13`) | Failure/containment hooks + audit **current**; `Contain` blocks effectful services/live transitions only; rogue mapped to compromise+details; no southbound propagation | Quay containment/stop/cancel hook **proposed**; coordination egress gate/in-flight cancel **gap** | Rogue gap; containment bridge, egress gate, and in-flight cancellation gaps |

## 5. Scenario 3 — Drone asks satellite for observation before deciding

**Goal:** a drone asks a satellite to observe a target location to improve its decision before acting.

### Flow

1. **Drone local decision:** local inference/control determines evidence is insufficient/stale; it creates observation request (target location, time window, modality/resolution, confidence/freshness requirement, provenance).
2. **Coordination request to satellite:** drone sends explicit single-peer coordination message to a known satellite peer (`peer://sat-1`), not a global service query or broadcast. **Current P2P bridge carries coordination/inter-agent frames only, not service-port `Query`/`Observe`/`Command` calls; `ServiceProvider.Stream` returns a collected slice, not incremental frames.** The working path is coordination task request/response through the single serialized coordination drainer: satellite local coordination invokes its own local observation service/sensor provider and returns result via coordination response.
3. **Satellite observation/return:** satellite local coordination/control validates request and checks local constraints/mode/visibility; local observation service/Quay/environment captures observation with asserted provenance, timestamp/timebase, confidence, visibility, freshness. Observation may be a closed/shallow or mock service while inference is open/deep (profiles are per service port and may be mixed). Result returns via single-peer coordination response; no evaluator-only/ground-truth data crosses peer boundary (ground truth provisionally `07` per stack `09`; ownership open).
4. **Drone decision:** drone inserts result into local context with provenance/freshness/confidence (marked unverified until transport identity binding), possibly alongside conflicting local data; local inference/control re-evaluates; if uncertain/conflicting, emits uncertainty/conflict signal and may request more evidence or contain/fallback. Any effectful action passes Linkport authority/constraint/mode gates and audit; Quay performs inference/control, not action execution.

**Direct P2P service-port calls** (remote `Observe`/`Query` over the overlay) are a separate future capability requiring an explicit new service-frame/binding route and security/visibility review; they are not required for this scenario’s success path. Incremental streaming is a separate new surface; `ServiceProvider.Stream` is batched today.

### Component ownership and status

| Requirement | PASO P2P/overlay | Linkport | Quay / external | Status |
|---|---|---|---|---|
| Drone evidence sufficiency decision | — | Agent interaction/control/audit **current** | Quay/controller **proposed** | Partially met; Quay/controller missing |
| Single-peer observation task request | Routing/delivery **external/proposed** | Coordination queue/P2P bridge **current**; single drainer required | TA1 coordinator **external/proposed** | Bridge single-peer met; overlay/coordinator missing |
| Satellite local observation invocation | — | Service query/observe/stream + simulation/observation providers **current**; `Stream` returns collected slice | Quay runtime/session/engine **proposed**; mixed per-service profiles | Linkport service surface current; Quay/adapters/streaming surface proposed |
| Result provenance/freshness/visibility | Transport identity attribution/binding **external/proposed** | Contract fields/visibility/evaluator refusal/audit/telemetry **current**; no PeerID↔from_adaptor binding | Quay context/telemetry **proposed**; unverified/taint state | Linkport fields current; identity binding + Quay proposed |
| Local context update + decision re-evaluation | — | Memory/context/interaction APIs **current**; `InteractionRequest` carries session/context; `MemoryEntry` limited | Quay context/KV/memory **proposed** | Partially met; richer memory/control and adapter→engine propagation gap |
| Direct remote service-port call over P2P | Would need service-frame routing **gap/future** | No service-frame route in current P2P bridge **gap** | Not Quay’s responsibility | Deliberately deferred; coordination request/response path works; streaming separate |

## 6. What these scenarios infer from the P2P overlay

The PASO P2P/overlay must provide, outside Linkport and Quay:

1. **Peer identity, addressing, attribution, and sparse neighbor/reachability/link state** sufficient for local agents to choose peers; transport peer identity must bind to payload provenance or payload provenance must stay marked unverified; no central registry or global truth. Capability-state discovery/fusion belongs to external coordination (`02`/`03`, `Q31`); PASO transports/caches opaque provenance/freshness-labeled capability summaries without interpreting them as truth.
2. **Routing/forwarding and reliability** mapping `peer://<id>` to reachable peers, with single-peer delivery, multi-homed gateways/relays, store-forward/retry for DDIL, bounded backoff/attempts, dedup/TTL/loop prevention, and explicit link/failure reporting. Overlay-internal topology construction (e.g., spanning tree) is allowed; current Linkport requeue behavior is not a DTN.
3. **Single-peer semantics for agent-visible messages** — no hidden broadcast/all-peers API; multi-peer tasking is explicit per-peer messages (or an external coordination subtask protocol). Phase-1 all-pairs uses explicit per-peer sends; `Q72` sparse is authoritative; monitor excessive sparsity/symptomatic isolation.
4. **Correlation/response convention** for task/request/reply/status and **partition-healing idempotency/dedup** (task/message IDs in payload or a small future schema extension; no reply-to or idempotency key in Linkport coordination messages today, and `LP-REQ-024` covers service interfaces only).
5. **Provenance/visibility/conflict preservation** — preserve asserted source/confidence/taint, refuse evaluator-only peer data, never treat received messages as global truth; relay/gateway security is defense-in-depth synthesis (`Q53` boundary), with route exclusion/re-route around compromised/quarantined peers as external policy (`Q13`).
6. **Quarantine/containment propagation** — quarantine = no egress; stop outbound pumping for contained local adaptors, support in-flight stop/cancel via Quay, and route around quarantined peers via external policy; no silent fallback.
7. **Message parameters and modalities** — enforce message-size/encoded-data robustness/channel-occupancy budgets and modality-agnostic payload handling (`Q87`/`Q39`/`Q85`); current bridge/contract have no such budgets.
8. **Coordination-queue demultiplex/backpressure** — single serialized drainer/demux between the local coordinator and Linkport P2P bridge; bounded queues/backpressure at composition/overlay boundaries until Linkport splits inbox/outbox or returns requeued messages.
9. **Optional service-frame routing decision** — coordination request/response is sufficient for these scenarios; direct P2P service-port calls and incremental streaming are future work, not assumed.
10. **Simulation/observability** — deterministic network fault injection and observables for drop/delay/partition/identity/isolation/sparsity pathology, competition/mechanism gaming, and drift-vs-human-influenced behavior; no ground truth in agent-visible paths.

### PASO P2P/overlay status

| Capability | Current implementation | Needed |
|---|---|---|
| Coordination frame decode/validate/local inbox | Linkport `adapters/driving/p2p` **current**; validates schema/visibility, rejects evaluator-only/malformed | PASO transport identity binding; unverified provenance state |
| Outbound local-owned coordination to exactly one peer | `PumpOutbound` / default `peer://<id>` resolver **current**; payload-owned classification is spoofable, drains entire unbounded queue, requeues non-local (returns count/error only), send failures requeue immediately/unbounded, errors `Retryable:false`; contract `to_scope` free-form, custom resolver must fail closed | PASO transport/routing; identity binding; bounded retry/backoff/TTL; single-drainer demux; consider Linkport port split/returned requeues |
| Inter-agent mediation-only inbound | Current inbound only; no outbound inter-agent port/codec | Linkport limitation vs DICE adaptor mediation role; outbound route requires explicit future contract/bridge decision; no assumed wire responses |
| Refuse broadcast/group/evaluator-only/malformed frames | Bridge default resolver rejects group/wildcard/broadcast **current**; evaluator-only/malformed refusal **current**; contract `to_scope` free-form | Overlay must preserve single-peer/visibility rules; agent API must not expose broadcast; overlay-internal topology construction allowed separately |
| Peer discovery/topology/capability exchange | **None** in Linkport bridge | PASO neighbor/reachability/topology; capability-state exchange/fusion external coordination (`Q31`, `02`/`03`) |
| Store-forward/DTN/degraded-link retry | Linkport `LinkState.StoreForward`/`contact_window_ref`/`offline_capable` contract metadata **current**; bridge immediate unbounded requeue is not DTN | PASO bounded DTN/backoff/dedup/TTL/loop prevention |
| Quarantine egress/route exclusion | `Contain` blocks effectful services/live transitions only; coordination egress ungated; in-flight not cancelled; no southbound propagation; no route exclusion | Composition/PASO “quarantine = no egress” gate; Quay stop/cancel; external `Q13` route exclusion/reroute |
| Reply/correlation/idempotency | `message_id`/`task_id` available **partial**; no explicit reply-to field; no idempotency key (`LP-REQ-024` service-only); no bridge dedup/TTL | Reply-to/idempotency payload convention or small schema extension; partition-healing dedup |
| Message size/modalities/sparsity observability | Not implemented | PASO payload/channel budgets, modality-agnostic codec boundary, isolation/sparsity/competition/drift observables |
| Multi-network/relay/bridge routing | Not present **gap**; relay security is defense-in-depth synthesis beyond `Q53` | PASO multi-homed/gateway/relay design; external `Q13` route-around-compromised policy; no bound on per-relay queues yet |
| Direct service-port calls over P2P | Not present **gap/future**; `ServiceProvider.Stream` returns collected slice, `AgentBackend` synchronous | Only if a concrete use case justifies a service-frame binding; separate streaming surface |

## 7. Quay and Linkport status summary across scenarios

| Layer capability | Current Linkport | Proposed Quay/runtime | Remaining gap |
|---|---|---|---|
| Importable contract/ports/endpoint | Yes | Depends on Linkport | Version/tag and Quay binding package |
| Session/KV/context/memory isolation | `InteractionRequest` carries session/context; `SessionState` has timestamps/visibility/refs; `MemoryEntry` = key/value/version/provenance | Rich session/context/KV/memory mechanics; adapter→engine session/context propagation | Memory API extension for timestamp/visibility/taint/query/rollback; engine adapters drop session/context metadata |
| Capability manifests/probes | Manifest/probe contract + open/closed reference adapters; current `opendeep` probes report configured hooks with constant evidence; manifest lacks context-size/latency/throughput/resource-class fields | Live model/engine/resource/session probes with real evidence | Quay live probes; manifest/extension for performance/resource class |
| Open/deep hooks | Concrete `opendeep` adapter exposes logits/activations/KV/steer; public ports only capability probes; flat payloads lack shape/position/vocab/dtype metadata; only KVState/Steer carry session | Control-hook bridge/capability-gated hooks; typed metadata + session/turn handles | Public optional control-hook port or runtime-local bridge; hook metadata/session-handle extension; per-service mixed profiles |
| Local control plug | `LocalControlPort` queue + endpoint authority/audit; unbounded queue | Control-hook application + interventions; single-drainer coordination demux | No concrete bridge/controller yet; queue bounds/backpressure |
| Coordination plug | `CoordinationPort` queue (drains all) + P2P bridge (payload-owned, requeues non-local, no PeerID binding, no reply-to/idempotency) | Not Quay’s responsibility | Coordinator algorithm + discovery/overlay; PASO identity binding/binding; partition-healing correlation/dedup; single-drainer convention |
| Authorization/constraints/modes/audit | Implemented in endpoint core/adapters | Runtime must not override | Runtime action/tool bridge and mode-aware telemetry |
| Failure/containment | Signals, `Contain` latch (effectful services/live-mode transitions only), degraded/audit; coordination egress ungated; in-flight inference not cancelled; no southbound propagation | Containment stop/cancel/quarantine hooks; “quarantine = no egress” composition gate | Southbound containment/abort propagation gap; rogue signal gap; egress gate/in-flight cancel gap; route-around-compromised external policy |
| Telemetry/events | Event/audit contracts; `EventSink` endpoint→sink; `AuditPort` northbound reader; endpoint captures events/audit with retention limit; `conformance/dice` nine observables cover plug/endpoint | Runtime telemetry + visibility/redaction; sparsity/isolation/competition/drift observables | One fan-in sink/correlation path; no southbound runtime emission port; evaluator-only channel gap; drift-vs-prompted observability |
| Policy/ROE/targeting | External authority/constraint hooks only | Runtime enforces neither | External services; `Q13` route simulation/policy |
| Simulation/TA3 | Simulation I/O provider/mocks/validation harness; perturbation/evaluator-only channel not public APIs; ground truth provisionally `07`/open | Not Quay’s responsibility | External TA3 environment/ground truth; `conformance/dice` does not validate P2P bridge |
| PASO P2P/overlay/routing/discovery | Bridge single-peer coordination inbox/outbox with current limitations above | Not Quay’s responsibility | External PASO implementation (identity binding, routing, DTN, quarantine egress, payload budgets) |

## 8. P2P direct communication and topology edge cases

### 8.1 Local/direct communication

For local neighborhoods, direct single-peer messaging through PASO is the default:

- An agent sends coordination frames to explicitly known peers in its local sparse view; PASO routes them.
- Linkport’s bridge default resolver enforces single-peer resolution and rejects group/wildcard/broadcast scopes; contract `to_scope` is free-form, so a custom `PeerResolver` must fail closed.
- Payload provenance/confidence/visibility is asserted; peers update only local context and no shared global view is held. Transport peer identity must be bound to `from_adaptor` (or provenance stays marked unverified/rejected); current bridge does not perform that binding.
- Exactly one serialized drainer owns the coordination queue; concurrent drainers are unsafe, queues are unbounded, and composition/overlay must add backpressure. `PumpOutbound`/`ReceiveCoordinationMessages` currently drain all and requeue non-local messages without returning them.
- Inter-agent conversation mediation is inbound-only today — a Linkport limitation relative to DICE's adaptor mediation role; if a future scenario needs outbound mediated chat, that is an explicit new contract/bridge decision, not an assumption.
- Containment must gate egress: a contained/quarantined local adaptor must stop pumping coordination and stop/cancel in-flight work; current `Contain` does not do this by itself.

### 8.2 Partitioned neighborhoods (drones only see drones; land vehicles nearby on another network)

Direct local-only forwarding cannot connect two disconnected local networks without either:

1. **Multi-homed peers/gateways:** some nodes have interfaces into both networks and forward frames. The gateway is a PASO transport relay, not a planner or source of truth. It must still honor single-peer addressing, visibility, provenance, and trust/policy boundaries, and must not silently aggregate/broadcast. Relay hardening (compromised relay handling) is defense-in-depth synthesis because `Q53` narrows DICE attack models away from network infrastructure; policy-level routing around compromised/quarantined agents is anchored in `Q13` and remains external.
2. **Scoped relay/bridge nodes:** an authorized transport relay forwards messages between network segments using local forwarding tables/routes; routing state is local/partial, not a global registry. Store-forward queues handle DTN/disconnection; bounded expiry/staleness/retry/backoff/dedup/TTL are explicit.
3. **Coordination liaisons (ordinary peers, not masters):** a peer may act as a subteam coordinator/liaison because a coordination algorithm selects it or mission config assigns it (`Q98` self-selected subteams). If this emerges, it is a **coordination role**, not a master infrastructure node or central planner. It must not become a single point of truth or bypass local decisions; capability/role/authority remain explicit and auditable. `Q29`/`Q37`/`Q38` leave emergent/hybrid coordination open/boilerplate; hard-coding a central master in Linkport/Quay is rejected, while TA3 centralized-orchestrator baseline experiments (`§13`) and expected hybrid systems (`§15`) are valid settings.
4. **Satellite/airborne relay or courier:** for DDIL, an in-range satellite/UAV/vehicle can relay/store-forward messages between partitions without becoming a coordinator; it is a transport bridge under the same peer/visibility/trust boundaries.
5. **Overlay-internal topology construction:** PASO may exchange topology/routing info among peers internally (for example spanning-tree discovery) to scale; agent-visible coordination semantics remain explicit single-peer messages. Phase-1 all-pairs is realized by explicit per-peer sends; `Q72` remains the authoritative sparse assumption.

**Recommendation:** do **not** introduce “master nodes” or a global coordinator into Quay or Linkport. Keep routing/relay as an external PASO capability (multi-homed peers/gateways, scoped relays, store-forward, internal topology construction), and allow coordination liaisons only as ordinary peer roles chosen by external coordination logic. `LP-CON-001` anchors the peer-to-peer requirement for the plugged-in coordination component; preserve no-global-truth assumptions while allowing disconnected networks to communicate through authorized transports.

### 8.3 Edge cases to explicitly test later

- **Spoofed peer identity/provenance (blocking):** inbound frame claims `from_adaptor` equal to the local adaptor ID, or another peer identity; current bridge enqueues it without comparing `Frame.PeerID`, and the next `PumpOutbound` can echo it to a peer. Must reject local-ID spoof/unverified provenance, bind transport identity, and test echo/impersonation/amplification.
- **Queue drain/backpressure (blocking):** coordinator and bridge both attached to one unbounded `CoordinationPort`; concurrent drainers steal traffic; `PumpOutbound` requeues non-local messages and returns no messages; send failures requeue immediately/unbounded with `Retryable:false`. Test single serialized drainer, bounded queues, slow consumer, retry storms, and future inbox/outbox split.
- **Containment isolation (blocking):** contained/quarantined adaptor continues inference/memory/coordination egress and in-flight generation; current `Contain` blocks effectful services/live transitions only. Test “quarantine = no egress”, Quay stop/cancel, southbound propagation, and route exclusion around quarantined peers.
- **Partitioned capability reachability:** drone’s neighbor set contains only drones; land vehicles are behind another network. PASO must route via a multi-homed/relay peer or report unreachable; external coordination must degrade/adapt (request via relay, accept partial backup, continue local autonomy) rather than assume global availability (PASO never does global lookup).
- **Stale capability information:** a relay advertises a land vehicle that is gone/offline; current capability probes report configured hooks with constant evidence, not live state. Peers must verify via live probes/provenance/freshness and handle refusal/timeouts.
- **Partition healing:** delayed/duplicate/out-of-order messages after reconnection; message/task IDs exist, but there is no reply-to field, no idempotency key (`LP-REQ-024` service-only), and no bridge dedup/TTL. Idempotency/staleness/conflict/taint handling needed at coordination/overlay boundary.
- **Compromised relay/bridge:** relay security/provenance checks, fail-closed handling, audit/containment, and external trust/attachment policy. This is defense-in-depth synthesis (`Q53` narrows network-infrastructure attack scope); a relay must not become an implicit trusted authority or leak evaluator-only data. Policy-level route exclusion/re-route around compromised peers (`Q13`) is external.
- **Cross-domain/coalition boundary:** relay only across authorized network/security domains; classification/visibility and local policy decisions stay external and explicit.
- **Loop prevention/echo:** the bridge “never echoes” claim is only true when payload `from_adaptor != localAdaptorID`; spoofed local-ID inbound currently violates it. Required overlay/bridge properties: bind transport identity, reject local-ID claims when unverified, and add TTL/dedup/loop prevention in PASO (not core contract).
- **Excessive sparsity/isolation pathology:** stack `01` distinguishes acceptable sparsity from symptomatic isolation; DICE notes high single-agent submolts/depth-1 behavior as pathology. Observables must include interaction depth/isolation, not just message counts; `Q72` sparse remains authoritative but targets are notional.
- **Emergent competition/mechanism gaming:** scenarios 1–3 are cooperative; DICE treats emergent competition and blackbox newcomers gaming mechanisms as possible (`§07`; `Coverage Matrix`). Test non-cooperative peers, misleading capability claims, free-riding, and subteam competition; Q98 self-selected subteams are external.
- **Drift vs human-influenced behavior:** TA3 observables should distinguish autonomous drift from human-influenced/prompted behavior (`Coverage Matrix`); test telemetry/prompt attribution without leaking evaluator-only data.
- **No direct service-port route:** scenario 3 succeeds via coordination request/response; if a future requirement needs remote `Query`/`Observe`, add an explicit service-frame binding with visibility/authorization review rather than overloading coordination semantics. `ServiceProvider.Stream` is a collected slice, not incremental streaming; streaming needs a new surface.
- **Closed/shallow later:** same coordination/overlay/control path; Quay capability probes report no deep hooks (honest refusal/live state); control uses context/memory/proxy/UQ only; no false deep capability claims; profiles may be mixed per service port.

### 8.4 Status of topology support

| Topology capability | Current | Proposed / decision |
|---|---|---|
| Local direct single-peer coordination | Linkport P2P bridge default resolver/pump **current**; PASO transport external; payload-owned classification/no identity binding; single drainer required | PASO transport with identity binding and bounded queues; composition single-drainer demux |
| Broadcast/multicast/group send | **Not exposed by bridge** (default resolver rejects group/wildcard); contract `to_scope` is free-form, so custom resolver must fail closed; no contract-level rejection | Use explicit per-peer messages or external coordination subteam protocol; PASO may use internal multi-peer topology construction (e.g., spanning tree) separately |
| Discovery/neighbor/capability state | **None** in Linkport bridge; neighbor/reachability is PASO; capability-state exchange/fusion is coordination (`Q31`, `02`/`03`) | PASO neighbor/topology state + opaque capability payload transport; external coordination fusion |
| Transport identity ↔ payload provenance | **Not bound**; spoofed local-ID inbound can echo; payload provenance asserted/unverified | PASO overlay binding now or Linkport contract extension; reject/unverified marker |
| Coordination queue demux/backpressure | Drain-all unbounded queue; `PumpOutbound` requeues non-local and returns count/error; concurrent drainers unsafe; immediate unbounded requeue; bridge errors `Retryable:false` | Single serialized drainer/demux; bounded backpressure; consider Linkport inbox/outbox split/returned requeues |
| Multi-homed peers/gateways, scoped relay, store-forward | **None** coded; Linkport `LinkState.StoreForward`/`contact_window_ref`/`offline_capable` metadata current; immediate requeue not DTN | PASO design; bounded queues/retry/backoff/dedup/TTL/loop prevention; defense-in-depth relay security (`Q53` boundary) + external `Q13` route exclusion |
| Quarantine egress/route exclusion | `Contain` blocks effectful services/live transitions only; coordination egress ungated; in-flight not cancelled; no southbound propagation | “Quarantine = no egress” composition/PASO gate; Quay stop/cancel; external `Q13` route around quarantined peers |
| Message size/modalities/sparsity observability | Not implemented | PASO payload/channel budgets, modality-agnostic codec boundary, isolation/sparsity/competition/drift observables |
| Master node / central coordinator | No hard-coded master in Linkport/Quay; `LP-CON-001` anchors peer-to-peer requirement for plugged-in coordination component; `Q37`/`Q38` open; TA3 centralized-baseline/hybrid settings valid | Optional external coordination liaison only (`Q98`), locally scoped/auditable; not Linkport/Quay core |
| Direct P2P service-port calls | **Not supported**; `ServiceProvider.Stream` batched slice; `AgentBackend` synchronous | Future explicit service-frame route only if concretely required; separate streaming surface |
| Simulator/test interference | Linkport mocks/testkit/validation harness current; `conformance/dice` covers coordination plug/endpoint, not bridge | PASO deterministic network fault-injection simulator + scenario tests (partition/relay/spoof/containment/competition) |

See [`p2p-overlay-topology-and-dice-mapping.md`](p2p-overlay-topology-and-dice-mapping.md) for the full PASO overlay functionality requirements (`P2P-01`–`P2P-25`), DICE traceability, and responsibility mapping to DICE stack layers `00`–`09`.

## 9. Open architecture decisions

1. Define PASO’s addressing/routing model and how `peer://<id>` resolves across partitions without a global registry; decide separate repo/module vs external system service (separate repo/module recommended; avoid `linkport-paso`/`quay-paso` naming).
2. Decide how transport peer identity binds to `from_adaptor` provenance (`P2P-22`): PASO overlay now (recommended initially) vs Linkport contract/bridge extension; define unverified/taint state.
3. Resolve the single-drainer coordination constraint (`P2P-23`): composition convention vs Linkport inbox/outbox split or `PumpOutbound` returning requeued messages; define bounded queue/backpressure semantics.
4. Decide where quarantine egress gating (`P2P-24`) is enforced: composition/PASO convention vs Linkport containment latch/contract change; define Quay stop/cancel bridge.
5. Decide whether multi-homed peer relay is a first-class PASO role and its authorization/visibility/provenance rules; relay security remains defense-in-depth (`Q53` boundary) with `Q13` external route exclusion.
6. Decide request/reply correlation and idempotency convention for task/observation responses and partition healing (payload convention vs minimal contract extension; no reply-to/idempotency fields today).
7. Decide whether coordination liaisons/subteam coordinators (`Q98`) are purely external coordination-algorithm roles or need a minimal Linkport message convention; never a master node.
8. Decide if/when direct P2P service-port routing or incremental streaming is needed; default to coordination request/response and keep streaming separate until justified.
9. Define overlay-internal topology construction rules (e.g., spanning-tree exchanges) vs strict single-peer agent-visible semantics, plus sparsity-pathology thresholds/observables.
10. Define PASO DTN/queue policy: queue bounds, retention/expiry, retry/backoff, dedup/TTL, and partition-healing behavior.
11. Define simulation/test harness: deterministic network fault injection and scenario acceptance suite for scenarios 1–3 plus spoofing/containment/competition/drift cases.
12. Keep Linkport and Quay free of master nodes, global truth, coordination algorithms, capability fusion, and policy/ROE decisions; document the DICE local-adaptor vs Linkport-plugs packaging interpretation and the risk of omitted per-agent coordinator/controller components.

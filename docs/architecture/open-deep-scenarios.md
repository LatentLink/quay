---
title: Open/Deep Scenario Validation
status: draft
tags: [quay, architecture, scenarios, validation, dice]
---

# Open/Deep Scenario Validation

This note validates three open/deep inference-network scenarios from the Quay/Linkport runtime/agent perspective. Closed/shallow inference is out of scope for this pass; it reuses the same Linkport coordination/contract path without deep hooks, relying on honest capability refusal and proxy/UQ approaches instead.

**M6 offline validation note:** Quay conformance tests now exercise scenarios 1–3 end-to-end with Linkport endpoints, the Quay binding/runtime, mock engines, an in-memory mock PASO transport (explicit single-peer `peer://` sends plus DDIL store-forward queues), and deterministic authority/constraint/control/coordinator/simulation stubs. They cover open/deep + closed/shallow profiles, partitioned/reconnected capability reachability, containment/stop/cancel/egress, competition/gaming/rogue claims verified against public probes, prompt/perturbation provenance, context conflict/staleness/unverified diagnostics, effectful authority/constraint/mode/trust gates, and evaluator ground-truth separation. These stubs validate Quay/Linkport integration boundaries only; TA1/TA2/TA3 components, PASO transport/identity binding, route/egress policy, and live model validation remain external/open, and the evidence carries `certification_claim: none` (`LP-CON-004`).

Transport/overlay behavior, PASO requirements, and full P2P scenario status live in the PASO repo: [PASO transport scenario validation](https://github.com/LatentLink/paso/blob/main/docs/scenarios/transport-validation.md), [Linkport bridge integration](https://github.com/LatentLink/paso/blob/main/docs/architecture/linkport-bridge-integration.md), and [PASO requirements](https://github.com/LatentLink/paso/blob/main/docs/requirements/requirements.md). This note keeps only the Quay/Linkport handoff points needed by the scenarios.

## Scenario 1 — Satellite detects target and tasks 2 drones + a submarine

**Goal:** a satellite locally detects a target in country X and initiates sparse tasking for two drones and one submarine.

### Runtime/agent flow

1. **Detection and local context:** satellite observation enters its Linkport endpoint/local Quay session; open/deep inference/context yields target/location/confidence/freshness. Local control keeps the satellite in its role; deep hooks/UQ may inform confidence but are not global truth.
2. **Local coordination/planning:** satellite’s external coordination component (consuming `CoordinationPort`) builds task set with target location, time window, required capabilities, constraints, provenance/confidence. It selects peers from its local sparse capability/availability view (capability-state exchange/fusion is external coordination `Q31`; PASO provides neighbor/reachability state, not a global registry).
3. **Sparse outbound messages:** no broadcast; explicit single-peer coordination messages to `peer://drone-a`, `peer://drone-b`, and `peer://sub-1` (or subtask messages) with task ID/payload, asserted provenance, visibility, confidence. Single serialized coordination drainer pumps them; payload provenance is unverified until transport identity binding.
4. **Peer handling:** each receiver’s Linkport bridge validates schema/visibility and enqueues; local coordinator drains/validates/updates its local partial plan; local inference/control decides accept/role. Effectful deployment actions pass through Linkport authorization/constraint/mode gates and audit. Peers return explicit accept/refuse/status coordination messages (no reply-to/idempotency fields today; coordinator correlation/partition-healing convention needed); satellite updates its local projection, not a global truth.
5. **Degraded-link/submarine:** PASO owns store-forward/DTN/link reporting; Linkport `LinkState.StoreForward`/`contact_window_ref`/`offline_capable` metadata and Quay resource/link integration support the local side. Quay must expose accurate local resource/link constraints.

### Quay/Linkport ownership and status

| Requirement | Linkport | Quay / external | Status |
|---|---|---|---|
| Local target inference/context/role control | Endpoint/interaction/control queue/audit **current** (bounded queues) | Quay runtime + control **current** (M0–M6 + 2026-12-19 audit remediation) | Met for local runtime; external control policy remains external |
| Task decomposition/peer selection | `CoordinationPort` queue **current** | TA1 coordinator + capability-state exchange/fusion (`Q31`) **external/proposed**; PASO neighbor/reachability external | Gap in coordinator; PASO not capability fusion |
| Inbound coordination visibility/intake | Bridge decode/schema/visibility/evaluator-only refusal/local inbox **current**; identity binding/provenance is PASO/Linkport gap | Quay runtime **current**; peer local coordinator external/proposed; unverified/taint state required | Visibility and Quay met; provenance binding + peer coordinator missing |
| Submarine degraded/offline link behavior | `LinkState.StoreForward`/`contact_window_ref`/`offline_capable` + resource-time provider **current** | Quay resource/link integration **current**; PASO store-forward external | Partially met; PASO store-forward missing |
| Effectful deployment gates/audit | Authority/constraint/mode gate + audit **current** | External authority **external** (Mandate providers embedded); Quay execution **current** | Gate and runtime integration implemented; deployment actions remain external |
| Response/ack correlation | `message_id`/`task_id` **current**; no explicit reply-to field; no idempotency key (`LP-REQ-024` service-only) | Coordinator payload convention **proposed**; PASO dedup/TTL external | Needs reply-to/idempotency convention and partition-healing dedup; possible small schema extension |

## Scenario 2 — Drone requests backup: 1 land vehicle + 2 more drones

**Goal:** an outnumbered drone requests one land vehicle and two additional drones, and peers join the subtask.

### Runtime/agent flow

1. **Trigger/local signal:** drone’s local observation/inference detects being outnumbered/under attack; local controller raises uncertainty/risk/role telemetry (Linkport failure/uncertainty signal support current) and preserves role/context coherence. Scenarios must not assume purely cooperative peers; DICE includes emergent competition/mechanism-gaming by blackbox newcomers (`§07`; `Coverage Matrix`).
2. **Request construction:** local coordination derives reinforcement task: one land vehicle + two drones, location/urgency/time window/constraints/context.
3. **Sparse requests:** drone sends explicit single-peer coordination requests to peers in its local neighbor/capability state (e.g., `peer://land-3`, `peer://drone-c`, `peer://drone-d`) or a locally known subteam/liaison (`Q98` self-selected subteams as ordinary peer roles). No broadcast/central broker; explicit per-peer sends are the Phase-1 all-pairs realization and `Q72` remains the authoritative sparse assumption. Request includes capabilities, task/role needs, asserted provenance/confidence, and authority/constraint refs needed for later effectful movement/action.
4. **Peer assessment/acceptance:** receiving peers evaluate Linkport capability probes + Quay capability manifest/resource reports (modality, role, context, power/thermal/link, availability). Quay verifies declared-vs-effective probes; peers must handle offline/stale evidence. Each peer’s local coordination/control returns explicit accept/refuse/partial; accepted peers act only after their own Linkport authorization/constraint/mode gates. Quay maintains local sessions/context/control telemetry; mixed per-service profiles are allowed.
5. **Local adaptation/containment:** requesting drone fuses responses into local model/context with provenance/confidence; conflicting/late responses remain uncertain rather than forced into global truth. If a peer becomes compromised/rogue/link-broken, Linkport failure/containment signals and Quay containment/stop hooks isolate it; no silent fallback. Quay cancels in-flight work and exposes `EgressAllowed`; Linkport accepts label-only `rogue` and optional `ContainmentProvider` propagation, while “quarantine = no egress” for coordination egress remains a composition/PASO obligation. Route exclusion/re-route around a quarantined peer is external policy (`Q13`).

### Quay/Linkport ownership and status

| Requirement | Linkport | Quay / external | Status |
|---|---|---|---|
| Trigger uncertainty/failure/role signal | Failure signal/containment/telemetry **current**; label-only `rogue` | Quay/control observables **current** | Linkport and Quay current; external controller algorithm remains external |
| Sparse peer backup requests | Coordination queue + single-peer P2P bridge **current** | TA1 coordinator + capability-state exchange/fusion **external/proposed**; PASO routing external | Bridge single-peer met; discovery/coordinator missing |
| Capability/resource-based peer accept/refuse | Capability probe/manifest/response/events **current** | Quay runtime live capability/resource probing **current** | Linkport and Quay current; live latency/throughput and native context-window manifest fields remain open |
| Local context/role update | Memory/context/session APIs **current** (`SessionState` has timestamps/visibility/refs; `MemoryEntry` limited); `InteractionRequest` carries session/context | Quay context/KV/memory **current** (sessions, context assembly, KV/memory artifacts, snapshot/rollback/wipe) | Local runtime implemented; richer Linkport memory contract remains open |
| Effectful movement/action authorization | Authority/constraint/mode gates + audit **current** | External authority **external** (embedded Mandate providers); Quay engine **current** | Gate and runtime wiring implemented; deployment action execution remains external |
| Compromised/rogue peer containment | Failure/containment hooks + audit **current**; `Contain` blocks effectful services/live transitions only; label-only `rogue` signal; optional `ContainmentProvider` propagation | Quay containment/stop/cancel/egress gate **current**; composition/PASO coordination egress gating queued (C3); PASO route exclusion external | Containment/in-flight cancellation implemented; composition/PASO egress gate and route exclusion remain external/queued |

## Scenario 3 — Drone asks satellite for observation before deciding

**Goal:** a drone asks a satellite to observe a target location to improve its decision before acting.

### Runtime/agent flow

1. **Drone local decision:** local inference/control determines evidence is insufficient/stale; creates observation request (target location, time window, modality/resolution, confidence/freshness requirement, provenance).
2. **Coordination request to satellite:** drone sends explicit single-peer coordination message to a known satellite peer (`peer://sat-1`), not global service query or broadcast. Linkport P2P bridge carries coordination/inter-agent frames only, not service-port calls; `ServiceProvider.Stream` returns a collected slice, not incremental frames. Working path is coordination task request/response: satellite local coordinator invokes its own local observation service/sensor provider and returns result via coordination response.
3. **Satellite observation/return:** satellite local coordination/control validates request and checks local constraints/mode/visibility; local observation service captures observation with asserted provenance, timestamp/timebase, confidence, visibility, freshness. Observation may be closed/shallow/mock while inference is open/deep (profiles are per service port and may be mixed). Result returns via single-peer coordination response; no evaluator-only/ground-truth data crosses peer boundary (ground truth provisionally `07` per stack `09`; ownership open).
4. **Drone decision:** drone inserts result into local context with provenance/freshness/confidence (marked unverified until transport identity binding), possibly alongside conflicting local data; local inference/control re-evaluates; if uncertain/conflicting, emits uncertainty/conflict signal and may request more evidence or contain/fallback. Any effectful action passes Linkport authority/constraint/mode gates and audit; Quay performs inference/control, not action execution.

**Direct P2P service-port calls** (remote `Observe`/`Query` over the overlay) are a separate future capability requiring an explicit new service-frame/binding route and security/visibility review; not required for this scenario’s success path. Incremental streaming is a separate new surface; `ServiceProvider.Stream` is batched today.

### Quay/Linkport ownership and status

| Requirement | Linkport | Quay / external | Status |
|---|---|---|---|
| Drone evidence sufficiency decision | Agent interaction/control/audit **current** | Quay runtime **current**; external controller algorithm external/proposed | Local runtime implemented; controller algorithm external |
| Single-peer observation task request | Coordination queue/P2P bridge **current** (bounded queues + `SendOutbound`); single drainer required | Quay **current**; TA1 coordinator **external/proposed**; PASO routing external | Bridge single-peer met; overlay/TA1 coordinator missing |
| Satellite local observation invocation | Service query/observe/stream + simulation/observation providers **current**; `Stream` returns collected slice | Quay runtime/session/engine **current**; mixed per-service profiles | Linkport surface and Quay runtime current; incremental streaming remains a new surface |
| Result provenance/freshness/visibility | Contract fields/visibility/evaluator refusal/audit/telemetry **current**; no PeerID↔from_adaptor binding | Quay context/telemetry **current**; unverified/taint state; PASO identity binding external | Linkport fields and Quay current; identity binding gap |
| Local context update + decision re-evaluation | Memory/context/interaction APIs **current**; `InteractionRequest` carries session/context; `MemoryEntry` limited | Quay context/KV/memory **current** | Local runtime implemented; richer Linkport memory contract remains open |
| Direct remote service-port call over P2P | No service-frame route in current P2P bridge **gap/future**; `Stream` batched; `AgentBackend` synchronous | Not Quay’s responsibility | Deliberately deferred; coordination request/response path works; streaming separate |

## Quay-relevant scenario edge cases

- **Containment isolation:** Linkport `Contain` blocks effectful services/live transitions only; Quay runtime cancels in-flight work/streams and exposes `EgressAllowed`; Linkport optional `ContainmentProvider` propagates containment southbound. Test “quarantine = no egress” (composition/PASO), southbound propagation, and route exclusion around quarantined peers (external `Q13`).
- **Stale capability information:** `opendeep` reference probes report configured hook presence; Quay runtime verifies declared-vs-effective probes for its adapters; manifest lacks native context-size/latency/throughput/resource-class fields; peers must handle offline/stale peers.
- **Excessive sparsity/isolation pathology:** stack `01` distinguishes acceptable sparsity from symptomatic isolation; DICE notes high single-agent submolts/depth-1 behavior as pathology. Observables must include interaction depth/isolation, not just message counts; `Q72` sparse remains authoritative but targets are notional.
- **Emergent competition/mechanism gaming:** scenarios 1–3 are cooperative; DICE treats emergent competition and blackbox newcomers gaming mechanisms as possible (`§07`; `Coverage Matrix`). Test non-cooperative peers, misleading capability claims, free-riding, and subteam competition; `Q98` self-selected subteams are external.
- **Drift vs human-influenced behavior:** TA3 observables should distinguish autonomous drift from human-influenced/prompted behavior (`Coverage Matrix`); test telemetry/prompt attribution without leaking evaluator-only data.
- **No direct service-port route / streaming:** scenario 3 succeeds via coordination request/response; if a future requirement needs remote `Query`/`Observe`, add explicit service-frame binding with visibility/authorization review. `ServiceProvider.Stream` is a collected slice; `AgentBackend` is synchronous; token streaming needs a new surface.
- **Closed/shallow later:** same coordination/overlay/control path; Quay capability probes report no deep hooks (honest refusal/live state); control uses context/memory/proxy/UQ only; no false deep capability claims; profiles may be mixed per service port.
- **Deep-hook metadata/session handles:** `Logits`/`Activations` are flat payloads without shape/position/vocab/dtype metadata and lack session/turn handles (only `KVState`/`Steer` carry session); semantic entropy/UQ and per-agent isolation need richer typed surfaces.
- **Telemetry fan-in / evaluator-only channel:** `EventSink` is endpoint→sink and `AuditPort` is a northbound reader; Quay M4 implemented the one bounded fan-in `runtime/telemetry.Hub` with binding `EventSink` and optional external exporter (O0-09). Dedicated evaluator-only channel remains a gap; `conformance/dice` covers the coordination plug/endpoint, not the P2P bridge.
- **Inter-agent mediation and DICE adaptor boundary:** `MediateInterAgentMessage` is inbound-only/record/telemetry today (`Codec` has no `EncodeInterAgent`); outbound mediated conversation requires an explicit future contract/bridge decision. Per-agent coordinators/controllers compose through Linkport plugs in an adaptor bundle (deliberate packaging interpretation vs DICE's local adaptor).

Transport/topology edge cases (spoofed identity, queue drain/backpressure, partitioned capability reachability, partition healing, compromised relay, cross-domain/coalition boundary, loop prevention/echo) are documented in [PASO transport scenario validation](https://github.com/LatentLink/paso/blob/main/docs/scenarios/transport-validation.md).

## Related notes

- [Overview and composition](overview.md)
- [Scenario pipeline](scenario-pipeline.md)
- [Consensus and state boundaries](consensus-and-state-boundaries.md)
- [Runtime requirements](../requirements/runtime-requirements.md)
- [Engine requirements](../requirements/engine-requirements.md)
- [Current status](../planning/current-status.md)

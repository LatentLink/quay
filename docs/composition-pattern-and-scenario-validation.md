---
title: Quay/Linkport Composition Pattern and Scenario Validation
status: draft
date: 2026-12-18
tags: [quay, linkport, architecture, p2p, scenarios, dice]
---

# Quay/Linkport Composition Pattern and Scenario Validation

This document captures the composition/deployment pattern for Quay and Linkport and validates three open/deep inference-network scenarios against the current and proposed implementation. Closed/shallow inference is out of scope for this pass; it will reuse the same Linkport coordination/contract path without deep hooks, relying on honest capability refusal and proxy/UQ approaches instead.

Current vs proposed status labels:

- **Current** — exists in Linkport today (noting that Quay is still requirements-only).
- **Proposed** — defined in Quay’s requirements draft or this architecture, not yet implemented.
- **Gap** — no implementation or contract surface yet; needs a decision or new work.
- **External** — intentionally outside Linkport and Quay (P2P overlay, coordination/control algorithms, policy/authority, simulation/TA3, etc.).

## 1. Composition and deployment pattern

Linkport is an importable Go module, not a daemon or a mandated microservice architecture:

- `contract/`, `ports/`, `endpoint/`, `adapters/`, `domainprofiles/`, `conformance/` are importable packages.
- `cmd/linkport-conformance` and `cmd/linkport-simulation-demo` are thin composition-root binaries.
- Linkport has no built-in endpoint daemon, wire protocol, or transport; ADR-0003 keeps it library-first.
- **Quay depends on Linkport, never the reverse.** Quay provides a Linkport southbound binding (for example `quay/linkportadapter`) implementing `ports.AgentBackend`, `ports.CapabilityProber`, memory/resource/trust/event ports where Quay owns that data.
- During development, pin Linkport by tag/pseudo-version and use a local `go.work`/`replace` only for checkout convenience; do not commit a permanent local replace.

### Recommended deployment shape

```text
per-agent Linkport endpoint / adaptor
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
  containment, telemetry, control hooks
              │
       ┌──────┼─────────────┐
       ▼      ▼             ▼
  llama.cpp  vLLM/API   closed provider
```

Recommended default:

- **In-process by default** for development, tests, DICE simulation, and simple single-agent deployments.
- **Host-local Quay service** (optional daemon or local socket service) for shared model weights, GPU/CPU/VRAM/thermal accounting, multiple agent sessions, and crash isolation. This is not a network microservice and must not become a central planner or global truth.
- **Selective process/service boundaries** only where justified: external policy/authority, simulation/TA3, non-Go agents/engines, transport/overlay, or remote coordination components.
- **Not microservices by default**: one process per agent at 500→100K simulated agents is operationally wrong; network boundaries add latency and failure modes and risk recreating centralized services. Scale should come from many lightweight sessions/endpoints in worker processes plus host-local runtime sharing.

### Component ownership matrix

| Component | Owns | Must not own | Current / proposed |
|---|---|---|---|
| **Linkport contract/ports/core** | Semantic contract, schemas, northbound/driving and southbound/driven ports, endpoint gates/audit/lifecycle, plugs | Runtime/engine implementation, policy/ROE decisions, coordination/control algorithms, wire formats | **Current** (library; no endpoint daemon) |
| **Quay runtime/engine wrapper** | Model/session lifecycle, engine adapters, local context/KV/memory mechanics, resource/session isolation, control hooks, local telemetry, containment stop paths | Northbound contract, policy/authority decisions, consensus/planning, global truth | **Proposed** (requirements draft only) |
| **Coordination / TA1 algorithms** | Distributed planning/decomposition, consensus/fusion, capability-state discovery, mechanism interactions | Runtime/engine internals, global truth/central planner, Linkport core | **External** (not implemented) |
| **Local control / TA2 algorithms** | Role coherence/mission alignment control, interventions/fallback policy, guarantee-contract negotiation | Runtime session mechanics, engine execution, northbound contract | **External** (not implemented) |
| **P2P overlay/transport** | Peer identity/addressing, sparse discovery/neighbor state, routing/forwarding, store-forward, transport security | Coordination policy/consensus, service semantics, Linkport contract changes, Quay inference | **External** (bridge exists; overlay/routing not implemented) |
| **Policy/authority/constraints** | Authorization, ROE/constraint decisions, leases, human override/abort authority | Linkport gate implementation, Quay engine/runtime, domain targeting logic | **External** (adapters exist; services external) |
| **Simulation / TA3** | Scenarios, environment semantics, perturbation injection, metrics, ground truth | Agent inference/control implementation, Linkport core, Quay runtime | **External** (reference simulation/mock and validation harness exist in Linkport; TA3 environment external) |
| **Conformance harness** | Test suite/reporting over public ports and subjects | Runtime hosting, mission evaluation, endpoint internals | **Current** (Linkport packages + CLI) |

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
        │ control hooks           │ CoordinationPort (local inbox/outbox)
        ▼                         ▼
Quay control hooks        Linkport P2P bridge → external overlay transport
                                      │
                              single-peer frame
                                      ▼
                              peer Linkport endpoint → peer Quay/coordinator/controller
```

Invariants:

- No agent assumes a central planner, global registry, shared world model, or global truth.
- Outbound P2P coordination messages resolve to explicit single peers; no broadcast primitive.
- Coordination/consensus remains in external TA1 components, not Quay or Linkport core.
- Effectful actions (drone movement, submarine deployment, effector/sensor tasking that changes the world) traverse Linkport authorization/constraint/mode gates; Quay does not execute effects.
- Quay local sessions isolate KV/context/memory/credentials per agent; model weights may be shared read-only.
- Open/deep hooks (logits, activations, KV, steering) are optional, capability-probed levers; scenarios do not mandate a specific steering algorithm.

## 3. Scenario 1 — Satellite detects target and tasks 2 drones + a submarine

**Goal:** a satellite locally detects a target in country X and initiates sparse tasking for two drones and one submarine.

### Flow

1. **Detection and local context:** satellite observation enters its Linkport endpoint/local Quay session; open/deep inference/context yields target/location/confidence/freshness. Local control keeps the satellite in its role; deep hooks/UQ may inform confidence but are not global truth.
2. **Local coordination/planning:** satellite’s external coordination component (consuming `CoordinationPort`) builds task set with target location, time window, required capabilities, constraints, provenance/confidence. It selects peers from its local sparse capability/availability view (`Q31`), not a global registry.
3. **Sparse outbound messages:** no broadcast; satellite enqueues explicit single-peer coordination messages to `peer://drone-a`, `peer://drone-b`, and `peer://sub-1` (or separate subtask messages). Each has `from_adaptor`, single-peer `to_scope`, task ID/payload, provenance, visibility, confidence.
4. **P2P bridge/overlay:** `adapters/driving/p2p.PumpOutbound` drains only local-adaptor-owned messages, validates, resolves exactly one peer, encodes, and sends over injected `Transport`. The overlay routes/adds store-forward for the submarine’s degraded link.
5. **Peer handling:** each receiver’s P2P bridge validates and enqueues via `SendCoordinationMessage`; local coordination drains/validates/updates its local partial plan; local inference/control decides accept/role. Effectful deployment actions pass through Linkport authorization/constraint/mode gates and audit. Peers return explicit accept/refuse/status coordination messages; satellite updates its local projection, not a global truth.

### Component ownership and status

| Requirement | P2P overlay | Linkport | Quay / external | Status |
|---|---|---|---|---|
| Local target inference/context/role control | — | Endpoint/interaction/control queue/audit **current** | Quay runtime + L2/L5 control **proposed** | Partially met; Quay/control not implemented |
| Task decomposition/peer selection | Discovery/capability-state exchange **external/proposed** | `CoordinationPort` queue **current** | TA1 coordinator **external/proposed** | Gap in coordinator/overlay discovery |
| Single-peer task delivery (3 peers, no broadcast) | Transport/routing **external/proposed** | P2P bridge single-peer validation/outbound pump **current** | — | Bridge met; overlay transport/routing missing |
| Inbound coordination + provenance/visibility check | Frame transport **external** | Bridge decode/validate/evaluator-only refusal/local inbox **current** | Peer local coordinator/Quay **proposed** | Bridge met; coordinator/Quay missing |
| Submarine degraded/offline link behavior | Store-forward/link reporting **external/proposed** | LinkState/resource-time provider + descriptors **current** | Quay resource/link integration **proposed** | Partially met; overlay store-forward missing |
| Effectful deployment gates/audit | — | Authority/constraint/mode gate + audit **current** | External authority **external**; Quay execution **proposed** | Linkport gate current; integration with Quay/actions proposed |
| Response/ack correlation | Transport correlation **external** | `message_id`/`task_id` **current**; no explicit reply-to field | Coordinator payload convention **proposed** | Needs convention/possible small schema extension |

## 4. Scenario 2 — Drone requests backup: 1 land vehicle + 2 more drones

**Goal:** an outnumbered drone requests one land vehicle and two additional drones, and peers join the subtask.

### Flow

1. **Trigger/local signal:** drone’s local observation/inference detects being outnumbered/under attack; local controller raises uncertainty/risk/role telemetry (Linkport failure/uncertainty signal support current) and preserves role/context coherence.
2. **Request construction:** local coordination derives reinforcement task: one land vehicle + two drones, location/urgency/time window/constraints/context.
3. **Sparse requests:** drone sends explicit single-peer coordination requests to peers in its local neighbor/capability state (e.g., `peer://land-3`, `peer://drone-c`, `peer://drone-d`) or a locally known subteam/liaison. No broadcast/central broker. Request includes capabilities, task/role needs, provenance/confidence, and authority/constraint refs needed for later effectful movement/action.
4. **Peer assessment/acceptance:** receiving peers evaluate Linkport capability probes + Quay capability manifest/resource reports (modality, role, context, power/thermal/link, availability). Each peer’s local coordination/control returns explicit accept/refuse/partial; accepted peers act only after their own Linkport authorization/constraint/mode gates. Quay maintains local sessions/context/control telemetry.
5. **Local adaptation/containment:** requesting drone fuses responses into local model/context with provenance/confidence; conflicting/late responses remain uncertain rather than forced into global truth. If a peer becomes compromised/rogue/link-broken, Linkport failure/containment signals and Quay containment/stop hooks isolate it; no silent fallback.

### Component ownership and status

| Requirement | P2P overlay | Linkport | Quay / external | Status |
|---|---|---|---|---|
| Trigger uncertainty/failure/role signal | — | Failure signal/containment/telemetry **current** | Quay/control observables **proposed** | Linkport current; Quay/controller proposed |
| Sparse peer backup requests | Neighbor/capability discovery/routing **external/proposed** | Coordination queue + single-peer P2P bridge **current** | TA1 coordinator **external/proposed** | Bridge met; discovery/coordinator missing |
| Capability/resource-based peer accept/refuse | — | Capability probe/manifest/response/events **current** | Quay runtime capability/resource probing **proposed** | Linkport surface current; Quay implementation missing |
| Local context/role update | — | Memory/context/session APIs **current** | Quay context/KV/memory placement **proposed** | Partially met; richer memory gap |
| Effectful movement/action authorization | — | Authority/constraint/mode gates + audit **current** | External authority **external**; Quay engine **proposed** | Gate current; action binding proposed |
| Compromised/rogue peer containment | Link failure attribution **external** | Failure/containment hooks + audit **current**; rogue signal mapped to compromise+details | Quay containment/stop hook **proposed**; southbound propagation **gap** | Rogue gap; containment bridge gap |

## 5. Scenario 3 — Drone asks satellite for observation before deciding

**Goal:** a drone asks a satellite to observe a target location to improve its decision before acting.

### Flow

1. **Drone local decision:** local inference/control determines evidence is insufficient/stale; it creates observation request (target location, time window, modality/resolution, confidence/freshness requirement, provenance).
2. **Coordination request to satellite:** drone sends explicit single-peer coordination message to a known satellite peer (`peer://sat-1`), not a global service query or broadcast. **Current P2P bridge carries coordination/inter-agent frames only, not service-port `Query`/`Observe`/`Command` calls.** The working path is coordination task request/response: satellite local coordination invokes its own local observation service/sensor provider and returns result via coordination response.
3. **Satellite observation/return:** satellite local coordination/control validates request and checks local constraints/mode/visibility; local observation service/Quay/environment captures observation with provenance, timestamp/timebase, confidence, visibility, freshness. Result returns via single-peer coordination response; no evaluator-only/ground-truth data crosses peer boundary.
4. **Drone decision:** drone inserts result into local context with provenance/freshness/confidence, possibly alongside conflicting local data; local inference/control re-evaluates; if uncertain/conflicting, emits uncertainty/conflict signal and may request more evidence or contain/fallback. Any effectful action passes Linkport authority/constraint/mode gates and audit; Quay performs inference/control, not action execution.

**Direct P2P service-port calls** (remote `Observe`/`Query` over the overlay) are a separate future capability requiring an explicit new service-frame/binding route and security/visibility review; they are not required for this scenario’s success path.

### Component ownership and status

| Requirement | P2P overlay | Linkport | Quay / external | Status |
|---|---|---|---|---|
| Drone evidence sufficiency decision | — | Agent interaction/control/audit **current** | Quay/controller **proposed** | Partially met; Quay/controller missing |
| Single-peer observation task request | Routing/delivery **external/proposed** | Coordination queue/P2P bridge **current** | TA1 coordinator **external/proposed** | Bridge met; overlay/coordinator missing |
| Satellite local observation invocation | — | Service query/observe/stream + simulation/observation providers **current** | Quay runtime/session/engine **proposed** | Linkport service surface current; Quay/adapters proposed |
| Result provenance/freshness/visibility | Transport attribution **external** | Contract fields/visibility/evaluator refusal/audit/telemetry **current** | Quay context/telemetry **proposed** | Linkport current; Quay proposed |
| Local context update + decision re-evaluation | — | Memory/context/interaction APIs **current** | Quay context/KV/memory **proposed** | Partially met; richer memory/control gap |
| Direct remote service-port call over P2P | Would need service-frame routing **gap/future** | No service-frame route in current P2P bridge **gap** | Not Quay’s responsibility | Deliberately deferred; coordination request/response path works |

## 6. What these scenarios infer from the P2P overlay

The P2P overlay must provide, outside Linkport and Quay:

1. **Peer identity, addressing, and sparse neighbor/capability state** sufficient for local agents to choose peers; no central registry or global truth.
2. **Routing/forwarding and reliability** mapping `peer://<id>` to reachable peers, with store-forward/retry for DDIL and explicit link/failure reporting.
3. **Single-peer semantics only** — no hidden broadcast/all-peers API; multi-peer tasking is explicit per-peer messages (or an external coordination subtask protocol).
4. **Correlation/response convention** for task/request/reply/status (task/message IDs in payload or a small future schema extension if required).
5. **Provenance/visibility/conflict preservation** — preserve source/confidence/taint; refuse evaluator-only peer data; never treat received messages as global truth.
6. **Optional service-frame routing decision** — coordination request/response is sufficient for these scenarios; direct P2P service-port calls are future work, not assumed.

### P2P overlay status

| Capability | Current implementation | Needed |
|---|---|---|
| Coordination frame decode/validate/local inbox | Linkport `adapters/driving/p2p` **current** | — |
| Outbound local-owned coordination to exactly one peer | `PumpOutbound` / default `peer://<id>` resolver **current** | Overlay transport/routing implementation |
| Inter-agent mediation-only inbound | Current; no outbound inter-agent port/codec | Keep boundary; do not add unplanned outbound inter-agent route |
| Refuse broadcast/group/evaluator-only/malformed frames | Current structured errors/requeue **current** | Overlay must preserve single-peer/visibility rules |
| Peer discovery/topology/capability exchange | None in Linkport bridge; external **gap** | External overlay/coordination implementation |
| Store-forward/DTN/degraded-link retry | Only Linkport link-state/contract metadata **current**; transport behavior **gap** | External overlay implementation |
| Reply/correlation for task request/response | `message_id`/`task_id` available **partial**; no explicit reply-to field | Payload convention or small schema extension decision |
| Multi-network/relay/bridge routing | Not present **gap** | External overlay/gateway design (see §8) |
| Direct service-port calls over P2P | Not present **gap/future** | Only if a concrete use case justifies a service-frame binding |

## 7. Quay and Linkport status summary across scenarios

| Layer capability | Current Linkport | Proposed Quay/runtime | Remaining gap |
|---|---|---|---|
| Importable contract/ports/endpoint | Yes | Depends on Linkport | Version/tag and Quay binding package |
| Session/KV/context/memory isolation | Basic `MemoryStore` (key/value/provenance) | Rich session/context/KV/memory mechanics | API/port extension for timestamp/visibility/taint/query/rollback |
| Capability manifests/probes | Manifest/probe contract + open/closed reference adapters | Live model/engine/resource/session probes | Quay adapter implementation |
| Open/deep hooks | Concrete `opendeep` adapter exposes logits/activations/KV/steer; public ports only capability probes | Control-hook bridge/capability-gated hooks | Linkport public optional control-hook port or runtime-local bridge decision |
| Local control plug | `LocalControlPort` queue + endpoint authority/audit | Control-hook application + interventions | No concrete bridge/controller yet |
| Coordination plug | `CoordinationPort` queue + P2P bridge | Not Quay’s responsibility | Coordinator algorithm + discovery/overlay |
| Authorization/constraints/modes/audit | Implemented in endpoint core/adapters | Runtime must not override | Runtime action/tool bridge and mode-aware telemetry |
| Failure/containment | Signals, `Contain` latch, degraded/audit | Containment stop/quarantine hooks | Southbound containment/abort propagation gap; rogue signal gap |
| Telemetry/events | Event/audit contracts and endpoint capture | Runtime telemetry + visibility/redaction | One emission/correlation path; evaluator-only channel gap |
| Policy/ROE/targeting | External authority/constraint hooks only | Runtime enforces neither | External services |
| Simulation/TA3 | Simulation I/O provider/mocks/validation harness | Not Quay’s responsibility | External TA3 environment/ground truth |
| P2P overlay/routing/discovery | Bridge single-peer coordination inbox/outbox | Not Quay’s responsibility | External overlay implementation |

## 8. P2P direct communication and topology edge cases

### 8.1 Local/direct communication

For local neighborhoods, direct single-peer messaging is the default:

- An agent sends coordination frames to explicitly known peers in its local sparse view; overlay routes them.
- Linkport’s bridge enforces single-peer resolution and rejects group/broadcast scopes.
- Peers preserve provenance/confidence/visibility and update only local context; no shared global view.
- Inter-agent conversation mediation is inbound-only today; if a future scenario needs outbound mediated chat, that is an explicit new contract/bridge decision, not an assumption.

### 8.2 Partitioned neighborhoods (drones only see drones; land vehicles nearby on another network)

Direct local-only forwarding cannot connect two disconnected local networks without either:

1. **Multi-homed peers/gateways:** some nodes have interfaces into both networks and forward frames. The gateway is a transport/overlay relay, not a planner or source of truth. It must still honor single-peer addressing, visibility, provenance, and trust/policy boundaries, and must not silently aggregate/broadcast.
2. **Scoped relay/bridge nodes:** an authorized transport relay forwards messages between network segments using local forwarding tables/routes; routing state is local/partial, not a global registry. Store-forward queues handle DTN/disconnection; expired/stale messages are marked/dropped per policy.
3. **Coordination liaisons (ordinary peers, not masters):** a peer may act as a subteam coordinator/liaison because a coordination algorithm selects it or mission config assigns it. If this emerges, it is a **coordination role**, not a master infrastructure node or central planner. It must not become a single point of truth or bypass local decisions; capability/role/authority remain explicit and auditable. DICE `Q29`/`Q37`/`Q38` leave emergent/hybrid coordination open/boilerplate; do not hard-code a central master.
4. **Satellite/airborne relay or courier:** for DDIL, an in-range satellite/UAV/vehicle can relay/store-forward messages between partitions without becoming a coordinator; it is a transport bridge under the same peer/visibility/trust boundaries.

**Recommendation:** do **not** introduce “master nodes” or a global coordinator into Quay or Linkport. Keep routing/relay as an **external overlay capability** (multi-homed peers/gateways, scoped relays, store-forward), and allow coordination liaisons only as ordinary peer roles chosen by external coordination logic. This preserves DICE’s no-central-planner/no-global-truth assumptions while still allowing disconnected networks to communicate through authorized transports.

### 8.3 Edge cases to explicitly test later

- **No path to requested capability:** drone’s neighbor set contains only drones; land vehicles are behind another network. The overlay must either route via a multi-homed/relay peer or report unreachable; the coordination component must degrade/adapt (e.g., request via relay, accept partial backup, continue local autonomy) rather than assume global availability.
- **Stale capability information:** a relay advertises a land vehicle that is gone/offline; peers must verify via probes/provenance/freshness and handle refusal/timeouts.
- **Partition healing:** delayed/duplicate/out-of-order messages after reconnection; message/task IDs, idempotency, staleness, and conflict/taint handling needed at coordination/overlay boundary.
- **Compromised relay/bridge:** provenance/visibility checks, fail-closed handling, audit/containment, and external trust/attachment policy; a relay must not become an implicit trusted authority or leak evaluator-only data.
- **Cross-domain/coalition boundary:** relay only across authorized network/security domains; classification/visibility and local policy decisions stay external and explicit.
- **Loop prevention/echo:** Linkport bridge never echoes local-owned inbound frames; multi-hop relay needs TTL/dedup/loop prevention in the overlay, not in core contract.
- **No direct service-port route:** scenario 3 succeeds via coordination request/response; if a future requirement needs remote `Query`/`Observe`, add an explicit service-frame binding with visibility/authorization review rather than overloading coordination semantics.
- **Closed/shallow later:** same coordination/overlay/control path; Quay capability probes report no deep hooks; control uses context/memory/proxy/UQ only; no false deep capability claims.

### 8.4 Status of topology support

| Topology capability | Current | Proposed / decision |
|---|---|---|
| Local direct single-peer coordination | Linkport P2P bridge **current**; overlay transport external | Overlay implementation |
| Broadcast/multicast/group send | Deliberately **not supported** in bridge/contract | Use explicit per-peer messages or external coordination subteam protocol |
| Discovery/neighbor/capability state | **None** in Linkport bridge | External overlay + coordination capability-state exchange (`Q31`) |
| Multi-homed peers/gateways, scoped relay, store-forward | **None** coded | External overlay design; must preserve no-global-truth/visibility/single-peer constraints |
| Master node / central coordinator | **Rejected by DICE no-central-planner constraint** | Do not build; optional liaison/coordinator role only via external coordination algorithm, locally scoped/auditable |
| Direct P2P service-port calls | **Not supported** | Future explicit service-frame route only if concretely required |

See [`p2p-overlay-topology-and-dice-mapping.md`](p2p-overlay-topology-and-dice-mapping.md) for the full overlay functionality requirements (`P2P-01`–`P2P-20`), DICE traceability, and responsibility mapping to DICE stack layers `00`–`09`.

## 9. Open architecture decisions

1. Define the overlay’s addressing/routing model and how `peer://<id>` resolves across partitions without a global registry.
2. Decide whether multi-homed peer relay is a first-class overlay role and what its authorization/visibility/provenance rules are.
3. Decide request/reply correlation convention for task/observation responses (`payload` convention vs minimal contract extension).
4. Decide whether coordination liaisons/subteam coordinators are purely external coordination-algorithm roles or need a minimal Linkport representation.
5. Decide if/when direct P2P service-port routing is needed; default to coordination request/response until then.
6. Keep Linkport and Quay free of master nodes, global truth, coordination algorithms, and policy/ROE decisions.

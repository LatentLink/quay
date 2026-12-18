---
title: Overview and Composition
status: draft
tags: [quay, architecture, boundaries, composition, deployment]
---

# Overview and Composition

## 1. Terms and boundaries

- **Inference engine:** the low-level model execution component. It loads a specific model/runtime format and performs tokenization, forward/generation, optional deep-hook access, and model-specific device work. An engine adapter may also wrap a **non-neural/analytic reasoner** with no tokenization/KV/steering surface; capabilities must be declared honestly.
- **Runtime wrapper:** the local control/hosting layer around one or more engines. It owns model/runtime lifecycle, sessions, scheduling, resource accounting, context/KV budgeting, control hooks, failure/containment, telemetry, and the Linkport southbound binding.
- **Linkport local adaptor:** the contract boundary around one agent/endpoint. It owns northbound contract behavior, capability/access manifest and probes, authority/constraint/mode gates, audit, interaction, memory/context APIs, plugs, and simulation I/O ports. Linkport implements **plugs only**, not coordination/control algorithms or policy.
- **PASO (Partition-Aware Sparse Operation) P2P/overlay:** the external transport/overlay. It owns peer addressing/identity attribution, sparse neighbor/reachability and link state, routing/forwarding, multi-homed gateways/relays, store-forward/DTN, and deterministic network test transport. It is external to Linkport and Quay; avoid naming it `linkport-paso` or `quay-paso`. It must not own capability-state fusion, coordination/consensus, policy/ROE, trust assertions, simulation semantics, or Quay inference.
- **External components:** PASO P2P/overlay, coordination/consensus/planning algorithms, local-control algorithms, policy/ROE/authority decisions, simulation semantics/scenarios, and TA3 evaluation/ground truth.

**DICE local adaptor vs Linkport adaptor boundary (deliberate interpretation):** DICE `§03`/`§07` describe coordination and local control inside or tightly coupled to the per-agent local adaptor (stack `04`, primary in `Coverage Matrix`), while Linkport deliberately exposes coordination/control as plugs with algorithms external (`LP-REQ-006`/`007`/`017`). Quay/Linkport adopt the Linkport plugs contract: per-agent coordination/control components are composed alongside the Linkport endpoint (an adaptor bundle at the composition root), not moved into Linkport core. This is a deliberate packaging interpretation, not a responsibility change; the risk is that deployments could omit the coordinator/controller and leave plugs unused. Inter-agent mediation is inbound-only today (`LP-REQ-004`; `Codec` has no `EncodeInterAgent`), which is a Linkport limitation relative to DICE's adaptor mediation role; outbound mediated conversation requires an explicit future contract/bridge decision.

The runtime wrapper is **not** Linkport core and must not become the northbound contract. Linkport remains the contract and conformance boundary; the runtime is a separate implementation/product behind Linkport’s southbound provider ports (or a standalone local service adapted to those ports). Per `Q79`, DICE agent instances are provided by the TA3 T&E performer; a runtime wrapper wraps/serves agents and engines, it is not an agent-construction framework.

Per `Q76`, individual agent/model architecture and inter-agent communication constraints are **not directly coupled**; the runtime/engine boundary must stay independent of P2P/transport semantics.

## 2. Composition and deployment pattern

Linkport is an importable Go module, not a daemon or a mandated microservice architecture:

- `contract/`, `ports/`, `endpoint/`, `adapters/`, `domainprofiles/`, `conformance/` are importable Linkport packages.
- `cmd/linkport-conformance` and `cmd/linkport-simulation-demo` are thin Linkport composition-root binaries.
- Linkport has no built-in endpoint daemon, wire protocol, or transport; ADR-0003 keeps it library-first.
- **Quay depends on Linkport, never the reverse.** Quay provides a Linkport southbound binding as a **driving adapter** in `adapters/driving/linkport/` implementing `ports.AgentBackend`, `ports.CapabilityProber`, memory/resource/trust/event ports where Quay owns that data. Only this binding and Quay composition roots/tests import Linkport public packages; `engine/` and `runtime/` stay Linkport-independent.
- **Quay’s own codebase follows Ports and Adapters** ([Ports and Adapters Architecture](ports-and-adapters.md), [ADR-0001](decisions/ADR-0001-ports-and-adapters.md)): pure `engine/` contract/driven port, `runtime/` core hexagon, `adapters/driving/linkport/`, `adapters/driven/engine/*` (mock, llama.cpp, closed provider), separate `conformance/` hexagon (`conformance/harnessports/`), test-only `testkit/`, explicit `composition/` constructors and optional `cmd/quay/`, enforced by `tools/archtest/` and `.golangci.yml` depguard.
- During development, pin Linkport by tag/pseudo-version and use a local `go.work`/`replace` only for checkout convenience; do not commit a permanent local replace.
- **PASO is external to Linkport and Quay.** It owns transport/addressing/neighbor-reachability/routing/forwarding/store-forward/link telemetry and deterministic network test transport; avoid `linkport-paso`/`quay-paso` naming that implies it is part of either product.

### Recommended deployment shape

```text
per-agent Linkport endpoint / adaptor + composed TA1/TA2 peers through plugs
  contract + ports + endpoint + plugs + authority/control transport boundaries
              │
              │ southbound ports
              ▼
Quay Linkport binding (adapters/driving/linkport)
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
  adapters/driven/engine/{mock,llamacpp,closedprovider}
```

Recommended default:

- **In-process by default** for development, tests, DICE simulation, and simple single-agent deployments.
- **Host-local Quay service** (optional daemon or local socket service) for shared model weights, GPU/CPU/VRAM/thermal accounting, multiple agent sessions, and crash isolation. This is not a network microservice and must not become a central planner or global truth.
- **Selective process/service boundaries** only where justified: external policy/authority, simulation/TA3, non-Go agents/engines, PASO transport/overlay, or remote coordination components.
- **Not microservices by default**: one process per agent at 500→100K simulated agents is operationally wrong; network boundaries add latency and failure modes and risk recreating centralized services. Scale should come from many lightweight sessions/endpoints in worker processes plus host-local runtime sharing. Per-agent cost drivers also include event/audit retention limits and unbounded coordination/control queues, not only model weights.
- **Composition root owns registration:** the composition root (`composition/` or `cmd/quay/`, not the southbound binding or runtime) constructs/validates/registers the `CapabilityManifest`/`ProfileDeclaration` via Linkport `LifecyclePort` and registers Quay-backed service ports via `ServiceRegistryPort`; explicit constructors wire all providers/adapters and no hidden global singletons are used.

### Component ownership matrix

| Component | Owns | Must not own | Current / proposed |
|---|---|---|---|
| **Linkport contract/ports/core** | Semantic contract, schemas, northbound/driving and southbound/driven ports, endpoint gates/audit/lifecycle, plugs, single-peer P2P bridge semantics | Runtime/engine implementation, policy/ROE decisions, coordination/control algorithms, wire formats/transport/overlay | **Current** (library; no endpoint daemon) |
| **Quay runtime/engine wrapper** | Core runtime hexagon (`runtime/`): model/session lifecycle, local context/KV/memory mechanics, resource/session isolation, control hooks, local telemetry, containment stop/cancel paths; engine adapters behind pure `engine/` port (`adapters/driven/engine/*`) | Northbound contract, policy/authority decisions, consensus/planning, global truth, PASO routing; core imports no Linkport/vendor/adapters | **Current M1–M5:** `engine/`, `runtime/` (sessions/context/memory/KV/measurement/diagnostics/representation + control/containment/telemetry/security + scheduling/resources/recovery/repro/loadharness), mock + llama.cpp + closedprovider adapters, testkit/harness fake, Linkport binding, composition constructors, and M6 conformance/scenario validation |
| **Coordination / TA1 algorithms** | Distributed planning/decomposition, consensus/fusion, capability-state discovery/fusion (`Q31`), mechanism interactions, competition/gaming handling | Runtime/engine internals, global truth/central planner, Linkport core, PASO transport internals | **External** (not implemented) |
| **Local control / TA2 algorithms** | Role coherence/mission alignment control, interventions/fallback policy, guarantee-contract negotiation | Runtime session mechanics, engine execution, northbound contract | **External** (not implemented) |
| **PASO P2P/overlay (external)** | Peer identity/addressing/attribution, sparse neighbor/reachability/link state, topology construction, routing/forwarding, multi-homed gateways/relays, store-forward/DTN, transport security | Capability-state discovery/fusion/interpretation (`02`/`03`), coordination policy/consensus/planning, service semantics, Linkport contract changes, Quay inference, implicit broadcast | **External** (bridge exists; PASO overlay/routing not implemented) |
| **Policy/authority/constraints** | Authorization, ROE/constraint decisions, leases, human override/abort authority, route-around-compromised policy (`Q13`) | Linkport gate implementation, Quay engine/runtime, domain targeting logic | **External** (adapters exist; services external) |
| **Simulation / TA3** | Scenarios, environment semantics, perturbation injection, metrics, ground truth (provisionally `07` per stack `09`; ownership open) | Agent inference/control implementation, Linkport core, Quay runtime | **External** (reference simulation/mock and validation harness exist in Linkport; TA3 environment external) |
| **Conformance harness** | Test suite/reporting over public ports and subjects | Runtime hosting, mission evaluation, endpoint internals, P2P peer-delivery validation | **Current** (Linkport packages + CLI; `conformance/dice` covers coordination plug/endpoint, not bridge; M6 adds Quay separate `conformance/` hexagon with `conformance/harnessports/` for engine/runtime and `testkit.Host`) |

## Related notes

- [Ports and Adapters Architecture](ports-and-adapters.md)
- [ADR-0001: Ports and Adapters Architecture](decisions/ADR-0001-ports-and-adapters.md)
- [Engine and Runtime Interfaces](engine-and-runtime-interfaces.md)
- [Consensus and state boundaries](consensus-and-state-boundaries.md)
- [Scenario pipeline](scenario-pipeline.md)
- [Open/deep scenarios](open-deep-scenarios.md)
- [Interface requirements](../requirements/interface-requirements.md)
- [DICE alignment](../program/dice-alignment.md)
- [DICE coverage matrix](../program/dice-coverage-matrix.md)

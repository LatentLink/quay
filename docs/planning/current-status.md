---
title: Current Status
status: draft
tags: [quay, planning, status, linkport, gaps]
---

# Current Status

Quay and Linkport current-vs-proposed status across the open/deep scenarios. **Current** exists in Linkport today or Quay M1 (implementation milestone sequencing is in [ROADMAP.md](../../ROADMAP.md)); **Proposed** defined in Quay architecture/requirements, not implemented yet; **Gap** no implementation/contract surface yet. PASO overlay status lives in [PASO current status](https://github.com/LatentLink/paso/blob/main/docs/planning/current-status.md).

| Layer capability | Current Linkport | Proposed Quay/runtime | Remaining gap |
|---|---|---|---|
| Importable contract/ports/endpoint | Yes | Depends on Linkport | Version/tag; Quay driving binding package `adapters/driving/linkport/` |
| Quay package architecture / dependency enforcement | Ports and adapters pattern + depguard/archtest in Linkport | Quay ports-and-adapters layout (ADR-0001), `tools/archtest/`, depguard rules; **Current M1:** `engine/`, `runtime/`, `adapters/driven/engine/mock/`, `testkit/` implemented | M2–M6 packages (Linkport binding, composition, conformance, real adapters) pending |
| Quay runtime/engine seam | Linkport contract/ports only | **Current M1:** pure engine contract/driven port, runtime host/registry/lifecycle/probes/generation/effective config, mock reference adapter, testkit fakes; ADR-0002 | Session/KV/memory, full typed deep hooks, scheduling/resources, real adapters, Linkport binding, conformance pending |
| Session/KV/context/memory isolation | `InteractionRequest` carries session/context; `SessionState` has timestamps/visibility/refs; `MemoryEntry` = key/value/version/provenance | Rich session/context/KV/memory mechanics; adapter→engine session/context propagation | Memory API extension for timestamp/visibility/taint/query/rollback; engine adapters drop session/context metadata |
| Capability manifests/probes | Manifest/profile/probe contract (including `ProfileDeclaration`, probe↔manifest invariants) + open/closed reference adapters; current `opendeep` probes report configured hooks with constant evidence; `CapabilityManifest` lacks native context-window/token-throughput fields; `ServiceDescriptor` carries latency/freshness/validity/timebase/resources/link/telemetry/limitations/per-service profile | **Current M1:** runtime Probe declared-vs-effective/inferred evidence + closed/shallow deep refusal; descriptor/query capability model | Linkport binding/manifest registration (M2); measured latency/throughput + limitations mapping still open |
| Open/deep hooks | Concrete `opendeep` adapter exposes logits/activations/KV/steer; public ports only capability probes; flat payloads lack shape/position/vocab/dtype metadata; only KVState/Steer carry session | **M1 scaffold:** engine deep-hook request/metadata (shape/dtype/units/scale/session/turn) + optional provider + closed refusal; full typed hook payloads M3 | M3 full typed hooks; public optional control-hook port/bridge; per-service mixed profiles |
| Local control plug | `LocalControlPort` queue + endpoint authority/audit; unbounded queue | Control-hook application + interventions; single-drainer coordination demux | No concrete bridge/controller yet; queue bounds/backpressure |
| Coordination plug | `CoordinationPort` queue (drains all) + P2P bridge (payload-owned, requeues non-local, no PeerID binding, no reply-to/idempotency) | Not Quay’s responsibility | Coordinator algorithm + discovery/overlay; PASO identity binding; partition-healing correlation/dedup; single-drainer convention |
| Authorization/constraints/modes/audit | Implemented in endpoint core/adapters | Runtime must not override | Runtime action/tool bridge and mode-aware telemetry |
| Failure/containment | Signals, `Contain` latch (effectful services/live-mode transitions only), degraded/audit; coordination egress ungated; in-flight inference not cancelled; no southbound `AgentBackend` propagation; partial `TrustEvidence.quarantined` gate (`TRUST_UNVERIFIED`) for effectful commands with `identity_required` | Containment stop/cancel/quarantine hooks; “quarantine = no egress” composition gate | Southbound containment/abort propagation gap beyond partial trust-evidence gate; rogue signal gap; egress gate/in-flight cancel gap; route-around-compromised external policy |
| Telemetry/events | Event/audit contracts; `EventSink` endpoint→sink; `AuditPort` northbound reader; endpoint captures events/audit with retention limit; `conformance/dice` nine observables cover plug/endpoint | Runtime telemetry + visibility/redaction; sparsity/isolation/competition/drift observables | One fan-in sink/correlation path; no southbound runtime emission port; evaluator-only channel gap; drift-vs-prompted observability |
| Policy/ROE/targeting | External authority/constraint hooks only | Runtime enforces neither | External services; `Q13` route simulation/policy |
| Simulation/TA3 | Simulation I/O provider/mocks/validation harness; perturbation/evaluator-only channel not public APIs; ground truth provisionally `07`/open | Not Quay’s responsibility | External TA3 environment/ground truth; `conformance/dice` does not validate P2P bridge |
| PASO P2P/overlay/routing/discovery | Bridge single-peer coordination inbox/outbox with current limitations; see PASO docs | Not Quay’s responsibility | External PASO implementation (identity binding, routing, DTN, quarantine egress, payload budgets) |

## Related notes

- [Ports and adapters architecture](../architecture/ports-and-adapters.md)
- [Open/deep scenarios](../architecture/open-deep-scenarios.md)
- [Linkport mapping and gaps](../reference/linkport-mapping.md)
- [Open questions and decisions](open-questions.md)
- [Verification evidence](evidence.md)
- [Roadmap](../../ROADMAP.md)
- [PASO current status](https://github.com/LatentLink/paso/blob/main/docs/planning/current-status.md)

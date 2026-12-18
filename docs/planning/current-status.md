---
title: Current Status
status: draft
tags: [quay, planning, status, linkport, gaps]
---

# Current Status

Quay and Linkport current-vs-proposed status across the open/deep scenarios. **Current** exists in Linkport today or Quay M1/M2/M3 (implementation milestone sequencing is in [ROADMAP.md](../../ROADMAP.md)); **Proposed** defined in Quay architecture/requirements, not implemented yet; **Gap** no implementation/contract surface yet. PASO overlay status lives in [PASO current status](https://github.com/LatentLink/paso/blob/main/docs/planning/current-status.md).

| Layer capability | Current Linkport | Proposed Quay/runtime | Remaining gap |
|---|---|---|---|
| Importable contract/ports/endpoint | Yes | Depends on Linkport; **M2:** pinned pseudo-version, `adapters/driving/linkport/` binding and `composition/` constructors implemented | Version/tag maintenance; optional `cmd/quay/` deferred |
| Quay package architecture / dependency enforcement | Ports and adapters pattern + depguard/archtest in Linkport | Quay ports-and-adapters layout (ADR-0001), `tools/archtest/`, depguard rules; **Current M1/M2:** `engine/`, `runtime/`, `adapters/driven/engine/mock/`, `adapters/driving/linkport/`, `composition/`, `testkit/` implemented | M3–M6 packages (memory/hooks, control/telemetry, scheduling, real adapters, conformance) pending |
| Quay runtime/engine seam | Linkport contract/ports only | **Current M1:** pure engine contract/driven port, runtime host/registry/lifecycle/probes/generation/effective config, mock reference adapter, testkit fakes; ADR-0002. **M2:** driving binding for agent interaction, capability probes, resource/link/time and trust providers, plus explicit composition constructors | Session/KV/memory, full typed deep hooks, scheduling/resources, real adapters, conformance pending |
| Session/KV/context/memory isolation | `InteractionRequest` carries session/context; `SessionState` has timestamps/visibility/refs; `MemoryEntry` = key/value/version/provenance | **Current M3:** scoped runtime sessions; context assembly/budgeting/truncation/compaction; memory/observation/evidence/shared-plan/representation artifacts with metadata/versioning/invalidation/snapshot/rollback/quarantine/wipe; KV handles + on-disk checkpoints with retention/wipe/quarantine/reconstruct; Linkport `MemoryStore` binding wired by default; no global truth | Linkport memory metadata/query contract extension remains open; credentials/secret boundary and containment remain M4; stable snapshot wire format/encryption open |
| Capability manifests/probes | Manifest/profile/probe contract (including `ProfileDeclaration`, probe↔manifest invariants) + open/closed reference adapters; current `opendeep` probes report configured hooks with constant evidence; `CapabilityManifest` lacks native context-window/token-throughput fields; `ServiceDescriptor` carries latency/freshness/validity/timebase/resources/link/telemetry/limitations/per-service profile | **Current M1:** runtime Probe declared-vs-effective/inferred evidence + closed/shallow deep refusal. **M2:** binding probe mapping; composition derives/validates manifest + profile and verifies live probes; configured trust/resource/link/time evidence | Measured latency/throughput + optional manifest extension still open |
| Open/deep hooks | Concrete `opendeep` adapter exposes logits/activations/KV/steer; public ports only capability probes; flat payloads lack shape/position/vocab/dtype metadata; only KVState/Steer carry session | **Current M3:** typed inspect/restore/apply operations, input values, embeddings/multimodal hook kinds, shape/position/vocab/dtype/units/scale validation (log-prob vs probability), session/KV handle isolation, proxy/representation/other-agent artifacts with provenance/confidence/validation, closed/shallow refusal | Optional Linkport public hook port extension and per-service mixed-profile deep hooks remain open; no cross-model transfer guarantee |
| Local control plug | `LocalControlPort` queue + endpoint authority/audit; unbounded queue | Control-hook application + interventions; single-drainer coordination demux | No concrete bridge/controller yet; queue bounds/backpressure |
| Coordination plug | `CoordinationPort` queue (drains all) + P2P bridge (payload-owned, requeues non-local, no PeerID binding, no reply-to/idempotency) | Not Quay’s responsibility | Coordinator algorithm + discovery/overlay; PASO identity binding; partition-healing correlation/dedup; single-drainer convention |
| Authorization/constraints/modes/audit | Implemented in endpoint core/adapters | Runtime must not override | Runtime action/tool bridge and mode-aware telemetry |
| Failure/containment | Signals, `Contain` latch (effectful services/live-mode transitions only), degraded/audit; coordination egress ungated; in-flight inference not cancelled; no southbound `AgentBackend` propagation; partial `TrustEvidence.quarantined` gate (`TRUST_UNVERIFIED`) for effectful commands with `identity_required` | Containment stop/cancel/quarantine hooks; “quarantine = no egress” composition gate | Southbound containment/abort propagation gap beyond partial trust-evidence gate; rogue signal gap; egress gate/in-flight cancel gap; route-around-compromised external policy |
| Telemetry/events | Event/audit contracts; `EventSink` endpoint→sink; `AuditPort` northbound reader; endpoint captures events/audit with retention limit; `conformance/dice` nine observables cover plug/endpoint | **Current M3:** per-session/per-turn inference-step and turn counters with explicit timebase/outcomes (turn count is proxy, not DICE role-coherence length); context consistency diagnostics (stale/conflicting/incomplete/tainted/unauthorized raw signals, no values/global truth) | M4 one fan-in sink/correlation path, event emission/audit wiring, evaluator-only channel gap, drift-vs-prompted observability |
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

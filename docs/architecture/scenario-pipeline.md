---
title: Scenario Pipeline
status: draft
tags: [quay, architecture, scenarios, pipeline, linkport]
---

# Scenario Pipeline

This is the shared open/deep pipeline for each agent in the Quay/Linkport composition. Transport details and overlay behavior are owned by PASO and Linkport; see [PASO transport scenario validation](https://github.com/LatentLink/paso/blob/main/docs/scenarios/transport-validation.md) and [Linkport bridge integration](https://github.com/LatentLink/paso/blob/main/docs/architecture/linkport-bridge-integration.md).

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

## Coordination plug demultiplex (integration constraint)

`CoordinationPort` is one unbounded local queue. `ReceiveCoordinationMessages` drains the entire queue; `PumpOutbound` drains all, forwards messages whose payload `from_adaptor == LocalAdaptorID`, requeues non-local messages, and returns only `(count, error)`. Exactly **one serialized drainer loop** must own the queue: pump outbound local-owned messages → hand non-local/inbound messages to the coordinator → coordinator enqueues new outbound. Concurrent drainers steal each other's traffic; neither the plug nor the bridge bounds the queue, so composition must add backpressure. Linkport also provides a per-message egress-gated `Bridge.SendOutbound` helper for composition roots that own the drain loop. A future Linkport inbox/outbox split or `PumpOutbound` returning requeued messages would remove this constraint. See [Linkport bridge integration](https://github.com/LatentLink/paso/blob/main/docs/architecture/linkport-bridge-integration.md) for current bridge limitations (payload-owned provenance, containment egress, identity binding, etc.).

## Invariants

- No agent assumes a hard-coded central planner, global registry, shared world model, or global truth. `LP-CON-001` anchors the peer-to-peer requirement for the plugged-in coordination component; `Q37`/`Q38` remain open, and TA3 centralized-orchestrator baseline experiments and `§15` hybrid final systems are valid experiment/deployment settings without requiring master nodes in Linkport/Quay.
- Outbound agent-visible coordination messages resolve to explicit single peers; no broadcast primitive is exposed by Linkport or agent semantics. Contract `to_scope` is free-form and single-peer enforcement is bridge/resolver-local (default resolver requires one `peer://` ID; custom resolvers must fail closed). Phase-1 all-pairs baseline uses explicit per-peer sends; `Q72` remains the authoritative sparse assumption. Overlay-internal topology exchanges are a PASO concern.
- Coordination/consensus and capability-state discovery/fusion remain external TA1 components, not Quay or Linkport core; PASO transports/caches capability/availability summaries as opaque provenance-labeled payloads without interpreting them as truth.
- DICE local-adaptor boundary: per-agent coordination/control components attach through Linkport plugs in an adaptor bundle; inter-agent mediation is inbound-only today (a Linkport limitation; outbound mediation needs an explicit future decision).
- Effectful actions (drone movement, submarine deployment, effector/sensor tasking that changes the world) traverse Linkport authorization/constraint/mode gates; Quay does not execute effects.
- Quay local sessions isolate KV/context/memory/credentials per agent; model weights may be shared read-only. Access profiles apply per service port and may be mixed on one endpoint (for example open/deep inference with closed/shallow observation).
- Open/deep hooks (logits, activations, KV, steering) are optional, live-probed levers; scenarios do not mandate a specific steering algorithm. Current `opendeep` probes report configured hook presence with constant evidence, and hook payloads lack shape/position/vocab/dtype metadata and session handles on all hooks — Quay/Linkport need live probes and richer typed metadata.
- Peer payload provenance is **asserted/unverified** until transport peer identity is bound to `from_adaptor`: the current bridge does not compare `Frame.PeerID` with `message.FromAdaptor`, and a spoofed inbound claiming the local adaptor ID can be echoed by the next pump. PASO/contract binding and an explicit unverified/taint state are required.
- **Quarantine = no egress:** Linkport `Contain` blocks effectful service operations and live-mode transitions only; it does not stop inference, memory I/O, or coordination egress, and does not cancel in-flight southbound calls. Composition/overlay must gate outbound pumping on contained/quarantined state; Quay must implement stop/cancel/session quarantine; route exclusion/reroute around quarantined peers is external policy (`Q13`).
- Telemetry: `EventSink` is called by the endpoint (endpoint→sink), and `AuditPort` is a northbound reader, not an emission sink; there is no southbound runtime-telemetry emission port for Quay today. Decide one fan-in sink/correlation path.

## Related notes

- [Overview and composition](overview.md)
- [Open/deep scenarios](open-deep-scenarios.md)
- [Runtime requirements](../requirements/runtime-requirements.md)
- [Engine requirements](../requirements/engine-requirements.md)
- [PASO architecture and topology](https://github.com/LatentLink/paso/blob/main/docs/architecture/topology-and-boundaries.md)

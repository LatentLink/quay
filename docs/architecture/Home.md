---
title: Architecture
status: active
tags: [quay, architecture, home]
---

# Architecture

Quay runtime/engine boundaries, composition with Linkport, state/coordination boundaries, and open/deep scenario validation. Part of the [Quay documentation](../Home.md).

## Contents

- [Ports and Adapters Architecture](ports-and-adapters.md) — Quay’s hexagon, package layout, dependency rules, driving/driven adapters, conformance/testkit separation, enforcement
- [ADR-0001: Ports and Adapters Architecture](decisions/ADR-0001-ports-and-adapters.md) — decision record for package layout and dependency rules
- [ADR-0002: Engine/Runtime Go Boundary and Contract Conventions](decisions/ADR-0002-engine-runtime-boundary.md) — exact Go driven port, runtime facade signatures, lifecycle/concurrency/error conventions
- [ADR-0003: Reference Engine Adapter Constraints](decisions/ADR-0003-engine-adapter-constraints.md) — llama.cpp/closed provider reference boundaries, egress/minimal-env/cache isolation and test constraints
- [ADR-0004: Post-M6 Assurance, Containment, Context, and Contract Semantics](decisions/ADR-0004-post-m6-assurance-semantics.md) — H0 decisions for control outcomes, containment scope/reversibility, context, cache receipt, unknown resources, visibility, trust/lifecycle, shared host, `cmd/quay`, Linkport H4 amendments
- [Usage Examples — Post-M6 Features](usage-examples.md) — practical CLI/API examples for `cmd/quay`, shared host, scope containment, atomic context generation, `AgentSession`, scoped trust, lifecycle/quota recovery, cache/resource behavior, deadlines/telemetry/conformance gates
- [Overview and composition](overview.md) — terms/boundaries, DICE local-adaptor vs Linkport plugs, composition/deployment shape, ownership matrix, deployment defaults
- [Engine and Runtime Interfaces](engine-and-runtime-interfaces.md) — Linkport southbound binding, Quay-owned engine adapter contract, deep hooks, control/guarantee, telemetry, simulation/authority boundaries, conformance
- [Consensus and state boundaries](consensus-and-state-boundaries.md) — consensus ownership, capability-state discovery, no authoritative global team-view memory
- [Scenario pipeline](scenario-pipeline.md) — shared open/deep pipeline, coordination plug demultiplex, Quay/Linkport invariants
- [Open/deep scenarios](open-deep-scenarios.md) — scenarios 1–3 from the Quay/Linkport perspective, ownership/status, Quay-relevant edge cases

## Related

- [Runtime requirements](../requirements/runtime-requirements.md)
- [Engine requirements](../requirements/engine-requirements.md)
- [PASO scenario validation](https://github.com/LatentLink/paso/blob/main/docs/scenarios/transport-validation.md)
- [Edge Device Composition — Single Binary, Config Manifests, and Hugging Face Models](edge-device-composition.md) — how a drone/laptop/submarine node connects via one entrypoint/config, core `cmd/*` ownership, provider modes, node manifest, and Hugging Face/Drydock model path

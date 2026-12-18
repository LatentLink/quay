---
title: Quay Documentation
status: active
tags: [quay, home, runtime, engine]
---

# Quay Documentation

Quay is a DICE-aligned local inference runtime and engine wrapper for Linkport adaptors. It implements runtime/engine concerns behind Linkport’s southbound provider ports; Linkport remains the contract and conformance harness, and PASO (Partition-Aware Sparse Operation) owns the external P2P/overlay.

## Documentation areas

| Area | Purpose | Start here |
|---|---|---|
| **Architecture** | Ports/adapters layout and dependency rules, boundaries, composition/deployment, consensus/state boundaries, scenario pipeline, open/deep scenario validation | [Architecture Home](architecture/Home.md) |
| **Requirements** | Canonical runtime (`RT-*`), engine (`ENG-*`), and interface (`IF-*`) requirements | [Requirements Home](requirements/Home.md) |
| **Program** | DICE properties/alignment, DICE coverage matrix, and source index | [Program Home](program/Home.md) |
| **Reference** | Linkport southbound mapping/gaps, battlefield/transition constraints, and Ollama pattern exploration | [Reference Home](reference/Home.md) |
| **Planning** | Architecture options, current status, open questions/decisions, and verification evidence | [Planning Home](planning/Home.md) |

Canonical roadmap and active task queue: [ROADMAP.md](../ROADMAP.md) and [TASKS.md](../TASKS.md). Post-M6 audit remediation is tracked in [ROADMAP-POST-M6.md](../ROADMAP-POST-M6.md), [Audit Traceability](planning/audit-traceability.md), and [Linkport Northbound Impact](planning/linkport-northbound-impact.md). For practical examples of the new CLI/APIs and operational behavior, see [Usage Examples — Post-M6 Features](architecture/usage-examples.md).

## Recommended paths

- **Runtime implementer:** [Architecture Home](architecture/Home.md) → [Ports and Adapters Architecture](architecture/ports-and-adapters.md) → [Overview and composition](architecture/overview.md) → [Engine and Runtime Interfaces](architecture/engine-and-runtime-interfaces.md) → [Runtime requirements](requirements/runtime-requirements.md) → [Linkport mapping](reference/linkport-mapping.md).
- **Engine adapter implementer:** [Engine requirements](requirements/engine-requirements.md) → [Interface requirements](requirements/interface-requirements.md) → [Engine and Runtime Interfaces](architecture/engine-and-runtime-interfaces.md) → [Linkport mapping](reference/linkport-mapping.md).
- **Architect / evaluator:** [DICE alignment](program/dice-alignment.md) → [DICE coverage matrix](program/dice-coverage-matrix.md) → [Scenario pipeline](architecture/scenario-pipeline.md) → [Open/deep scenarios](architecture/open-deep-scenarios.md) → [Roadmap](../ROADMAP.md).

## Status labels

- **Current** — exists in Linkport today or Quay M1–M6 (`engine/`, `runtime/` + session/context/memory/KV/measurement/diagnostics/representation/control/containment/telemetry/security/scheduler/resources/recovery/repro/loadharness subpackages, mock + llama.cpp + closedprovider adapters, testkit/harness fake, Linkport binding, composition constructors, typed deep hooks, control/telemetry/containment/trust boundaries, scheduling/resources/recovery/reproducibility diagnostics, offline conformance/scenario/hardening suite).
- **Proposed** — defined in Quay’s requirements/architecture, not implemented yet (external TA1/TA2/TA3/PASO components, live llama.cpp validation, dedicated evaluator-only channel, trust/attestation, and Linkport contract extensions remain open/external).
- **Gap** — no implementation or contract surface yet; needs a decision or new work.
- **External** — intentionally outside Linkport and Quay: PASO P2P/overlay, coordination/control algorithms, policy/authority, simulation/TA3, etc.

## Related products

- Linkport (contract/ports/endpoint/conformance): <https://github.com/LatentLink/linkport>
- PASO (external Partition-Aware Sparse Operation P2P/overlay): <https://github.com/LatentLink/paso>
- Upstream DICE context: <https://github.com/LatentLink/latentlink-dice>

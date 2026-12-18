---
title: Open Questions and Decisions
status: draft
tags: [quay, planning, decisions, open-questions]
---

# Open Questions and Decisions

Unresolved runtime, engine, Linkport-binding, and boundary questions for Quay. P2P/PASO overlay decisions (identity binding, coordination drain/backpressure, egress gate location, DTN, correlation/idempotency, liaison roles, topology construction, simulation harness) are tracked in [PASO open decisions](https://github.com/LatentLink/paso/blob/main/docs/planning/open-decisions.md).

1. Is the runtime a separate repository/product with an optional embedded library, or a per-agent library first? (Recommendation: standalone host-local runtime service with reusable embedded core.)
2. What is the first engine target and hardware envelope: llama.cpp/CPU/GPU, vLLM/OpenAI-compatible, closed API, mock only?
3. Do we extend Linkport public ports for streaming/control/guarantee contracts, or keep them runtime-local first and add minimal optional ports after validating DICE use cases?
4. Who owns hierarchical memory/context policy vs physical KV/context storage: runtime, separate memory module, or controller? (Recommendation: runtime owns physical context/KV/session mechanics; control/memory strategy is pluggable/separate.)
5. What are the canonical guarantee-contract fields exchanged between runtime/controller/coordination?
6. What is the deployment/isolation model for multiple agents per host (process-per-engine, worker pools, cgroups/containers, GPU partitioning)?
7. What retention/encryption/audit requirements apply to local session/memory snapshots on edge devices?
8. How is deterministic/replayable execution handled across heterogeneous hardware and nondeterministic GPU kernels?
9. Validate candidate control levers (steering/hierarchical memory/UQ/semantic entropy) under continuous multi-turn interaction, not just single-request prompts.
10. Track fixed-model (`Q95`) vs fine-tuning (`Q24`/`Q25`) tension; confirm whether training/adaptation is out of scope for this runtime product.
11. Confirm the DICE local-adaptor vs Linkport plugs interpretation: keep coordination/local-control algorithms composed alongside the endpoint through plugs (recommended), and document the risk of deployments omitting them; decide whether outbound inter-agent mediation needs a future contract/bridge route.
12. Decide the Quay stop/cancel/session quarantine bridge for containment and its handoff to PASO’s “quarantine = no egress” gate and external route-exclusion policy (`Q13`); current Linkport `Contain` blocks effectful services/live transitions only, does not cancel in-flight work, and does not propagate southbound.
13. Decide whether deep hooks/streaming need a public optional Linkport port with shape/position/vocab/dtype metadata and session/turn handles; decide whether live capability-probe evidence and manifest performance/resource-class fields (`LP-REQ-003` gap) require a contract extension.
14. Decide the single telemetry fan-in sink/correlation path and whether Quay needs a southbound runtime-telemetry emission port; decide whether a dedicated evaluator-only channel is required (ground-truth ownership provisionally `07`, open).
15. Decide coordinator/controller composition packaging inside the per-agent adaptor bundle (plug attachment, single serialized coordination drainer, bounded queues/backpressure) without moving algorithms into Linkport/Quay core.

## Related notes

- [Current status](current-status.md)
- [Architecture options](architecture-options.md)
- [Requirements](../requirements/runtime-requirements.md)
- [Engine requirements](../requirements/engine-requirements.md)
- [PASO open decisions](https://github.com/LatentLink/paso/blob/main/docs/planning/open-decisions.md)

---
title: Open Questions and Decisions
status: draft
tags: [quay, planning, decisions, open-questions]
---

# Open Questions and Decisions

Unresolved runtime, engine, Linkport-binding, and boundary questions for Quay. Gate-blocking questions are summarized in [ROADMAP.md](../../ROADMAP.md); this is the full register. P2P/PASO overlay decisions (identity binding, coordination drain/backpressure, egress gate location, DTN, correlation/idempotency, liaison roles, topology construction, simulation harness) are tracked in [PASO open decisions](https://github.com/LatentLink/paso/blob/main/docs/planning/open-decisions.md).

1. **Decided direction (M2/M5 details remain):** standalone host-local runtime service with reusable embedded core; remaining decision is host-local service/IPC security and deployment details vs per-agent embedded-only deployments.
2. **Partially decided:** reference targets are mock engine, llama.cpp adapter, and closed/shallow provider adapter; remaining decision is concrete hardware/device envelope and whether additional vLLM/OpenAI-compatible adapters are needed.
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
13. Decide whether deep hooks/streaming need a public optional Linkport port with shape/position/vocab/dtype metadata and session/turn handles; decide whether live capability-probe evidence and context-window/token-throughput manifest fields (`LP-REQ-003` gap; latency/resources/link/telemetry/limitations already via `ServiceDescriptor`) require a contract extension.
14. Decide the single telemetry fan-in sink/correlation path and whether Quay needs a southbound runtime-telemetry emission port; decide whether a dedicated evaluator-only channel is required (ground-truth ownership provisionally `07`, open).
15. Decide coordinator/controller composition packaging inside the per-agent adaptor bundle (plug attachment, single serialized coordination drainer, bounded queues/backpressure) without moving algorithms into Linkport/Quay core.
16. **Decided for Quay M1:** exact engine contract/signatures, runtime facade, lifecycle/concurrency/error conventions, streaming/cancel/usage frames, and profile/probe behavior are recorded in [ADR-0002](../architecture/decisions/ADR-0002-engine-runtime-boundary.md) and implemented in `engine/`/`runtime/`. Remaining open: whether any Quay-owned engine surface (streaming/usage, deep-hook metadata, etc.) should be proposed upstream as optional Linkport port extensions (`IF-03`, `IF-09`, `IF-13`).
17. Decide runtime-local vs Linkport contract extension for richer memory/context artifacts (timestamp/visibility/taint/query/rollback/shared-plan observations), declared-but-unbacked `memory_context_ops` (update/version/snapshot/rollback), context-window/token-throughput manifest fields, and typed deep-hook metadata/session handles (`IF-04`, `IF-05`, `IF-10`).
18. Define runtime-local `ControlMessage` kind/payload conventions, guarantee-contract metadata fields, and role/control-target lifecycle/update/rollback semantics for the coordination↔control contract (`IF-11`, `RT-22`, `RT-40`).
19. Decide how much proxy-model/representation feedback and other-agent local modeling support Quay engine/runtime exposes, and how to validate cross-model transfer/limitations without overclaiming (`RT-46`, `ENG-05`, `§11`).
20. Decide capacity/load-benchmark harness scope, target notional scale regimes, and evidence recording without hard-coding DICE notional thresholds (`RT-44`, `Q77`, `LP-CON-002`).
21. Decide trust lineage/revocation/attestation protocol boundary and closed-model purpose-rights/version-record evidence fields; keep trust policy external (`RT-47`, `Q27`/`Q49`/`Q66`/`Q93`).
22. Decide how to record/preserve perturbation/attack metadata, prompt/control/human-influence provenance, and context consistency diagnostics without leaking evaluator ground truth or owning TA3 metric definitions (`RT-38`, `RT-39`, `RT-31`).
23. Decide whether Quay’s engine/runtime conformance suite lives in Quay only or contributes an optional engine-adapter conformance profile to Linkport later (`ENG-15`, `IF-14`).
24. From [Ollama exploration](../reference/ollama-exploration.md): should the reference llama.cpp adapter use subprocess/loopback HTTP isolation (Ollama-style) or FFI/in-process, and how are per-session KV/context/prompt-cache/on-disk-checkpoint isolation, cancellation, and cross-session OOM eviction blast radius controlled across that boundary?
25. Where is model-specific rendering/parsing/tool/structured-output/grammar ownership (engine template vs Go renderer vs `/apply-template` inspection/outer compatibility adapter), and how are effective template/config/truncation/discard/clamp values recorded?
26. What local model artifact/manifest/registry format and compatibility metadata should Quay support (content-addressed blobs, manifest layers/lists including `draft`/embed artifacts, variant selection, version/deprecation/license/provenance), and how are untrusted updates verified?
27. What local-service transport/auth/redaction/logging policy applies (actual inbound auth/mTLS/loopback/Unix socket, host/origin checks for all binds, strict CORS, no default pprof/prompt-body logs, bounded/rotated debug artifacts)?
28. What resource/eviction/keep-alive/OOM/thermal/parallel-slot × context policy is configurable vs fixed, how is cross-session recovery blast radius controlled/accounted, and how is effective configuration reported to Linkport resource/trust enforcement without hard-coded notional thresholds?

## Related notes

- [Current status](current-status.md)
- [Architecture options](architecture-options.md)
- [Verification evidence](evidence.md)
- [Runtime requirements](../requirements/runtime-requirements.md)
- [Engine requirements](../requirements/engine-requirements.md)
- [Interface requirements](../requirements/interface-requirements.md)
- [DICE coverage matrix](../program/dice-coverage-matrix.md)
- [Roadmap](../../ROADMAP.md)
- [PASO open decisions](https://github.com/LatentLink/paso/blob/main/docs/planning/open-decisions.md)

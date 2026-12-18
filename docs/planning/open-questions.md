---
title: Open Questions and Decisions
status: draft
tags: [quay, planning, decisions, open-questions]
---

# Open Questions and Decisions

Unresolved runtime, engine, Linkport-binding, and boundary questions for Quay. Gate-blocking questions are summarized in [ROADMAP.md](../../ROADMAP.md); this is the full register. P2P/PASO overlay decisions (identity binding, coordination drain/backpressure, egress gate location, DTN, correlation/idempotency, liaison roles, topology construction, simulation harness) are tracked in [PASO open decisions](https://github.com/LatentLink/paso/blob/main/docs/planning/open-decisions.md).

1. **Decided direction (M2/M5 details remain):** standalone host-local runtime service with reusable embedded core; remaining decision is host-local service/IPC security and deployment details vs per-agent embedded-only deployments.
2. **Partially decided:** reference targets are mock engine, llama.cpp adapter, and closed/shallow provider adapter; remaining decision is concrete hardware/device envelope and whether additional vLLM/OpenAI-compatible adapters are needed.
3. **M2 default: runtime-local first; extension open.** Streaming/usage/cancellation stay on the Quay engine/runtime surface; Linkport `AgentBackend` stays synchronous. Expand to an optional Linkport public port only after validating DICE use cases; no M2 contract change.
4. Who owns hierarchical memory/context policy vs physical KV/context storage: runtime, separate memory module, or controller? (Recommendation: runtime owns physical context/KV/session mechanics; control/memory strategy is pluggable/separate.)
5. What are the canonical guarantee-contract fields exchanged between runtime/controller/coordination?
6. What is the deployment/isolation model for multiple agents per host (process-per-engine, worker pools, cgroups/containers, GPU partitioning)?
7. What retention/encryption/audit requirements apply to local session/memory snapshots on edge devices?
8. How is deterministic/replayable execution handled across heterogeneous hardware and nondeterministic GPU kernels?
9. Validate candidate control levers (steering/hierarchical memory/UQ/semantic entropy) under continuous multi-turn interaction, not just single-request prompts.
10. Track fixed-model (`Q95`) vs fine-tuning (`Q24`/`Q25`) tension; confirm whether training/adaptation is out of scope for this runtime product.
11. Confirm the DICE local-adaptor vs Linkport plugs interpretation: keep coordination/local-control algorithms composed alongside the endpoint through plugs (recommended), and document the risk of deployments omitting them; decide whether outbound inter-agent mediation needs a future contract/bridge route.
12. Decide the Quay stop/cancel/session quarantine bridge for containment and its handoff to PASO’s “quarantine = no egress” gate and external route-exclusion policy (`Q13`); current Linkport `Contain` blocks effectful services/live transitions only, does not cancel in-flight work, and does not propagate southbound.
13. **M2 default: runtime-local/typed Quay hook contract; extension open.** Deep-hook shape/position/vocab/dtype metadata and session/turn handles stay in `engine/`/`runtime/` (M3), never Linkport packages. Binding maps live probe evidence into `CapabilityProbeResult` and composition verifies probe↔manifest agreement; context-window/token-throughput remain `ServiceDescriptor`/limitation metadata until a manifest extension is justified.
14. **M2 default: endpoint→`EventSink` only; fan-in decision remains open (M4).** Composition accepts an injected `EventSink` without adding a second emission path. Decide the single fan-in sink/correlation path vs a new southbound runtime-telemetry emission port, and whether a dedicated evaluator-only channel is required (ground-truth ownership provisionally `07`, open).
15. Decide coordinator/controller composition packaging inside the per-agent adaptor bundle (plug attachment, single serialized coordination drainer, bounded queues/backpressure) without moving algorithms into Linkport/Quay core.
16. **Decided for Quay M1:** exact engine contract/signatures, runtime facade, lifecycle/concurrency/error conventions, streaming/cancel/usage frames, and profile/probe behavior are recorded in [ADR-0002](../architecture/decisions/ADR-0002-engine-runtime-boundary.md) and implemented in `engine/`/`runtime/`. Remaining open: whether any Quay-owned engine surface (streaming/usage, deep-hook metadata, etc.) should be proposed upstream as optional Linkport port extensions (`IF-03`, `IF-09`, `IF-13`).
17. **M3 implemented runtime-local first; Linkport extension open.** Composition wires the binding `MemoryStore` by default, declares only backed `memory_context_ops` (`read`/`write`/`invalidate`), and rejects inert `update`/`version`/`snapshot`/`rollback`. Runtime per-session artifact/context/KV/representation substrate, typed deep hooks, and diagnostics remain Quay-owned until an explicit Linkport contract decision (`IF-04`, `IF-05`, `IF-10`).
18. Define runtime-local `ControlMessage` kind/payload conventions, guarantee-contract metadata fields, and role/control-target lifecycle/update/rollback semantics for the coordination↔control contract (`IF-11`, `RT-22`, `RT-40`).
19. Decide how much proxy-model/representation feedback and other-agent local modeling support Quay engine/runtime exposes, and how to validate cross-model transfer/limitations without overclaiming (`RT-46`, `ENG-05`, `§11`).
20. Decide capacity/load-benchmark harness scope, target notional scale regimes, and evidence recording without hard-coding DICE notional thresholds (`RT-44`, `Q77`, `LP-CON-002`).
21. **M2 default: configured trust evidence only; policy/protocol external/open.** Binding exposes runtime/model identity, credential, quarantine, and revocation evidence; `TrustEvidence.quarantined` remains partial effectful-command containment, not full containment. Decide trust lineage/revocation/attestation protocol and closed-model purpose-rights/version-record fields while keeping trust policy external (`RT-47`, `Q27`/`Q49`/`Q66`/`Q93`).
22. Decide how to record/preserve perturbation/attack metadata, prompt/control/human-influence provenance, and context consistency diagnostics without leaking evaluator ground truth or owning TA3 metric definitions (`RT-38`, `RT-39`, `RT-31`).
23. Decide whether Quay’s engine/runtime conformance suite lives in Quay only or contributes an optional engine-adapter conformance profile to Linkport later (`ENG-15`, `IF-14`).
24. From [Ollama exploration](../reference/ollama-exploration.md): should the reference llama.cpp adapter use subprocess/loopback HTTP isolation (Ollama-style) or FFI/in-process, and how are per-session KV/context/prompt-cache/on-disk-checkpoint isolation, cancellation, and cross-session OOM eviction blast radius controlled across that boundary?
25. Where is model-specific rendering/parsing/tool/structured-output/grammar ownership (engine template vs Go renderer vs `/apply-template` inspection/outer compatibility adapter), and how are effective template/config/truncation/discard/clamp values recorded?
26. What local model artifact/manifest/registry format and compatibility metadata should Quay support (content-addressed blobs, manifest layers/lists including `draft`/embed artifacts, variant selection, version/deprecation/license/provenance), and how are untrusted updates verified?
27. What local-service transport/auth/redaction/logging policy applies (actual inbound auth/mTLS/loopback/Unix socket, host/origin checks for all binds, strict CORS, no default pprof/prompt-body logs, bounded/rotated debug artifacts)?
28. What resource/eviction/keep-alive/OOM/thermal/parallel-slot × context policy is configurable vs fixed, how is cross-session recovery blast radius controlled/accounted, and how is effective configuration reported to Linkport resource/trust enforcement without hard-coded notional thresholds?

29. **M2 gap:** Linkport validates `ProfileDeclaration` but exposes no `LifecyclePort` registration method; composition validates and retains it in `composition.Bundle.ProfileDeclaration` while registering only the manifest. Confirm whether Linkport should add a profile-registration surface or keep profile validation composition-local (`IF-04`, `IF-16`; no contract change in M2).

30. **M3 decided (runtime-local):** Linkport endpoint still forwards caller-supplied `InteractionRequest.SessionID` unchanged and only fills it when empty; binding requires an explicit `SessionScope` (composition sets it from the manifest) and passes it as `MemoryScope`; Quay-owned session state is keyed by `(SessionID, Scope)` with per-session context/memory/KV/metrics. Engine adapters that keep prompt/prefix/KV/grammar/on-disk caches must include `MemoryScope` in cache keys (mock updated; M6 conformance must enforce for reference/real adapters). Linkport `MemoryStore` has no per-call session ID, so one binding per agent is the deployment rule for memory isolation. Reusing an ID within the same scope addresses the same session by design; global caller-supplied ID validation/migration remains deployment policy (`RT-06`, `RT-08`, `IF-02`).

31. **M3 open:** Session snapshots are exported/restored as Go structs (`runtime.SessionSnapshot`) with on-disk KV checkpoints reconstructing through `runtime/kv`; a stable wire/JSON serialization format, encryption/at-rest policy, and long-horizon retention/compaction thresholds remain deployment/policy decisions (open question 7, `RT-13`).

32. **M3 documented non-blocking gaps:** per-key artifact version history (beyond current/invalidated+snapshot), context-session caps/eviction and value-size bounds (M5 quotas), KV handle persistence across process restart (fail-closed currently), checkpoint→engine deep-hook restore integration, context-assembly auto-wiring into generation stats (caller/controller path), diagnostics evaluator-signal filtering (metadata-only), and session-snapshot wire/encryption format remain documented follow-ups rather than hidden guarantees (`open question 7`, `RT-13`, `RT-25`, `RT-37`, `RT-41`, M4/M5/M6).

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

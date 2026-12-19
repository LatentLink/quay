# Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/ (runtime, engine, interface), docs/architecture/ports-and-adapters.md, ADR-0001, ADR-0002, docs/architecture/engine-and-runtime-interfaces.md, and docs/program/dice-coverage-matrix.md before starting work.
     policy: Milestone gates govern execution order; priority bands are execution ordering only across tasks.
     policy: Enforce Quay/Linkport/PASO and ports-and-adapters boundaries: Linkport imports only in driving binding/composition/tests; runtime/engine core Linkport-independent; no engine/vendor types in Linkport contract/ports; no coordination/control/policy/transport algorithms in Quay core; no runtime/P2P coupling.
     policy: Use installed Go skills (use-modern-go, go) for all Go work and keep the go.mod toolchain floor.
     policy: Do not tick top-level checkboxes; claim with (@agent), then remove the whole task block on completion and record verification evidence in docs/planning/evidence.md.
     policy: Update ROADMAP.md, docs/planning/evidence.md, requirements docs, and DICE coverage matrix when behavior or milestone status changes.
     policy: Do not mark a task complete without its Acceptance and Verification evidence.
     policy: Do not hard-code DICE notional metrics/thresholds, leak evaluator ground truth, claim operational certification, or add live-model/network requirements to core tests. -->

## P1 — 2026-12-19 audit remediation (non-PASO)

### `q-audit-stream-kv-concurrency`

- **ID:** `q-audit-stream-kv-concurrency`
- **Tags:** quay, audit, correctness, concurrency, performance, non-paso
- **Milestone:** Audit remediation (before post-M6 follow-up work)
- **Details:** Fix abandoned `Stream()` slot leak (ctx watchdog/finalizer; test cancel without Next/Close); make KV writes atomic (temp+fsync+rename) and avoid holding global lock across file I/O; fix scheduler O(queue²) admission scans, context assembly O(n²)/triple-clone hot path, redactor per-call/per-key allocations, and telemetry hub O(retention) scan/memmove + protected-event eviction bug + read-only/stats exposure; add benchmarks/races per `coord/docs/audits/2026-12-19-comprehensive-frontier-audit.md`. Preserve deterministic behavior and no DICE thresholds.
- **Files:** `runtime/generate.go`, `runtime/kv/`, `runtime/scheduler/`, `runtime/contextstore/`, `runtime/security/`, `runtime/telemetry/`, `runtime/redaction.go`
- **Acceptance:** Regression tests for canceled abandoned stream returning active count 0; atomic KV crash-safety tests; telemetry protected eviction fixed/counted; benchmarks for scheduler/hub/redact/context; no races; evidence recorded.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** —

### `q-audit-descriptor-trust-control`

- **ID:** `q-audit-descriptor-trust-control`
- **Tags:** quay, audit, correctness, trust, conformance, non-paso
- **Milestone:** Audit remediation (before post-M6 follow-up work)
- **Details:** Make `composition.New` fail closed when adapter lacks `Descriptor()` (O0-02); add trust evidence freshness/TTL + fail-closed stale behavior and require authenticated/signature-gated quarantine clear; gate generation/memory/coordination on trust revocation or document explicit policy/non-claim; reconcile contained scope semantics with Linkport conformance; fix `intervention` conformance false assurance (actuation or explicit refusal; no silent no-op success) and rename `role_coherence_steps` to honest session identity metric; expose read-only telemetry stats / avoid mutable hub access; add doc caveats for unsigned state/control actuation gaps.
- **Files:** `composition/`, `runtime/trust.go`, `runtime/security/`, `runtime/observability.go`, `runtime/control/`, `conformance/`, `docs/`
- **Acceptance:** Descriptor-less adapter fails closed test; stale/unsigned trust negatives; trust-gated generation/memory policy tests; conformance intervention/scope/metric tests; docs/evidence updated.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** —
## Queue

No active tasks — M0–M6 baseline and post-M6 H0–H5 remediation are complete in [ROADMAP.md](ROADMAP.md) and [ROADMAP-POST-M6.md](ROADMAP-POST-M6.md). Verification evidence is in [docs/planning/evidence.md](docs/planning/evidence.md); final validation is in [docs/planning/audits/2026-12-18-h5-validation.md](docs/planning/audits/2026-12-18-h5-validation.md); audit closure is in [docs/planning/audit-traceability.md](docs/planning/audit-traceability.md). External operator actions are tracked in the LatentLink coordination workspace. Add future task blocks here with IDs/tags/milestone metadata before starting work.

### `q-engine-deep-inference-llamacpp`

- **ID:** `q-engine-deep-inference-llamacpp`
- **Tags:** quay, engine-adapter, deep-hooks, ollama, llamacpp, investigation, follow-up
- **Milestone:** Post-M6 / Phase 2 follow-up (deferred until Convoy laptop slice unblocked)
- **Details:** Evaluate whether llama.cpp/Ollama integration can satisfy Quay deep-inference requirements (logits, activations, KV state, steering) for open-weight models. Compare llama-server extensions, Ollama runner behavior/integration, in-process/FFI engine adapter, and Sounding bridge options; document what the current reference `llamacpp` HTTP/subprocess adapter honestly exposes (generation/streaming/tokenize/chat-template/health/resources; deep hooks unavailable), capability/profile semantics (`open_deep` is not hook availability), isolation/cache/control implications, and future `engine.kind` allowlist implications for Convoy. No deep-hook availability claim or new adapter until a decision/ADR and live-probe tests.
- **Files:** `docs/architecture/`/`docs/reference/ollama-exploration.md`/`docs/planning/open-questions.md`, future `adapters/driven/engine/*` if accepted
- **Acceptance:** Written options/decision note grounded in Quay deep-hook/engine requirements and upstream llama.cpp/Ollama capabilities; no false `open_deep` deep-hook claim; follow-up implementation task/ADR if approved.
- **Verification:** docs/decision review; `task docs:links`; evidence recorded.
- **Blocked by:** — (investigation; implementation requires accepted decision/ADR).

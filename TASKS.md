# Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/ (runtime, engine, interface), docs/architecture/ports-and-adapters.md, ADR-0001, ADR-0002, docs/architecture/engine-and-runtime-interfaces.md, and docs/program/dice-coverage-matrix.md before starting work.
     policy: Milestone gates govern execution order; priority bands are execution ordering only across tasks.
     policy: Enforce Quay/Linkport/PASO and ports-and-adapters boundaries: Linkport imports only in driving binding/composition/tests; runtime/engine core Linkport-independent; no engine/vendor types in Linkport contract/ports; no coordination/control/policy/transport algorithms in Quay core; no runtime/P2P coupling.
     policy: Use installed Go skills (use-modern-go, go) for all Go work and keep the go.mod toolchain floor.
     policy: Do not tick top-level checkboxes; claim with (@agent), then remove the whole task block on completion and record verification evidence in docs/planning/evidence.md.
     policy: Update ROADMAP.md, docs/planning/evidence.md, requirements docs, and DICE coverage matrix when behavior or milestone status changes.
     policy: Do not mark a task complete without its Acceptance and Verification evidence.
     policy: Do not hard-code DICE notional metrics/thresholds, leak evaluator ground truth, claim operational certification, or add live-model/network requirements to core tests. -->

## P3

### Q5.1 — Resource-aware scheduling, admission, backpressure, fallback/recovery

- **ID:** `q5-scheduling-resources`
- **Tags:** m5, runtime, scheduling, resources, recovery
- **Milestone:** M5
- **Details:** Implement admission control, per-agent quotas/fairness, priority hints, deadlines, cancellation, streaming/backpressure, batching; resource budgets/reports (CPU/GPU/VRAM/memory/storage/bandwidth/energy/thermal/battery with unit/priority); parallel-slot/context-multiplication accounting; host-local multi-session weight safety/isolation (weights-only sharing; prompt/KV/disk/grammar caches scoped); crash/OOM/restart recovery with configurable cross-session blast-radius policy/per-agent accounting; model/engine selection/fallback/degraded signaling; engine resource limits/device assignment mapping.
- **Files:** `runtime/` scheduler/resources/recovery subpackages, `engine/` resource types, tests
- **Acceptance:** `RT-14`–`RT-17`, `ENG-08`; no global scheduler/central planner; no hard-coded numeric thresholds (configurable policy and effective-policy reporting); parallel-slot/context accounting; recovery blast-radius policy/accounting/reporting; resource reports reject negative usage and document Linkport enforcement consequences; backpressure/limit/OOM/device-failure negative tests; weight sharing does not share session/prompt-cache/grammar-cache state; dependency directions preserved (`task archtest`/depguard clean).
- **Verification:** `go test -race ./...`; resource/scheduling/recovery/fallback tests; `task check`.
- **Blocked by:** M2 gate; M3 gate
- **Blocked:** —

### Q5.2 — Capacity diagnostics, load harness, config/reproducibility bundle

- **ID:** `q5-diagnostics-repro`
- **Tags:** m5, runtime, scale, diagnostics, reproducibility
- **Milestone:** M5
- **Details:** Implement runtime resource/queue/session/throughput/latency diagnostics and deterministic local load/benchmark harness hooks; maintain/export runtime/engine configuration and assumption manifest/reproducibility bundle (model/runtime/engine/hardware/precision/quantization/tokenizer/template/sampling/seed/context/KV/capability/version/deprecation/license/provenance/non-determinism, parallel-slot/context multiplication, speculative decoding/draft config, prompt-cache state/effective config); support export/import/reconstruct/audit/replay; closed model version/deprecation pinning.
- **Files:** `runtime/` diagnostics/repro subpackages, load harness, tests
- **Acceptance:** `RT-18`, `RT-44`, `RT-45`; deterministic harness/worker behavior; no global scheduler; notional scale targets not hard-coded; repro bundle includes parallel slots, draft/speculative config, prompt-cache/effective config; round-trip/replay tests; aligns with M1 versioning/interface contract.
- **Verification:** diagnostics/load/repro bundle tests; `go test -race ./...`; `task check`.
- **Blocked by:** M2 gate; M3 gate
- **Blocked:** —

### Q5.3 — Reference llama.cpp engine adapter

- **ID:** `q5-llamacpp-adapter`
- **Tags:** m5, engine, adapter, llamacpp
- **Milestone:** M5
- **Details:** Implement the reference llama.cpp engine adapter behind the Quay engine contract: lifecycle/load/validate/unload/health, tokenization/templates, generation/streaming/cancel/usage, live probes, resource/device reports, optional deep-hook boundary, deterministic metadata, structured errors; use upstream interface or thin isolated FFI/subprocess bridge unless ADR justifies a minimal patch; no fork of both runtime and engine. Record verified Ollama-derived adapter constraints in ADR/docs: no `-ngl`/`-t` by default; template via engine chat path vs Go render; grammar via request-body fields + Go fallback; `--offline`/`Proxy: nil`/`--no-webui`; minimal environment; randomized media markers where applicable; prompt/prefix/KV cache scoping; no silent context/option clamps.
- **Files:** `adapters/driven/engine/llamacpp/`, adapter tests, docs/build notes
- **Acceptance:** Implements the M1/M5 engine contract requirements (`ENG-01`/`02`/`03`/`06`/`07`/`08`/`09`/`10`/`11`/`12`/`13`/`14` as applicable); driven adapter imports only `engine/` + vendor/protocol libs (never runtime/Linkport/driving adapters/conformance/testkit/composition/cmd); no vendor types leak into `engine/`/Linkport; capability honesty and closed/shallow boundary; prompt-cache scoping/per-session KV isolation/minimal-env/no unattributed log leakage; offline/mockable tests plus opt-in adapter tests; no operational-certification claim; `task archtest`/depguard clean.
- **Verification:** adapter unit/integration tests (skippable without engine artifact); `go test -race ./...`; `task check`.
- **Blocked by:** M1 gate; M2 gate; M3 gate; `q1-engine-contract`; `q5-scheduling-resources`
- **Blocked:** —

### Q5.4 — Closed/shallow provider adapter

- **ID:** `q5-closed-adapter`
- **Tags:** m5, engine, adapter, closed-shallow
- **Milestone:** M5
- **Details:** Implement a closed/shallow provider adapter behind the engine contract using a standard agentic API surface (mockable; no model internals assumed), honest deep-capability refusal, model version/deprecation metadata, structured error/resource mapping, no hidden egress/credentials.
- **Files:** `adapters/driven/engine/closedprovider/`, tests/docs
- **Acceptance:** Implements the M1/M5 closed/shallow engine contract requirements (`ENG-01`/`06`/`07`/`10`/`14` as applicable); driven adapter imports only `engine/` + vendor/protocol libs (never runtime/Linkport); always reports deep hooks unavailable even with fallback prober; offline tests; no vendor SDK in contract/runtime; `task archtest`/depguard clean.
- **Verification:** adapter tests; `go test -race ./...`; `task check`.
- **Blocked by:** M1 gate; M2 gate; M3 gate; `q1-engine-contract`
- **Blocked:** —

### Q5.5 — Host-local service scale and isolation hardening

- **ID:** `q5-scale-hardening`
- **Tags:** m5, runtime, scale, isolation, service
- **Milestone:** M5
- **Details:** Harden host-local multi-session/service mode under concurrent sessions/agents: isolation, quotas, queue bounds/backpressure, crash/OOM/recovery, deterministic load tests, no global scheduler/planner, optional host-local IPC security/credential boundaries; record capacity/scale evidence (notional DICE regimes without hard-coded thresholds).
- **Files:** `runtime/` service/scale tests, optional `composition/`/`cmd/quay/` hardening, evidence docs
- **Acceptance:** `RT-16`, `RT-44` hardening; concurrent session isolation/load tests; no shared state/credentials; no central planner/global truth; evidence recorded; aligns with accepted M2 composition/deployment contract.
- **Verification:** race/shuffle tests; scale/load/isolation tests; `task check`.
- **Blocked by:** M2 gate; M3 gate; `q5-scheduling-resources`; `q5-diagnostics-repro`
- **Blocked:** —

### Q6.1 — Engine/runtime conformance suite

- **ID:** `q6-engine-conformance`
- **Tags:** m6, conformance, engine, runtime, tests
- **Milestone:** M6
- **Details:** Implement the separate conformance hexagon (`conformance/` with `conformance/harnessports/`) as an offline, vendor-independent engine/runtime conformance suite with mock engine/reference adapters/fault injection covering lifecycle, live probe honesty, streaming/cancel/usage, session/context propagation/isolation, prompt-cache/KV/grammar-cache scoping, deep-hook metadata/units/session handles, resource/error mapping, determinism metadata, containment/stop/quarantine, visibility/redaction, closed/shallow deep refusal; add negative/fault cases for prompt-cache bleed, cross-session OOM eviction, logprob unit ambiguity, unattributed engine-log leakage, declared-vs-effective capability drift; production conformance imports only `engine/`/conformance packages (no runtime internals/adapters/testkit/Linkport). Add a subject-agnostic conformance testdriver under `conformance/` (harnessports/engine-only) so runtime subjects can be wired by tests without production conformance importing runtime; tests may wire runtime facade/reference adapters/testkit/Linkport public packages for scenarios; separate from Linkport contract conformance; no certification claim.
- **Files:** `conformance/`, `conformance/harnessports/`, `testkit/`, fixtures/tests
- **Acceptance:** `ENG-15`, `IF-14`; separate hexagon boundary enforced (production no runtime/adapters/testkit/Linkport; optional conformance testdriver depends only on harnessports/engine); suite passes against mock/reference adapters; negative/fault tests include all listed cases; runs offline; no certification/DICE-validation overclaim; `task archtest`/`task lint:smoke`/depguard clean. If a Quay conformance CLI under `cmd/` is desired, record an ADR/rule update because `cmd/*` currently cannot import `conformance/`.
- **Verification:** conformance suite run; `go test -race ./...`; `task check`.
- **Blocked by:** M2–M5 gates
- **Blocked:** —

### Q6.2 — End-to-end scenario validation and fault injection

- **ID:** `q6-scenario-validation`
- **Tags:** m6, scenarios, integration, validation, dice
- **Milestone:** M6
- **Details:** Validate scenarios 1–3 end-to-end with Linkport + runtime/engine adapters + mock/in-memory PASO transport + deterministic authority/control/coordinator stubs; cover open/deep and closed/shallow, partitioned/DDIL/capability reachability, containment/stop/cancel/egress, competition/gaming/drift/prompt-provenance, context inconsistency, ground-truth separation; record evidence in docs/planning/evidence.md.
- **Files:** scenario tests/fixtures (conformance test wiring may import runtime facade/reference adapters/testkit/Linkport public packages), docs/planning/evidence.md, docs/architecture/open-deep-scenarios.md if updates needed
- **Acceptance:** Scenarios cover `RT-24`/`RT-26`/`RT-31`/`RT-33`/`RT-37`–`RT-43`/`IF-07`/`IF-08`/`IF-12`/`IF-15`; no evaluator-only leakage; no silent fallback; no operational-certification/DICE program-validation claim; no runtime internals or Linkport conformance imported by production conformance code.
- **Verification:** scenario tests; `go test -race ./...`; `task check`; evidence updated.
- **Blocked by:** M2–M5 gates; `q6-engine-conformance` (or parallel)
- **Blocked:** —

### Q6.3 — Scale, observability, and security hardening verification

- **ID:** `q6-scale-observability-hardening`
- **Tags:** m6, scale, observability, security, hardening
- **Milestone:** M6
- **Details:** Verify capacity/observability against DICE notional regimes without hard-coding thresholds; re-run safety/secret/containment/visibility/version negatives; verify agent/evaluator visibility separation, no ground truth in prompts/agent-visible outputs/telemetry, no API-key leakage, and all nine `conformance/dice` observable mappings; document remaining external/open gaps (TA1/TA2 algorithms, TA3 ground truth, PASO transport, trust/attestation, contract extensions).
- **Files:** tests/benchmarks, `docs/planning/evidence.md`, `docs/program/dice-coverage-matrix.md`, relevant docs
- **Acceptance:** Evidence recorded; gaps documented; no overclaim; all assigned requirements verified/hardened.
- **Verification:** benchmark/negative tests; `task check`, `task cover`, `task vuln`.
- **Blocked by:** M2–M5 gates; `q6-engine-conformance`
- **Blocked:** —

### Q6.4 — Documentation, traceability, and evidence closure

- **ID:** `q6-docs-traceability-closure`
- **Tags:** m6, docs, traceability, evidence
- **Milestone:** M6
- **Details:** Update requirements traceability, DICE coverage matrix, linkport mapping, ports-and-adapters/ADR docs, Ollama exploration references, interface docs, AGENTS/README/ROADMAP/TASKS/evidence; ensure links/vault structure and boundary docs remain consistent; record final milestone gates and no-certification disclaimer.
- **Files:** `docs/`, `ROADMAP.md`, `TASKS.md`, `AGENTS.md`, `README.md`
- **Acceptance:** Docs/requirements/evidence consistent; ports-and-adapters rules/ADR and Ollama exploration cited from ROADMAP/TASKS/traceability set; `task docs:links` and `task check` pass; roadmap/tasks status updated; cross-repo links reviewed.
- **Verification:** `task check`; `task docs:links`; `task vuln`.
- **Blocked by:** M2–M5 gates; other M6 tasks (or final closure task)
- **Blocked:** —

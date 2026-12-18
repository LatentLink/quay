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

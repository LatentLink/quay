# Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/ (runtime, engine, interface), docs/architecture/ports-and-adapters.md, ADR-0001, docs/architecture/engine-and-runtime-interfaces.md, and docs/program/dice-coverage-matrix.md before starting work.
     policy: P1 tasks are the M1 gate; priority bands are execution ordering only and milestone/task dependencies and gates govern across priorities.
     policy: Enforce Quay/Linkport/PASO and ports-and-adapters boundaries: Linkport imports only in driving binding/composition/tests; runtime/engine core Linkport-independent; no engine/vendor types in Linkport contract/ports; no coordination/control/policy/transport algorithms in Quay core; no runtime/P2P coupling.
     policy: Use installed Go skills (use-modern-go, go) for all Go work and keep the go.mod toolchain floor.
     policy: Do not tick top-level checkboxes; claim with (@agent), then remove the whole task block on completion and record verification evidence in docs/planning/evidence.md.
     policy: Update ROADMAP.md, docs/planning/evidence.md, requirements docs, and DICE coverage matrix when behavior or milestone status changes.
     policy: Do not mark a task complete without its Acceptance and Verification evidence.
     policy: Do not hard-code DICE notional metrics/thresholds, leak evaluator ground truth, claim operational certification, or add live-model/network requirements to core tests. -->

## P1

### Q1.1 — Engine/runtime boundary ADR and Go contract conventions

- **ID:** `q1-engine-adr`
- **Tags:** m1, architecture, adr, docs
- **Milestone:** M1
- **Details:** Record the exact Quay runtime/engine Go boundary/signatures, concurrency/lifecycle/error conventions, request/result/error mapping, and how Linkport southbound ports map to runtime/engine surfaces without vendor/engine types crossing into Linkport `contract/`/`ports/`/`endpoint/`. Build on accepted [ADR-0001](docs/architecture/decisions/ADR-0001-ports-and-adapters.md) and [Ports and Adapters Architecture](docs/architecture/ports-and-adapters.md) package layout/dependency rules; do not re-open those rules without an ADR update.
- **Files:** `docs/architecture/engine-and-runtime-interfaces.md`, `docs/architecture/decisions/ADR-0001-ports-and-adapters.md` (only if changing accepted rules), `docs/architecture/ports-and-adapters.md`, `ROADMAP.md`, `AGENTS.md`
- **Acceptance:** Exact runtime/engine boundary/signatures recorded; runtime facade's exported subject/driving API is expressible using `engine/` + standard-library types (so a conformance-local testdriver can match it structurally without runtime/conformance package imports); alignment with accepted ADR-0001 package layout/dependency rules; requirements `IF-01`, `IF-09`, `ENG-13`/`ENG-14` alignment documented; `engine/`/`runtime/` remain Linkport-independent; no Linkport contract change implied without explicit decision.
- **Verification:** ADR inspection; `task docs:links`; `task check`.
- **Blocked by:** M0 gate
- **Blocked:** —

### Q1.2 — Quay-owned engine adapter contract and types

- **ID:** `q1-engine-contract`
- **Tags:** m1, engine, contract, types
- **Milestone:** M1
- **Details:** Implement the pure Quay-owned engine contract + driven port in `engine/`: model descriptor/handle, lifecycle operations, generate/stream/cancel/usage frames, live probes/capability metadata, session/context/KV handles, optional deep-hook interface scaffolding (full typed hook contract in M3), resource/device reports, determinism/version metadata, structured error mapping, and interfaces for mock/real adapters. Contract names prompt/prefix-cache scope and deep-hook units/dtype; declared-vs-effective capability distinction; minimal-env subprocess boundary is an adapter obligation, not a mandated transport. Imports stdlib/engine subpackages only; no runtime, Linkport, adapter, conformance, testkit, or vendor SDK imports (`IF-01`/`IF-09`, ADR-0001).
- **Files:** `engine/` (types/interfaces/tests), `docs/requirements/engine-requirements.md` if clarifications needed
- **Acceptance:** Contract covers `IF-09`, `IF-03`, `ENG-01`/`02`/`03`/`06`/`07`/`09`/`10`/`11`/`12`/`13`/`14`; compile-time interface checks; unit tests for validation/error mapping; no runtime/Linkport/vendor type leakage; `task archtest`/depguard clean; deep-hook scaffolding aligns with M3 `IF-10` work and names units/dtype/scale; prompt/prefix-cache scope declaration + per-session scoping/disable hooks exist; declared-vs-effective capability fields exist; subprocess minimal-env obligation documented; no full typed hook claim yet.
- **Verification:** `go test -race ./...`; `task check`.
- **Blocked by:** M0 gate (ADR recommended for final layout); `q1-engine-adr`
- **Blocked:** —

### Q1.3 — Runtime host, model/engine registry, live probes, and profiles

- **ID:** `q1-runtime-core`
- **Tags:** m1, runtime, lifecycle, probes
- **Milestone:** M1
- **Details:** Implement runtime host skeleton: model/engine registry/lifecycle/warm-up/readiness/health/watchdog/shutdown/restart plumbing, live capability probes with evidence, declared-vs-effective/inferred capability distinction, profile handling (open/deep, closed/shallow, mock/simulated, non-neural/analytic), generation/error/determinism metadata, effective-config records (including truncation/discard policy and parallel-slot context multiplication), fixed-model/no-hidden-learning and no-egress boundaries.
- **Files:** `runtime/` core facade/subpackages/tests
- **Acceptance:** Covers `RT-02`–`RT-05`, `RT-07`, `ENG-06`/`ENG-07`/`ENG-09`/`ENG-10`/`ENG-11`/`ENG-12`/`ENG-14`, `IF-01`, `IF-04`, `IF-13`; imports only stdlib/`engine/`/runtime subpackages (no Linkport/adapters/conformance/testkit/vendor); probes reflect live state/evidence and distinguish declared vs effective; inferred/heuristic capability marked with evidence; closed/shallow never claims deep access; effective config/truncation/slot multiplication recorded; tests are offline; `task archtest`/depguard clean.
- **Verification:** `go test -race ./...`; negative probe/error/determinism tests; `task check`.
- **Blocked by:** M0 gate; `q1-engine-adr`; `q1-engine-contract` (interface alignment)
- **Blocked:** —

### Q1.4 — Mock engine and core runtime/engine contract tests

- **ID:** `q1-mock-engine`
- **Tags:** m1, engine, mock, tests
- **Milestone:** M1
- **Details:** Provide the shipped deterministic reference mock engine behind the Quay engine contract in `adapters/driven/engine/mock/` covering generation/tokenization/template boundaries, modalities/input limits, streaming/cancel/usage frames, live capability probes, resource/health reports, and structured error/failure cases. Add runtime/engine tests that require no live models or network; keep test-only engine fakes/fixtures in `testkit/` (separate from the shipped mock adapter). M1 testkit needs only `engine/` fakes; harnessports fakes land with M6 so testkit stays independent of M6.
- **Files:** `adapters/driven/engine/mock/`, `testkit/` (test-only fakes/fixtures), tests/fixtures
- **Acceptance:** Covers `ENG-01`/`ENG-02`/`ENG-03`/`ENG-06`/`ENG-07`/`ENG-10`, `RT-04`/`RT-05`/`RT-07`, `ENG-13` offline test requirements; deterministic and race-clean; no vendor types; mock adapter imports `engine/` only (no runtime/Linkport); production code never imports `testkit/`; M1 testkit has no M6 harnessports dependency; `task archtest`/`task lint:smoke`/depguard clean.
- **Verification:** `go test -race ./...`; `task check`.
- **Blocked by:** `q1-engine-contract`; `q1-runtime-core` (for integration tests)
- **Blocked:** —

## P2

### Q2.1 — Linkport southbound binding

- **ID:** `q2-linkport-binding`
- **Tags:** m2, linkport, binding, integration
- **Milestone:** M2
- **Details:** Implement the Linkport southbound binding as a driving adapter in `adapters/driving/linkport/` over the Quay runtime public facade/`engine/` port for `AgentBackend.Interact`, `CapabilityProber`, `ResourceLinkTimeProvider` (link/time may delegate internally to injected PASO/edge provider), and `TrustProvider`; propagate session/context/turn metadata where supported; map engine/provider errors to Linkport structured errors; preserve visibility/isolation; no vendor/engine types in Linkport packages. Import only Linkport public `contract`/`ports` + Quay `engine/` + runtime facade (never Linkport endpoint/conformance/adapters/testkit, runtime subpackages, driven adapters, testkit, composition, cmd, or vendor libs). Note Linkport enforcement consequences for resource/trust reports and partial `TrustEvidence.quarantined` containment path. Wire remaining Linkport providers (`MemoryStore`, `EventSink`, `SimulationProvider`) as M3/M4 capabilities land. Manifest/profile construction/registration is composition-root work, not binding work.
- **Files:** `adapters/driving/linkport/`, tests; Linkport dependency pin in `go.mod`
- **Acceptance:** `RT-29`, `RT-34`, `IF-02`; offline tests with Linkport contracts/testkit/mocks; manifest/probe invariants respected (declared capabilities only, probe result reason/environment/checked_at, one probe per declared capability); no Linkport endpoint wiring or P2P/inference routing coupling; no global state; `task archtest`/depguard clean.
- **Verification:** `go test -race ./...`; binding negative/error/visibility tests; `task check`.
- **Blocked by:** M1 gate
- **Blocked:** —

### Q2.2 — Composition roots and deployment boundary

- **ID:** `q2-composition-roots`
- **Tags:** m2, composition, deployment, integration
- **Milestone:** M2
- **Details:** Implement explicit library composition constructors in `composition/` for embedded runtime use and optional thin host-local service/composition root (`cmd/quay/` if selected), constructing/validating/registering `CapabilityManifest`/`ProfileDeclaration` via `LifecyclePort` and registering Quay-backed service ports via `ServiceRegistryPort`, wiring Linkport endpoint/plugs, runtime facade, engine adapters, authority/telemetry hooks, resource/trust providers, and external PASO transport boundary with no hidden global singletons. Composition/wiring only: no business logic; import Linkport public `contract`/`ports`/`endpoint`, Quay public packages; no third-party transport/vendor libraries. Confirm no microservice mandate and no runtime/P2P coupling.
- **Files:** `composition/`, optional `cmd/quay/`, tests/docs
- **Acceptance:** `RT-01`, `RT-06`, `RT-35`, `IF-15`, `IF-16`; embedded/host-local modes preserve Linkport northbound semantics and session isolation; manifest/profile/service registration ownership explicit; explicit wiring only; composition not imported by core/adapters/conformance production/testkit; no P2P routing/discovery in runtime; `task archtest`/depguard clean.
- **Verification:** composition/integration tests; `go test -race ./...`; `task check`.
- **Blocked by:** M1 gate; `q2-linkport-binding`
- **Blocked:** —

### Q2.3 — Linkport contract extension decisions and gap tracking

- **ID:** `q2-contract-gaps`
- **Tags:** m2, linkport, contract, docs, decisions
- **Milestone:** M2
- **Details:** Record/decide Linkport contract extension candidates (streaming/usage, session/context/turn propagation, memory metadata/query/rollback and declared-but-unbacked memory ops, telemetry emission/fan-in, typed deep-hook metadata, live-probe/manifest fields, manifest vs ServiceDescriptor metadata scope, trust/request idempotency) with runtime-local defaults and open questions; keep `linkport-mapping`/interface docs current. No contract changes without explicit decision.
- **Files:** `docs/reference/linkport-mapping.md`, `docs/requirements/interface-requirements.md`, `docs/planning/open-questions.md`, ADR if needed
- **Acceptance:** Each gap has an owner/decision status; runtime-local vs Linkport-extension path documented; no hidden contract forks; docs/traceability updated; interface decisions align with later milestone interface requirements without re-homing requirement IDs.
- **Verification:** `task docs:links`; `task check`.
- **Blocked by:** M1 gate
- **Blocked:** —

### Q3.1 — Session/context/KV/memory and observation/shared-artifact substrate

- **ID:** `q3-session-context`
- **Tags:** m3, runtime, sessions, memory, context
- **Milestone:** M3
- **Details:** Implement session/turn IDs and isolation, context assembly/budgeting/truncation/compaction, KV/context handles, prompt/prefix-cache and on-disk KV checkpoint scoping/retention/wipe/quarantine, local memory/context/observation/evidence/shared-plan artifact substrate with provenance/confidence/freshness/visibility/versioning/invalidation/rollback, snapshot/rollback/quarantine/wipe, safe persistence/reconstruct, and Linkport `MemoryStore` wiring; no global truth.
- **Files:** `runtime/` session/context/KV/memory/artifact subpackages, `adapters/driving/linkport/` memory wiring, tests
- **Acceptance:** `RT-08`–`RT-13`, `RT-41`, `ENG-04`, `IF-05`; per-agent isolation/no shared KV/prompt-cache/credentials; on-disk KV checkpoint retention/wipe/quarantine tested; no authoritative global team view; negative isolation/no-global-truth and prompt-cache/KV-prefix bleed tests; binding enforces/declares `read`/`write`/`invalidate` in whatever manifest the composition root supplies (other declared ops documented as inert/pending extension).
- **Verification:** `go test -race ./...`; persistence/snapshot/rollback/isolation tests; `task check`.
- **Blocked by:** M1 gate
- **Blocked:** —

### Q3.2 — Inference-step/turn accounting and context consistency diagnostics

- **ID:** `q3-measurement-diagnostics`
- **Tags:** m3, runtime, observability, diagnostics
- **Milestone:** M3
- **Details:** Implement per-session/per-turn inference-step/turn counters/IDs with explicit timebase and lifecycle outcomes; structured context consistency/incompleteness/taint/freshness/conflict diagnostics with provenance/confidence/visibility; expose raw signals for control/evaluation without implementing fusion/consensus policy or global truth.
- **Files:** `runtime/` measurement/diagnostics packages, tests
- **Acceptance:** `RT-25`, `RT-37`, `RT-38`; deterministic tests for counters/timebase and stale/conflicting/incomplete/tainted diagnostics; `conformance/dice` `role_coherence_steps` is treated as turn-count proxy, not DICE role-coherence-length measurement; no ground-truth leak; metric constructs not hard-coded.
- **Verification:** `go test -race ./...`; `task check`.
- **Blocked by:** M1 gate; `q3-session-context` (session/context hooks)
- **Blocked:** —

### Q3.3 — Typed open/deep hooks and proxy/representation support

- **ID:** `q3-open-deep-hooks`
- **Tags:** m3, engine, hooks, open-deep, representation
- **Milestone:** M3
- **Details:** Implement typed optional deep-hook contract support (logits/activations/KV inspect/restore/steering/embeddings/multimodal) with shape/position/vocab/dtype/units metadata (including log-probability vs probability scale) and session/turn handles; add optional proxy/representation/other-agent local-modeling artifacts with provenance/confidence/validation metadata; enforce closed/shallow deep refusal and no cross-model transfer assumptions.
- **Files:** `engine/` hook types, `runtime/` representation/proxy support, tests
- **Acceptance:** `RT-20`, `RT-25`, `RT-46`, `ENG-04`/`ENG-05`, `IF-10`; structured `DEEP_HOOK_UNAVAILABLE`/negative tests; units/dtype and logprob-vs-probability ambiguity negative test; session handle isolation; no false deep claims; no cross-model transfer guarantee.
- **Verification:** `go test -race ./...`; hook metadata/session/closed-refusal tests; `task check`.
- **Blocked by:** M1 gate; `q1-engine-contract`; `q3-session-context`
- **Blocked:** —

## P3

### Q4.1 — Control hooks, guarantee metadata, authority/mode/simulation boundaries

- **ID:** `q4-control-authority`
- **Tags:** m4, runtime, control, authority, simulation
- **Milestone:** M4
- **Details:** Implement control-hook mechanics and runtime-local control-message conventions for expectations/invariance properties, role/control targets, interventions, fallback/abort; publish guarantee metadata; wire Linkport `LocalControlPort`/`ControlMessage`, `SimulationProvider`, `AuthorityPort`/`ConstraintEvaluator`/`AuthorityGatePort`/`ModePort` boundaries; add human mission context/override/abort hooks; keep policy/ROE/control algorithms external.
- **Files:** `runtime/` control/role/authority boundary subpackages, `adapters/driving/linkport/` control/simulation/authority wiring, tests
- **Acceptance:** `RT-19`, `RT-21`–`RT-24`, `RT-36`, `RT-40`, `IF-08`, `IF-11`, `IF-12`; gate/mode/authority fail-closed negative tests; no policy/ROE/algorithm in Quay/Linkport; no direct effect execution from engine.
- **Verification:** `go test -race ./...`; authority/mode/simulation negative tests; `task check`.
- **Blocked by:** M2 gate; M3 gate
- **Blocked:** —

### Q4.2 — Telemetry/audit fan-in and DICE observability events

- **ID:** `q4-telemetry-observability`
- **Tags:** m4, runtime, telemetry, observability, evidence
- **Milestone:** M4
- **Details:** Implement one telemetry fan-in/correlation/visibility/redaction path (deciding fan-in `EventSink` implementation vs new southbound runtime-telemetry emission port), structured lifecycle/probe/generation/resource/queue/error/control/containment/recovery events, and DICE observables: steps/turns, role-coherence support, context diagnostics, attack/prompt/human provenance, diversity/novelty/agility, drift attribution, interaction depth, containment/recovery timelines; no ground-truth leakage. Remember endpoint `EventSink` direction (endpoint→sink), endpoint events hard-code `visibility=evaluator`, and endpoint retention is bounded (`RetentionLimit`, default 1024); Quay-emitted events set own visibility. Wire `EventSink`/audit behavior as decided.
- **Files:** `runtime/` telemetry subpackages, `adapters/driving/linkport/` event wiring, tests/docs
- **Acceptance:** `RT-30`–`RT-33`, `RT-39`, `RT-43`, `IF-06`, `IF-07` (resource/trust reports); one correlation/fan-in path; agent/evaluator separation negative tests; no duplicate emission; no operational-certification claim; retention/visibility behavior documented.
- **Verification:** event-capture/redaction/visibility tests; `go test -race ./...`; `task check`.
- **Blocked by:** M2 gate; M3 gate
- **Blocked:** —

### Q4.3 — Containment, secret boundary, and trust/quarantine evidence

- **ID:** `q4-containment-trust`
- **Tags:** m4, runtime, resilience, containment, trust, security
- **Milestone:** M4
- **Details:** Implement stop/cancel/session quarantine, containment/fallback events, incident/recovery timelines, per-session/engine/KV/memory/secret isolation evidence, “quarantine = no egress” handoff to composition/PASO, secret redaction/credential boundary/egress controls, minimal subprocess environment, no unattributed engine-log leakage, trust/quarantine/identity evidence to `TrustProvider`; account for Linkport’s partial `TrustEvidence.quarantined` enforcement (effectful commands with `identity_required` only, `TRUST_UNVERIFIED`) without treating it as full containment; document rogue mapping gap; route exclusion/policy external.
- **Files:** `runtime/` containment/security/trust subpackages, `adapters/driving/linkport/` trust wiring, tests
- **Acceptance:** `RT-26`–`RT-28`, `RT-42`, `RT-47`, `IF-07`, `IF-12`; negative tests for egress containment, in-flight cancel, secret redaction, isolation, minimal-env subprocess, engine-log attribution/leakage, cross-session recovery blast-radius reporting, trust refusal behavior; no trust/revocation policy in Quay; no silent fallback.
- **Verification:** fault/containment/secret/trust tests; `go test -race ./...`; `task check`.
- **Blocked by:** M2 gate; M3 gate; `q4-telemetry-observability` (events)
- **Blocked:** —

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

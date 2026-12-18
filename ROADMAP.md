# Quay Roadmap

**Canonical sequence, status, dependencies, and exit gates for Quay engineering.**

- **Status:** In progress — M0 specification/docs vault/roadmap baseline, M1 engine-neutral runtime core/engine adapter seam, M2 Linkport southbound binding/composition roots, and M3 session/context/memory/KV/measurement/diagnostics/typed deep hooks are complete; M4–M6 pending.
- **Current position:** M3 implemented scoped per-session runtime state (`runtime.Session`) with context assembly/truncation/compaction, memory/observation/evidence/shared-plan/representation artifacts (metadata/versioning/invalidation/snapshot/rollback/quarantine/wipe), on-disk/memory KV checkpoints with retention/reconstruct, per-session inference-step/turn measurement and explicit timebase, deterministic context diagnostics, Linkport `MemoryStore` binding/wiring, and typed deep-hook operations/metadata/closed refusal with proxy/representation validation. M3 known gaps are documented in [Engine and Runtime Interfaces](docs/architecture/engine-and-runtime-interfaces.md) §3.7 and [Open Questions](docs/planning/open-questions.md). `task check`/`task cover` (81.0%)/`task vuln` pass; M4 (control/authority/telemetry/containment) is next.
- **Active task queue:** [TASKS.md](TASKS.md)
- **Documentation:** [docs/Home.md](docs/Home.md)
- **Requirements:** [Runtime](docs/requirements/runtime-requirements.md), [Engine](docs/requirements/engine-requirements.md), [Interface](docs/requirements/interface-requirements.md)
- **Architecture/interfaces:** [Ports and Adapters Architecture](docs/architecture/ports-and-adapters.md), [ADR-0001](docs/architecture/decisions/ADR-0001-ports-and-adapters.md), [ADR-0002](docs/architecture/decisions/ADR-0002-engine-runtime-boundary.md), [Engine and Runtime Interfaces](docs/architecture/engine-and-runtime-interfaces.md), [Overview and Composition](docs/architecture/overview.md)
- **DICE traceability:** [DICE Coverage Matrix](docs/program/dice-coverage-matrix.md), [DICE Alignment](docs/program/dice-alignment.md)
- **Reference patterns:** [Linkport Mapping](docs/reference/linkport-mapping.md), [Ollama Exploration](docs/reference/ollama-exploration.md)
- **Verification evidence:** [Evidence log](docs/planning/evidence.md)
- **Last updated:** 2026-12-18

## How to use this roadmap

- This file is canonical for **milestone sequence, status, dependencies, requirement assignment, and exit gates**.
- [TASKS.md](TASKS.md) is the active agent task queue (completed tasks are removed; evidence survives in this file and the evidence log).
- Requirements are canonical in [docs/requirements/](docs/requirements/Home.md); each `RT-*`, `ENG-*`, and `IF-*` requirement is assigned to **one primary milestone** below. Later milestones may harden or verify it but do not change its primary assignment.
- A milestone is complete only when all its task IDs are verified and evidence is recorded in [docs/planning/evidence.md](docs/planning/evidence.md). Completed task blocks are removed from `TASKS.md` per convention; milestone detail and evidence retain their task IDs.
- Priority bands in `TASKS.md` are execution ordering only; milestone/task dependencies and gates govern across priorities.
- This table lists gate-blocking open questions only; the full register is [docs/planning/open-questions.md](docs/planning/open-questions.md).
- Do not hard-code DICE notional metrics (`Q77`, `LP-CON-002`), conflate DICE simulation with production assurance/operational certification (`LP-CON-004`), leak evaluator ground truth, or move coordination/control/policy/transport algorithms into Quay/Linkport core.
- Quay depends on Linkport and is external to PASO; P2P/overlay docs live in <https://github.com/LatentLink/paso>.

## Open questions that gate milestones

| Item | Gate / owner | Status |
|---|---|---|
| Reference llama.cpp subprocess/FFI isolation; per-session KV/context/prompt-cache/on-disk-checkpoint scoping; cross-session OOM eviction blast radius | M1 contract surface / M5 `q5-llamacpp-adapter`, `q5-scheduling-resources` — `RT-09`/`RT-42`/`ENG-04`, open question 24 | Open; [Ollama Exploration](docs/reference/ollama-exploration.md) evidence |
| Model-specific renderer/parser/grammar ownership (engine template vs Go renderer vs `/apply-template`/outer compatibility adapter) and effective config/truncation records | M1 `q1-engine-contract` / M5 `q5-llamacpp-adapter` — `IF-09`, `RT-09`/`RT-45`, open question 25 | Open; three-way split is reference evidence, not mandate |
| Local model artifact/manifest/registry format, variant selection, deprecation metadata | M5 — `RT-03`/`RT-45`, `IF-13`, open question 26 | Open/proposed |
| Local-service inbound auth/mTLS/loopback/Unix socket, host/origin checks for all binds, strict CORS, no default pprof/prompt-body logs, bounded/rotated debug artifacts | M2/M5 — `IF-16`, `RT-27`/`RT-32`, open question 27 | Open; Ollama exploration shows auth/logging gaps not to copy |
| Resource/eviction/keep-alive/OOM/thermal/parallel-slot × context policy, effective-policy reporting, cross-session recovery blast-radius control | M5 — `RT-14`–`RT-16`/`RT-44`/`RT-45`, open question 28 | Open; configurable policy, no hard-coded thresholds |
| Linkport public contract/port extension decisions: streaming/usage, session/context/turn handles, live-probe/manifest fields, typed memory metadata, telemetry emission/fan-in, deep-hook typed metadata | M1–M4 — Interface requirements `IF-02`–`IF-11`, `IF-13` | Open; runtime-local first unless decided otherwise |
| Guarantee-contract schema and control-message conventions (`ControlMessage` kind/payload) | M4 — `IF-11`, `RT-22` | Open |
| Host-local service/IPC security and deployment shape vs embedded runtime core | M2/M5 — `IF-16` | Open; embedded core + optional host-local service recommended |
| Single telemetry fan-in sink/correlation path and whether Quay needs a southbound emission port | M4 — `IF-06`, `RT-30` | Open |
| Ground-truth ownership and dedicated evaluator-only channel | M4/M6 — `RT-31`, `LP-REQ-011` synthesis | Open; ownership provisionally `07` |
| Model/engine version pinning, closed-provider deprecation, and reproducibility bundle fields | M5 — `RT-03`/`RT-18`/`RT-45`, `IF-13` | Open/proposed |
| Trust lineage/revocation/recoverability and remote attestation protocol | M4 — `IF-07`, `RT-47` | Open/BAA-dependent; policy external |
| DICE scale/benchmark harness scope and target envelopes | M5/M6 — `RT-44` | Open; notional/TA3-revisable |
| Engine/runtime conformance suite ownership boundary vs Linkport harness | M6 — `ENG-15`, `IF-14` | Open; Quay-owned engine-adapter suite recommended |
| PASO/Linkport dependency version pinning and cross-repo link maintenance | M1/M2 | Open; pin by tag/pseudo-version; no permanent local replace |

## Accepted non-blocking follow-ups

| ID | Follow-up | Resolve by | Tracking |
|---|---|---|---|
| **GitHub settings** | Configure branch protection/required checks for `main` (required CI jobs: `format`, `vet`, `archtest`, `lint`, `test`, `build`, `docs`, `workflows`); enable Dependabot alerts/security updates, secret scanning, and read-only default token permissions; record commit SHA/CI run in evidence after first push | Before M1 implementation / after first push | Operator action recorded in [evidence.md](docs/planning/evidence.md) pending operator actions |
| **Cross-repo links** | CI link checker validates repo-local links only; GitHub URLs to Linkport/PASO docs are not validated by `task docs:links`. Keep paths in sync when PASO/Linkport docs move; consider a scheduled link check | M1 onward | Tracked in evidence/doc maintenance |

## Milestones

| ID | Milestone | Requirements assigned / verified | Constraints / invariants | Primary slices | Code paths | Depends on | Exit criteria / gate | Status |
|---|---|---|---|---|---|---|---|---|
| **M0** | Specification, docs vault, roadmap/tasks, and repository baseline | All `RT-*`, `ENG-*`, `IF-*` definitions established (no implementation) | Quay/Linkport/PASO boundaries; no notional thresholds as fixed requirements; ground-truth separation; no operational certification; docs vault/link checks | `quay-docs-evidence` | `docs/`, `ROADMAP.md`, `TASKS.md`, `AGENTS.md`, `README.md`, tooling baseline | — | All M0 task IDs (`q0-docs-vault`, `q0-spec-requirements`, `q0-roadmap-tasks`, `q0-validation`) verified; docs vault/coverage matrix/requirements/interface design/ROADMAP/TASKS/evidence complete; `task check`/`task docs:links`/`task vuln` pass; frontier validation applied; no implementation claims | Complete |
| **M1** | Engine-neutral runtime core and engine adapter seam | `RT-02`, `RT-03`, `RT-04`, `RT-05`, `RT-07`, `ENG-01`, `ENG-02`, `ENG-03`, `ENG-06`, `ENG-07`, `ENG-09`, `ENG-10`, `ENG-11`, `ENG-12`, `ENG-13`, `ENG-14`, `IF-01`, `IF-03`, `IF-04`, `IF-09`, `IF-13` | Quay depends on Linkport; Linkport contract/ports imported only by driving binding/composition/tests; `engine/`/`runtime/` Linkport-independent; no vendor types in Linkport contract/ports; runtime wrapper API is not contract; no live models/network for core tests; no hidden learning/egress; closed/shallow deep refusal; fixed models/adaptor memory; declared-vs-effective/inferred capability split; cache scope declared; minimal-env adapter obligation; ports-and-adapters dependency rules enforced | `quay-engine-contract`, `quay-runtime-core`, `quay-engine-mock` | `engine/`, `runtime/`, `adapters/driven/engine/mock/`, `testkit/`, tests/docs | M0 gate | M1 ADR records exact runtime/engine Go boundary/signatures consistent with ADR-0001; pure engine contract + mock driven adapter + runtime host/registry/live probes/profiles; engine contract names prompt/prefix-cache scope and deep-hook units/dtype; declared-vs-effective capability distinction; generation/tokenization/modalities/streaming/cancel/usage/error mapping/determinism metadata; core tests offline; `task archtest`/`task lint:smoke` and depguard clean; docs/traceability updated; `go test -race`, `task check` clean | Complete |
| **M2** | Linkport southbound binding and composition roots | `RT-01`, `RT-06`, `RT-29`, `RT-34`, `RT-35`, `IF-02`, `IF-15`, `IF-16` | Quay depends on Linkport never reverse; Linkport imports restricted to `adapters/driving/linkport/` and composition/tests; no engine/vendor types leak; binding is a driving adapter and does not wire Linkport endpoint; no P2P/routing/discovery in runtime; no central planner/global truth; embedded core + optional host-local service same semantics; composition root owns manifest/profile registration and service registration | `quay-linkport-binding`, `quay-composition` | `adapters/driving/linkport/`, `composition/`, optional `cmd/quay/`, tests/docs | M1 gate | Linkport binding (driving adapter) implements `AgentBackend`, `CapabilityProber`, `ResourceLinkTimeProvider` (link/time may delegate internally to injected PASO/edge provider), and `TrustProvider` over runtime public facade; composition root constructs/validates/registers manifest and validates/holds `ProfileDeclaration`, registers Quay-backed services via `ServiceRegistryPort`, wires Linkport endpoint/plugs, runtime, engines/adapters, authority/telemetry/PASO boundary explicitly; no transport/vendor leakage; offline binding/composition tests; `task archtest`/`task lint:smoke` clean; docs/traceability updated. Optional `cmd/quay` deferred (embedded library constructors chosen for M2). | Complete |
| **M3** | Sessions, context/KV/memory, and open/deep hooks | `RT-08`, `RT-09`, `RT-10`, `RT-11`, `RT-12`, `RT-13`, `RT-20`, `RT-25`, `RT-37`, `RT-38`, `RT-41`, `RT-46`, `ENG-04`, `ENG-05`, `IF-05`, `IF-10` | Per-agent/session isolation; no shared KV/context/credentials; no global truth; fixed models/adaptor memory; deep hooks optional/live-capability-gated; no cross-model transfer guarantee; evaluator ground truth excluded | `quay-runtime-core`, `quay-engine-contract` | `runtime/` session/context/KV/memory/artifact subpackages, `engine/` hook types, `adapters/driving/linkport/` memory wiring, tests/docs | M1 gate (can run in parallel with M2) | Session/turn/context/KV/memory/observation/shared-artifact substrate with snapshot/rollback/quarantine/wipe/persistence; inference-step/turn accounting; context consistency/incompleteness diagnostics; typed deep hooks with metadata/session handles and closed/shallow refusal; proxy/representation support; Linkport `MemoryStore` wiring; negative isolation/no-global-truth tests. Known non-blocking gaps documented (§3.7/Open Questions #31–32): per-key version history, session/value quotas, KV handle process-restart persistence, checkpoint→engine hook restore, stable snapshot wire format/encryption. | Complete |
| **M4** | Local control hooks, telemetry/audit, and resilience/containment | `RT-19`, `RT-21`, `RT-22`, `RT-23`, `RT-24`, `RT-26`, `RT-27`, `RT-28`, `RT-30`, `RT-31`, `RT-32`, `RT-33`, `RT-36`, `RT-39`, `RT-40`, `RT-42`, `RT-43`, `RT-47`, `IF-06`, `IF-07`, `IF-08`, `IF-11`, `IF-12` | Control/guarantee/coordination algorithms external; authority/policy/ROE external; Linkport gates enforced; one fan-in telemetry path; agent/evaluator visibility separation; no evaluator ground truth; quarantine=no egress handoff; secrets redacted; trust/attestation policy external | `quay-runtime-core`, `quay-control-telemetry`, `quay-linkport-binding` | `runtime/` control/telemetry/containment/trust subpackages, `adapters/driving/linkport/` event/simulation/authority/trust wiring, tests/docs | M2 gate, M3 gate | Control hooks/guarantee metadata/control conventions; authority/simulation/mode gates wired; telemetry fan-in/correlation/visibility/redaction and DICE observables (inference steps, context diagnostics, perturbation/prompt provenance, role lifecycle, diversity/novelty, containment/recovery); containment stop/cancel/session quarantine/egress handoff/secret boundary/trust evidence; human mission/override/abort hooks; no policy/ROE; negative containment/visibility/secret tests | Pending |
| **M5** | Resource-aware scheduling, host-local service scale, and reproducibility diagnostics | `RT-14`, `RT-15`, `RT-16`, `RT-17`, `RT-18`, `RT-44`, `RT-45`, `ENG-08` | No global scheduler/central planner; no hard-coded numeric thresholds (`LP-CON-002`); model weights shareable read-only, state isolated (prompt/KV/disk/grammar caches scoped); host-local service optional/local/secure; engine fail-closed on resource limits; minimal subprocess env; deterministic/repro metadata recorded; recovery blast radius policy-controlled | `quay-runtime-core`, `quay-engine-adapters`, `quay-composition` | `runtime/` scheduler/resources/registry/repro subpackages, `adapters/driven/engine/llamacpp/`, `adapters/driven/engine/closedprovider/`, optional `composition/`/`cmd/quay/`, tests/docs | M2 gate, M3 gate (can run alongside M4) | Admission/quotas/priority/deadlines/cancel/streaming/backpressure; resource/link/time budgets/reports with units/priority and parallel-slot/context accounting; host-local multi-session weight sharing/isolation/restart/OOM recovery/fallback with blast-radius policy; capacity diagnostics/load harness; config/assumption/reproducibility bundle export/import/replay (incl. parallel slots, draft/speculative config, prompt-cache state); llama.cpp reference adapter + closed-provider adapter; adapter conformance for prompt-cache scoping, per-session KV isolation under shared runner, minimal subprocess env, no unattributed log leakage; offline/scale tests | Pending |
| **M6** | Validation, conformance, and scenario hardening | `ENG-15`, `IF-14` (hardens/verifies all prior requirements) | No operational certification or DICE program-validation claim (`LP-CON-004`); deterministic offline tests required; evaluator-only/ground-truth separation; notional metrics remain TA3-owned; no live model/network required for core conformance | `quay-conformance`, `quay-docs-evidence` | `conformance/` separate hexagon (`conformance/harnessports/`), `adapters/driven/engine/mock/`, `testkit/`, scenario tests, evidence/docs | M2–M5 gates | Engine/runtime conformance suite passes (lifecycle, live probes, streaming/cancel, session isolation, prompt-cache/KV scoping, deep-hook metadata/units, resource/errors, containment/visibility, closed/shallow deep refusal); fault-injection cases include cross-session OOM eviction blast radius, prompt-cache bleed, logprob unit ambiguity, unattributed engine-log leakage, declared-vs-effective capability drift; end-to-end scenarios 1–3 with Linkport + mock/PASO transport + authority/control/coordinator stubs (open/deep and closed/shallow; partitioned/DDIL/containment/competition/drift); scale/observability evidence; `task check`, `task cover`, `task vuln`; docs/traceability/evidence updated; no overclaim | Pending |

## Slice to code mapping

Package layout and dependency rules are recorded in [ADR-0001](docs/architecture/decisions/ADR-0001-ports-and-adapters.md) and [Ports and Adapters Architecture](docs/architecture/ports-and-adapters.md) and enforced by `tools/archtest/`/depguard:

| Slice | Code paths |
|---|---|
| `quay-engine-contract` | `engine/` (pure Quay-owned engine contract + driven port), engine contract tests |
| `quay-runtime-core` | `runtime/` core facade/subpackages (host/lifecycle/registry/probes/sessions/context/KV/memory/resources/scheduling/control/containment/telemetry) |
| `quay-engine-mock` | `adapters/driven/engine/mock/` shipped reference mock engine, `testkit/` test-only fixtures |
| `quay-engine-adapters` | `adapters/driven/engine/llamacpp/`, `adapters/driven/engine/closedprovider/` |
| `quay-linkport-binding` | `adapters/driving/linkport/` driving adapter implementing Linkport southbound ports |
| `quay-control-telemetry` | `runtime/` control/telemetry/containment/trust subpackages, `adapters/driving/linkport/` event/authority/trust wiring |
| `quay-composition` | `composition/` explicit library constructors, optional `cmd/quay/` host-local composition root |
| `quay-conformance` | `conformance/` separate hexagon (`conformance/harnessports/`), `testkit/` |
| `quay-docs-evidence` | `docs/`, `ROADMAP.md`, `TASKS.md`, `AGENTS.md`, `README.md` |

## Milestone detail

### M0 — Specification, docs vault, roadmap/tasks, and repository baseline

- **q0-docs-vault** Obsidian-style docs vault (`docs/Home.md` + area hubs), P2P/runtime separation, link checks, frontier review of split.
- **q0-spec-requirements** Canonical runtime/engine/interface requirements, DICE coverage matrix/traceability, interface design, architecture/scenario docs.
- **q0-roadmap-tasks** ROADMAP.md/TASKS.md, milestone/requirement assignment, evidence log, AGENTS/README updates.
- **q0-validation** Local quality checks (`task check`, `task docs:links`, `task vuln`) and frontier validation/fixes recorded in evidence.
- Keep tooling baseline: `task check`, `task docs:links`, CI/vuln/workflows; no implementation claims.
- **M0 gate:** all M0 task IDs verified; docs/requirements/coverage/interface/roadmap/tasks/evidence complete; `task check`/`task docs:links` pass; frontier validation applied; no stale P2P/runtime cross-concern docs; no implementation claimed.

### M1 — Engine-neutral runtime core and engine adapter seam

- **q1-engine-adr** Exact runtime/engine Go boundary/signatures: lifecycle/concurrency/error conventions, request/result/error mapping, and how Linkport southbound ports map to runtime/engine surfaces, consistent with accepted [ADR-0001](docs/architecture/decisions/ADR-0001-ports-and-adapters.md) package layout/dependency rules; engine types never leak into Linkport contract/ports; `engine/` remains pure and Linkport-independent.
- **q1-engine-contract** Pure Quay-owned engine contract + driven port in `engine/`: model descriptor/handle, lifecycle, generate/stream/cancel/usage, probes, session/context/KV handles, optional deep-hook types scaffolding (full typed hook contract in M3), resource/determinism metadata, structured errors (`IF-09`, `IF-03`, `ENG-01`/`02`/`03`/`06`/`07`/`09`/`10`/`11`/`12`/`13`/`14`).
- **q1-runtime-core** Runtime core facade/subpackages: host/model registry/lifecycle/live probes/profile handling (open/deep, closed/shallow, mock, non-neural), fixed-model/no-hidden-learning constraints, deterministic metadata; imports only stdlib/`engine/`/runtime subpackages (`RT-02`..`RT-05`, `RT-07`, `ENG-06`/`07`/`09`/`10`/`11`/`12`/`14`, `IF-01`/`IF-04`/`IF-13`).
- **q1-mock-engine** Shipped reference mock engine in `adapters/driven/engine/mock/` + runtime tests: generation/tokenization/modalities/streaming/cancel/usage/error mapping, live probe evidence, closed/shallow deep refusal, offline/no-network core tests; test-only engine fakes/fixtures in `testkit/` (harness fakes land with M6 `conformance/harnessports/`) (`ENG-01`/`02`/`03`, `RT-04`/`RT-07`, `ENG-13`).
- Preserve boundaries: no Linkport imports in `engine/`/`runtime/`; no vendor types in Linkport contract/ports; no coordination/control/policy/transport in runtime; no live models required for core tests; `task archtest`/depguard enforce package directions.
- **M1 gate:** all M1 task IDs verified; ADR-0001 accepted and M1 boundary ADR/signatures recorded; engine contract/mock/runtime skeleton tests pass; package directions match ADR-0001 (`task archtest`/`task lint:smoke`/depguard clean); engine contract names prompt/prefix-cache scope and deep-hook units/dtype; declared-vs-effective capability distinction and minimal-env adapter obligation recorded; no Linkport contract changes without decision; docs/traceability/evidence updated; `task check` clean.

### M2 — Linkport southbound binding and composition roots

- **q2-linkport-binding** Driving adapter `adapters/driving/linkport/` implementing `AgentBackend.Interact`, `CapabilityProber`, `ResourceLinkTimeProvider` (link/time optionally delegated internally to injected PASO/edge provider), and `TrustProvider` over runtime public facade/engine contract; session/context mapping; structured error mapping; visibility/isolation; no Linkport endpoint wiring (composition owns); no engine/vendor type leakage (`RT-29`, `RT-34`, `IF-02`; aligns with accepted M1 manifest/probe contract).
- **q2-composition-roots** Explicit `composition/` constructors + optional host-local `cmd/quay` root: construct/validate/register `CapabilityManifest`/`ProfileDeclaration` via `LifecyclePort`, register Quay-backed service ports via `ServiceRegistryPort`, and wire Linkport endpoint/plugs, runtime facade, engine adapters, authority/telemetry hooks, external PASO transport boundary; embedded vs host-local same semantics; composition-root-only wiring; no global singletons/central planner (`RT-01`, `RT-06`, `RT-35`, `IF-15`, `IF-16`).
- **q2-contract-gaps** Record/decide Linkport contract extension candidates (streaming/usage, memory metadata/declared-but-unbacked memory ops, telemetry emission/fan-in, deep-hook typed surface, manifest performance/resource metadata) in docs/open questions; keep runtime-local defaults documented.
- **M2 gate:** all M2 task IDs verified; binding tests offline against Linkport contracts/testkit; binding imports only Linkport public contract/ports and runtime facade; composition uses explicit constructors and owns manifest/profile/service registration; no P2P/routing in runtime; `task archtest`/depguard clean; docs/traceability/evidence updated; `task check` clean.

### M3 — Sessions, context/KV/memory, and open/deep hooks

- **q3-session-context** Runtime core session/turn IDs, per-agent/session isolation, context assembly/budgeting/truncation/compaction, KV/context handles, memory/context/observation/evidence/shared-plan artifact substrate, snapshot/rollback/quarantine/wipe, persistence/reconstruct; Linkport `MemoryStore` wiring in `adapters/driving/linkport/` (`RT-08`..`RT-13`, `RT-41`, `ENG-04`, `IF-05`).
- **q3-measurement-diagnostics** Inference-step/turn accounting/timebase; context consistency/incompleteness diagnostics; provenance/freshness/visibility; no global truth (`RT-25`, `RT-37`, `RT-38`; records provenance/freshness fields later used by M4 observability).
- **q3-open-deep-hooks** Typed capability-gated deep hooks with metadata/session handles; proxy/representation/other-agent modeling artifacts; closed/shallow deep refusal; harness tests; no cross-model transfer guarantees (`RT-20`, `RT-46`, `ENG-05`, `IF-10`).
- **M3 gate:** all M3 task IDs verified; session isolation/no-global-truth negative tests; snapshot/rollback/quarantine/wipe and persistence tests; deep-hook metadata/session-handle tests; docs/traceability/evidence updated; `task check` clean.

### M4 — Local control hooks, telemetry/audit, and resilience/containment

- **q4-control-authority** Control hooks/guarantee metadata/control-message conventions; Linkport `LocalControlPort` binding/handoff; authority/constraint/mode/simulation gates wired; human mission/override/abort hooks; no policy/ROE/control algorithms (`RT-19`, `RT-21`, `RT-22`, `RT-23`, `RT-24`, `RT-36`, `RT-40`, `IF-08`, `IF-11`, `IF-12`).
- **q4-telemetry-observability** Single telemetry fan-in/correlation/visibility/redaction path; runtime/engine/control/resource/containment/observability events; DICE observables (steps/turns, role coherence support, context diagnostics, attack/prompt/human provenance, diversity/novelty, drift attribution, interaction depth, recovery/containment timelines); event/audit sink decision (`RT-30`..`RT-33`, `RT-39`, `RT-43`, `IF-06`, `IF-07` Resource/Trust).
- **q4-containment-trust** Containment/stop/cancel/session quarantine/egress gate handoff; secret boundary/redaction/egress controls; isolation/compromise-propagation evidence; trust/quarantine/revocation evidence; partial `TrustEvidence.quarantined` enforcement awareness; rogue mapping gap documentation; external route policy handoff (`RT-26`..`RT-28`, `RT-42`, `RT-47`, `IF-07`).
- **M4 gate:** all M4 task IDs verified; control/authority/mode/visibility/secret/containment negative tests; telemetry observables tests; no policy/ROE/ground truth leak; docs/traceability/evidence updated; `task check` clean.

### M5 — Resource-aware scheduling, host-local service scale, and reproducibility diagnostics

- **q5-scheduling-resources** Admission/quotas/priority/deadlines/cancellation/streaming/backpressure; resource budgets/reports maps (CPU/GPU/VRAM/memory/storage/bandwidth/energy/thermal/battery) with units/priority and Linkport enforcement consequences; host-local multi-session weight sharing/isolation/restart/OOM recovery/fallback/degraded (`RT-14`..`RT-17`, `ENG-08`).
- **q5-diagnostics-repro** Capacity diagnostics/load-benchmark harness hooks; config/assumption/reproducibility bundle export/import/replay; nondeterminism/precision/version/deprecation metadata (`RT-18`, `RT-44`, `RT-45`).
- **q5-llamacpp-adapter** Reference llama.cpp engine adapter behind engine contract: lifecycle, tokenization/templates, streaming/cancel, live probes, resource/device reporting, deep-hook/extension boundary, deterministic metadata, structured errors; no fork unless ADR justifies (implements M1/M5 engine contract requirements).
- **q5-closed-adapter** Closed/shallow provider adapter behind engine contract: standard API path, no deep internals, honest refusal, model version/deprecation metadata, resource/error mapping (implements M1/M5 engine contract requirements).
- **q5-scale-hardening** Host-local service scale/isolation/load tests; no global scheduler/thresholds; evidence/benchmark notes (`RT-16`, `RT-44`).
- **M5 gate:** all M5 task IDs verified; scheduling/resource/limit/backpressure tests; host-local multi-session isolation/recovery tests; adapter conformance passes for prompt-cache scoping, per-session KV isolation under shared runner, minimal subprocess environment, and no unattributed engine-log leakage; recovery blast-radius policy/accounting and parallel-slot/context accounting tested; llama.cpp/closed adapters pass engine contract tests without vendor leakage; diagnostics/repro bundle tests; docs/traceability/evidence updated; `task check` clean.

### M6 — Validation, conformance, and scenario hardening

- **q6-engine-conformance** Separate conformance hexagon (`conformance/` + `conformance/harnessports/`): vendor-independent engine/runtime conformance suite with mock engine/reference adapters/fault injection; lifecycle/live probes/streaming/cancel/session isolation/prompt-cache/KV scoping/deep-hook metadata/resource/errors/containment/visibility/closed-shallow deep refusal; optional subject-agnostic conformance driver under `conformance/` depends only on engine/harness ports; production conformance imports no runtime/adapters/testkit/Linkport; tests may wire runtime facade/reference adapters/testkit/Linkport public packages for scenarios; offline; no certification/DICE-validation overclaim (`ENG-15`, `IF-14`).
- **q6-scenario-validation** End-to-end scenario validation with Linkport + mock/in-memory PASO transport + authority/control/coordinator stubs: scenarios 1–3 open/deep and closed/shallow; partitioned/DDIL/containment/competition/drift/context-consistency cases; no ground truth leak; evidence.
- **q6-scale-observability-hardening** Benchmarks/capacity/observability verification against DICE notional regimes; re-run safety/secret/containment/visibility/version negatives; document remaining external/open gaps (`RT-33`/`RT-37`..`RT-45` verification; `LP-CON-002`/`004`).
- **q6-docs-traceability-closure** Update requirements traceability, DICE coverage matrix, evidence log, AGENTS/README/ROADMAP/TASKS, and Ollama exploration references; run `task check`, `task cover`, `task vuln`; confirm no operational certification claim.
- **M6 gate:** all M6 task IDs verified; conformance suite passes; scenarios/benchmarks/fault tests recorded in evidence including cross-session OOM eviction blast radius, prompt-cache bleed, logprob unit ambiguity, unattributed engine-log leakage, and declared-vs-effective capability drift; `task check`, `task cover`, `task vuln` pass; docs/traceability/evidence consistent; no overclaim.

## Dependency and ordering rules

- M0 precedes all implementation milestones.
- M1 requires the M0 gate.
- M2 and M3 require the M1 gate; they may run in parallel.
- M4 requires M2 and M3 gates.
- M5 requires M2 and M3 gates; it may run alongside M4 but M6 waits for both.
- M6 requires M2–M5 gates.
- A milestone may start only when its dependencies are complete or explicitly waived in an ADR.
- Dependencies and gates govern across task priorities.
- Each requirement ID is assigned to exactly one primary milestone in the table above; later milestones may harden/verify but must not re-home it without updating this roadmap and evidence.

## Status update procedure

1. Pick/claim tasks from [TASKS.md](TASKS.md) (claim syntax `(@agent)`).
2. Record acceptance/verification evidence in [docs/planning/evidence.md](docs/planning/evidence.md) and remove completed task blocks from `TASKS.md` per the tasks.md convention.
3. Update the milestone table/status/current position here when a task changes milestone state.
4. Update [docs/requirements/](docs/requirements/Home.md), [docs/program/dice-coverage-matrix.md](docs/program/dice-coverage-matrix.md), and affected architecture docs when behavior/requirements change.
5. Flag blockers in `TASKS.md` (`Blocked by` / `Blocked`) and update current position here if a milestone is blocked.
6. Keep cross-repo boundaries exact: Quay runtime/engine, Linkport contract/ports/conformance, PASO external P2P/overlay.

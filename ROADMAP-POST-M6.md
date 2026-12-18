---
title: Post-M6 Audit Remediation Roadmap
status: active
tags: [quay, roadmap, post-m6, audit, remediation, dice]
---

# Post-M6 Audit Remediation Roadmap

Canonical remediation roadmap for the [2026-12-18 full systems/DICE audit](docs/planning/audits/2026-12-18-full-systems-dice-audit.md). M0–M6 remain the completed baseline in [ROADMAP.md](ROADMAP.md); this document tracks post-M6 audit findings without reopening completed milestones. Finding closure is tracked in [audit-traceability.md](docs/planning/audit-traceability.md); H5 final validation is recorded in [2026-12-18-h5-validation.md](docs/planning/audits/2026-12-18-h5-validation.md); H0 decisions are in [ADR-0004](docs/architecture/decisions/ADR-0004-post-m6-assurance-semantics.md); code seams/sequencing are in [remediation-integration-map.md](docs/planning/remediation-integration-map.md); Linkport impact is in [linkport-northbound-impact.md](docs/planning/linkport-northbound-impact.md); external/deployment gaps are in [external-deployment-gaps.md](docs/planning/external-deployment-gaps.md).

- **Status:** H0–H5 complete with evidence. H5 final full-tree frontier/reviewer validation passed/conditional residuals recorded in [H5 validation record](docs/planning/audits/2026-12-18-h5-validation.md); all canonical audit rows closed (`fixed`/`external-boundary`/`deferred` with trigger). Linkport IF-17/IF-18 implemented, pushed (`13ae054`/`787228a`/`3e103d7`/`9533559`), with Linkport gates passed; Quay pin bumped to `v0.0.0-20261218153052-9533559aafb6` and composition `Options.Containment` wired to the binding. No operational certification/DICE program-validation claim.
- **Baseline:** HEAD `8d73170` (M0–M6 complete). Baseline local gate evidence is recorded in [docs/planning/evidence.md](docs/planning/evidence.md); the frontier audit itself was static and did not execute tests.
- **Active task queue:** [TASKS.md](TASKS.md) (complete; H0–H5 task blocks removed after verification).
- **Foundational constraints:** preserve existing `RT-*`/`ENG-*`/`IF-*` IDs and M0–M6 history; no new central planner/global truth/policy/control algorithm/P2P transport in Quay; no hard-coded DICE notional thresholds; no evaluator/ground-truth leakage; no operational certification/DICE-validation overclaim (`LP-CON-004`); keep Quay/Linkport/PASO boundaries; offline deterministic tests; Linkport changes require Linkport-repo ADR/conformance/version pin bump.

## Requirement assignment (post-M6 H phases)

Existing `RT-*`/`ENG-*`/`IF-*` IDs remain unchanged and assigned to their original M0–M6 milestones. New requirements added by `h0-requirements-gaps` are assigned exactly once to a primary H phase in this table; main [ROADMAP.md](ROADMAP.md) links here for post-M6 assignment.

| Requirement | Primary phase | Scope | Audit mapping |
|---|---|---|---|
| **RT-48** | H2 | Control outcome semantics: `recorded`/`acknowledged` vs `applied`; optional bounded actuation boundary; preserve real fallback/abort containment effects | AUD-L3, AUD-D3 |
| **RT-49** | H2 | Agent/scope-level containment, egress, wipe, isolation reporting across all sessions in a scope | AUD-L4, AUD-E1, AUD-D1 |
| **RT-50** | H2 | Atomic context assemble/generate path, stale/tainted hygiene defaults, conflict-resolution semantics, redaction/degradation | AUD-L6, AUD-P3 |
| **RT-51** | H3 | Trust-evidence scoping, timestamp/skew validation, refusal telemetry, credential-status alignment | AUD-L8, AUD-B4, AUD-D5 |
| **RT-52** | H3 | Session lifecycle/close/TTL/eviction/quotas, bounded accounting and KV/checkpoint stocks, active/recent blast-radius accounting | AUD-L10, AUD-R3, AUD-D6 |
| **RT-53** | H2 | Mechanical evaluator/agent visibility boundary (safe agent view vs evaluator/audit view) | AUD-L11 |
| **RT-54** | H2 | Reversible containment lifecycle: contain/quarantine/release/wipe distinction, audited release preserving long-horizon state | AUD-L5, AUD-E2, AUD-D7 |
| **ENG-16** | H1 | Cache-partition transport/receipt obligation and claim-vs-enforced `CacheReport`/adapter metadata | AUD-L1, AUD-L2, AUD-D2 |
| **ENG-17** | H1 | Unknown resource usage semantics distinct from `0`; fail-closed enforcement/reporting | AUD-E6, AUD-D4 |
| **IF-17** | H4 (accepted) | Optional Linkport containment propagation hook + validated `Scope` semantics + `Endpoint.Interact` containment behavior; no policy/P2P/runtime hosting in Linkport | AUD-L4, AUD-E1 |
| **IF-18** | H4 (accepted) | Optional Linkport northbound non-destructive containment release/recover operation preserving endpoint state | AUD-L5, AUD-E2 |

## Phase summary

| Phase | Goal | Primary audit coverage | Exit gate |
|---|---|---|---|
| **H0** | Capture audit/traceability, decide semantics/ADRs, add real missing requirement IDs, decide Linkport northbound amendments | AUD-L1–L11, AUD-R1–R3, AUD-B1–B5, AUD-E1–E6, AUD-P1–P4, AUD-D1–D7 | Audit report + traceability matrix + roadmap + impact assessment; decisions recorded in [ADR-0004](docs/architecture/decisions/ADR-0004-post-m6-assurance-semantics.md); new requirements RT-48–RT-54/ENG-16–ENG-17/IF-17–IF-18 assigned; Linkport amendments accepted/rejected explicitly |
| **H1** | Make declared-vs-effective mechanical for cross-boundary properties and redaction | AUD-L1, AUD-L2, AUD-L7, AUD-E3, AUD-E6, AUD-D2, AUD-D4, AUD-B3, AUD-B5, AUD-P4 | Cache partition/receipt enforced and negatively tested; resource unknown fail-closed; prompt-cache effective config honest; redaction degradation observed; conformance gate requires implementing-layer evidence |
| **H2** | Honest control/containment/context/visibility semantics | AUD-L3, AUD-L4, AUD-L5, AUD-L6, AUD-L11, AUD-E1, AUD-E2, AUD-D1, AUD-D3, AUD-D7 | Control outcomes truthful; scope-level containment/egress/isolation; reversible containment/release; context wired into shipped generation; visibility mechanically enforced; Linkport containment amendments applied if accepted |
| **H3** | Lifecycle, resilience, operational bounds | AUD-L8, AUD-L9, AUD-L10, AUD-R1, AUD-R2, AUD-R3, AUD-B4, AUD-E4, AUD-E5, AUD-P2, AUD-D5, AUD-D6 | Session close/eviction/accounting/KV bounds + snapshot continuity; deadlines/timeouts; trust/recovery hardening; telemetry reservation/eviction counters; auto-recovery/blast-radius dynamics fixed; closed-provider error mapping; shared-host composition or explicit boundary |
| **H4** | External/deployment gap registry and `cmd/quay` decision/implementation | External gaps; remaining Linkport extension candidates (containment propagation/release, resource Option A, control outcome, trust scope); `cmd/quay` | Each external gap mapped to DICE stack layer/requirement/properties/touchpoint/owner/trigger; `cmd/quay` decision/implementation recorded; Linkport changes if selected |
| **H5** | Final frontier re-validation and closure | All canonical `AUD-*` IDs + DICE alignment | Independent frontier full-tree re-audit + reviewer pass; every finding fixed/external/deferred with evidence; docs/requirements/coverage/evidence/TASKS aligned; `task check`, `task cover`, `task vuln` pass |

## H0 — Audit baseline, decisions, and contract ADRs

### `h0-audit-capture`

- **ID:** `h0-audit-capture`
- **Tags:** post-m6, audit, traceability, docs
- **Milestone:** H0
- **Details:** Preserve the full frontier audit verbatim in `docs/planning/audits/2026-12-18-full-systems-dice-audit.md`; create the structured finding→code/feature→requirement→task→Linkport-impact matrix in `docs/planning/audit-traceability.md`; create this roadmap and link from main ROADMAP/TASKS; ensure every canonical audit ID (`AUD-L1`–`AUD-L11`, `AUD-R1`–`AUD-R3`, `AUD-B1`–`AUD-B5`, `AUD-E1`–`AUD-E6`, `AUD-P1`–`AUD-P4`, `AUD-D1`–`AUD-D7`, `AUD-REC1`–`AUD-REC11`) and every non-ID audit observation has a non-droppable closure row.
- **Files:** `docs/planning/audits/`, `docs/planning/audit-traceability.md`, `ROADMAP-POST-M6.md`, `ROADMAP.md`, `TASKS.md`, `AGENTS.md`, `README.md`
- **Acceptance:** Audit captured in full; all findings and non-ID observations mapped with severity/epistemic basis, code/feature gap, requirements, remediation task, Linkport impact, verification and status; no missing IDs or unmapped audit observations.
- **Verification:** `task docs:links`; frontier re-validation of capture completeness; cross-check IDs against audit report.
- **Blocked by:** —
- **Blocked:** frontier validation pending

### `h0-linkport-impact`

- **ID:** `h0-linkport-impact`
- **Tags:** post-m6, linkport, audit, contracts
- **Milestone:** H0
- **Details:** Document which audit items are Quay-local vs require northbound Linkport changes: containment southbound propagation/scope semantics, northbound release/recover containment, explicit unknown resource usage (Option A/B), optional control outcome acknowledgement, trust scope/time (default defer), `Endpoint.Interact` vs `effectfulBlocked`, and already-open extensions. Record that `ContainmentRequest`/`ControlMessage`/`InteractionRequest`/`FailureSignal` are hand-written (`contract/operations.go`), while `ResourceBudget`/`TrustEvidence` are schema-generated; separate the Linkport file/test/version-pin impact. Decide accepted amendments and keep H2 Quay-local work unblocked from Linkport pairing amendments.
- **Files:** `docs/planning/linkport-northbound-impact.md`, `ROADMAP-POST-M6.md`, `docs/planning/open-questions.md`
- **Acceptance:** Every audit item classified no-change / candidate Linkport amendment / deferred external contract; accepted amendments have exact contract/port/endpoint/schema/conformance/documentation impact and dependency ordering.
- **Verification:** Frontier validation of Linkport impact analysis; if accepted, Linkport `task check`/`cover`/`vuln`/`docs:links` recorded before pin bump.
- **Blocked by:** `h0-audit-capture`
- **Blocked:** decisions for §2.1–§2.5 in impact doc

### `h0-decisions-adrs`

- **ID:** `h0-decisions-adrs`
- **Tags:** post-m6, architecture, adr, decisions
- **Milestone:** H0
- **Details:** Make explicit decisions/ADRs for: (a) control outcome semantics — actuation vs recorded/acknowledged, distinguishing `recorded` state from `applied` engine effects while preserving real fallback/abort containment effects; (b) containment scope and reversibility — contain/quarantine/release/wipe, agent/scope boundary, and Linkport pairing/release as H4 convenience; (c) context assembly ownership, atomic generate path, conflict-flag resolution/clear semantics and hygiene defaults; (d) cache partition receipt/engine contract change with explicit default (refuse `SessionScopedPromptCache` on `*HTTPProtocol` and declare disabled unless validated partition transport is selected; do not fabricate result scope); (e) unknown resource usage semantics with default Option B fail-closed (plus error-category choice `degraded` vs `backend_error`) and Option A deferred to H4; (f) shared-host composition vs single-agent boundary; (g) `cmd/quay` scope/security decision; (h) Linkport northbound amendment list, `Endpoint.Interact` vs `effectfulBlocked`, and trust-scope deferral unless multi-agent-per-endpoint is required.
- **Files:** `docs/architecture/decisions/ADR-0004-*.md` (or split), `ROADMAP-POST-M6.md`, `docs/planning/open-questions.md`
- **Acceptance:** Each decision records chosen alternative, rejected alternatives, DICE/boundary implications, second-order effects, and implementation/verification tasks; no unresolved semantic ambiguity blocks H1/H2.
- **Verification:** Frontier review of ADR decisions; `task docs:links`.
- **Blocked by:** `h0-audit-capture`
- **Blocked:** —

### `h0-requirements-gaps`

- **ID:** `h0-requirements-gaps`
- **Tags:** post-m6, requirements, dice, traceability
- **Milestone:** H0
- **Details:** Add stable requirement IDs for genuine gaps without changing existing IDs: RT-48 control outcome/actuation contract (recorded vs applied; preserve fallback/abort); RT-49 agent/scope containment/egress/isolation/wipe; RT-50 atomic context assemble/generate + hygiene/conflict-resolution defaults; RT-51 trust evidence scope/timestamp/refusal telemetry; RT-52 session lifecycle/close/eviction/quotas/bounded stocks; RT-53 mechanical evaluator/agent visibility boundary; RT-54 reversible containment lifecycle/release vs wipe; ENG-16 cache partition transport/receipt; ENG-17 unknown resource usage semantics; assign accepted IF-17 (containment propagation/scope/Interact) and IF-18 (northbound release/recover) for H4; deferred candidates remain open without IDs. Update the H requirement-assignment table above, main roadmap pointers, DICE coverage matrix/requirements/roadmap mapping, and open questions for all external gaps; seams are recorded in [remediation-integration-map.md](docs/planning/remediation-integration-map.md).
- **Files:** `docs/requirements/runtime-requirements.md`, `engine-requirements.md`, `interface-requirements.md`, `docs/program/dice-coverage-matrix.md`, `ROADMAP-POST-M6.md`, `docs/planning/open-questions.md`
- **Acceptance:** New requirements validated, assigned exactly once to H milestones, mapped to audit IDs; old requirement IDs unchanged; DICE matrix updated; external gaps remain clearly external.
- **Verification:** Requirement-ID script audit; `task docs:links`; frontier validation.
- **Blocked by:** `h0-decisions-adrs`
- **Blocked:** —

## H1 — Cross-boundary assurance correctness

### `h1-cache-partition-receipt`

- **ID:** `h1-cache-partition-receipt`
- **Tags:** post-m6, engine, cache, conformance, security
- **Milestone:** H1
- **Details:** Resolve AUD-L1/L2: extend Quay engine cache contract/receipt (or explicit enforced/claimed fields) so a bridge/Protocol must prove received cache partition identity and adapter result mapping cannot fabricate `PromptCacheScope` from the request; implement H0 cache decision (default: refuse `SessionScopedPromptCache` on `*HTTPProtocol` and declare disabled honestly unless partition transport is validated/selected; alternatively transmit key/header/body field with served model/version checks); update ADR-0003/architecture claims; conformance fake tracks received key/scope and a negative fake dropping the key fails; cross-session isolation verified at transport layer, not hit self-report.
- **Files:** `engine/generate.go`, `adapters/driven/engine/llamacpp/adapter.go`, `http.go`, `conformance/engine_suite.go`, tests, ADR-0003, docs/architecture/engine-and-runtime-interfaces.md
- **Acceptance:** ENG-16; no false session-cache claim; cross-session bleed/missing receipt detected for reference adapter; mock/fake behavior honest; offline tests.
- **Verification:** `go test -race ./adapters/driven/engine/llamacpp ./conformance ./engine`; conformance negative test; `task check`.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`
- **Blocked:** —

### `h1-unknown-resource-semantics`

- **ID:** `h1-unknown-resource-semantics`
- **Tags:** post-m6, resources, binding, linkport, engine
- **Milestone:** H1
- **Details:** Resolve AUD-E6 with default Option B (no Linkport schema change): stop reporting fabricated `Usage: 0`; add explicit unknown metadata in engine/runtime as decided and make Linkport binding return a structured fail-closed provider error for unknown declared-envelope usage (decide `degraded` vs `backend_error`); note no-provider enforcement skip and public `ResourceBudgets` observability impact. Include llama.cpp/closedprovider empty-resource baseline behavior/tests. Option A Linkport schema/contract change is deferred to H4 if selected.
- **Files:** `engine/model.go`, `runtime/resources` or `runtime/lifecycle.go`, `adapters/driving/linkport/resource.go`, Linkport repo if Option A, conformance/hardening tests, docs
- **Acceptance:** ENG-17; unknown usage cannot pass as within-budget; known usage still reports accurately; effectful gate fails closed; docs honest.
- **Verification:** Unit/integration tests unknown vs zero vs over-budget; binding tests; Linkport tests if amended; `task check`.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`
- **Blocked:** —

### `h1-prompt-cache-effective`

- **ID:** `h1-prompt-cache-effective`
- **Tags:** post-m6, runtime, repro, cache
- **Milestone:** H1
- **Details:** Resolve AUD-L7: apply `Config.PromptCacheMode` in `Host.Generate`/`Stream` (with request override semantics) or explicitly distinguish requested vs effective config; ensure `ReproBundle` never records an unapplied request cache mode; update audit/replay tests.
- **Files:** `runtime/generate.go`, `runtime/repro.go`, `runtime/repro`, tests, docs
- **Acceptance:** Host effective config matches actual request; repro bundle/replay consistency; tests cover config default/session/disabled overrides.
- **Verification:** `go test -race ./runtime ./runtime/repro ./conformance`; `task check`.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`
- **Blocked:** —

### `h1-redaction-degradation`

- **ID:** `h1-redaction-degradation`
- **Tags:** post-m6, runtime, security, telemetry
- **Milestone:** H1
- **Details:** Resolve AUD-E3: when secret redaction mutates prompt/context/input before adapter execution, emit observable degradation metadata/telemetry (no secret values) and record effective-input assumptions; tests for generate/stream/tokenize/template paths.
- **Files:** `runtime/generate.go`, `runtime/redaction.go`, `runtime/measure`/telemetry, tests, docs
- **Acceptance:** Redaction mutation observable without leaking secrets; no false normal path; other degradation records conserve RT-09 semantics.
- **Verification:** Tests checking degradation event/metadata and no secret leakage; `task check`.
- **Blocked by:** —
- **Blocked:** —

### `h1-conformance-gate-evidence`

- **ID:** `h1-conformance-gate-evidence`
- **Tags:** post-m6, conformance, tests, process
- **Milestone:** H1
- **Details:** Resolve AUD-L2/AUD-B3/AUD-B5/AUD-P4/AUD-REC10: conformance checks must validate implementing-layer evidence (Protocol/HTTP receipt, resource unknown, containment/wire behavior) and include negative mutants for each claimed cross-boundary property; add post-start probe↔manifest drift detection/revalidation trigger (B3) with test/documented trigger; update suite policy docs and milestone gate/checklist to require declaration-vs-enforcement evidence for ADR claims.
- **Files:** `conformance/`, `docs/architecture/engine-and-runtime-interfaces.md`, `docs/planning/evidence.md`, roadmap/checklist docs
- **Acceptance:** New negative tests fail when transport drops cache key/unknown resource is forged/etc.; conformance reports explain evidence type; process gate documented.
- **Verification:** `go test -race ./conformance/...`; mutant tests; `task check`.
- **Blocked by:** `h0-requirements-gaps`, `h1-cache-partition-receipt`, `h1-unknown-resource-semantics`
- **Blocked:** —

## H2 — Control, containment, context, and visibility

### `h2-control-semantics`

- **ID:** `h2-control-semantics`
- **Tags:** post-m6, runtime, control, audit
- **Milestone:** H2
- **Details:** Resolve AUD-L3/AUD-D3: implement chosen ADR semantics. Distinguish `recorded` state (expectation/invariance/role/target/mission) from `applied` engine effects; preserve real fallback/abort containment effects; if actuation is chosen, bind only explicit supported effects to engine/deep-hook/sampling/context with auditable applied record; update binding/telemetry/DICE matrix/conformance; no controller/policy algorithms in Quay.
- **Files:** `runtime/control`, `runtime/control.go`, `adapters/driving/linkport/control.go`, `conformance`, docs/program/dice-coverage-matrix.md, docs/open-questions
- **Acceptance:** No false `applied`; audit/telemetry matches effect; external controller contract documented; Linkport optional outcome decision applied; tests.
- **Verification:** Control unit/integration/conformance tests; `task check`; docs links.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`
- **Blocked:** —

### `h2-scope-containment`

- **ID:** `h2-scope-containment`
- **Tags:** post-m6, runtime, containment, binding, linkport
- **Milestone:** H2
- **Details:** Resolve AUD-L4/AUD-E1/AUD-D1 entirely Quay-local: add runtime scope/agent-level containment/egress/wipe/isolation report covering all sessions in a scope; binding default containment targets adapter scope (`SessionScope`); tests for memory + interaction session agents and blast-radius/grouping (`sessionsForScope` pattern). Linkport southbound propagation hook/scope semantics is an H4 pairing convenience, not a blocker for this task.
- **Files:** `runtime/containment.go`, `runtime/observability.go`, `runtime/containment`, `runtime/session.go`, `runtime/host.go`, `adapters/driving/linkport/control.go`, conformance tests, docs
- **Acceptance:** RT-49; binding default containment covers all agent sessions; `EgressAllowed` scope-aware; isolation report accurate; legacy per-session APIs documented; no cross-agent effect.
- **Verification:** Multi-session agent containment/egress/isolation/regression tests; `task check`.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`, `h2-reversible-containment`
- **Blocked:** —

### `h2-reversible-containment`

- **ID:** `h2-reversible-containment`
- **Tags:** post-m6, runtime, containment, linkport
- **Milestone:** H2
- **Details:** Resolve AUD-L5/AUD-E2/AUD-D7 entirely Quay-local: separate reversible contain/release from destructive data quarantine/wipe; add audited release/unquarantine in contextstore/memory/kv that preserves state (wipe only when explicitly requested); map Linkport `ContainmentRequest` to reversible containment unless explicit quarantine semantics; preserve rollback/quarantine/trust guards; update docs/open questions. Linkport northbound release/recover is an H4 optional amendment.
- **Files:** `runtime/containment.go`, `runtime/contextstore`, `runtime/memory`, `runtime/kv`, `runtime/containment`, `adapters/driving/linkport/control.go`, tests/docs
- **Acceptance:** RT-54; containment/release preserves long-horizon state; wipe remains explicit/destructive; audit distinguishes contain/quarantine/release/wipe; Linkport mapping tests; trust/data guards remain.
- **Verification:** State-preservation, release, audit, guard, binding tests; `task check`.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`
- **Blocked:** —

### `h2-context-wiring`

- **ID:** `h2-context-wiring`
- **Tags:** post-m6, runtime, context, binding
- **Milestone:** H2
- **Details:** Resolve AUD-L6/AUD-P3 (RT-50): decide ownership and implement atomic context-assemble + generation path (prefer new `Host` facade method: OpenSession → AssembleContext → fold assembly.Messages/Degradation into `GenerateRequest`/result → existing Generate body) wiring budget/truncation, `DropStale`/`DropTainted` defaults, diagnostics/provenance/degradation into shipped generation; define conflict-flag resolution/clear semantics; binding uses session/context refs correctly; keep Quay substrate not agent framework.
- **Files:** `runtime/generate.go`, `runtime/session.go`, `runtime/contextstore`, `runtime/diagnostics`, `adapters/driving/linkport/adapter.go`, tests/docs
- **Acceptance:** RT-50; production generate path uses assembled agent-visible context under budget; evaluator-only entries excluded; stale/tainted default behavior documented/tested; no evaluator leakage.
- **Verification:** Multi-turn context/budget/hygiene/redaction/degradation tests; binding interaction test; `task check`.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`
- **Blocked:** —

### `h2-visibility-enforcement`

- **ID:** `h2-visibility-enforcement`
- **Tags:** post-m6, runtime, security, visibility, archtest
- **Milestone:** H2
- **Details:** Resolve AUD-L11/RT-53: make evaluator/agent visibility boundary mechanical via facade type split (e.g., narrow `AgentSession` interface/view accepted by binding, `*Session` for evaluator/audit) rather than relying on method-choice convention; keep binding on agent view; add facade/binding/conformance negative tests that evaluator data cannot leak via agent APIs/telemetry. Note `tools/archtest` enforces imports only and cannot enforce intra-package method choice.
- **Files:** `runtime/session.go`, `runtime/containment.go`, `runtime/observability.go`, `adapters/driving/linkport/memory.go`, tests, conformance tests, docs
- **Acceptance:** RT-53; facade type split prevents agent-facing callers from invoking unfiltered evaluator methods; evaluator/audit path remains available; negative tests; `task check` clean.
- **Verification:** Facade type-compile/binding/conformance visibility negative tests; `task check`.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`
- **Blocked:** —

## H3 — Lifecycle, resilience, and operational hardening

### `h3-session-lifecycle-stocks`

- **ID:** `h3-session-lifecycle-stocks`
- **Tags:** post-m6, runtime, session, resources, kv
- **Milestone:** H3
- **Details:** Resolve AUD-L10/R3/D6: add session close/TTL/eviction (paired with snapshot/restore for continuity), accountant/session-map cleanup, KV handle/checkpoint byte caps, active/recent blast-radius accounting instead of ever-bound sessions; configurable local policy, no hidden DICE thresholds; tests for bounded growth and recovery policy.
- **Files:** `runtime/host.go`, `runtime/session.go`, `runtime/session_lifecycle.go`, `runtime/resources`, `runtime/kv`, `runtime/scheduling.go`, `runtime/recovery.go`, `runtime/recovery`, tests/docs
- **Acceptance:** RT-52 + RT-13/16/44/45; close/evict frees state/accounting/KV; snapshot restore preserves continuity; blast radius considers active/recent; tests.
- **Verification:** Eviction/close/accounting/KV-byte/blast-radius tests; `task check`.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`
- **Blocked:** —

### `h3-deadlines-timeouts`

- **ID:** `h3-deadlines-timeouts`
- **Tags:** post-m6, runtime, adapter, binding, scheduler
- **Milestone:** H3
- **Details:** Resolve AUD-L9: configurable default deadline/priority on binding/config; llama.cpp HTTP client/request/response timeout and structured timeout mapping; tests proving hung upstream releases scheduler/session active work; document caller obligations/limits.
- **Files:** `adapters/driving/linkport/adapter.go`, `runtime/generate.go`, `runtime/scheduler`, `adapters/driven/engine/llamacpp/http.go`, tests/docs
- **Acceptance:** Defaults configurable, not hard-coded DICE thresholds; stuck upstream times out structured; scheduler lease/session release verified; `task check`.
- **Verification:** Timeout/hung-server/deadline tests; `task check`.
- **Blocked by:** —
- **Blocked:** —

### `h3-trust-recovery-hardening`

- **ID:** `h3-trust-recovery-hardening`
- **Tags:** post-m6, runtime, security, trust, recovery
- **Milestone:** H3
- **Details:** Resolve AUD-L8/AUD-B4/AUD-D5 Quay-locally: align `Session.Recover` with non-valid credential refusal; scope Quay/binding trust evidence per agent/session/model boundary as decided (default: per-endpoint suffices, Linkport trust scope fields deferred to H4 unless multi-agent-per-endpoint is required); bound timestamp skew and prevent future-dated trust signal wedge; require clear-signal provenance/ref; emit telemetry for refused trust signals; add tests.
- **Files:** `runtime/trust.go`, `runtime/security`, `adapters/driving/linkport/trust.go`, tests/docs
- **Acceptance:** RT-51 + RT-47/42; credential statuses fail closed; skew/refusal telemetry; scope isolation; tests. Linkport trust scope/time amendments explicitly deferred to H4 unless needed.
- **Verification:** Trust/order/scope/recovery tests; `task check`.
- **Blocked by:** `h0-decisions-adrs`, `h0-requirements-gaps`
- **Blocked:** —

### `h3-telemetry-reservations`

- **ID:** `h3-telemetry-reservations`
- **Tags:** post-m6, runtime, telemetry, audit
- **Milestone:** H3
- **Details:** Resolve AUD-R1: add per-class/per-session reservation or priority so containment/trust/recovery evidence cannot be silently evicted by chatty admission/probe/resource events; track eviction separately from validation drops; avoid emitting resource-query telemetry churn; update isolation report/telemetry tests/docs.
- **Files:** `runtime/telemetry`, `runtime/observability.go`, `runtime/scheduling.go`, `runtime/recovery.go`, `runtime/lifecycle.go`, tests/docs
- **Acceptance:** Critical events retained under noisy load; eviction counter distinct from validation drops; no unbounded memory; tests.
- **Verification:** Telemetry retention/eviction/reservation tests; `task check`.
- **Blocked by:** —
- **Blocked:** —

### `h3-recovery-autorecovery-dynamics`

- **ID:** `h3-recovery-autorecovery-dynamics`
- **Tags:** post-m6, runtime, recovery, concurrency
- **Milestone:** H3
- **Details:** Resolve AUD-R2/E5: ensure auto-recovery/model restart handles in-flight requests deterministically (drain/refuse/notify affected sessions), emits per-session availability/recovery evidence, avoids restart amplification loops; document/test safe opt-in combinations (prompt cache + auto-recovery + blast radius).
- **Files:** `runtime/recovery.go`, `runtime/lifecycle.go`, `runtime/recovery`, tests/docs
- **Acceptance:** No silent loss/undistinguished affected sessions; tests for in-flight auto-recovery/stale handle/combination; docs truthful.
- **Verification:** Concurrency/race tests; `task check`.
- **Blocked by:** —
- **Blocked:** —

### `h3-closedprovider-errors`

- **ID:** `h3-closedprovider-errors`
- **Tags:** post-m6, adapter, errors
- **Milestone:** H3
- **Details:** Resolve AUD-E4: map closed-provider failures into structured capacity/rate-limit/timeout/auth/internal categories with conservative retryable metadata (without leaking raw provider text/causes); tests for each class and sanitization.
- **Files:** `adapters/driven/engine/closedprovider/closedprovider.go`, tests/docs
- **Acceptance:** No raw provider text leak; structured categories/retryability; no behavior regression; tests.
- **Verification:** Adapter tests; `task check`.
- **Blocked by:** —
- **Blocked:** —

### `h3-shared-host-composition`

- **ID:** `h3-shared-host-composition`
- **Tags:** post-m6, composition, scale, dice
- **Milestone:** H3
- **Details:** Resolve P2: either allow `composition` to accept/use a pre-built host/handle for multi-agent weight sharing or explicitly document/test that `composition.New` is single-agent with the supported multi-agent construction path; update architecture/coverage.
- **Files:** `composition/`, tests, docs/architecture/overview.md, docs/planning/open-questions.md
- **Acceptance:** RT-16 weight-sharing path reachable or boundary explicit; tests; no hidden global host.
- **Verification:** Composition tests; `task check`; docs links.
- **Blocked by:** `h0-decisions-adrs`
- **Blocked:** —

## H4 — External/deployment gaps and `cmd/quay`

### `h4-external-gap-registry`

- **ID:** `h4-external-gap-registry`
- **Tags:** post-m6, docs, dice, external-boundaries
- **Milestone:** H4
- **Details:** Expand [external-deployment-gaps.md](docs/planning/external-deployment-gaps.md) in depth: for each intentionally external/deployment gap, record DICE stack layer (`00`–`09`), required DICE properties and requirement IDs, current Quay/Linkport/PASO code touchpoints, missing owner/contract, enablement trigger/dependency, and whether any audit finding is actually a boundary bug vs external responsibility.
- **Files:** `docs/planning/external-deployment-gaps.md`, linkport-mapping, open-questions, architecture/coverage docs
- **Acceptance:** DICE-stack external responsibilities, deployment/operator gaps, and generic productization/extras are separated; every tracked external/deployment gap plus unmapped non-ID audit observations (human mission/oversight interface, conflict stickiness, deep-hook reachability, audit coverage blind spots) has stack layer, requirements/properties, touchpoint, owner, trigger, audit-ID linkage, and explicit “boundary bug vs external responsibility” classification; no overclaim; Links checked.
- **Verification:** `task docs:links`; frontier validation.
- **Blocked by:** `h0-audit-capture`, `h0-linkport-impact`
- **Blocked:** discussion/decisions in H4

### `h4-linkport-extensions`

- **ID:** `h4-linkport-extensions`
- **Tags:** post-m6, linkport, contracts, integration
- **Milestone:** H4
- **Details:** Implement accepted northbound Linkport amendments (containment southbound propagation hook + scope semantics, northbound release/recover containment, resource unknown Option A if selected, optional control outcome contract, trust scope/time fields if justified, wire formats/telemetry/evaluator channel if decided); note hand-written `contract/operations.go` vs schema-generated `ResourceBudget`/`TrustEvidence` impact; each change stays contract-generic, optional/backward-compatible, no policy/P2P/runtime hosting in Linkport; bump Quay pin and binding/composition compatibility; update Linkport/Quay docs/tests. H2 Quay-local fixes are not blocked by these pairing conveniences.
- **Files:** Linkport repo contract/ports/endpoint/conformance/tests/docs; Quay `go.mod`/`go.sum`, binding/composition tests
- **Acceptance:** Only accepted changes implemented; Linkport gates pass; Quay gates pass with new pin; docs/traceability updated.
- **Verification:** Linkport `task check`/`cover`/`vuln`/`docs:links`; Quay `task check`/`cover`/`vuln`/`docs:links`.
- **Blocked by:** `h0-decisions-adrs`, `h0-linkport-impact` (H1–H3 Quay-local work is not blocked)
- **Blocked:** —

### `h4-cmd-quay`

- **ID:** `h4-cmd-quay`
- **Tags:** post-m6, cmd, composition, deployment
- **Milestone:** H4
- **Details:** Decide and document whether optional `cmd/quay` remains deferred or is implemented as thin host-local composition root (flags/config, wiring `composition/`, signal/exit codes; no daemon/microservice/Linkport daemon; no business logic; no third-party transport/vendor; optional local IPC security plan if selected; ADR if any import-rule change such as conformance CLI).
- **Files:** `cmd/quay/` if implemented, `composition/`, ADR/docs/tests
- **Acceptance:** Decision recorded; if implemented, tests/offline CLI behavior/exit codes/signal handling and dependency rules clean; optional embedded core remains primary; docs updated.
- **Verification:** `task check`; CLI smoke tests if implemented; docs links.
- **Blocked by:** `h0-decisions-adrs`, `h4-external-gap-registry`
- **Blocked:** —

## H5 — Final validation and closure

### `h5-final-frontier-validation`

- **ID:** `h5-final-frontier-validation`
- **Tags:** post-m6, frontier, audit, validation
- **Milestone:** H5
- **Details:** Run final full-tree frontier systems/DICE audit over all remediation changes and explicitly cover files/channels the first audit did not read (`conformance/checks.go`, `report.go`, `scenarios_test.go`, `runtime_conformance_test.go`, `harnessports/`, `testkit/`, `composition/manifest.go`, full `mock.go`/`repro`/`loadharness`/`diagnostics`, `docs/architecture/overview.md`, `ports-and-adapters.md`, ADR-0001/0002, `battlefield-constraints.md`, `ollama-exploration.md`, `current-status.md`, `.github/workflows`, Taskfile, and run vulnerability scan); verify every canonical attention ID (`AUD-L*`, `AUD-R*`, `AUD-B*`, `AUD-E*`, `AUD-P1`–`P4`, `AUD-D1`–`D7`, `AUD-REC*`) plus non-ID observations is fixed, external-boundary documented, or deferred with explicit trigger; verify Linkport amendments preserve boundaries; run independent reviewer pass; update evidence/roadmap/tasks/coverage/current status and close audit matrix.
- **Files:** `docs/planning/audits/`, `docs/planning/audit-traceability.md`, `docs/planning/evidence.md`, `ROADMAP-POST-M6.md`, `TASKS.md`, `docs/program/dice-coverage-matrix.md`
- **Acceptance:** Frontier closure report records no unexplained gaps; all findings closed with evidence; no overclaim; all local gates pass; TASKS queue clean for completed items.
- **Verification:** Final frontier audit result; reviewer pass; `GOTOOLCHAIN=go1.27.5 task check`, `task cover` (≥75%), `task vuln`, `task docs:links`; Linkport gates if amended.
- **Blocked by:** H0–H4 tasks
- **Blocked:** —

## Ordering and dependency rules

- H0 precedes H1–H4 implementation; decisions/ADRs must resolve semantic ambiguities before code.
- H1 precedes H2/H3 where cache/resource/conformance contracts are dependencies; H2/H3 may overlap once H1 contract shapes are fixed.
- H2 Quay-local containment/control/context/visibility work does not depend on Linkport amendments; accepted Linkport containment propagation/release and resource Option A are H4 extensions after H0 decisions. H1 unknown-resource defaults to Quay-local Option B; cache receipt is Quay-local. H0 decisions may choose Option A or refuse HTTP opt-in defaults.
- H4 external gap registry can start after H0 and run alongside H1–H3; `cmd/quay` follows H0 decision and external gap registry.
- H5 waits for all H0–H4 tasks; final frontier re-audit is mandatory before declaring remediation complete.
- Do not drop audit findings; update [audit-traceability.md](docs/planning/audit-traceability.md) as each task closes.

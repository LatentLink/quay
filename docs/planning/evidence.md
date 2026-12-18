---
title: Verification Evidence
status: active
tags: [quay, planning, evidence, verification]
---

# Verification Evidence

Verification evidence log for Quay milestones and tasks. Tasks are removed from [TASKS.md](../../TASKS.md) after completion; evidence records the commands/results and doc updates. Do not claim a command passed until it has been run.

## M0 — Specification, docs vault, roadmap/tasks, and repository baseline

| Date | Task ID | Scope | Verification | Result / notes |
|---|---|---|---|---|
| 2026-12-18 | `q0-docs-vault` | Obsidian-style docs vault; P2P/runtime separation; PASO vault split; link validation | `task docs:links`: `Checked 28 Markdown files`, `Links and path checks OK`, 7 link-checker unit tests OK; frontier vault-split review | Passed; original Quay docs removed only after frontier review confirmed coverage/separation; local `.obsidian/` ignored. |
| 2026-12-18 | `q0-spec-requirements` | Canonical runtime/engine/interface requirements; DICE coverage matrix; interface design; architecture/scenario docs | Requirement-ID audit: 47 `RT-*` + 15 `ENG-*` + 16 `IF-01`–`IF-16` = 78 unique IDs; frontier cross-read vs DICE sections/Q&A/stack and Linkport ports/contract/endpoint; findings applied | Passed after fixes: manifest↔probe invariants (`ProfileDeclaration`/`UNDECLARED_CAPABILITY`/`CompareCapabilityProbes`), `EventSink` direction, resource/trust ownership + enforcement/partial containment, metric ownership, citation/source-index/coverage fixes. |
| 2026-12-18 | `q0-roadmap-tasks` | `ROADMAP.md`/`TASKS.md` milestones, requirement assignment, evidence log, AGENTS/README | Script audit: 78/78 requirement IDs assigned exactly once to one primary milestone, no duplicates/gaps; 22/22 active roadmap detail task IDs match `TASKS.md` IDs (M0 task IDs retained in roadmap/evidence per convention); frontier roadmap/tasks review | Passed after fixes: M0 task IDs added, milestone/task cross-milestone references cleaned, M5 task dependencies align M2/M3 gates, open-question/task registers cross-linked. |
| 2026-12-18 | `q0-validation` | Local quality gate and frontier validation/fixes | `GOTOOLCHAIN=go1.27.5 task versions`: Go 1.27.5, Task 3.55.0, golangci-lint v2.16.0, govulncheck v1.11.0, goimports v0.54.0, actionlint v1.7.12; `GOTOOLCHAIN=go1.27.5 task check` exit 0 (fmt:check, tidy:check, vet, lint, test:race, build, workflows, docs:links 28 files/7 tests); `GOTOOLCHAIN=go1.27.5 task vuln` → `No vulnerabilities found.`; frontier initial review findings applied and follow-up verification completed | Passed; final validation rerun after all doc/task/evidence fixes. |

## Pre-M1 — Ports and Adapters architecture adoption

| Date | Task ID | Scope | Verification | Result / notes |
|---|---|---|---|---|
| 2026-12-18 | `q1-engine-adr` (architecture baseline) | Adopt Linkport Ports and Adapters layout/dependency rules for Quay: `docs/architecture/ports-and-adapters.md`, accepted `ADR-0001-ports-and-adapters.md`, AGENTS/requirements/roadmap/tasks/planning alignment, `tools/archtest/`, depguard rules + `tools/check_depguard.py`, Taskfile/CI enforcement | `GOTOOLCHAIN=go1.27.5 task check` exit 0 (fmt/tidy/vet, lint `0 issues`, `task lint:smoke` 50/50 cases pass, `task archtest` pass, `test:race`/build/workflows pass, `docs:links` 31 Markdown files + 7 tests pass); `GOTOOLCHAIN=go1.27.5 task vuln` → `No vulnerabilities found.`; frontier review confirmed hexagon classification/deviation soundness and found 6 blocking tooling/evidence issues, all fixed and re-verified | Passed as architecture baseline and enforcement; `q1-engine-adr` remains active for exact runtime/engine Go boundary/signatures. Fixed frontier findings: depguard engine glob overlap with driven engine adapters, linkport direct-file glob misses (`{**/,}`), missing self/package imports, exact runtime-facade enforcement (`$`/prefix rules), archtest adapter external-test allowances and `cmd/` facade tightening, and smoke-test/evidence verification. Non-blocking review items also applied: ADR accepted, slice mapping, testkit/M6 and conformance testdriver docs, test-only edge documentation, root/grouping rules (depguard root rule removed in favor of archtest), smoke coverage for facade/grouping/harnessports/sibling/nested tests, temp-fixture gitignore/preflight/clean, naming/conformance-CLI notes, and `q1-engine-adr` facade type constraint. Independent reviewer high/medium hardening applied: cross-GOOS archtest (`go list -e` linux/darwin/windows) + module-root path guard, depguard/tightened adapter sibling/root/tools denies, byte-prefix/generated-file caveats, documented build-tag/collision limits, nested strict-family smoke cases, go.mod-derived smoke go version, stronger depguard assertion, signal/lock/preflight cleanup, stronger archtest and determinism tests. |

## M1 — Engine-neutral runtime core and engine adapter seam

| Date | Task ID | Scope | Verification | Result / notes |
|---|---|---|---|---|
| 2026-12-18 | `q1-engine-adr` | Exact engine/runtime Go boundary/signatures, lifecycle/concurrency/error conventions, structural runtime facade, Linkport boundary; accepted [ADR-0002](../architecture/decisions/ADR-0002-engine-runtime-boundary.md) and updated interface/architecture docs | Frontier review conditional sign-off and follow-up sign-off; blocking probe-kind/ADR-before-code/doc-status findings fixed and re-checked; `docs:links` 32 files + 7 tests pass; `task check` | Passed after fixes; exact signatures match `engine/`/`runtime/`; runtime facade uses only `engine/` + stdlib for subject methods; Linkport-independent core; no Linkport contract change implied. |
| 2026-12-18 | `q1-engine-contract` | Pure `engine/` contract + driven port: descriptors, profiles/capabilities, caches, resources/health, tokenize/template, generation/stream/cancel/usage/degradation/applied/determinism metadata, structured errors, deep-hook scaffold; validation tests | `go test -race ./engine`; `task check` (archtest/depguard/lint:smoke); frontier + reviewer static validation; `task cover` | Passed after fixes: probe-kind mismatch guard, stream validation wrapper added at runtime boundary, typed-nil/context-cause error fixes, metadata/validation refinements; no runtime/Linkport/vendor imports. |
| 2026-12-18 | `q1-runtime-core` | `runtime/` per-instance host: registry, load/warmup/unload/restart/shutdown/watchdog, health/resources, live probes with declared/effective/inferred evidence, closed/shallow deep refusal, validation of adapter results, effective config/parallel-slot multiplication, tokenize/template/generate/stream/cancel/deep-hook facade | `go test -race ./runtime`; `task check`; `task cover` 76.7% (≥75%); frontier + reviewer findings applied | Passed after fixes: probe kind bypass, concurrent load/shutdown lifecycle serialization, terminal host state, readiness gating, stream frame validation, model version check, orphan unload, inferred-positive downgrade, lifecycle/race tests. |
| 2026-12-18 | `q1-mock-engine` | Shipped deterministic `adapters/driven/engine/mock/` reference adapter + test-only `testkit/` scripted engine; tokenize/template/generate/stream/cancel/usage/cache/degradation/probe/health/resources/deep-hook scaffold for open/closed/mock/analytic profiles; offline tests | `go test -race ./adapters/driven/engine/mock ./testkit`; `task check`; `task cover`; depguard smoke adds engine/mock baseline cases (53/53 pass) | Passed after fixes: mock adapter imports stdlib+engine only; testkit imports stdlib+engine only; mock stream active-identity/cancel/terminal bookkeeping, per-session cache hits, deep-hook metadata shape/positions, probe kind and cancel handle checks, capability-gated deep hook. |
| 2026-12-18 | M1 gate | All M1 task IDs verified; boundary/dependency rules enforced; offline tests; no live models/network; docs/traceability/evidence updated | `GOTOOLCHAIN=go1.27.5 task check` (fmt/tidy/vet/lint 0 issues, lint:smoke 53/53, archtest, test:race, build, workflows, docs:links 32 files/7 tests) exit 0; `GOTOOLCHAIN=go1.27.5 task cover` 76.7%; `GOTOOLCHAIN=go1.27.5 task vuln` no vulnerabilities; frontier + independent reviewer findings applied | Complete; M2 (Linkport binding + composition roots) next. |

## Future milestone evidence

Add one row per completed task/milestone: date, requirement IDs verified, command(s) run, result, and docs/traceability updated. For M6, explicitly separate DICE simulation/observability evidence from production assurance and state `certification_claim: none` (`LP-CON-004`); do not present `conformance/dice` `role_coherence_steps` (turn-count proxy) as DICE role-coherence-length measurement.

## Operator actions pending

- **GitHub settings:** branch protection/required checks, Dependabot alerts/security updates, secret scanning, read-only default token permissions; record commit SHA + CI run after first push.
- **Cross-repo docs links:** CI link check is repo-local; GitHub URLs to Linkport/PASO docs are not validated.

## Related notes

- [Current status](current-status.md)
- [Open questions](open-questions.md)
- [Roadmap](../../ROADMAP.md)

# Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/ (runtime, engine, interface), docs/architecture/ports-and-adapters.md, ADR-0001, ADR-0002, docs/architecture/engine-and-runtime-interfaces.md, and docs/program/dice-coverage-matrix.md before starting work.
     policy: Milestone gates govern execution order; priority bands are execution ordering only across tasks.
     policy: Enforce Quay/Linkport/PASO and ports-and-adapters boundaries: Linkport imports only in driving binding/composition/tests; runtime/engine core Linkport-independent; no engine/vendor types in Linkport contract/ports; no coordination/control/policy/transport algorithms in Quay core; no runtime/P2P coupling.
     policy: Use installed Go skills (use-modern-go, go) for all Go work and keep the go.mod toolchain floor.
     policy: Do not tick top-level checkboxes; claim with (@agent), then remove the whole task block on completion and record verification evidence in docs/planning/evidence.md.
     policy: Update ROADMAP.md, docs/planning/evidence.md, requirements docs, and DICE coverage matrix when behavior or milestone status changes.
     policy: Do not mark a task complete without its Acceptance and Verification evidence.
     policy: Do not hard-code DICE notional metrics/thresholds, leak evaluator ground truth, claim operational certification, or add live-model/network requirements to core tests. -->

## Queue

H0–H4 post-M6 remediation tasks are complete and removed from the active queue after acceptance/verification evidence in [docs/planning/evidence.md](docs/planning/evidence.md); closure ledger remains [docs/planning/audit-traceability.md](docs/planning/audit-traceability.md). Remaining active task:

### H5 — Final frontier re-validation and closure

- **ID:** `h5-final-frontier-validation`
- **Tags:** post-m6, frontier, audit, validation
- **Milestone:** H5
- **Details:** Run final full-tree frontier systems/DICE audit over all remediation changes and explicitly cover files/channels the first audit did not read (`conformance/checks.go`, `report.go`, `scenarios_test.go`, `runtime_conformance_test.go`, `harnessports/`, `testkit/`, `composition/manifest.go`, full `mock.go`/`repro`/`loadharness`/`diagnostics`, `docs/architecture/overview.md`, `ports-and-adapters.md`, ADR-0001/0002, `battlefield-constraints.md`, `ollama-exploration.md`, `current-status.md`, `.github/workflows`, Taskfile, and run vulnerability scan); verify every canonical attention ID (`AUD-L*`, `AUD-R*`, `AUD-B*`, `AUD-E*`, `AUD-P1`–`P4`, `AUD-D1`–`D7`, `AUD-REC*`) plus non-ID observations is fixed, external-boundary documented, or deferred with explicit trigger; verify Linkport amendments preserve boundaries; run independent reviewer pass; update evidence/roadmap/tasks/coverage/current status and close audit matrix.
- **Files:** `docs/planning/audits/`, `docs/planning/audit-traceability.md`, `docs/planning/evidence.md`, `ROADMAP-POST-M6.md`, `TASKS.md`, `docs/program/dice-coverage-matrix.md`
- **Acceptance:** Frontier closure report records no unexplained gaps; all findings closed with evidence; no overclaim; all local gates pass; TASKS queue clean for completed items.
- **Verification:** Final frontier audit result; reviewer pass; `GOTOOLCHAIN=go1.27.5 task check`, `task cover` (≥75%), `task vuln`, `task docs:links`; Linkport gates if amended.
- **Blocked by:** H0–H4 tasks (complete)
- **Blocked:** final frontier/reviewer pass and local gates

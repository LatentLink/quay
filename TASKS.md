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

No active tasks — M0–M6 baseline and post-M6 H0–H5 remediation are complete in [ROADMAP.md](ROADMAP.md) and [ROADMAP-POST-M6.md](ROADMAP-POST-M6.md). Verification evidence is in [docs/planning/evidence.md](docs/planning/evidence.md); final validation is in [docs/planning/audits/2026-12-18-h5-validation.md](docs/planning/audits/2026-12-18-h5-validation.md); audit closure is in [docs/planning/audit-traceability.md](docs/planning/audit-traceability.md). External operator actions (Linkport publication/pin bump/composition containment wiring) remain tracked in [external-deployment-gaps.md](docs/planning/external-deployment-gaps.md). Add future task blocks here with IDs/tags/milestone metadata before starting work.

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

Post-M6 audit remediation is active. M0–M6 are complete in [ROADMAP.md](ROADMAP.md); H0 tasks are queued below from [ROADMAP-POST-M6.md](ROADMAP-POST-M6.md).

## H0 — Audit baseline, decisions, and contract ADRs

### H0 — Audit capture and traceability

- **ID:** `h0-audit-capture`
- **Tags:** post-m6, audit, traceability, docs
- **Milestone:** H0
- **Details:** Preserve full frontier audit verbatim; maintain finding→code/feature→requirement→task→Linkport-impact→closure traceability; link from main ROADMAP/TASKS/AGENTS/docs.
- **Files:** `docs/planning/audits/2026-12-18-full-systems-dice-audit.md`, `docs/planning/audit-traceability.md`, `ROADMAP-POST-M6.md`, `ROADMAP.md`, `TASKS.md`, `AGENTS.md`, `README.md`
- **Acceptance:** Every audit finding (`L*`/`R*`/`B*`/`E*`/`P*`/`D*`/`REC*`) captured/mapped; no dropped IDs; docs links pass.
- **Verification:** `task docs:links`; frontier re-validation of audit completeness.
- **Blocked by:** —
- **Blocked:** frontier validation pending

### H0 — Linkport northbound impact assessment

- **ID:** `h0-linkport-impact`
- **Tags:** post-m6, linkport, audit, contracts
- **Milestone:** H0
- **Details:** Classify each audit item as Quay-local vs candidate northbound Linkport amendment vs deferred external contract; document contract/port/endpoint/schema/conformance/version-pin impact (hand-written operations vs schema-generated types), `Endpoint.Interact` vs `effectfulBlocked`, H2 decoupling, Option B default, trust-scope deferral, and accepted H4 amendments.
- **Files:** `docs/planning/linkport-northbound-impact.md`, `ROADMAP-POST-M6.md`, `docs/planning/open-questions.md`
- **Acceptance:** Containment propagation/scope, reversible containment release, unknown resource usage Option A/B, optional control outcome, trust scope/time, `Endpoint.Interact` containment semantics and deferred extensions each have decision/impact/ordering; H2 Quay-local work is not blocked on optional H4 Linkport pairing.
- **Verification:** Frontier validation; Linkport gates if amended: `task check`, `task cover`, `task vuln`, `task docs:links`.
- **Blocked by:** `h0-audit-capture`
- **Blocked:** H0 decision outcomes

### H0 — Semantic decisions and ADRs

- **ID:** `h0-decisions-adrs`
- **Tags:** post-m6, architecture, adr, decisions
- **Milestone:** H0
- **Details:** Record ADR decisions for control outcome/actuation (recorded vs applied preserving fallback/abort), containment scope/reversibility, context assembly ownership/conflict resolution/hygiene, cache receipt/contract with HTTP opt-in default, unknown resource Option B default/error category, shared-host composition, `cmd/quay` scope, and accepted H4 Linkport amendments.
- **Files:** `docs/architecture/decisions/ADR-0004-*.md`, `ROADMAP-POST-M6.md`, `docs/planning/open-questions.md`
- **Acceptance:** Decisions include alternatives, DICE/boundary implications, second-order effects and implementation tasks; H1/H2 unblocked.
- **Verification:** Frontier review; `task docs:links`.
- **Blocked by:** `h0-audit-capture`
- **Blocked:** —

### H0 — Requirement gap closure

- **ID:** `h0-requirements-gaps`
- **Tags:** post-m6, requirements, dice, traceability
- **Milestone:** H0
- **Details:** Add stable requirement IDs for genuine gaps: RT-48 control outcome/actuation, RT-49 agent/scope containment/egress/wipe/isolation, RT-50 atomic context assemble/generate + hygiene/conflict resolution, RT-51 trust scope/skew/refusal telemetry, RT-52 session lifecycle/quotas/bounded stocks, RT-53 mechanical visibility boundary, RT-54 reversible containment lifecycle/release vs wipe, ENG-16 cache partition receipt, ENG-17 unknown resource semantics, and accepted Linkport IF extension IDs; record primary H-phase assignment in ROADMAP-POST-M6; update DICE coverage matrix/open questions; preserve old IDs.
- **Files:** requirements docs, `docs/program/dice-coverage-matrix.md`, `ROADMAP-POST-M6.md`, `docs/planning/open-questions.md`
- **Acceptance:** IDs unique/assigned once in ROADMAP-POST-M6 requirement table; mapped to audit IDs; external gaps remain external; requirement audit clean; old IDs unchanged.
- **Verification:** Requirement-ID script audit; `task docs:links`; frontier validation.
- **Blocked by:** `h0-decisions-adrs`
- **Blocked:** —

---
title: 2026-12-18 H5 Final Validation Record
status: active
tags: [quay, planning, audit, h5, remediation, validation]
---

# H5 Final Validation Record — 2026-12-18

This record captures the H5 final full-tree validation of the post-M6 remediation (baseline M6 commit `8d73170`; remediation commits through `b9db650` plus the H5 residual fixes applied after conditional review; Linkport local commits `13ae054`/`787228a`). Read-only audits/reviews were performed statically; local gates were executed on the final Quay tree and Linkport tree and recorded in [Verification Evidence](../evidence.md).

## 1. H5 condition validation (first pass, Quay `b82e1c5`)

- **Frontier full-tree systems/DICE re-audit verdict:** CONDITIONAL. Every canonical ID (`AUD-L1`–`L11`, `R1`–`R3`, `B1`–`B5`, `E1`–`E6`, `P1`–`P4`, `D1`–`D7`, `REC1`–`REC11`) present in the ledger and no fabricated closures found; findings F1–F12 covered default destructive TTL eviction, HTTP total-stream timeout, foreign `session.Scope`, missing final gate record, capacity/scope serialization, steering advertisement, stale ContextRefs doc/ledger statuses, docs staleness, cancel-only drain, protocol-echo cache receipts, within-skew trust wedge, and Linkport pin-bump residual.
- **Independent reviewer verdict:** CONDITIONAL PASS. No blocking defects; findings covered stopped/fallback reactivation on scope release, host-wide revocation masking, foreign session scope, HTTP stream cap, existing-session capacity, destructive eviction, active wipe, idle-session stale-handle notification, telemetry classes/floods, non-text redaction policy, `cmd/quay` model identity, artifact role/order, RevalidateProbes race, dead fields, closedprovider Load mapping, close-accounting assertion, and ledger/doc staleness.

## 2. H5 fixes and follow-up validation

All conditional findings were fixed or explicitly recorded as residuals in [ADR-0004](../../architecture/decisions/ADR-0004-post-m6-assurance-semantics.md) §10 and [Audit Traceability](../audit-traceability.md) §8, including:

- Default idle TTL eviction disabled (opt-in local policy), scope-local/quarantine-aware/snapshot-retained eviction with `MaxEvictedSnapshots`/`MaxEvictedSnapshotBytes` (disableable/clearable), stopped/fallback preservation on scope release, active-work scope-wipe refusal.
- HTTP connect/response-header timeout only (long SSE streams not capped by client timeout), foreign session-scope rejection in all binding helpers, fail-closed host/scoped trust merge, idle bound-session stale-handle notification on recovery, protected telemetry classes, distinct non-text redaction-boundary policy, standard user role + prioritized ContextRef artifacts, race-safe `RevalidateProbes`, `cmd/quay` mock model identity, closedprovider Load error mapping, control-hook advertisement cleanup, and Linkport follow-up preserving fallback degraded state/resolving timebase.
- **Frontier follow-up validation verdict (Quay `b9db650`):** PASS — post-M6 remediation can be declared complete; one new non-blocking availability advisory (`sessionOpsMu` held across snapshot/wipe/containment-cancel callbacks) and low residuals (snapshot byte-cap/disable/clear, host-global capacity vs scope-local eviction fairness, stale comments/doc drift) were recorded; the snapshot byte-cap/disable/clear and doc updates were applied after this follow-up, while the capacity fairness and lock-narrowing advisories remain documented follow-ups in ADR-0004 §10.
- **Independent reviewer follow-up verdict (Quay `b9db650` + Linkport `787228a`):** conditional pass with no blocking/high findings; R1–R3 (evicted snapshot retention bounds/clear/disable, shared-host capacity fairness, ContextRef artifact role authority) were addressed or recorded as explicit residuals (snapshot byte cap/disable/clear and `user` role applied; per-scope quota fairness recorded in ADR-0004 §10).

## 3. Final gate evidence

Recorded in [Verification Evidence](../evidence.md) (H5 entry): Quay `task check`, `task cover` (≥75%), `task vuln`, `task docs:links`, and Linkport `task check`, `task cover` (≥75%), `task vuln`. Linkport IF-17/IF-18 pin bump and composition `Options.Containment` wiring remain an explicit external operator action pending publication under the local-only no-push constraint; `certification_claim: none` (`LP-CON-004`) remains.

## 4. End-state

- All canonical audit IDs and non-ID audit observations are closed as `fixed`, `external-boundary`, or `deferred` with triggers in [Audit Traceability](../audit-traceability.md).
- M0–M6 baseline is preserved as completed; post-M6 H0–H5 remediation is complete on the Quay tree.
- Residual boundaries are explicit and do not claim operational certification or DICE program validation.

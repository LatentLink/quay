---
title: "ADR-0004: Post-M6 Assurance, Containment, Context, and Contract Semantics"
status: accepted
tags: [quay, adr, architecture, post-m6, audit, dice, assurance]
---

# ADR-0004: Post-M6 Assurance, Containment, Context, and Contract Semantics

- **Status:** Accepted (H0 decisions; implementation tracked in `ROADMAP-POST-M6.md`)
- **Date:** 2026-12-18
- **Deciders:** LatentLink
- **Related:** [Full systems/DICE audit](../../planning/audits/2026-12-18-full-systems-dice-audit.md), [Audit traceability](../../planning/audit-traceability.md), [Post-M6 roadmap](../../../ROADMAP-POST-M6.md), [Linkport northbound impact](../../planning/linkport-northbound-impact.md), [Remediation integration map](../../planning/remediation-integration-map.md), [ADR-0002](ADR-0002-engine-runtime-boundary.md), [ADR-0003](ADR-0003-engine-adapter-constraints.md), [Runtime requirements](../../requirements/runtime-requirements.md), [Engine requirements](../../requirements/engine-requirements.md), [Interface requirements](../../requirements/interface-requirements.md), [DICE coverage matrix](../../program/dice-coverage-matrix.md)

## Context

The post-M6 full-tree systems/DICE audit found that several declarations were not mechanically tied to implementing-layer behavior: prompt-cache partition identity was declared but not transmitted, conformance relied on adapter self-report, control outcomes overstated record-only state, containment was per-session and irreversible without wiping long-horizon state, context assembly was not on the shipped generation path, visibility separation relied on method-choice convention, trust evidence was host-scoped, session accounting/KV stocks had no outflow, and resource usage fabricated `0` when an engine reported nothing. The audit also identified reinforcing/emergent risks (static/plausible from the audit material) and missing DICE-layer properties.

H0 must choose semantics before H1–H3 code changes so implementations do not re-open the same ambiguity. H0 preserves the M0–M6 baseline, the existing requirement ID space, the Quay/Linkport/PASO boundary, and `certification_claim: none` (`LP-CON-004`). No controller/policy/coordination algorithm, central planner, global truth, or P2P transport enters Quay core.

## Decision

### 1. Control outcomes: recorded state vs applied effects (`RT-48`, `AUD-L3`/`AUD-D3`)

- Add an explicit `recorded` outcome to runtime control results/events. `applied` is reserved for a verified runtime-side effect: real fallback/abort containment actions and any explicit supported actuation effect (for example a bounded prompt/sampling/context/deep-hook update) with an auditable applied record.
- Expectation, invariance, role update, control-target update, mission-context, and role/control-target rollback messages persist/restore controller-supplied state and return `recorded` (or `refused`/`unsupported`), not `applied`. They do not claim an engine effect by themselves.
- `KindIntervention` with no supported actuation target returns `unsupported` (or `refused` for malformed/unsupported conditions) rather than `applied`. Because no actuation boundary is implemented, runtime `SupportedHooks`/`Host.ControlHooks` and composition-derived manifest `control_hooks` do not advertise `intervention`; declaring a hook that only records/refuses would recreate the declared≠effective defect. If H2 chooses to implement an actuation boundary later, it must bind only explicit supported effects and record what was applied; no policy/controller algorithm is added.
- `KindFallback`/`KindAbort` retain real containment effects and may return `applied` only after the runtime action succeeds.
- Update telemetry, Linkport binding, conformance assertions, architecture text, and the DICE coverage matrix so `control_messages`/`control_telemetry_events` do not imply engine actuation that did not occur. A structured northbound Linkport control-result contract remains an optional H4 extension.

**Alternatives rejected:** keep returning `applied` for all accepted messages (overclaims); silently drop record-only kinds (hides controller state); implement a general policy/actuation engine in Quay (violates boundaries).

### 2. Containment scope and reversible lifecycle (`RT-49`, `RT-54`, `AUD-L4`/`L5`/`E1`/`E2`/`D1`/`D7`)

- Separate three concepts in runtime and binding: (a) **containment** — reversible stop/cancel/no-new-work/no-egress for a session or agent scope; (b) **quarantine** — local data/trust quarantine guard that recovery must resolve explicitly; (c) **wipe** — destructive deletion of local state. Release/un-contain clears containment without wiping context/memory/KV; wipe remains explicit/destructive.
- Add scope-level runtime APIs (for example `Host.ContainScope`/`ReleaseScope` and scope-aware `EgressAllowed`/`IsolationReport`) covering every session whose `(SessionID, Scope)` or agent scope belongs to the target scope. The binding's default containment target is the adapter's configured `SessionScope`, not only an endpoint memory session. Isolation reports enumerate affected sessions and state the active/recent blast radius semantics explicitly.
- Preserve existing fail-closed guards: rollback does not clear containment; recovery does not bypass data/trust quarantine; cross-agent actions do not affect other scopes. Audit records distinguish contain/release/quarantine/wipe.
- Quay-local RT-49/RT-54 plus the binding default close `AUD-L4`/`L5`/`E1`/`E2`/`D1`/`D7` without a Linkport change. Linkport southbound containment propagation/scope semantics and northbound release/recover are accepted H4 pairing conveniences (`IF-17`/`IF-18`), not H2 blockers. `Endpoint.Interact` remains non-effectful by design (endpoint containment historically gates effectful services/live transitions only); H4 implements an optional southbound `ports.ContainmentProvider` hook so paired backends/runtimes receive containment/release and stop inference, while unpaired endpoint callers retain prior behavior. Quay runtime scope containment remains required regardless.

**Alternatives rejected:** map Linkport reversible containment to destructive `QuarantineSession` (destroys long-horizon state and discourages containment); rely only on a Linkport propagation hook while runtime stays per-session (fails direct/embedded callers); make release silently wipe data (violates reversibility/audit).

### 3. Context assembly ownership (`RT-50`, `AUD-L6`/`AUD-P3`)

- Quay runtime owns context assembly/budgeting mechanics; it remains a substrate, not an agent framework or controller. Add an atomic runtime generation path on the public facade (for example `Host.GenerateWithContext`) that resolves/opens the session, assembles agent-visible context under the configured token budget and truncation/compaction policy, folds the resulting messages and degradation/provenance metadata into the existing `GenerateRequest`/generation result path, and reuses existing admission/accounting/redaction logic rather than duplicating it.
- The shipped path defaults to filtering stale and tainted entries (`DropStale`/`DropTainted` on by default for this path, configurable by caller/runtime configuration), excludes evaluator-only entries mechanically, and records degradation/diagnostics. Conflict markers remain visible until explicit `ResolveArtifactConflict`/resolution when a corrected value or explicit resolution arrives, without global truth/consensus.
- Linkport `InteractionRequest` already carries session/context refs; binding `Interact` uses the atomic path. `ContextRefs` semantics are explicit: a ref matches an agent-visible context entry key or an agent-visible memory artifact `ContextRef`; matching agent-visible artifacts are folded into assembled context, evaluator-only entries/artifacts are excluded, and refs that match nothing are reported as `unresolved_refs` telemetry rather than silently ignored or causing a global lookup. Secret redaction mutations emit observable degradation metadata (no secret values) on generate/stream/tokenize/template paths.

**Alternatives rejected:** require every caller/controller to remember to call `AssembleContext` before `Generate` (current gap); move context pipeline into Linkport contract (wrong layer); include stale/tainted content by default while only warning (keeps the assurance gap).

### 4. Cache partition receipt and prompt-cache honesty (`ENG-16`, `AUD-L1`/`L2`/`E5`/`D2`)

- Extend the pure `engine/` contract so a cache report/receipt distinguishes what was requested from what the implementing transport/protocol actually enforced (for example a receipt with effective scope, partition identity/digest, enforced/claimed state, and reason). Adapter result mapping must never fabricate `PromptCacheScope` from the request; if the protocol reports no cache behavior, the result reports disabled/unknown honestly.
- Default H1 implementation for the reference llama.cpp adapter: refuse `SessionScopedPromptCache` with `*HTTPProtocol` and declare/describe prompt cache as disabled for that transport unless a validated partition transport is implemented. Any future HTTP partition transport must transmit a session/model-derived cache partition identity/header/body field, verify served model/version binding, and prove isolation in loopback tests. Correct ADR-0003/architecture/requirement claims that implied the HTTP bridge already provides session-scoped cache.
- Conformance must assert implementing-layer evidence (protocol-received partition/receipt and cross-session isolation), not adapter self-reported hits; a negative mutant that drops the key/receipt must fail. Mock/fake and reference-adapter behavior remains honest; prompt-cache config mode is applied or recorded as requested-vs-effective (`AUD-L7`).

**Alternatives rejected:** keep key derivation only in the adapter while HTTP drops it (current defect); trust self-reported hits in conformance; invent a new cache-scope enum value that breaks existing declaration validation (use explicit receipt fields/reason instead).

### 5. Unknown resource usage (`ENG-17`, `AUD-E6`/`D4`)

- Represent unknown usage distinctly from `0` in the engine/runtime contract (`ResourceUsage.Unknown`, zero-value compatible; validation rejects unknown with a nonzero value). Contract validation cannot distinguish a deliberately reported known `0` from a zero-value unknown marker, so every consumer/binding must treat missing declared-envelope observations and explicit unknown observations as unknown and must never coerce them to zero; this is a per-consumer obligation (ENG-17). Empty engine reports remain empty/unknown rather than a fabricated valid `0` usage; llama.cpp/closed-provider baselines must state what they actually report.
- Default H1 Linkport binding behavior is **Option B** (no Linkport schema change): for a declared resource envelope whose current usage is missing or explicitly unknown (engine reports nothing at all is treated as unknown for declared envelopes), the binding returns a structured Linkport `StructuredError` with category `degraded` and stable code `RESOURCE_USAGE_UNKNOWN` (including the offending kind/unit), causing endpoint `ResourceBudgets` provider errors to propagate and effectful commands to fail closed instead of treating usage as within budget. Partial unknown is all-or-nothing: any unknown declared envelope fails the report with an explicit error rather than silently emitting a partial budget list. There is no implicit opt-out: an operator/descriptor that cannot report usage must omit `ResourceEnvelope` (no declared budget enforcement) or supply a truthful `Protocol`/`ResourceReporter`; declaring an envelope with the reference HTTP bridge fails effectful commands closed by design. H1 documents the caveat that a deployment without a wired `ResourceLinkTime` provider has no enforcement, and that the public `ResourceBudgets` surface returns the error for observability consumers too. Known usage (including explicit known zero) still reports accurately.
- Linkport Option A (schema/contract explicit unknown representation, e.g. `usage_known` or optional usage with enforcement semantics) is deferred to H4 (`IF-*` candidate) only if report-level unknown state is required. Adding it must not allow unknown to pass as within budget.

**Alternatives rejected:** continue reporting `Usage: 0` (fails open); overload `ResourceReport.Degraded` as a usage state (conflates degraded-with-known-usage); add a Linkport schema change as an H1 prerequisite (unnecessary for fail-closed behavior).

### 6. Visibility boundary (`RT-53`, `AUD-L11`)

- Replace method-choice convention with a facade type split: `runtime.AgentSession` is obtained via `Session.AgentView()`/`Host.OpenAgentSession()` and exposes only agent-safe operations (append/assemble/compact/clear agent context, agent-visible `AgentContextEntries`/GetAgentArtifact/ListAgentArtifacts/PutArtifact/InvalidateArtifact/ResolveArtifactConflict, metrics, containment/egress status, atomic generation). It exposes no unfiltered `GetArtifact`/`ListArtifacts`/`ContextEntries`, diagnostics, snapshots, control/timeline history, or containment/wipe actions, and its write methods reject evaluator-only visibility. The Linkport binding's memory path accepts only `AgentSession`; evaluator/audit/operator paths (control/containment helpers) retain the full `*Session`. Reflection/binding/conformance negative tests verify the method set and no evaluator leakage; `tools/archtest` remains import-graph-only and is not claimed to enforce method choice.

**Alternatives rejected:** rely on caller discipline/method naming (audit finding); add evaluator data to Linkport contract (out of scope); claim archtest enforces method choice.

### 7. Trust, timestamps, and session lifecycle (`RT-51`, `RT-52`, `RT-54`, `AUD-L8`/`B4`/`L10`/`R3`/`D5`/`D6`)

- Align `Session.Recover` with Linkport credential semantics: any non-valid credential status fails closed; trust quarantine/revocation requires explicit clearance. Require an explicit reference or provenance source for clear/revoke signals (empty ref+source is refused); rejected/refused trust signals emit telemetry.
- Bound trust signal timestamp handling: reject signals dated beyond a configurable maximum future skew and never store an out-of-bound `lastObserved`; keep the stale-order guard. To prevent an already-wedged axis (legacy accepted future timestamp or clock step), when the stored `lastObserved` itself lies beyond the future-skew window a new in-window signal is accepted and re-anchors the axis with telemetry rather than being rejected forever. Scope runtime trust evidence per configured scope; the default endpoint/binding scope suffices for one-endpoint-per-agent, but **when a shared host is enabled each agent/binding scope requires an isolated runtime trust boundary** (or the shared-host combination is disallowed), so one agent's revocation cannot silently apply to another. Linkport `TrustEvidence` scope/time fields are deferred to H4 unless multi-agent-per-endpoint becomes a requirement (`IF-*` candidate).
- Add session lifecycle outflow: explicit close/eviction and configurable idle/TTL/quota policy paired with snapshot/restore for continuity, cleanup of host session maps/accountant/resource accounting/KV handles/checkpoints, byte/count caps on local artifacts and KV checkpoints, and active/recent-window blast-radius accounting instead of ever-retained bindings. Defaults are configurable local runtime policy; no hard-coded DICE notional thresholds.
- Telemetry retains critical containment/trust/recovery events under noisy load via bounded per-class/per-session reservation and reports eviction separately from validation drops; routine resource-query emission must not churn critical evidence. Auto-recovery handles in-flight work deterministically (drain/refuse/notify affected sessions) and avoids restart amplification.

**Alternatives rejected:** rely on operator restart for session cleanup; leave future skew unbounded; make Linkport trust schema change a prerequisite; add hard-coded numeric DICE limits.

### 8. Shared-host composition and deployment shape (`RT-16`, `IF-16`, `AUD-P2`/`P3`)

- Allow explicit shared runtime host/handle composition (for example an optional prebuilt host/handle on `composition` config/options) so multiple agents can share loaded weights safely while each binding retains isolated session scope/state. No package-global host or hidden singleton. If a shared path is not selected, composition must explicitly document and test its single-agent boundary.
- Default deadlines/timeouts: configurable runtime/binding defaults plus llama.cpp HTTP client/request timeouts so hung upstreams release scheduler/session active work with structured timeout errors (no hard-coded DICE thresholds).
- `cmd/quay` remains optional. H4 may implement a thin host-local composition-root CLI only: flags/config, explicit `composition/` wiring, signal handling/exit codes, no daemon/microservice or network listener by default, no third-party transport/vendor libraries, no business logic, no prompt/secret logging. Any local-service IPC/auth transport requires a separate security plan/ADR.

**Alternatives rejected:** global singleton host (violates explicit composition); mandatory daemon/microservice (not needed for embedded deployment); full host environment/network defaults in CLI.

### 9. Linkport northbound amendments (`IF-17`/`IF-18`, H4)

- **Accepted for H4 (not H1–H3 blockers):** `IF-17` optional containment propagation hook + validated `Scope` semantics (including resolution of `Endpoint.Interact` containment behavior via backend propagation); `IF-18` northbound release/recover containment operation preserving endpoint state. Implemented locally in the Linkport repository (`13ae054`/`787228a`/`3e103d7`: `ports.ContainmentProvider`, `ports.FailureContainmentReleasePort`, `endpoint.Options.Containment`, `Endpoint.Contain`/`Abort`/`Override` propagation, `Endpoint.ReleaseContainment`, `Interact` remains non-effectful by design, tests and contract docs); Linkport `task check` passed. Quay optional binding hooks implemented; Quay pin bump + composition `Options.Containment` wiring remain pending Linkport publication (local-only no-push constraint) and are tracked externally. Changes are contract-generic, optional/backward-compatible, with no policy/P2P/runtime hosting in Linkport.
- **Deferred (H4 candidates only if justified):** explicit resource unknown schema (Option A), structured control outcome/acknowledgement contract, trust evidence scope/timestamp fields, deep-hook northbound port, streaming/turn/deadline fields, wire formats/evaluator/telemetry extensions, rogue failure signal type, profile registration.
- **Quay-local first:** H1/H2/H3 fixes for cache/resource/control/containment/context/visibility/trust/lifecycle do not wait on Linkport amendments. `IF-17`/`IF-18` close pairing/ergonomics gaps for direct endpoint users; the runtime remains authoritative for embedded Quay callers.


### 10. H5 closure clarifications and residual boundaries

- **Session eviction:** automatic idle TTL eviction is disabled by default (`SessionIdleTTL=0` = opt-in local policy). When configured, capacity/idle eviction is scope-local (never evicts another agent/scope on a shared host), skips active, data-quarantined, individually stopped/fallback, and scope-contained sessions, and snapshots into a bounded `MaxEvictedSnapshots`/`MaxEvictedSnapshotBytes` store (`TakeEvictedSnapshot`) before wiping so continuity is recoverable by an explicit caller (`TakeEvictedSnapshot` + `OpenSession` + `Rollback`); retention can be disabled with `MaxEvictedSnapshots=0`, and retained snapshots are cleared on host shutdown and scope wipe. `ReleaseScope` releases only reversible scope-contained sessions and preserves independently stopped/fallback/quarantined states. `WipeScope` refuses sessions with active work.
- **HTTP timeout semantics:** `llamacpp.HTTPConfig.Timeout`/`DefaultHTTPTimeout` bounds connect and response-header wait only; it does not cap total SSE stream/body duration. Total duration is bounded by caller runtime/binding context deadlines (`DefaultInteractionDeadline` default 2m, configurable).
- **Control hook advertisements:** `steering` (like `intervention`, `context`, `memory`) is not advertised in `SupportedHooks`/manifest `control_hooks` because control targets are recorded state without an engine actuation path; target-hook capability gating remains available for explicit future actuation.
- **Trust merge:** host-wide invalid/revoked evidence cannot be masked by scoped credential-valid evidence; `TrustEvidenceForScope` merges fail-closed (revoked wins). Signals dated within the allowed future-skew window can still temporarily wedge their ordering axis until the wall clock catches up; beyond-window wedges re-anchor on the next in-window signal.
- **Linkport propagation residuals:** Linkport `13ae054`/`787228a`/`3e103d7` latches endpoint containment before southbound propagation and keeps the latch on propagation failure (split-brain is audited and returned as an error); release preserves independent fallback operator-degraded state and resolves audit timebase. Quay pin bump/composition `Options.Containment` wiring remains pending Linkport publication (local-only no-push constraint).
- **Capacity/fairness and lock boundaries:** `MaxSessions` remains the host-wide ceiling while `MaxSessionsPerScope` (default 64, clamped to `MaxSessions`) prevents one shared-host scope from exhausting the global budget; eviction remains scope-local. `sessionOpsMu` serializes session open/close/scope operations; adapter `Cancel` callbacks are bounded by `AdapterCancelTimeout` (default 5s), but snapshot/wipe/KV I/O still runs under the serialized operations, so very slow KV storage can delay session opens host-wide (shipped adapters use in-memory/loopback KV by default). `WipeScope` clears retained evicted snapshots for that scope; host shutdown clears all retained snapshots.
- **Residual trust/assurance notes:** cache partition receipts are protocol-echo assertions (HTTP session cache refused by default; no shipped transport proves partition enforcement beyond mock in-process keying); recovery drain cancels active work without a join barrier before unload; no shipped production history writer appends context turns through Linkport; telemetry reservations are best-effort under a protected-only flood.

## Consequences

### Positive

- Every audit finding has a chosen semantic direction and a clear implementation owner/sequence; H1/H2/H3 are unblocked.
- Declared-vs-effective claims become mechanical at the implementing layer; containment becomes reversible and scope-aware; context assembly and visibility boundaries become shipped/mechanical instead of caller conventions.
- Linkport changes are limited to optional H4 integration ergonomics; core assurance is fixed Quay-side without cross-repo coupling.

### Negative / trade-offs

- `recorded` vs `applied` is a visible API/telemetry change and requires conformance/hardening test updates.
- Refusing session-scoped prompt cache on the reference HTTP bridge is less featureful than transmitting a partition key; it is honest and smaller, with validated transport left as a future task.
- Linkport direct endpoint users still have pairing/release ergonomics gaps until H4; those are documented external/pairing gaps, not hidden guarantees.
- Reversible containment adds more states/audit distinctions and release APIs to maintain; scope-level grouping and lifecycle quotas add runtime policy surface (configurable, not hard-coded DICE thresholds).
- Trust scoping/refusal telemetry changes signal acceptance rules; future-dated/reference-less clear signals are rejected more strictly.

## Implementation tracking

| Decision | Requirements | H tasks | Verification |
|---|---|---|---|
| Control recorded/applied semantics | RT-48 | `h2-control-semantics` | Outcome/audit/telemetry/conformance tests; no false `applied`. |
| Scope containment + reversible lifecycle | RT-49, RT-54 | `h2-reversible-containment`, `h2-scope-containment` | Multi-session scope containment/egress/isolation; state-preserving release/wipe/guard tests. |
| Atomic context path + conflict/hygiene | RT-50 | `h2-context-wiring` | Context/budget/hygiene/conflict/ContextRefs/redaction degradation tests; binding interaction. |
| Cache receipt + HTTP refusal default | ENG-16 | `h1-cache-partition-receipt`, `h1-conformance-gate-evidence` | Protocol receipt/key negative mutants; honest descriptor/cache report; ADR-0003 corrected. |
| Unknown resource fail-closed Option B | ENG-17 | `h1-unknown-resource-semantics`, `h1-conformance-gate-evidence` | Unknown-vs-zero vs over-budget; binding structured error; no fabricated zero. |
| Mechanical visibility split | RT-53 | `h2-visibility-enforcement` | Agent view compile/binding/conformance negatives; evaluator path intact. |
| Trust/skew/refusal + lifecycle quotas | RT-51, RT-52, RT-30 | `h3-trust-recovery-hardening`, `h3-session-lifecycle-stocks`, `h3-telemetry-reservations`, `h3-recovery-autorecovery-dynamics` | Credential/skew/re-anchor/refusal/scope; close/evict/KV-byte/blast-radius/telemetry tests. |
| Redaction degradation | RT-09/RT-27 | `h1-redaction-degradation` | Secret mutation degradation/telemetry without leaks. |
| Shared host + deadlines + `cmd/quay` scope | RT-16, IF-16 | `h3-shared-host-composition`, `h3-deadlines-timeouts`, `h4-cmd-quay` | Composition sharing tests; hung-upstream timeout; CLI smoke if implemented. |
| Linkport H4 amendments | IF-17, IF-18 | `h4-linkport-extensions` | Linkport gates + Quay pin bump + binding/composition tests. |

Evidence is recorded in [Verification Evidence](../../planning/evidence.md) as tasks complete; closure remains in [Audit Traceability](../../planning/audit-traceability.md).

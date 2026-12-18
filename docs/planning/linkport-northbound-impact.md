---
title: Linkport Northbound Impact Assessment
status: active
tags: [quay, linkport, planning, audit, remediation, contracts]
---

# Linkport Northbound Impact Assessment

Assessment of the post-M6 frontier audit findings against Linkport's **northbound** contract/ports/endpoint behavior (the separate Linkport repository, pinned in Quay `go.mod` at `v0.0.0-20261218153052-9533559aafb6`). The goal is to separate:

1. fixes that stay Quay-local and need **no** Linkport northbound change;
2. Linkport northbound **candidate amendments** needed for seamless integration;
3. items that are external contract/design extensions and remain deferred until an explicit Linkport decision/ADR/version bump.

Accepted H4 Linkport extensions (`IF-17`/`IF-18`) have been implemented in Linkport and published; other candidate extensions remain deferred per the Order-0 decisions (coord workspace). H0 owns decisions/ADRs; any further accepted Linkport change must be implemented in the Linkport repo, version-bumped/pinned here, and covered by Linkport conformance + Quay binding/composition tests.

## 1. Quay-local fixes — no Linkport northbound change required

| Audit finding | Quay-side fix | Why Linkport northbound is unchanged |
|---|---|---|
| `AUD-L1`/`L2` cache partition transport/conformance | Add cache partition identity/receipt to Quay `engine/`/`llamacpp` `Protocol` boundary and verify at the `Protocol`/HTTP layer; conformance fake tracks received key. | Linkport manifest describes capabilities/limitations only; engine cache partitioning is a Quay engine-adapter concern (`IF-09`/`ENG-12`). Linkport `CapabilityManifest` can mention limitations if advertised, but no contract field is required. |
| `AUD-L7` inert host prompt-cache policy | Apply `Config.PromptCacheMode` in Quay `Host.Generate`/`Stream` and distinguish requested/effective values in repro bundles. | Linkport consumes engine/runtime behavior through existing interaction/binding surfaces; no northbound field implied. |
| `AUD-L6` context assembly wiring | Add a Quay runtime atomic assemble-and-generate facade and call it from the binding/runtime consumer path; decide ownership in H0. | Linkport `InteractionRequest` already has `SessionID`/`ContextRefs`; a future turn/context extension remains a separately tracked option, not required for Quay to own local context assembly. |
| `AUD-L3` control applied vs recorded | Change Quay `runtime/control` outcome semantics and/or add an explicit actuation boundary; update DICE matrix/conformance assertions. | Linkport `LocalControlPort` is intentionally a generic queue; external controller drains and calls Quay binding helper. An acknowledgement/result contract is an optional future Linkport extension, not needed to stop false Quay `applied` claims. |
| `AUD-L11` visibility enforcement | Split evaluator/agent facade types (e.g., narrow `AgentSession` view for binding; `*Session` for evaluator/audit); negative facade/binding/conformance tests. Note `tools/archtest` only checks imports, not intra-package method choice. | Linkport `MemoryStore` already binds agent-visible views; evaluator-only channel is a separately tracked Linkport/external gap. |
| `AUD-L4`/`E1` scope-level containment | Add runtime scope/agent-level containment/egress/isolation (`RT-49`) and make binding default target `SessionScope`; this closes L4/E1 entirely Quay-side. | Linkport propagation hook/scope semantics is a pairing-convenience H4 extension for direct endpoint users; **not required for L4/E1 closure and not an H2 blocker.** |
| `AUD-L5`/`E2` reversible containment | Separate reversible contain/release from destructive data quarantine/wipe (`RT-54`), preserve context/memory/KV on release, map Linkport `ContainmentRequest` to reversible containment unless quarantine explicit. | Linkport northbound release/recover operation is an H4 convenience; **not required for L5/E2 closure and not an H2 blocker.** |
| `AUD-L9` deadlines/timeouts | Quay binding/config supplies default deadline/priority; llama.cpp HTTP client timeout in Quay adapter. | Linkport `InteractionRequest` has no deadline/priority field; defaults are composition config today. Future northbound deadline field is optional, not required. |
| `AUD-L10`/`R3` session lifecycle/stocks | Add Quay `Host.CloseSession`/TTL/eviction/accounting/KV cleanup and active/recent blast-radius accounting. | Linkport has one endpoint-level `SessionState`; local Quay session lifecycle is runtime-owned. A northbound session-close API remains an optional extension if a host-local service needs caller-driven close. |
| `AUD-E3` redaction degradation | Emit Quay degradation record/telemetry when redaction mutates input/context. | Linkport event contract already carries events; no northbound change needed. |
| `AUD-E4` closed-provider error mapping | Improve Quay closedprovider mapping to capacity/timeout/retryable structured errors. | Linkport maps backend structured errors at binding; no Linkport change needed. |
| `AUD-R1` telemetry reservations/eviction accounting | Add Quay `runtime/telemetry` reservations/counters; binding maps existing Linkport `EventSink`. | No new southbound runtime telemetry emission port required (M4 option (a) remains). |

## 2. Linkport northbound candidate amendments

These are the findings where northbound Linkport behavior/contracts create a structural gap or manual/dangerous integration. They are H4 amendments unless an H0 decision explicitly promotes one earlier; H2 Quay-local findings are **not** blocked on them. `ContainmentRequest`/`ControlMessage`/`InteractionRequest`/`FailureSignal` are hand-written in `contract/operations.go` (no schema/codegen), while `ResourceBudget` and `TrustEvidence` are schema-generated.

### 2.1 Containment propagation hook and scope semantics (`AUD-L4`, `AUD-E1`)

**Current Linkport code:**
- `contract/operations.go` `ContainmentRequest` has `RequestID`, `Reason`, `Scope`, `Provenance`, but `endpoint/failure.go` `Contain` uses `Scope` only in the event/audit payload; the latch is endpoint-wide.
- `ports/driving.go` `FailureContainmentPort` exposes `EmitFailureSignal`, `Contain`, `Fallback`; there is no southbound/backend containment provider hook and no automatic call from endpoint into a backend/binding on `Contain`/`Fallback`.
- Quay currently pairs manually via `adapters/driving/linkport/control.go` `ApplyContainment`/`ApplyFallback`/`ApplyFailureSignal` (with `validateSessionRef` scope checks). Direct endpoint users bypassing the pairing leave Quay sessions running.
- `Endpoint.Interact` (`endpoint/interaction.go`) does not check `effectfulBlocked`; only effectful service commands consult the latch. A contained Linkport endpoint still answers `Interact`; only Quay runtime session/scope containment stops generation. H0 must decide whether `Interact` is non-effectful by design or whether containment propagation/gating is required (H4 if accepted).
- **Why event-driven reaction is not sufficient:** binding `EventSink.Emit` receives an endpoint `containment` event (`endpoint/failure.go` dispatch), but it is post-latch/advisory/async, dispatch errors are joined after local state mutation, there is no acknowledgement/refusal path back to the endpoint, and scope is not carried as a runtime session target. It cannot provide atomic pairing or refuse containment when southbound propagation fails; an optional direct hook/port is needed for that guarantee. It also is **not a substitute for Quay `RT-49` scope containment**.

**Required decision / candidate Linkport amendment:**
- Add optional southbound lifecycle hooks/ports, e.g. `ports.ContainmentProvider` or optional methods on an existing backend extension interface:
  - `Contain(ctx, request) error` / `ReleaseContainment(ctx, request) error` (or callback with scope/reason/provenance)
  - optional `Fallback(ctx, request) error` / failure signal propagation if desired.
- Endpoint Options accepts optional hook; `Contain`/`Fallback`/`Abort`/`Override` invoke it with the same request/scope after validating local latch state, and return/propagate structured errors; audit records whether southbound propagation succeeded.
- Define `ContainmentRequest.Scope` semantics: agent/endpoint-scoped vs session-scoped target; ensure default empty scope means endpoint/agent scope (one binding = one agent) and Quay binding maps it to all sessions in its `SessionScope`.
- Backward compatible: existing subjects without hook keep current behavior; Quay binding implements hook and delegates to new Quay scope containment.
- Conformance additions: hook invocation/scope/refusal/audit cases + mutant where endpoint latch succeeds but hook was not called.

**H0 decision (ADR-0004 §9):** accepted for H4 (`IF-17`). Implemented locally in Linkport commit `13ae054`/`787228a`/`3e103d7` (optional `ports.ContainmentProvider`, `Options.Containment`, `Contain`/`Abort`/`Override` propagation with audit `propagation` field, `Endpoint.Interact` non-effectful by design plus backend propagation, tests/docs; Linkport `task check` passed; follow-up `787228a` resolves audit timebase and `3e103d7` preserves independent fallback degraded state across containment release) and Quay binding `ContainContainment` hook. Linkport is published; Quay pins `v0.0.0-20261218153052-9533559aafb6` and wires composition `Options.Containment`. Quay-local `RT-49` + binding default scope containment closes AUD-L4/E1 regardless.

**Seamless Quay integration point:** Quay binding already owns `SessionScope` and runtime host; implementing the optional hook at the binding boundary lets endpoint containment atomically target all runtime sessions for that agent. No change to `InteractionRequest` or memory ports required.

**Why it may be required:** Without it, containment pairing depends on every caller/composition path remembering to call Quay binding after Endpoint.Contain; direct calls silently leave Quay sessions active. This is the exact seam for L4/E1.

### 2.2 Northbound release/recover containment (`AUD-L5`, `AUD-E2`)

**Current Linkport code:**
- `endpoint/failure.go` `Contain` sets `health=degraded`, `effectfulBlocked=true`, `operatorDegraded=true`, and audit/event.
- Recovery from endpoint containment/abort/override requires `Deregister` → `Register` → `Start` (`docs/usage/services-and-authorization.md`; `endpoint/lifecycle.go` `Deregister` clears leases/services/registration). There is no northbound `Recover`/`ReleaseContainment` operation.
- `ports/driving.go` `FailureContainmentPort` has no release/recover method.

**Required decision / candidate Linkport amendment:**
- Add an explicit audited northbound operation, e.g. `RecoverContainment`/`ReleaseContainment(ctx, request)` (new contract request type) on `FailureContainmentPort` + optional southbound hook:
  - validates lifecycle/operator state, requires reason/provenance, policy/authority check remains external (must not turn Linkport into policy engine);
  - clears only operator containment/degraded latch when external conditions/trust are valid; does not silently clear trust/link degradation;
  - emits audit event distinct from deregistration; preserves registered services/leases that recovery via deregistration currently destroys;
  - optionally calls Quay binding release hook (scope-level) to return runtime containment to active without wiping data.
- Alternative if Linkport keeps deregistration-only recovery: document explicitly that northbound containment release is destructive to service/lease registration, and keep Quay `Session.Recover` separate; but audit L5/E2 remains a UX/Policy-Resistance risk.

**H0 decision (ADR-0004 §9):** accepted for H4 (`IF-18`). Implemented locally in Linkport commit `13ae054`/`787228a`/`3e103d7` (`ports.FailureContainmentReleasePort`, `Endpoint.ReleaseContainment`, southbound release propagation, service/lease preservation, degraded-source preservation, audit/tests/docs) and Quay binding `ReleaseContainment` hook. Linkport is published; Quay pins `v0.0.0-20261218153052-9533559aafb6` and wires composition `Options.Containment`. Quay-local reversible `RT-54` closes AUD-L5/E2 regardless.

**Seamless Quay integration point:** `runtime.Host.ReleaseScope`/`ReleaseScopeQuarantine` and reversible data quarantine release; Linkport endpoint release calls binding hook to clear Quay session/scope containment. This is an H4 amendment after Quay-local `RT-54`; H2 does not wait on it.

### 2.3 Explicit unknown resource usage semantics (`AUD-E6`)

**Current Linkport code/schema:**
- `schemas/resource-budget.schema.json` and `contract/schema/types_gen.go` `ResourceBudget.Usage float64` required, finite non-negative.
- `contract/resource_trust_audit.go` `ValidateResourceBudget` rejects only NaN/Inf/negative usage.
- `endpoint/enforcement.go` `enforceCommandResourceBudget` refuses only when `Usage > Budget`; `endpoint/resource_trust_audit.go` reports over-budget/degraded.
- Therefore Quay reporting `Usage: 0` when an engine provides no report is interpreted as within budget; Linkport cannot represent "unknown usage" explicitly.

**Required decision / candidate Linkport amendment:**
- **Option B (recommended default; no Linkport schema change):** Quay binding treats unknown engine usage as an explicit provider error for a declared-envelope kind; Linkport `ResourceBudgets` provider error propagates through `enforceCommandReadiness` and refuses effectful commands (fail-closed). Caveats: (a) `enforceCommandResourceBudget` skips enforcement when no `ResourceLinkTime` provider is wired, so composition must wire it; (b) `Endpoint.ResourceBudgets` is also the public `ResourceLinkTimePort` surface, so provider error also breaks report/observability consumers; (c) Linkport `mapBackendError` classifies provider errors as `backend_error`, so H0 must decide whether to use a degraded/unknown style structured error or document the category. Document that providers must not fabricate `Usage: 0`.
- Option A (Linkport contract/schema amendment, H4 if selected): add explicit unknown representation, e.g. `usage_known: bool` (default true for compatibility; `additionalProperties:false` in schema must be relaxed) or optional `usage` with validation that unknown does not satisfy enforcement. Update `schemas/resource-budget.schema.json`, `tools/schemagen`, `contract/schema/types_gen.go`/`schemas_gen.go`, fixtures, `ValidateResourceBudget`, endpoint enforcement/reporting/audit/events, conformance, docs. A command with unknown budget usage for a required service must fail closed rather than passing.
- H0 recommendation: choose Option B for H1 (Quay-local fail-closed) and keep Option A as an H4 extension only if explicit report-level unknown state is required; decide error category in H0.

**H0 decision (ADR-0004 §5/§9):** Option B is the H1 default (no Linkport schema change; structured `degraded`/`RESOURCE_USAGE_UNKNOWN` provider error). Option A schema/contract extension is deferred to H4 only if report-level unknown state is required.

### 2.4 Control outcome acknowledgement (`AUD-L3`, optional)

**Current Linkport code:** `ports/driving.go` `LocalControlPort` only `SendControlMessage`/`ReceiveControlMessages`; `contract.ControlMessage` has free-form `Kind`/`Payload`; no result/outcome port/schema. Quay binding `ApplyControl` returns runtime `ControlResult` only to local callers.

**Candidate amendment (optional/deferred, H4):**
- Add a control outcome/acknowledgement contract/event (e.g., `ControlResult`/`control_decision` event with message ID, outcome `applied|recorded|refused|unsupported`, reason, hook) or keep outcome in audit/telemetry payloads if external controller uses Quay binding directly.
- Not required to stop Quay returning false `applied`; required only if northbound caller needs structured control outcomes without coupling to Quay facade. Note `KindFallback`/`KindAbort` already route to real containment; RT-48 should distinguish those from record-only kinds and pure no-op `KindIntervention`.

**H0 decision (ADR-0004 §1/§9):** Quay-side recorded/applied/unsupported outcomes close AUD-L3/D3. A structured northbound control-result contract remains a deferred H4 candidate.

### 2.5 Trust evidence scope/time (`AUD-L8`, `AUD-B4`, optional/likely)

**Current Linkport code/schema:** `TrustEvidence` has `evidence_id`, `identity_ref`, `attestation_ref`, `credential_status`, `revocation_ref`, `quarantined`, `provenance` — no scope key or observed-at timestamp; `TrustProvider` is per endpoint/binding and `enforceCommandReadiness` requires `credential_status == valid` and `!quarantined` for effectful commands with `identity_required`.
- Quay can fix runtime-local trust scope/skew/refusal telemetry without Linkport change by scoping runtime evidence per `SessionScope`/binding and returning endpoint-scoped evidence from `TrustProvider`. `endpoint.Options` already has one `TrustProvider` per endpoint, and enforcement/evidence reporting are per-endpoint.
- **Default: defer Linkport trust scope/time fields.** Adding `scope`/`observed_at` to `TrustEvidence` is only justified if multi-agent-per-endpoint becomes a requirement; currently one endpoint/binding per agent is the model. H3 trust hardening is therefore Quay-local and not blocked on Linkport.

**H0 decision (ADR-0004 §7/§9):** Quay-local trust scoping/skew/re-anchor/refusal telemetry closes AUD-L8/B4/D5 now; per-scope runtime trust boundaries are required whenever shared host is enabled. Linkport `TrustEvidence` scope/time fields are deferred to H4 unless multi-agent-per-endpoint becomes a requirement.

### 2.6 Already-open Linkport contract extensions (no new amendment now)

These remain external/open and are not introduced by this audit as new code requirements:
- streaming/turn/usage/deadline/priority northbound fields;
- typed deep-hook ports and live-probe/manifest performance fields;
- dedicated evaluator-only channel/telemetry emission port/wire format;
- session-scoped memory metadata/query/inert memory ops;
- guarantee-contract schema; domain profile/contract versioning.
- **Order-0 O0-03:** `rogue` is added as a label-only `contract.FailureSignal` type in v1 with no distinct routing/containment/policy semantics; `details.condition=rogue` on `compromise` remains accepted for compatibility; dedicated rogue semantics remain deferred;
- **Order-0 O0-10/O0-13:** typed deep-hook northbound port, typed guarantee-contract schema, resource unknown Option A, streaming/turn/deadline fields, evaluator-only channel, telemetry wire formats, profile registration remain deferred candidates; guarantee return path is closed in v1 via generic `ControlMessage` kinds (O0-07);
- `CommandRequest.Deadline` already exists and is enforced; only `InteractionRequest` lacks a deadline/priority field (future optional extension, currently composition defaults suffice); typed deep-hook port absence means TA2 has no deep-hook lever through northbound Linkport yet (documented consequence in H4/open gaps);
- `cmd/linkport-endpoint` / transport deferred per Linkport ADR-0003.

## 2.7 Complete classification of remaining audit items

| Audit item | Linkport northbound change? | Reason / owner |
|---|---|---|
| AUD-L1/L2/L7/E3/E4/R1/L9/L10/R2/R3/B1/B2/B3/B4/B5/P1/P2/P3/P4 | No | Quay engine/runtime/binding/conformance/documentation; Linkport only consumes existing interfaces. |
| AUD-L4/E1 (scope containment) | No for closure; optional H4 propagation hook | Quay `RT-49` + binding `SessionScope` default closes audit; hook only for direct endpoint pairing (H4). |
| AUD-L5/E2 (reversible containment) | No for closure; optional H4 release/recover API | Quay `RT-54` + binding mapping closes audit; northbound release improves endpoint ergonomics (H4). |
| AUD-L6 (context wiring) | No | `InteractionRequest` already carries session/context refs; Quay runtime owns local assembly. Future turn/stream/deadline fields remain separately deferred. |
| AUD-L3/D3 (control semantics) | No for Quay honesty; optional H4 control-result | Quay outcome/audit semantics; Linkport generic queue unchanged unless structured northbound result desired. |
| AUD-L8/B4/D5 (trust) | Deferred H4 only if scope/time fields needed | Quay/binding per-endpoint/host scope + skew/refusal fixes suffice now. |
| AUD-L11/RT-53 (visibility) | No | Facade type split Quay-local; dedicated evaluator channel remains external/H4 open. |
| AUD-E6/D4 (unknown resources) | Default Option B Quay-local; Option A H4 schema | Quay binding provider error fail-closed; Linkport schema extension only if explicit report unknown state selected. |
| AUD-E5, AUD-P1/P4, AUD-REC1–REC11 | No (unless specific selected extension above) | Quay-local/process/test/documentation; no Linkport contract change required beyond selected H4 items. |
| AUD-D1/D2/D3/D4/D5/D6/D7 | No for core; selected H4 extensions above | Quay requirements/implementation; Linkport contract extensions tracked individually. |
| Rogue signal type, deep-hook northbound port, streaming/turn/deadline, guarantee schema, evaluator-only channel, telemetry emission/wire formats, profile registration, inert memory ops | Existing open/deferred H4 Linkport extension candidates | Need Linkport ADR/requirements if pursued; not immediate remediation prerequisites. |

## 3. Linkport code/test/versioning impact checklist for accepted amendments

**Ownership/sequencing:** accepted amendments are implemented in **H4** (or explicitly promoted in H0); H2 Quay-local containment/release work is not blocked. `contract/operations.go` types (`ContainmentRequest`, `ControlMessage`, `InteractionRequest`, `FailureSignal`) are hand-written and need no schema/codegen; `ResourceBudget`/`TrustEvidence` are schema-generated and need schema + codegen + fixtures.

If H0 accepts any of §2.1–§2.5, update Linkport via its own repo conventions:
- `contract/` schemas + `tools/schemagen` generated files + fixtures/validators;
- `ports/` northbound/driven interfaces;
- `endpoint/` Options/validation/behavior/audit/telemetry;
- `testkit/` mocks/fixtures;
- `conformance/` profiles/mutants/validation reports;
- `docs/core/contract/`, `docs/core/requirements/requirements.md`, `ROADMAP.md`, `TASKS.md`, evidence;
- run Linkport `task check`, `task cover`, `task vuln`, `task docs:links`;
- bump Quay `go.mod` Linkport pseudo-version/commit pin; update Quay binding/composition/conformance tests and evidence.

## 4. Preliminary recommendation

- **No Linkport change required** for L1/L2 cache receipt, L7 prompt-cache effective config, E3 redaction degradation, E4 closedprovider error mapping, R1 telemetry reservations, L9 deadlines/timeouts, L10/R3 session lifecycle, and L11 visibility enforcement (Quay/binding local).
- **Recommended sequencing:** H2 Quay-local `RT-49`/`RT-54` + binding default/mapping close scope containment/reversible containment without Linkport changes. H4 then implements accepted pairing conveniences: containment southbound propagation hook + scope semantics and northbound release/recover. H1 defaults unknown-resource to Quay-local Option B; Option A is an H4 schema candidate. Control outcome and trust scope/time fields are optional H4/ deferred; decide in H0 based on concrete deployment need.
- **Do not expand Linkport into policy/control algorithms or P2P/runtime hosting**; all new hooks stay optional and contract-generic.

---
title: Post-M6 Remediation Integration Map
status: active
tags: [quay, planning, post-m6, remediation, integration, go, boundaries]
---

# Post-M6 Remediation Integration Map

This map records the **seamless integration points** for the post-M6 remediation decisions in [ADR-0004](../architecture/decisions/ADR-0004-post-m6-assurance-semantics.md). It is written from a first-principles Go/boundary perspective: extend existing seams and copy existing in-repo precedents before adding new layers. Package dependency directions stay as in [ADR-0001](../architecture/decisions/ADR-0001-ports-and-adapters.md) and are enforced by `tools/archtest/` and depguard.

**Systems/DICE lens:** each cluster closes a “declared ≠ effective” gap by moving the property from documentation/convention to a mechanical receipt, state-machine distinction, facade type, or bounded-stock invariant. The closures stay local to Quay unless a Linkport pairing/convenience seam is genuinely required (`IF-17`/`IF-18`, H4). No cluster adds a central planner, global truth, policy/control algorithm, or P2P transport.

## 1. H1 — cache partition receipt (`ENG-16`, `AUD-L1`/`L2`)

| Seam | Exact integration point |
|---|---|
| Contract shape precedent | Copy the `engine.ProbeResult{Declared, Effective, Inferred, Evidence, Reason, CheckedAt, Environment}` pattern (`engine/lifecycle.go`) rather than inventing a parallel receipt type. Extend `engine.CacheReport` (`engine/generate.go`) with claim-vs-enforced/receipt fields or a nested receipt; keep `CacheReport.Validate` strict (disabled must not report hits/reuse). Avoid adding a new `CacheScope` enum value: `engine.ModelDescriptor` cache declaration validation treats any non-`disabled` scope as enabled. |
| Fabricated result mapping | `adapters/driven/engine/llamacpp/adapter.go` `buildResult` and `terminalFrame` currently default `CacheReport.PromptCacheScope` and `AppliedGeneration.PromptCacheScope` from `bridgeReq.CacheScope` when the protocol reports nothing. Remove that fallback; the adapter reports only what the protocol actually returned/enforced. |
| Transport | `adapters/driven/engine/llamacpp/http.go` `openAIRequest` already has `CompletionRequest.CacheKey` (`adapter.go`) but never transmits it; `openAIRequest()` sends only `cache_prompt`/`user`. H0 default: refuse `SessionScopedPromptCache` when `Protocol` is `*HTTPProtocol` and keep the descriptor/probe honest (disabled), unless a validated partition field/served-model check is implemented. `Complete`/`Stream` must populate the receipt when a protocol reports it. |
| Conformance | `conformance/engine_suite.go` `checkPromptCacheIsolation` must assert protocol-received partition/receipt, not self-reported `PromptCacheHit`. The subject fake `conformance/conformance_test.go` `conformanceProtocol` currently ignores the request; make it record received key/scope and add a mutant that drops the key. Production conformance may import only `engine/` + conformance packages; the receipt must live in `engine/` types. |
| Docs correction | [ADR-0003](../architecture/decisions/ADR-0003-engine-adapter-constraints.md), [Engine and Runtime Interfaces](../architecture/engine-and-runtime-interfaces.md), open questions 24/36. |

## 2. H1 — unknown resource usage (`ENG-17`, `AUD-E6`)

| Seam | Exact integration point |
|---|---|
| Contract | Extend `engine.ResourceUsage`/`ResourceReport` (`engine/model.go`) with an explicit zero-value-compatible unknown/known marker (do not overload `ResourceReport.Degraded`+`Reason`, which conflates degraded-with-known-usage). Validate unknown is not usable as zero. |
| Empty report sources | `adapters/driven/engine/llamacpp/http.go` returns `nil, nil, nil` for empty resource data; `closedprovider` defines the optional `ResourceReporter` but no shipped client implements it, yielding an empty-but-valid report. Missing declared-envelope usage is treated as unknown and fails closed; operators omit `ResourceEnvelope` or supply a truthful `Protocol`/`ResourceReporter`. |
| Binding fail-closed seam | `adapters/driving/linkport/resource.go` builds `Usage: usageByKey[key]`, fabricating `0` for a declared envelope with no observation. Return a structured Linkport error (`ErrorCategoryDegraded`, stable code `RESOURCE_USAGE_UNKNOWN`) when usage for a declared envelope kind is unknown. Endpoint `enforceCommandResourceBudget` propagates provider errors and refuses effectful commands; document the no-provider skip and public `ResourceBudgets` observability consequence. No Linkport change (Option B). |
| Runtime/telemetry | `runtime/lifecycle.go` `resourcesReport` already has an `emit bool` seam (`Resources` passes `true`, `repro.go` passes `false`) for R1's noise fix; keep unknown metadata in reports/telemetry without fabricating values. |
| Conformance | `conformance/engine_suite.go` resource check currently only calls `report.Validate()`; add unknown-vs-zero assertion and negative mutant. |

## 3. H1 — prompt-cache effective config and redaction degradation (`AUD-L7`/`E3`)

| Seam | Exact integration point |
|---|---|
| Runtime config | `runtime/config.go` `Config.PromptCacheMode` is validated/exported but never read by `runtime/generate.go` `Generate`/`Stream`. Apply it when `request.Cache.PromptCache` is empty/default with explicit request-override semantics; update `runtime/repro.go` and `runtime/repro` so requested vs effective cache mode is recorded honestly. |
| Redaction degradation | `redactGenerateRequest` is defined in `runtime/redaction.go` and called from `runtime/generate.go`; when redaction mutates input/context, emit `engine.DegradationRecord` (validated policy/reason) plus `redaction_degradation` telemetry with no secret values across generate/stream/tokenize/template. |

## 4. H1 — conformance evidence gate (`AUD-L2`/`B3`/`B5`/`P4`)

| Seam | Exact integration point |
|---|---|
| Suite checks/report | `conformance/engine_suite.go` (`rec.run` list), `conformance/host_suite.go`, `conformance/report.go`, `conformance/checks.go`, `conformance/doc.go`. Add implementing-layer evidence checks and negative mutants for each claimed cross-boundary property; report evidence type in results. |
| Drift/revalidation (B3) | `composition/composition.go` verify probes and host-local re-probe seam; add an explicit post-start probe↔manifest drift detection/revalidation trigger with a test/documented trigger (composition/host-local, not a new layer). |
| Process/docs | Milestone/ADR evidence gates in [Engine and Runtime Interfaces](../architecture/engine-and-runtime-interfaces.md) and [Verification Evidence](evidence.md): ADR claims require implementing-layer evidence, not declaration-only review. `composition.Bundle.RevalidateProbes` is the drift/revalidation trigger. |

## 5. H2 — control semantics (`RT-48`, `AUD-L3`)

| Seam | Exact integration point |
|---|---|
| Outcome type/state machine | `runtime/control/control.go` `Outcome` values and `State.Apply`; add `recorded` and map record-only kinds to it; make `KindIntervention` return `unsupported`/`refused` without a supported actuation effect. |
| Runtime interception | `runtime/control.go` `applyControl` intercepts `KindFallback`/`KindAbort` before `control.State.Apply` and performs real containment; keep those `applied` only after success. Any chosen actuation boundary belongs here/`runtime/generate.go` before `entry.adapter.Generate`, resolving control state into explicit request/context effects with audit. |
| Binding/tests/docs | `adapters/driving/linkport/control.go` `ApplyControl`; update conformance assertions (`conformance/hardening_test.go`, `conformance/scenarios_test.go`) and DICE matrix §2.10 `control_messages`/`control_telemetry_events` wording to the recorded/applied/unsupported distinction. |

## 6. H2 — reversible, scope-level containment (`RT-49`, `RT-54`, `AUD-L4`/`L5`)

| Seam | Exact integration point |
|---|---|
| Scope grouping | `runtime/host.go` `sessions map[sessionKey]*Session`, `runtime/session.go` session scope key, and `runtime/recovery.go` `sessionsForModel` is the existing group-by pattern; copy it for `sessionsForScope`/scope containment. |
| Containment state machine | `runtime/containment.go` containment hooks/`applyContainment`; `runtime/containment/containment.go` states/timelines. Add reversible contain/release distinct from quarantine and wipe; keep `Restore` (`containment.go`) and rollback/snapshot guards intact. |
| Destructive state split | `runtime/contextstore/contextstore.go`, `runtime/memory/memory.go`, `runtime/kv/kv.go` now expose data-preserving `Release` (KV marker/checkpoint flags cleared) distinct from destructive `Wipe`; session `Release`/`ReleaseQuarantine` audit the distinction. `kv.Store.Restore` can also clear snapshot quarantine state; rollback still cannot clear active quarantine without explicit release/wipe. |
| Binding | `adapters/driving/linkport/control.go` session-ref handling (`validateSessionRef`); target the adapter's required non-empty `SessionScope` (`adapter.go`). Map Linkport reversible `ContainmentRequest` to reversible containment unless explicit quarantine is requested. Linkport hook/release (`IF-17`/`IF-18`) is an H4 addition on the binding; no import-rule change needed (binding may import Linkport `ports`; composition may import Linkport `endpoint`). |
| Egress/report | `runtime/observability.go` `Host.EgressAllowed`/`IsolationReport`; `runtime/containment.go` `Session.EgressAllowed` (`BlastRadius` currently counts contained sessions); make scope-aware and accurate. |

## 7. H2 — atomic context path and visibility (`RT-50`, `RT-53`, `AUD-L6`/`L11`)

| Seam | Exact integration point |
|---|---|
| Atomic generation | `Host.GenerateWithContext` in `runtime/generate.go` opens/resolves the session, calls `AssembleContextWithRefs` (`runtime/session.go`, `runtime/contextstore`), folds `assembly.Messages`/`assembly.Degradation` into `engine.GenerateRequest`/generation result, then delegates to the existing `Host.Generate` body so admission/active-work/accounting/redaction/telemetry are not duplicated. `ContextRefs` match agent-visible context keys/artifact `ContextRef`s; unmatched refs are reported in `context_assembled` telemetry. |
| Hygiene/conflicts | `runtime/contextstore/contextstore.go` `DropStale`/`DropTainted` defaults are currently off; turn on for the shipped path via explicit assembly options/config; add conflict resolve/clear semantics when corrected values arrive (`runtime/memory/memory.go` conflict flag handling) without global truth/consensus. |
| Binding | `adapters/driving/linkport/adapter.go` `Interact` currently sends `Context: nil` while copying `ContextRefs`; route through the atomic path and resolve configured refs. |
| Visibility facade split | `runtime/session.go` has unfiltered methods (`GetArtifact`, `ListArtifacts`) and filtered agent methods (`GetAgentArtifact`, `ListAgentArtifacts`). Introduce a narrow `runtime.AgentSession` view/type exposing agent-safe methods; binding `adapters/driving/linkport/memory.go` accepts the agent view; keep `*Session` for evaluator/audit. `tools/archtest` is import-only and must not be claimed to enforce method choice. |

## 8. H3 — trust, lifecycle, telemetry, recovery, shared host

| Cluster | Seam |
|---|---|
| Trust/skew (`RT-51`) | `runtime/security/security.go` `TrustEvidence`/`ApplyExternalSignal` (stale guard, `lastObserved` wedge, no future bound); `runtime/host.go` host-scoped trust boundary; `runtime/trust.go` `ApplyTrustSignal`/`runtime/containment.go` `Recover` (currently blocks only `Quarantined`/`revoked` — align with Linkport non-valid credential statuses); `adapters/driving/linkport/trust.go` scope evidence to configured `SessionScope`; emit refusal telemetry; require provenance/ref for clear signals. |
| Session lifecycle/stocks (`RT-52`) | `runtime/host.go` `OpenSession`/`Shutdown` (no close/TTL/evict), `runtime/resources/resources.go` `ResetSession` (only outflow), `runtime/kv/kv.go` bounds checkpoint count not bytes, `runtime/session.go` sticky model binding and `runtime/recovery` `Evaluate` ever-growing affected sets. Add close/evict/quota/TTL + snapshot continuity + bounded bytes + active/recent blast-radius window; all configurable local policy. |
| Telemetry (`AUD-R1`) | `runtime/telemetry/telemetry.go` bounded hub silently truncates; `runtime/observability.go` `emit`/`IsolationReport.DroppedTelemetryEvents`; noise sources `runtime/lifecycle.go` resource queries and `runtime/scheduling.go` admission events. Add per-class/session reservation, separate eviction counter, reduce churn. |
| Auto-recovery (`AUD-R2`/`E5`) | `runtime/recovery.go` `handleEngineFailure`/`Recover` and `runtime/lifecycle.go` restart; drain/refuse/notify affected sessions deterministically; test combinations with prompt cache/blast radius. |
| Deadlines (`AUD-L9`) | `adapters/driving/linkport/adapter.go` `Config`/`Interact` default deadline/priority; `adapters/driven/engine/llamacpp/http.go` client currently has no `Timeout` (bare `net.Dialer{}`); `CompletionRequest.Deadline` is propagated from `adapter.go` but is not sent by `openAIRequest` and is inert in the HTTP transport, so the only effective bound today is `Host.Generate` context deadline; add configurable HTTP timeout/request propagation and wire usage. |
| Closed provider errors (`AUD-E4`) | `adapters/driven/engine/closedprovider/closedprovider.go` `mapClientError`; mirror `llamacpp/http.go` allowlist mapping approach; use `engine/errors.go` `ErrCapacity`/`ErrTimeout`/`WithRetryable` without raw provider text. |
| Shared host (`AUD-P2`) | `composition/composition.go` always calls `runtime.NewHost` and `LoadModel`; `composition/config.go` has no host/handle field. Add explicit optional host/handle injection (wiring only, no global) and per-scope trust boundaries whenever shared host is enabled (RT-51), or document/test single-agent boundary. |

## 9. H4 — Linkport amendments and deployment

| Item | Seam / repo |
|---|---|
| `IF-17` propagation + scope | Linkport: optional port in `ports/driven.go`, `contract/operations.go` `ContainmentRequest.Scope` semantics/validation (hand-written, no schema), `endpoint/endpoint.go` `Options` wiring/validation, `endpoint/failure.go`/`authority.go` (`Contain`/`Fallback`/`Abort`/`Override`), `endpoint/interaction.go` containment decision (`Interact` currently ignores `effectfulBlocked`), `conformance/` production/endpoint tests, docs. Quay: implement optional port on `*binding.Adapter`, wire in `composition`, pin bump, tests. |
| `IF-18` release/recover | Linkport: `ports/driving.go` `FailureContainmentPort` method, `contract/operations.go` request type, `contract/types.go` audit event type, `endpoint/endpoint.go` latch release without `clearRegistrationStateLocked`, `endpoint/lifecycle.go`/`failure.go`/`authority.go`, conformance/tests/docs. Quay: binding hook clears runtime scope containment; pin bump/tests. |
| Deferred candidates | Resource Option A (`ResourceBudget`/`TrustEvidence` are schema-generated + `tools/schemagen`); control outcome; trust scope/time; deep-hook northbound port; streaming/turn/deadline fields; rogue signal type; profile registration; external gap registry and `cmd/quay` decision/implementation in H4. |

## 10. Sequencing

H1 contract shapes (`engine.CacheReport`, `engine.ResourceUsage`, conformance evidence checks) land first because conformance/H2/H3 tests consume them. H2 Quay-local containment/control/context/visibility proceeds without Linkport changes. H3 hardens lifecycle/trust/resources/telemetry and composition. H4 handles external gaps, optional `cmd/quay`, and accepted Linkport amendments (`IF-17`/`IF-18`) with pin bump and both-repo gates. H5 re-audits the full tree, including first-audit coverage blind spots, and closes every canonical `AUD-*` row.

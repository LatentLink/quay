---
title: Usage Examples — Post-M6 Features
status: active
tags: [quay, architecture, usage, examples, cli, runtime, post-m6]
---

# Usage Examples — Post-M6 Features

This page shows practical usage of the features added or changed by the post-M6 remediation (H0–H5). It is a usage companion to [ADR-0004](decisions/ADR-0004-post-m6-assurance-semantics.md), [Engine and Runtime Interfaces](engine-and-runtime-interfaces.md), and the [Post-M6 roadmap](../../ROADMAP-POST-M6.md). It is not an agent framework, controller, or policy layer; controller/policy/coordination algorithms remain external.

## 1. Optional `cmd/quay` CLI

The thin host-local composition-root CLI is optional; embedded Go use through `composition/`/`runtime` remains primary. It never starts a network listener or daemon, has no third-party dependencies, and uses explicit wiring only.

```bash
# Validate/construct a mock-backed runtime and print a JSON readiness summary
go run ./cmd/quay -engine mock -adaptor-id agent-a -agent-id agent-a

# Run one interaction through the mock engine
go run ./cmd/quay -engine mock -prompt "hello"

# Use a loopback llama.cpp HTTP server (base URL must be literal loopback IP)
go run ./cmd/quay \
  -engine llamacpp-http \
  -base-url http://127.0.0.1:8080 \
  -model-id llama-local -model-version 1.0.0 -model-hash sha256:model \
  -prompt "hello"
```

Taskfile shortcuts: `task run:quay -- <flags>` (passes flags to `cmd/quay`), `task demo:quay` (mock prompt), and `task run:quay:llamacpp` (requires `QUAY_BASE_URL`; optional `QUAY_MODEL_ID`, `QUAY_MODEL_VERSION`, `QUAY_MODEL_HASH`, `QUAY_PROMPT`).

Expected output for the mock readiness and prompt runs:

```json
{"status":"ready","engine":"mock","adaptor_id":"agent-a","agent_id":"agent-a","model_id":"quay-mock"}
{"status":"completed","engine":"mock","adaptor_id":"quay-cli","agent_id":"quay-agent","model_id":"quay-mock","output":"mock response: hello"}
```

What the summary shows:
- `status`: `ready` when runtime/model/endpoint composition started successfully; `completed` after the optional single interaction succeeds.
- `engine`: selected adapter (`mock` or `llamacpp-http`).
- `adaptor_id` / `agent_id`: identity registered in the Linkport capability manifest (and runtime session scope).
- `model_id`: model descriptor ID (mock identity flags are honored).
- `output`: present only when `-prompt` was supplied.

`cmd/quay` never starts a daemon or network listener; it composes, optionally runs one interaction, emits this JSON summary, and shuts down. It is a smoke-level proof of composition and endpoint interaction, not a diagnostics/telemetry dump or certification claim. Useful flags: `-engine mock|llamacpp-http`, `-profile`, `-adaptor-id`, `-agent-id`, `-model-id`, `-model-version`, `-model-hash`, `-context-window`, `-prompt` (`-h` prints flags). Errors go to stderr with non-zero exit codes; prompts/secrets are not logged. Exit code `2` is invalid usage/configuration; `1` is runtime/startup/interaction failure.

See [ADR-0004 §8](decisions/ADR-0004-post-m6-assurance-semantics.md) and [External and Deployment Gaps](../planning/external-deployment-gaps.md) for deployment scope and external service hardening.

## 2. Embedded composition and shared host

Default `composition.New` creates and owns a host + loaded model + endpoint. To share weights across agents/scripts, pass an explicit `Host` and optionally `Handle`; the caller owns the shared host/model lifecycle, and shutting down one bundle does not unload another agent’s model.

```go
host, err := runtime.NewHost(runtime.WithConfig(cfg)) // caller owns host.Shutdown
// register/load/warm once, or let the first composition bundle do it
bundle, err := composition.New(ctx, composition.Config{
    Runtime: cfg,
    Host:    host,                  // shared host; nil creates an owned host
    Handle:  loaded.Handle,         // optional; nil reuses loaded handle or loads
    Model:   composition.Model{Adapter: adapter, Descriptor: adapter.Descriptor()},
    Identity: composition.Identity{AdaptorID: "agent-a", AgentID: "agent-a"},
})
// Each binding has isolated SessionScope/trust scope; use Identity.AdaptorID per agent.
```

Revalidate capability probes after model reload/restart, health degradation, or a configured periodic trigger:

```go
err := bundle.RevalidateProbes(ctx) // refreshes the binding handle and re-runs probes
```

`RevalidateProbes` is caller-invoked, not an automatic background loop.

## 3. Scope containment, reversible release, quarantine, and wipe

Containment is reversible and distinct from data quarantine and destructive wipe. Scope containment covers existing sessions in the agent scope plus sessions opened later in that scope.

```go
prov := engine.Provenance{Source: "controller"}
if err := host.ContainScope(ctx, "agent-a", "agent compromised", prov); err != nil { ... }
if host.ScopeEgressAllowed("agent-a") { ... } // false while contained
// Reversible release preserves context/memory/KV:
if err := host.ReleaseScope(ctx, "agent-a", "operator release", prov); err != nil { ... }
// Or explicitly release local data quarantine while preserving state:
if err := host.ReleaseScopeQuarantine(ctx, "agent-a", "operator data release", prov); err != nil { ... }
// Destructive path (requires reason/provenance; refuses active sessions):
if err := host.WipeScope(ctx, "agent-a", "operator wipe", prov); err != nil { ... }
```

Session-level API is analogous: `session.Contain`, `session.Release`, `session.ReleaseQuarantine`, `session.QuarantineSession`, `session.Wipe`. `ReleaseScope` releases only reversible scope containment; independently stopped/fallback/quarantined sessions stay in their state. Trust/data quarantine guards fail closed. Linkport binding `ApplyContainment` maps `ContainmentRequest` to reversible containment and targets the adapter’s configured agent scope; foreign session/request scopes are rejected.

## 4. Atomic context generation, hygiene, conflicts, and visibility

Use `Host.GenerateWithContext` (the Linkport binding’s `Interact` does this for you) to assemble agent-visible context, apply budget/truncation, exclude evaluator-only entries, fold degradation into generation telemetry/results, and resolve `ContextRefs`:

```go
req := engine.GenerateRequest{
    RequestID: "req-1", ModelHandle: handle,
    Session: engine.SessionContext{
        SessionID: "s1", MemoryScope: "agent-a",
        ContextRefs: []engine.ContextRef{"ref-1"}, // matches agent-visible context key/artifact ContextRef
    },
    Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}},
}
result, err := host.GenerateWithContext(ctx, req, runtime.ContextBudget{
    TokenLimit: 2048, Policy: runtime.ContextPolicyPrefixKeep,
    // KeepStale/KeepTainted opt out; defaults drop stale/tainted entries.
})
```

- ContextRef-resolved agent-visible artifacts are folded as leading `user` context (prioritized under `prefix_keep`); conflicted/partial/empty artifacts are excluded with a `context_ref_filter` degradation; unresolved refs are listed in `context_assembled` telemetry.
- Caller `Context`/`Input` tokens count against `TokenLimit`; insufficient remaining budget returns `CAPACITY`.
- Conflict markers are sticky until explicit resolution with reason/provenance:
  `session.ResolveArtifactConflict(ctx, key, "reason", prov)`.
- Agent-facing code should use the narrow view (`agent, err := host.OpenAgentSession(ctx, ref)` or `session.AgentView()`). It cannot call evaluator-only artifact/context/snapshot/diagnostic/control/containment methods, rejects evaluator writes, and pins `GenerateWithContext` to its session/scope. Use the full `*Session` for evaluator/audit/operator paths.
- No shipped production writer auto-appends turns to session history; callers/controllers own history policy.

## 5. Trust signals, scoping, and recovery

External trust signals are evidence only; policy/attestation remains external. Host-wide signals are explicit; use scoped signals for shared-host per-agent isolation.

```go
// Scoped for one agent/binding (isolated from other scopes):
err := host.ApplyTrustSignalForScope("agent-a", runtime.TrustSignal{
    Kind: runtime.TrustSignalQuarantine, Value: "true", Ref: "quarantine://a",
    Provenance: engine.Provenance{Source: "controller"},
})
// Clear/update signals require explicit ref or provenance source:
err = host.ApplyTrustSignalForScope("agent-a", runtime.TrustSignal{
    Kind: runtime.TrustSignalQuarantine, Value: "false", Ref: "quarantine://clear",
    Provenance: engine.Provenance{Source: "controller"},
})
evidence, applied := host.TrustEvidenceForScope("agent-a")
```

- Future-dated signals beyond `Config.TrustMaxClockSkew` are refused with `trust_signal_refused` telemetry.
- Host-wide invalid/revoked credential evidence cannot be masked by a scoped `valid` signal; revoked wins.
- Non-valid credential statuses block runtime recovery/release. A previously future-wedged ordering axis re-anchors on the next in-window signal (within-skew future signals can still temporarily wedge until wall clock catches up).
- Binding `TrustProvider` reports its configured `SessionScope`.

## 6. Sessions: close, bounds, eviction, and snapshot recovery

Defaults are local policy, not DICE thresholds: `MaxSessions=128`, `MaxSessionsPerScope=64`, `SessionIdleTTL=0` (automatic idle eviction **disabled** by default), context/artifact/KV byte caps, `MaxEvictedSnapshots=64`, `MaxEvictedSnapshotBytes=8 MiB`, and `AdapterCancelTimeout=5s`. Set `MaxSessionsPerScope=MaxSessions` if one scope should be allowed to use the full host budget.

```go
snap, _ := session.Snapshot(ctx)          // caller can snapshot before explicit close
if err := host.CloseSession(ctx, ref); err != nil { ... } // fails if active work
restored, _ := host.OpenSession(ctx, ref)
err := restored.Rollback(ctx, snap)
```

Capacity/idle eviction is scope-local, skips active/data-quarantined/stopped/fallback/contained sessions, retains a bounded snapshot if enabled, and emits `session_evicted`. To recover an auto-evicted session:

```go
snapshot, ok := host.TakeEvictedSnapshot(ref)
if ok {
    s, _ := host.OpenSession(ctx, ref)
    _ = s.Rollback(ctx, snapshot)
}
```

Set `MaxEvictedSnapshots: 0` to disable snapshot retention. `Host.EvictIdleSessions(ctx)` is an explicit trigger when `SessionIdleTTL > 0` is configured. `WipeScope` refuses sessions with active work and clears retained evicted snapshots for that scope. `IsolationReport` includes dropped vs evicted telemetry counts.

## 7. Cache receipts, resources, and prompt-cache honesty

- `engine.CacheReport` now carries `PromptCacheEnforced`, `PromptCachePartition`, and `PromptCacheReason`. Adapters must prove the partition actually enforced; result scope is never fabricated from the request. `GenerationStats.Validate` requires applied cache scope to match cache report scope.
- The reference llama.cpp `*HTTPProtocol` refuses `SessionScopedPromptCache` and reports prompt cache disabled; no HTTP partition key is transmitted. Mock cache hits require matching prompt prefix and length-prefixed session partition.
- `ResourceUsage.Unknown` represents unknown usage distinctly from known `0`. The Linkport binding returns structured `degraded`/`RESOURCE_USAGE_UNKNOWN` for missing/unknown usage in a declared `ResourceEnvelope` (all-or-nothing, no implicit opt-out). If no usage can be reported, omit `ResourceEnvelope` or supply a truthful `Protocol`/`ResourceReporter`; declaring an envelope with the reference HTTP bridge fails effectful commands closed by design.

## 8. Timeouts, telemetry, recovery, and conformance gates

- Binding `Config.DefaultDeadline` defaults to 2 minutes and `DefaultPriority` is configurable; `InteractionRequest` has no per-call deadline/priority field today. Deadlines use wall clock because runtime/scheduler deadlines are wall-clock.
- `llamacpp.HTTPConfig.Timeout`/`DefaultHTTPTimeout` (30s) bounds connect and response-header wait only; long SSE streams are not capped by client timeout, but total duration is still bounded by caller/runtime/binding context deadlines. Configure shorter/longer HTTP header timeout or binding deadline as needed.
- Telemetry hub protects containment/trust/recovery/availability/control/diagnostic/lifecycle classes against noisy admission/probe/resource traffic on a best-effort basis; eviction is counted separately from validation drops. Protected-only floods can still evict oldest retained events. Routine resource queries no longer emit telemetry churn.
- Recovery drains/cancels affected active sessions deterministically, emits per-session `recovery_affected` telemetry (including stale-handle notices for idle bound sessions), and enforces configurable `RecoveryPolicy.AutoRecoverCooldown`. Blast-radius policy remains active/recent-windowed (`RecentWindow`).
- Conformance is an evidence gate: `RunEngineSuite`/`RunHostSuite` require implementing-layer cache receipts and unknown-resource validation plus negative-mutant tests. Keep `RevalidateProbes` caller-invoked after restart/health changes.
- Optional Linkport containment hooks (`ContainContainment`/`ReleaseContainment` on the Quay binding; `ports.ContainmentProvider`/`ports.FailureContainmentReleasePort` in Linkport local `13ae054`/`787228a`) are ready; Quay pin bump/composition `Options.Containment` wiring awaits Linkport publication (local-only no-push constraint).

## 9. Residual boundaries to remember

- No operational certification or DICE program-validation claim (`certification_claim: none`).
- Linkport pin bump/composition containment wiring is an external operator action pending Linkport publication.
- Cache partition receipts are protocol-echo assertions; no shipped transport proves partition enforcement beyond mock in-process keying (HTTP session cache refused).
- Recovery drain cancels active work without a join barrier before unload.
- No shipped production history writer appends turns automatically; `ContextRefs`/context assembly are explicit caller/controller paths.
- Linkport `Endpoint.Interact` remains non-effectful by design (it is not blocked by endpoint `effectfulBlocked`); Quay session/scope containment stops generation, and backend containment propagation depends on optional Linkport `ports.ContainmentProvider`/release extensions once published.
- `Host.ControlHooks`/manifest `control_hooks` do not advertise `steering` (nor intervention/context/memory) because those targets are recorded/state-only without an engine actuation path; control actions report `recorded` vs `applied` honestly.
- Secret redaction mutates text and emits `secret_redaction`/`redaction_degradation`; opaque non-text bytes with no text mutation emit a distinct `non_text_redaction_boundary` record instead of claiming secret mutation.
- `MaxSessions` is host-global while eviction is scope-local; `MaxSessionsPerScope` prevents one scope from consuming the whole budget, but multiple scopes can still collectively fill the host cap. `sessionOpsMu` serializes session/scope operations and may delay opens while snapshot/wipe KV I/O is slow; adapter cancel callbacks are bounded by `AdapterCancelTimeout`.

---
title: "ADR-0002: Engine/Runtime Go Boundary and Contract Conventions"
status: accepted
tags: [quay, adr, architecture, engine, runtime, contract]
---

# ADR-0002: Engine/Runtime Go Boundary and Contract Conventions

- **Status:** Accepted (frontier + independent reviewer validation; findings applied)
- **Date:** 2026-12-18
- **Deciders:** LatentLink
- **Related:** [ADR-0001](ADR-0001-ports-and-adapters.md), [Engine and Runtime Interfaces](../engine-and-runtime-interfaces.md), [Interface Requirements](../../requirements/interface-requirements.md), [Engine Requirements](../../requirements/engine-requirements.md), [Runtime Requirements](../../requirements/runtime-requirements.md), [Roadmap](../../../ROADMAP.md), [Tasks](../../../TASKS.md)

## Context

M1 implements Quay’s engine-neutral runtime core and engine adapter seam. ADR-0001 fixed the Ports and Adapters package layout (`engine/` pure contract/driven port, `runtime/` core facade, `adapters/driven/engine/*` driven adapters, `adapters/driving/linkport/` later driving binding, `conformance/` separate hexagon). This ADR records the exact Go boundary, signatures, state/concurrency/error conventions, and how Linkport southbound ports map onto the runtime/engine surfaces without engine/vendor types crossing into Linkport.

## Decision

### 1. Package ownership and dependency direction

- `engine/` is the pure Quay-owned contract and driven port. It imports only the standard library and contains IDs/handles, descriptors, capability/profile/cache declarations, lifecycle/generation/stream/probe/resource/determinism/error types, and the `Engine`/`Stream`/`DeepHookProvider` interfaces.
- `runtime/` is the core hexagon facade. `Host` imports only the standard library and `engine/`; each `Host` owns its registry, lifecycle state, handles, and effective configuration. There is no package-global mutable state.
- `adapters/driven/engine/mock/` is the shipped reference driven adapter implementing `engine.Engine` and `engine.DeepHookProvider`, importing only the standard library and `engine/`.
- `testkit/` contains test-only fakes/fixtures importing only the standard library and `engine/` in M1 (conformance harness ports arrive in M6).
- `adapters/driving/linkport/` (M2) is a driving adapter that may import Linkport public `contract`/`ports`, `engine/`, and the `runtime` facade. `engine/` and `runtime/` never import Linkport, adapters, conformance, testkit, composition, cmd, vendor, or transport packages.

### 2. Engine driven-port signature (implemented in `engine/`)

```go
type Engine interface {
	Info(ctx context.Context) (Info, error)
	Validate(ctx context.Context, descriptor ModelDescriptor) error
	Load(ctx context.Context, request LoadRequest) (LoadResult, error)
	WarmUp(ctx context.Context, handle ModelHandle) error
	Unload(ctx context.Context, handle ModelHandle) error
	Shutdown(ctx context.Context) error
	Health(ctx context.Context, handle ModelHandle) (HealthReport, error)
	Resources(ctx context.Context, handle ModelHandle) (ResourceReport, error)
	Probe(ctx context.Context, request ProbeRequest) (ProbeResult, error)
	Tokenize(ctx context.Context, request TokenizeRequest) (TokenizeResult, error)
	ApplyChatTemplate(ctx context.Context, request TemplateRequest) (TemplateResult, error)
	Generate(ctx context.Context, request GenerateRequest) (GenerationResult, error)
	Stream(ctx context.Context, request GenerateRequest) (Stream, error)
	Cancel(ctx context.Context, request CancelRequest) error
}

type Stream interface {
	Next() (StreamFrame, error) // terminal frame, then io.EOF
	Close() error              // idempotent
}

type DeepHookProvider interface { // optional; closed/shallow adapters expose none
	DeepHook(ctx context.Context, request DeepHookRequest) (DeepHookResult, error)
}
```

Key contract shapes:

- **Identity/session handles:** `ModelID`, opaque adapter-owned `ModelHandle`, `RequestID`, `SessionID`, `TurnID`, `ContextRef`, `KVHandle`; `SessionContext` propagates session/turn/context/KV/role/memory handles into generation and deep hooks.
- **Model descriptor:** `ModelDescriptor` carries identity/version/hash/format/quantization, tokenizer/chat-template metadata, engine build, `AccessProfile`, context/input limits, modalities, declared `Capability` list, `CacheDeclaration`, resource envelope, license/provenance, artifact variants, deprecation, and determinism metadata. Validation rejects unknown profiles/kinds, duplicate capability/modality/artifact IDs, invalid cache scopes, negative resources, and available/degraded deep capabilities for non-open profiles.
- **Profiles/capabilities:** `AccessProfile` is `open_deep`, `closed_shallow`, `mock_simulated`, or `analytic`. `Capability` declares name/kind/hook kind/`Availability` and a reason when unavailable/degraded. `ProbeResult` carries `Declared` vs `Effective`, `Inferred`, `Evidence`, `Reason`, `CheckedAt`, and `Environment`; validation always requires evidence, environment, checked-at, and reason whenever effective availability is not available. The runtime downgrades inferred-only `available` claims to `degraded` with a reason so heuristic inference is never the sole basis for a positive live claim.
- **Caches/hidden state:** `CacheDeclaration` requires every cache (`PromptPrefix`, `KVCache`, `OnDiskKVCheckpoints`, `GrammarSchema`) to be `disabled`, `session`, or `session_independent`, and enabled caches to be disposable and quarantinable. `GenerateRequest.Cache.PromptCache` supports default/disabled/session modes; `GenerationResult` reports effective scope, hit, and reused token counts. No persistent hidden state beyond declared artifacts is part of the contract.
- **Generation/streaming/usage:** `GenerateRequest` includes request/model/session/context handles, context messages, input parts/modalities, generation config (temperature/top-p/top-k/max tokens/stop/seed), cache request, and provenance. `GenerationResult`/`StreamFrame` carry deterministic output/tokens, finish reason, usage, cache report, degradation records (policy, kept/discarded tokens, clamps, reason), applied configuration (model/engine version/build, seed, sampling, template, prompt-cache scope, context window), and determinism metadata. `Usage` requires non-negative values and `TotalTokens == InputTokens + OutputTokens`.
- **Resources/health/determinism:** `ResourceBudget`/`ResourceUsage` require valid resource kinds, non-empty units, and finite non-negative values; `ResourceReport`/`HealthReport` require timestamps, non-empty device IDs when devices are listed, and reasons for degraded/not-ready states. `Info` must report `ContractVersion` compatible with `engine.ContractVersion` (`v1`, exact match in M1; range negotiation is not claimed). Deprecation metadata requires a message when deprecated.
- **Errors:** all boundary failures use `*engine.Error{Kind, Code, Op, Message, Cause, Retryable, Estimated, Details}` with stable kinds/codes (including `DEEP_HOOK_UNAVAILABLE`, `UNDECLARED_CAPABILITY`, `INVALID_PROBE_RESULT`). `MapError` copies/preserves structured errors and maps `context.Canceled`/`DeadlineExceeded` to canceled/timeout errors; `ContextError` preserves both context cancellation/deadline and custom cancellation causes; `Estimated` marks log-derived defensive fallback classifications.
- **Deep hooks (M1 scaffold):** `DeepHookRequest` carries session/turn handles; `DeepHookMetadata` carries shape, positions, vocabulary/token IDs, dtype, units, scale, layer/subspace, session/turn IDs, provenance/confidence/validation metadata, and validates required shape/dtype/units/scale/session/confidence fields plus ranges for provided positions/token IDs; `DeepHookResult` validates value count against shape and rejects NaN. Full typed hook payloads remain M3 (`IF-10`); this scaffold does not claim full deep-hook support.

### 3. Runtime public facade (implemented in `runtime/`)

The subject/driving-facing methods use only `engine/` and standard-library types so a conformance-local driver can match them structurally without importing `runtime` or `conformance`:

```go
func NewHost(opts ...Option) (*Host, error)

func (h *Host) RegisterModel(ctx context.Context, adapter engine.Engine, descriptor engine.ModelDescriptor) error
func (h *Host) LoadModel(ctx context.Context, id engine.ModelID) (engine.LoadResult, error)
func (h *Host) WarmUpModel(ctx context.Context, handle engine.ModelHandle) error
func (h *Host) UnloadModel(ctx context.Context, handle engine.ModelHandle) error
func (h *Host) RestartModel(ctx context.Context, handle engine.ModelHandle) (engine.LoadResult, error)
func (h *Host) Health(ctx context.Context, handle engine.ModelHandle) (engine.HealthReport, error)
func (h *Host) Resources(ctx context.Context, handle engine.ModelHandle) (engine.ResourceReport, error)
func (h *Host) Probe(ctx context.Context, request engine.ProbeRequest) (engine.ProbeResult, error)
func (h *Host) Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error)
func (h *Host) Stream(ctx context.Context, request engine.GenerateRequest) (engine.Stream, error)
func (h *Host) Cancel(ctx context.Context, request engine.CancelRequest) error
func (h *Host) Tokenize(ctx context.Context, request engine.TokenizeRequest) (engine.TokenizeResult, error)
func (h *Host) ApplyChatTemplate(ctx context.Context, request engine.TemplateRequest) (engine.TemplateResult, error)
func (h *Host) DeepHook(ctx context.Context, request engine.DeepHookRequest) (engine.DeepHookResult, error)
func (h *Host) Watchdog(ctx context.Context, handle engine.ModelHandle, interval time.Duration, observe func(engine.HealthReport)) error
func (h *Host) Shutdown(ctx context.Context) error
```

Diagnostics/configuration not required by the subject interface are runtime-local: `Host.Models() []engine.ModelDescriptor`, `Host.ModelStatus(engine.ModelHandle) (ModelStatus, bool)`, `Host.ModelIDForHandle(engine.ModelHandle) (engine.ModelID, bool)`, `Host.EffectiveConfig() EffectiveConfig`. `Config`/`EffectiveConfig` record environment/runtime version, parallel slots, per-slot context window and multiplication, truncation/discard policy, prompt-cache mode, and fixed safety boundary flags (`FixedModels=true`, `HiddenLearning=false`, `EgressAllowed=false`); in M1 these records are recorded rather than enforced (admission/context/cache/scheduling enforcement lands in M3–M5), and the safety flags state the boundary rather than providing an enforcement sandbox.

### 4. State, concurrency, lifecycle, and error conventions

- **Explicit ownership:** one `Host` instance owns registry/lifecycle state; model entries are protected by a mutex and mutating lifecycle operations are serialized by a per-host lifecycle mutex. Adapter calls are made outside the host registry mutex; lifecycle state is updated after successful calls; failed/duplicate loads unload the orphaned adapter handle. No globals or hidden wiring.
- **Lifecycle:** `RegisterModel` validates descriptor and adapter metadata (`Info`, `Validate`); `LoadModel` returns a handle and records loaded state; `WarmUpModel` transitions to ready; `Generate`/`Stream`/`Tokenize`/`ApplyChatTemplate`/`DeepHook` require ready/degraded lifecycle status; `Health`/`Resources` report and validate live adapter data; `UnloadModel` clears handles; `RestartModel` unloads/reloads/warms (restart policy beyond that—such as retrying a failed unload or watchdog-driven restart—is caller/composition-driven in M1); `Shutdown` marks the host terminal before shutting down adapters and clears handles only on clean shutdown; `Watchdog` runs a context-bound health loop with no detached goroutines.
- **Validation at boundaries:** the runtime validates requests before adapter calls and validates adapter results before returning them, including stream frames (validating each frame, request identity, strictly increasing sequence, terminal stats, terminal-before-EOF via a host-side stream wrapper). Stream Close may wait for an in-flight adapter Next to return; callers should cancel via context for blocking adapters. Malformed adapter output or invalid probe/resource/health/generation/stream results map to structured `MALFORMED_OUTPUT`/`INVALID_PROBE_RESULT` errors. Probe results must match requested names/kinds/hooks/identities; generated results must preserve request/model/session/turn identity and report applied model ID/version matching the registered descriptor.
- **Honest capabilities:** probes answer only declared capabilities (`UNDECLARED_CAPABILITY` otherwise), reject name/kind/hook mismatches, overwrite declared truth from the descriptor, preserve effective/inferred evidence, downgrade inferred-only available claims to degraded, and force deep capabilities unavailable for non-open profiles even if a fallback prober claims availability. Deep hooks on closed/shallow profiles return `DEEP_HOOK_UNAVAILABLE`; models must be ready/degraded before generation, tokenization, templating, or deep hooks.
- **Cancellation/deadlines:** all long-running/effectful methods take `context.Context` first and honor cancellation/deadlines; stream cancellation surfaces structured canceled/timeout errors; `Close` is idempotent. Adapters should return structured errors via `engine.NewError`/`MapError` and must not panic across the boundary.
- **Adapter obligations:** adapters own provider mechanics and isolate vendor types/errors; adapters launching subprocesses must pass a minimal allowlisted environment (not full host environment), avoid inheriting network/egress behavior where supported, and must not append unattributed shared-subprocess log text to errors (log-derived classification is estimated fallback only).
- **Profiles:** runtime/mock support open/deep, closed/shallow, mock/simulated, and non-neural/analytic profiles; analytic descriptors declare no token/KV/deep hooks and refuse token generation honestly.

### 5. Linkport mapping boundary

- Linkport remains authoritative for northbound contract/ports/endpoint; Quay’s `adapters/driving/linkport/` (M2) maps Linkport `AgentBackend.Interact`, `CapabilityProber`, `ResourceLinkTimeProvider`, `TrustProvider`, and other southbound ports onto the runtime facade/engine contract.
- Composition roots construct/validate/register `CapabilityManifest`/`ProfileDeclaration`; the binding only supplies truthful probe answers/behavior and maps engine/runtime failures into Linkport `StructuredError` categories/codes. Engine types never cross into Linkport packages.
- Linkport token streaming/usage and richer deep-hook metadata remain Quay-owned adapter surfaces for now; any Linkport contract extension requires an explicit decision (open question 16 remains only for upstream extension choices).

## Consequences

### Positive

- Runtime core and engine contract are pure, testable offline, and independent of Linkport/vendor libraries.
- Mock/testkit allow deterministic offline tests of lifecycle, probes, generation/streaming/cancellation, errors, and profile honesty before real adapters.
- Structural runtime facade permits a conformance-local testdriver without importing runtime or conformance packages.

### Negative / risks

- M1 contract is broad (lifecycle, tokenization/template, probes, streaming, deep-hook scaffold); real adapters must map carefully and may identify needed refinement in later milestones.
- Deep-hook and richer memory/session/resource semantics remain partial M1 scaffolding/M3–M5 work; no overclaim of full production certification.

## Alternatives considered

- **Keep engine methods limited to Generate/Probe only** — rejected: misses lifecycle/health/resource/tokenization/template requirements needed for adapters and runtime probes.
- **Return runtime-local types through the facade** — rejected: a conformance-local driver could not match runtime subjects structurally without importing runtime.
- **Let adapters own runtime registry/lifecycle policy** — rejected: violates Ports and Adapters ownership; runtime owns lifecycle/session/resource policy, adapters report low-level behavior.

## Status and tracking

Implemented in `engine/`, `runtime/`, `adapters/driven/engine/mock/`, and `testkit/`; verification evidence is in [Verification Evidence](../../planning/evidence.md). Remaining full typed deep hooks, sessions/KV/memory, scheduling/resources, Linkport binding, real adapters, and conformance remain assigned to M2–M6 in [ROADMAP.md](../../../ROADMAP.md).

---
title: Engine and Runtime Interfaces
status: draft
tags: [quay, architecture, engine, runtime, linkport, contracts, interface]
---

# Engine and Runtime Interfaces

This note specifies how Quay interfaces with Linkport and inference engines: the boundary contracts, what data crosses each boundary, and why. The M1 Go contract is implemented in `engine/`, runtime facade in `runtime/`, reference adapter in `adapters/driven/engine/mock/`, and test fakes in `testkit/`; M2 implements the Linkport driving binding in `adapters/driving/linkport/` and explicit composition constructors in `composition/`; M3 adds the runtime session/context/memory/KV/measurement/diagnostics/representation substrate and typed deep-hook contract. The exact signatures and conventions are recorded in [ADR-0002](decisions/ADR-0002-engine-runtime-boundary.md). Requirement IDs are in [Interface Requirements](../requirements/interface-requirements.md) (`IF-*`), [Runtime Requirements](../requirements/runtime-requirements.md) (`RT-*`), and [Engine Requirements](../requirements/engine-requirements.md) (`ENG-*`).

## 1. Boundary overview

```text
external TA1/TA2/authority/TA3
        │  Linkport northbound plugs / gates / service & simulation ports
        ▼
Linkport endpoint / adaptor (contract + ports + endpoint + audit)
        │  southbound provider ports  (IF-01..IF-08, IF-12)
        ▼
Quay Linkport binding (adapters/driving/linkport; driving adapter)
        │  runtime public API (sessions, context/KV/memory, resources, control, telemetry)
        ▼
Quay runtime core (runtime/)
  sessions/turns, context assembly/KV/memory, role/control state,
  scheduling/resources, containment/stop, probes, telemetry, assumptions
        │  engine/ driven port + contract (IF-09/IF-10; Quay-owned)
        ▼
Engine adapter(s) (adapters/driven/engine/*)  ── vendor/process/IPC/FFI/API ──►  engine/provider
  (mock reference, llama.cpp, closed/shallow provider, analytic/non-ML)
```

Boundary rules:

- **Linkport owns the contract/ports/endpoint/gates/audit and conformance harness.** Quay depends on Linkport; Linkport never imports Quay or engine/vendor types (`IF-01`).
- **Quay follows Ports and Adapters** ([Ports and Adapters Architecture](ports-and-adapters.md), [ADR-0001](decisions/ADR-0001-ports-and-adapters.md)): `runtime/` is the core hexagon, `engine/` is the pure engine contract/driven port, `adapters/driving/linkport/` is the Linkport driving adapter, `adapters/driven/engine/*` are engine driven adapters, `conformance/` is a separate hexagon, and `composition/`/`cmd/quay/` are composition roots.
- **Quay runtime is not the northbound contract.** Its public/runtime API is a backend/consumer of Linkport southbound ports and a host for engine adapters (`RT-02`, `RT-34`, `RT-35`). `engine/` and `runtime/` import no Linkport packages; only the driving binding and composition roots/tests import Linkport public packages.
- **Engine adapters own provider mechanics** (tokenization, model formats, devices, IPC/FFI/API); vendor types/errors stay behind the adapter (`IF-09`, `ENG-10`, `ENG-14`). Driven adapters import `engine/` and provider libraries only, never runtime core or Linkport.
- **P2P is external.** Linkport’s P2P bridge/PASO carry coordination/inter-agent mediation frames only; Quay/runtime/engine never embed transport/routing/discovery or route inference/service calls over P2P by default (`IF-15`).

## 2. Linkport southbound binding (Quay implements)

Quay provides a Linkport binding as a driving adapter in `adapters/driving/linkport/` implementing the southbound ports against the runtime public facade. Linkport ports remain canonical. The binding imports Linkport public `contract`/`ports` plus Quay `engine/` and the `runtime` facade only — never Linkport `endpoint`/`conformance`/adapters/testkit, runtime implementation subpackages, concrete engine adapters, testkit, composition, cmd, or vendor libraries.

| Linkport port / contract | Quay binding responsibility | Current Linkport surface and gap | Requirement |
|---|---|---|---|
| `LifecyclePort.Register`/`Start` + `CapabilityManifest`/`ProfileDeclaration` | **Not owned by the binding:** the composition root constructs/validates the `CapabilityManifest` and `ProfileDeclaration` and registers/starts the endpoint northbound. The binding supplies live probe answers and runtime behavior consistent with the declaration. | `ValidateManifest` requires non-empty `modalities` and `supported_modes`, unique capability/tool names, fields including `capabilities`, `tools` (name/kind/description), `simulation_io`, `memory_context_ops`, `control_hooks`, `limitations`; `ValidateProfileDeclaration` rejects deep-internal features in `closed_shallow` `required_access`/`optional_features`. `ProbeCapability` returns `UNDECLARED_CAPABILITY` for undeclared names; `CompareCapabilityProbes` requires exactly one probe per declared capability and matching availability; probe results require `reason` when `available=false`, non-empty `environment`, and valid `checked_at`. | `IF-04`, `IF-16`, `RT-04`, `RT-07` |
| `AgentBackend.Interact(ctx, InteractionRequest) (InteractionResult, error)` | Validate/map request, resolve session/context/turn, call runtime/engine generate, return output + provenance, map failures to `StructuredError`; never leak engine types. | Synchronous minimal surface; `InteractionRequest` has `session_id`, `context_refs`, `provenance`; endpoint fills `SessionID` from session state when empty and enriches request/result provenance from manifest; endpoint records only input/output lengths. Engine adapters currently drop session/context metadata at the engine seam; no token streaming/usage/cancellation beyond `ctx`. | `IF-02`, `IF-03`, `RT-02`, `RT-08`, `RT-29` |
| `CapabilityProber.ProbeCapability(ctx, name)` | Probe live model/engine/profile state with real evidence; answer only declared capability names; match manifest/probe availability; distinguish declared vs effective capability and mark inferred/heuristic capability with evidence; avoid false deep claims; expose hook health/limitations. Context-window/token-throughput metadata must be declared as capabilities/limitations or via `ServiceDescriptor` timing/resources (latency/freshness/validity/timebase, budget_ref/cost, per-service access_profile, limitations); only context-window/token-throughput lack native manifest/descriptor fields. | `CapabilityManifest` has access_profile, capabilities/hook kind/availability, control hooks, memory ops, modalities, simulation_io, tools, limitations, modes. `ServiceDescriptor` carries timing/resources/link/telemetry/limitations/access_profile; current `opendeep` probes report configured hooks with constant evidence. | `IF-04`, `RT-03`, `RT-04`, `RT-07`, `RT-22` |
| `MemoryStore` (`Read`/`Write`/`Invalidate`) / `SessionState` | Map local memory/context operations with provenance; declare `read`/`write`/`invalidate` in manifest `memory_context_ops` (endpoint returns `CAPABILITY_UNAVAILABLE` if undeclared); enforce local-only/no global truth; expose richer runtime APIs separately where needed. | `MemoryEntry` = key/value/version/provenance; no timestamp/visibility/taint/list-query/rollback; `SessionState` has session timestamps/visibility/refs. Manifest/validation allows `memory_context_ops` values `update`/`version`/`snapshot`/`rollback` but `MemoryContextPort`/`MemoryStore` expose no methods for them (declaring them is currently inert). | `IF-05`, `RT-10`, `RT-11`, `RT-41` |
| `SimulationProvider.Execute(ctx, SimulationIO)` | Bind runtime/observation/action requests to an external simulation/domain provider only where Quay backs such a service; never execute effects directly. | Abstract tool/sensor/actuator contract exists; perturbation injection and dedicated evaluator channel are not modeled public APIs. | `IF-08`, `RT-24` |
| `EventSink.Emit(ctx, EventEnvelope)` / `contract.EventEnvelope` | **Direction:** Linkport calls `EventSink` (endpoint→sink). Quay can either (a) implement `EventSink` as a **fan-in sink** that merges endpoint events with Quay runtime telemetry on one correlation path, or (b) require a **new southbound runtime-telemetry emission port** (proposed) if Quay must push events independently. No existing southbound port (`AgentBackend`, `MemoryStore`, `SimulationProvider`, `ResourceLinkTimeProvider`, `TrustProvider`) carries runtime telemetry. | Endpoint events hard-code `visibility=evaluator`, retain events/audit up to `RetentionLimit` default 1024, derive correlation/service/operation/timebase from payload keys, auto-generate `audit-corr-N`; `AuditPort` is a northbound reader. Quay-emitted events must set their own visibility; no duplicate emission. | `IF-06`, `RT-30`, `RT-31`, `RT-32`, `RT-33` |
| `ResourceLinkTimeProvider` (`ResourceBudgets`/`LinkState`/`Timebase`) | **Quay implements the port:** report local resource budgets from live runtime state and return link state/timebase, delegating `LinkState`/`Timebase` internally to an injected PASO/edge provider (failing explicitly when unavailable); map CPU/GPU/VRAM/memory/storage/bandwidth/energy/thermal/battery into `ResourceBudget` kinds/units/priority; never report negative usage. Note Linkport enforcement consequences: any `usage > budget` blocks effectful commands with `RESOURCE_BUDGET_EXHAUSTED`, and transport link state can block with `LINK_DEGRADED`; resource pressure can also drive operational health to degraded. | `kind` enum `compute|energy|fuel|thermal|storage|bandwidth|other`; `Unit`/`Priority` available; schema validation rejects negative usage. `LinkState` includes connected/intermittent/degraded/partitioned/offline; `ServiceDescriptor.link` controls `offline_capable`/`required_connectivity` enforcement. | `IF-07`, `RT-15`, `RT-18`, `RT-42` |
| `TrustProvider.TrustEvidence(ctx)` | **Quay implements the port:** expose runtime/model/artifact identity, credential/quarantine status evidence; trust/revocation decisions stay external. Note enforcement consequence: when a service descriptor has `trust.identity_required`, `TrustEvidence.quarantined=true` or credential status != valid refuses effectful commands with `TRUST_UNVERIFIED` and can drive endpoint health degraded; this is an existing **partial southbound containment mechanism** (effectful command path only), not a substitute for stop/cancel/session quarantine. | Port exists; crypto/attestation protocol and trust lineage/revocation open (`Q27`/`Q49`/`Q93`). | `IF-07`, `RT-25`, `RT-42`, `RT-47` |
| `ServiceProvider` (`Query`/`Observe`/`Stream`/`Command`/`Operation`/`Cancel`) / `ServiceRegistryPort` | Only where Quay backs an observation/inference service; `ServiceRegistryPort.RegisterService` is the only path to register a Quay-backed service port/provider; defer effectful commands to Linkport gates/authority; `Stream` is batched, not token streaming. | Service descriptors/interfaces exist; `Stream` returns collected `[]ServiceInterfaceResult`. | `IF-02`, `IF-03`, `IF-08` |
| `AuthorityPort` / `ConstraintEvaluator` / `AuthorityGatePort` / `ModePort` | Not implemented by Quay; runtime routes effectful/simulation/mode decisions through Linkport gates and never overrides decisions or policy. | Linkport implements gate/lease/fail-closed semantics; authority/constraint policy services external. | `IF-12`, `RT-24`, `RT-36` |
| `LocalControlPort` / `CoordinationPort` | Not Quay algorithms; runtime exposes control-hook mechanics/guarantee metadata and a control-message convention if needed; coordination/controller components attach through Linkport plugs in the composition root. | Generic queues (`ControlMessage` kind/payload free-form; `CoordinationMessage`), no inline loop. | `IF-11`, `RT-19`, `RT-22`, `RT-23`, `RT-40` |

### Binding behavior

- **Errors:** engine/provider errors map to Linkport `StructuredError` categories/codes at the binding boundary; no silent success; fail closed on unsafe/unknown states (`RT-29`, `ENG-10`).
- **Visibility:** agent-visible context/output never includes evaluator-only data or TA3 ground truth; telemetry carries `agent|evaluator` visibility labels and redaction (`RT-31`, `IF-06`).
- **Isolation:** per-agent/session workspace, KV/context, memory scope, credentials, quotas, and quarantine state stay isolated; model weights may be shared read-only (`RT-06`, `RT-08`, `ENG-04`, `ENG-11`).
- **No policy:** runtime/binding does not decide policy/ROE/authority, coordination, consensus, capability fusion, or simulation semantics (`RT-24`, `RT-36`, `ENG-14`, `IF-12`).

## 3. Quay engine adapter contract (Quay-owned, M1 implemented)

This is the internal contract between Quay runtime and engines/providers, defined in the pure `engine/` package as Quay’s contract + driven port. It is deliberately not Linkport’s northbound or southbound contract, though engine adapters such as Linkport’s `opendeep`/`closedshallow` inform its shape. `engine/` imports only the standard library/engine subpackages (no runtime, Linkport, adapter, conformance, testkit, or vendor imports); `runtime/` consumes it. Concrete adapters live under `adapters/driven/engine/*`. Exact Go signatures and conventions are recorded in [ADR-0002](decisions/ADR-0002-engine-runtime-boundary.md); the required semantic surface is below.

The M1 driven port is `engine.Engine` with `Info`, `Validate`, `Load`, `WarmUp`, `Unload`, `Shutdown`, `Health`, `Resources`, `Probe`, `Tokenize`, `ApplyChatTemplate`, `Generate`, `Stream`, and `Cancel`; `engine.Stream` delivers frames until `io.EOF`; `engine.DeepHookProvider` is the optional M1 deep-hook scaffold. The runtime facade (`runtime.Host`) exposes matching methods using only `engine/` and standard-library types so a conformance-local driver can match it structurally. See [ADR-0002](decisions/ADR-0002-engine-runtime-boundary.md) for exact signatures and validation/error/state conventions.

### 3.1 Model/engine lifecycle and registry

- **Model descriptor / handle:** model identity, version/hash, format/quantization, tokenizer/chat-template metadata, engine/runtime build, capability profile, license/provenance, resource envelope, determinism/precision assumptions (`RT-03`, `RT-45`, `ENG-02`, `ENG-07`, `IF-13`).
- **Lifecycle:** validate/compatibility check, load/warm-up, readiness/health, unload, graceful shutdown, watchdog, crash/OOM restart/recovery, versioned hot-swap where supported (`RT-05`, `ENG-07`, `ENG-08`).
- **Live probes:** probe hook availability/health, modalities, context/limits, streaming/tools/structured output, latency/throughput/resource class; return real evidence/checked-at/environment; closed/shallow deep refusal (`IF-04`, `RT-04`).

### 3.2 Generation, session, and context

- **Generate request:** model handle, session ID, turn ID, input/modalities (`Q39`/`Q85`/`Q114` TA3-defined), context refs/assembled context, provenance, generation config (temperature/top-p/max tokens/stop/seed), deadline/cancellation, requested hooks/streaming, response/usage expectations (`RT-08`, `RT-09`, `RT-14`, `ENG-01`, `ENG-02`, `ENG-06`). Note Linkport endpoint behavior: `endpoint.Interact` fills `request.SessionID` from session state when empty and enriches request/result provenance from the manifest; it records only input/output lengths, not token usage.
- **Generate/stream result:** output/tokens/stream frames, partial/terminal status, token usage where available, provenance, applied model/engine/config metadata, structured error. Streaming/cancellation/usage are Quay adapter-level now (`IF-03`, `ENG-03`).
- **Session/context handles:** session ID, turn ID, role/control-target state reference, context/KV handle, memory scope, snapshot/rollback/reset/quarantine/wipe. Session/context/turn handles must propagate into engine calls where supported; never share KV/context/prompt-prefix caches/on-disk KV checkpoints/grammar-schema caches across agents unless session-scoped or proven session-independent (`RT-08`, `RT-12`, `RT-13`, `RT-42`, `ENG-04`, `ENG-12`).
- **Context assembly/budgeting:** token budget, truncation/compaction, prefix/KV reuse, freshness/staleness metadata, configurable priority/inclusion rules, attention quadratic cost accounting. Prompt-cache reuse scope/opt-out/cache-hit counts and truncation/clamp degradation records (discard policy, kept/discarded token counts) must be observable (`RT-09`, `ENG-02`).

### 3.3 Deep hooks and representation/proxy support

- **Typed optional hooks:** logits/token probabilities; activations/hidden states; KV/context inspection/restore; steering/modulation (target, subspace, strength, input/session/turn); embeddings/multimodal inputs; optional representation-similarity/proxy-feedback artifacts where supported (`RT-20`, `RT-46`, `ENG-05`, `IF-10`).
- **Metadata requirements:** shape, token positions, vocabulary/token mapping, dtype/layer/subspace labels, **units/scale** (for example log-probability vs probability, normalized vs raw), session/turn ID, provenance/confidence/validation evidence as applicable. Flat unlabeled slices/maps or ambiguous zero values are insufficient for semantic entropy/UQ and safe per-agent isolation (`IF-10`, `ENG-05`).
- **Honesty:** hooks are capability-gated; unavailable hooks return structured errors; closed/shallow providers expose none; no false internal access or cross-model transfer guarantee (`RT-20`, `ENG-05`, `Q69`).
- **Proxy/representation support:** engine adapter may accept a proxy-model adapter or representation feedback artifact with explicit provenance/limitations; Quay records source/confidence/validation metadata but does not claim transfer (`RT-46`, `§11`).

### 3.4 Resources, determinism, and errors

- **Resource/device reporting:** actual memory/device/precision/quantization/thermal/OOM/device-loss constraints; honor runtime limits/device assignment; fail closed rather than silently changing behavior (`RT-15`, `ENG-08`). Reports must not contain negative usage (Linkport schema rejects it); over-budget resource reports can block Linkport effectful commands (`RESOURCE_BUDGET_EXHAUSTED`), so runtime must report accurately and deliberately.
- **Determinism/reproducibility:** where supported, report seed/config/version/non-determinism/precision assumptions; runtime records execution metadata for replay/audit (`RT-18`, `RT-45`, `ENG-09`).
- **Structured errors:** load/OOM/device loss/timeout/cancellation/malformed output/unavailable capability map to structured errors with context; no opaque panics; preserve cancellation/deadline semantics; do not append unattributed shared-subprocess log text to session/agent-visible errors; log-derived classification is defensive fallback only, marked estimated/unverified (`RT-29`, `ENG-10`).
- **Minimal subprocess environment:** adapters launching engine subprocesses should pass a minimal allowlisted environment, not the full host environment; log redaction is not the only secret control. Where supported, use offline/no-webui/no-proxy modes (`RT-27`, `RT-28`, `IF-09`).
- **No hidden behavior:** no autonomous background learning or uncontrolled memory writes beyond explicit, declared model/KV/context/cache artifacts; prompt/KV/grammar caches and on-disk checkpoints must be declared/scoped/disposable/quarantinable; no network egress/tool execution/credential handling/coordination/policy unless explicitly part of an external provider boundary (`RT-27`, `RT-28`, `ENG-11`, `ENG-12`).

### 3.5 Conformance

The engine adapter contract must be testable independently of the runtime and Linkport endpoint: mock engine, reference adapters, fault injection, live probe honesty, streaming/cancel, session isolation, deep-hook metadata/handles, resource/error mapping, determinism metadata, containment/stop, and closed/shallow deep refusal; offline and without live models/network (`IF-14`, `ENG-13`, `ENG-15`). Quay’s suite is a separate conformance hexagon (`conformance/` + `conformance/harnessports/`): production code imports only `engine/`/conformance packages; an optional subject-agnostic conformance testdriver under `conformance/` depends only on harnessports/engine and conformance tests wire the runtime facade into it via Go structural interfaces; test files may wire the runtime facade/reference adapters/testkit/Linkport public packages for scenarios, never runtime internals. The suite is Quay-owned/engine-adapter-oriented; Linkport’s harness validates contract/adaptor compliance (`LP-REQ-020`), not engine conformance or mission performance.

## 4. Control, role, and guarantee interfaces

- **Control hooks/mechanics (Quay):** role/context/memory/intervention/abort/fallback hooks, control targets, versioned role/control-target state, role discovery/realignment/refinement updates, role vectors/representation artifacts where supported, history/rollback, and audit (`RT-19`, `RT-21`, `RT-23`, `RT-40`).
- **Linkport plugs (queues only):** `LocalControlPort` carries `ControlMessage` with free-form kind/payload; `CoordinationPort` carries coordination messages. Quay may define runtime-local `ControlMessage` kind/payload conventions for expectations/invariance properties, control targets, guarantee metadata, interventions, and fallback; it must not implement controller/coordinator/consensus algorithms (`IF-11`).
- **Guarantee contract:** runtime publishes machine-readable capability/guarantee metadata (context/control/isolation/availability/latency/resource limitations) for controller/coordination guarantee contracts; exact schema remains open (`RT-22`, `Q12`, `§12`).
- **Human authority:** high-level mission/role/control context accepted; override/abort hooks exposed; no continuous human prompts required; no mission policy/ROE decisions (`RT-36`, `IF-12`).

### 3.6 Session/context/memory/KV substrate (M3 implemented)

`runtime.Host.OpenSession(SessionRef{SessionID, Scope})` creates an isolated per-agent/per-session `runtime.Session` (facade aliases over private runtime subpackages). `Session` owns context entries (`contextstore`), local memory/artifact state (`memory` + `representation`), KV handles/checkpoints (`kv`, optional on-disk session-hashed store with retention/wipe/quarantine and reconstruction), measurement (`measure`), and diagnostics (`diagnostics`). Context assembly enforces token budgets with `prefix_keep`/`middle_discard`/`priority`, excludes evaluator-only entries from agent-visible messages, emits degradation records, and estimates quadratic attention tokens; compaction mutates stored context to the kept set. Memory/artifact entries support provenance/confidence/freshness/visibility/taint/conflict/versioning/invalidation, partial shared-plan projections with source-peer attribution, snapshot/rollback/quarantine/wipe, and no global/team-authoritative store. Measurement tracks per-session/per-turn inference-step and turn counters with explicit timebase and start/completion/cancel/error/restart outcomes; the turn count is an interaction-turn proxy, not DICE role-coherence-length measurement (TA2/TA3-owned). `Timebase.Monotonic` is caller-asserted metadata; default UTC clocks are not monotonic. Diagnostics expose raw stale/conflicting/incomplete/tainted/unauthorized signals without values or fusion/consensus policy. Session snapshots can be retained/exported as structs and restored across host/model restarts; on-disk KV checkpoints reconstruct through the KV store. Binding requires an explicit `SessionScope` and uses a configured endpoint memory session ID so Quay-owned runtime state cannot collide across adapters sharing a host; Linkport `MemoryStore` has no per-call session ID, so deployments use one binding per agent for memory isolation.

### 3.7 M3 known boundaries and gaps

- **Engine-side cache scoping:** Quay-owned session state is keyed by `(SessionID, Scope)`. Adapters that keep prompt/prefix, KV, grammar, or on-disk caches must include `SessionContext.MemoryScope` in cache keys (the mock adapter does); M6 conformance must enforce this for all adapters. Runtime passes `ContextRefs` as opaque handles to adapters; automatic ref resolution into `Context` is not claimed—callers use `Session.AssembleContext` explicitly and should fold any degradation records into their own observability path.
- **Memory visibility:** `GetArtifact`/`ListArtifacts` are unfiltered runtime/audit views; agent-facing callers use `GetAgentArtifact`/`ListAgentArtifacts` (and Linkport `MemoryStore.Read` uses the agent view). Diagnostics signals are metadata-only but include evaluator-derived signals; filter by `Visibility` before agent-facing use. Conflict flags are sticky until resolved/restored; per-key version chains are not retained beyond snapshot/invalidation state. Shared-plan peer provenance defaults to unverified and is surfaced as an explicit diagnostic signal.
- **KV persistence:** In-memory handle ownership and on-disk checkpoints reconstruct across store reopen; previously issued in-memory handles are not restored after process restart (fail-closed). Checkpoint IDs are validated (`cp-<n>`) and paths are session-hash confined; rollback refuses to clear an active memory/KV quarantine (wipe first). Checkpoint-to-engine `DeepHook` restore is not integrated in M3: `DeepHookRequest.InputValues` restores values, while `runtime/kv` checkpoints are opaque bytes.
- **Snapshots/quotas:** `SessionSnapshot` export/restore is a Go struct plus on-disk KV reconstruction; a stable wire/JSON format, encryption/at-rest policy, session-count quotas, and retention bounds remain M4/M5/deployment decisions. Quarantine here is local data quarantine, not M4 session containment/egress enforcement. KV restore/eviction I/O is not yet transactionally atomic (write failure can diverge memory/disk); KV store load is fail-closed on malformed/misplaced files and orphaned pre-fix session directories require operator cleanup. `Stream.Next` is single-consumer, while `Close` may run concurrently to unblock a pending `Next`.

## 5. Telemetry, evaluation, and reproducibility data contract

Runtime/engine should emit structured, correlated observables with session/turn IDs, timebase, visibility, provenance, and redaction (`IF-06`, `RT-30`..`RT-33`, `RT-37`..`RT-45`):

- lifecycle/probe/generation/resource/queue/latency/error/containment/restart-recovery events;
- per-session **inference-step/turn** counters and role-coherence support signals (`Q50`, `RT-37`, `RT-33`);
- context inconsistency/incompleteness indicators and stale/conflicting/incomplete/tainted flags (`RT-38`, `RT-25`);
- perturbation/attack exposure metadata and prompt/control/human-influence provenance useful for attack-strength and drift-vs-human-influenced evaluation (`RT-39`, `§06`);
- behavioral diversity/novelty/agility observables to detect single-choice collapse (`RT-43`);
- containment/compromise-propagation boundary events and isolation evidence (`RT-42`);
- resource/utilization/capacity diagnostics and load/benchmark results (`RT-44`).

TA3/metric definitions and ground truth remain external; Quay emits observables and execution metadata, not program success claims or operational certification (`RT-31`/`RT-33`, `LP-CON-004`). Unique fan-in sink/correlation path is an open decision (`IF-06`).

## 6. What communicates where (summary)

| Question | Interface | Notes |
|---|---|---|
| How does an agent invoke inference? | Linkport `AgentBackend.Interact` → Quay binding → runtime/engine generate | Session/context/turn propagation and optional streaming surface resolved by `IF-02`/`IF-03`. |
| How are capabilities declared/probed? | Linkport `CapabilityManifest`/`CapabilityProber` ← Quay live probes | Live evidence and manifest extension gaps in `IF-04`/`RT-04`. |
| How is memory/context stored/shared? | Linkport `MemoryStore`/`SessionState` ← Quay local memory/context | Richer artifacts/projections runtime-local first; no global truth (`IF-05`, `RT-41`). |
| How do coordination/control components interact? | Linkport `CoordinationPort`/`LocalControlPort` plugs ↔ external TA1/TA2; Quay control hooks/guarantee metadata | Algorithms/policy external; runtime-local conventions `IF-11`. |
| How are actions/effects gated? | Linkport `SimulationProvider`, `AuthorityPort`, `ConstraintEvaluator`, `ModePort` | Quay never executes effects or decides policy (`IF-08`, `IF-12`). |
| How is telemetry/audit emitted? | Linkport `EventSink` (endpoint→sink; Quay can implement it as fan-in sink) or new southbound runtime emission port + events/audit contracts | Direction/fan-in decision open (`IF-06`); no existing southbound port carries runtime telemetry. |
| How are resources/link/time/trust reported? | Linkport `ResourceLinkTimeProvider`/`TrustProvider` ← Quay/PASO edge | Policy/attestation external (`IF-07`). |
| How do engines talk to runtime? | `engine/` engine contract/port (`IF-09`/`IF-10`) → `adapters/driven/engine/*` | Engine-neutral; vendor mechanics isolated; mock reference + llama.cpp + closed provider adapters. |
| How do peers communicate? | Linkport P2P bridge → external PASO P2P/overlay | Coordination/inter-agent frames only; no service/inference calls by default (`IF-15`). |
| How is deployment wired? | Composition root (embedded or host-local service) | No hidden global singletons; no central planner (`IF-16`). |

## Related notes

- [Ports and Adapters Architecture](ports-and-adapters.md)
- [ADR-0001: Ports and Adapters Architecture](decisions/ADR-0001-ports-and-adapters.md)
- [ADR-0002: Engine/Runtime Go Boundary and Contract Conventions](decisions/ADR-0002-engine-runtime-boundary.md)
- [Interface Requirements](../requirements/interface-requirements.md)
- [Composition and Deployment](overview.md)
- [Scenario Pipeline](scenario-pipeline.md)
- [Runtime Requirements](../requirements/runtime-requirements.md)
- [Engine Requirements](../requirements/engine-requirements.md)
- [Ollama Engineering Exploration](../reference/ollama-exploration.md)
- [DICE Coverage Matrix](../program/dice-coverage-matrix.md)

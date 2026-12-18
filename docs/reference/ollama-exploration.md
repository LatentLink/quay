---
title: Ollama Engineering Exploration
status: draft
tags: [quay, reference, ollama, architecture, engine, runtime, patterns, dice]
---

# Ollama Engineering Exploration

This note synthesizes engineering patterns observed in [Ollama](https://github.com/ollama/ollama) that can inform Quay’s runtime/engine wrapper design. It is a pattern exploration, not a code-copy plan: we adopt the architectural ideas and apply Quay’s own boundaries, requirements, and Linkport/DICE constraints.

**Observed revision:** Ollama `f15458bf6` (`v0.40.24-rc2`) at the time of review. Ollama is a local Go model server/wrapper with a scheduler, engine subprocesses, a content-addressed model store, model-specific renderers/parsers, streaming HTTP APIs, and local/cloud provider paths. It is not DICE-aligned by itself; differences are called out below.

**Related Quay notes:**

- [Engine and Runtime Interfaces](../architecture/engine-and-runtime-interfaces.md)
- [Interface Requirements](../requirements/interface-requirements.md)
- [Runtime Requirements](../requirements/runtime-requirements.md)
- [Engine Requirements](../requirements/engine-requirements.md)
- [DICE Coverage Matrix](../program/dice-coverage-matrix.md)

## 1. Executive summary

| Ollama area | Useful pattern to learn from | Quay adaptation / boundary | DICE anchor |
|---|---|---|---|
| Engine wrapper (`llm/llama_server.go`) | Engine behind a narrow Go interface; upstream engine runs as isolated subprocess behind loopback HTTP; health/loading states, stall timeout, streaming/error handling | Quay-owned engine contract (`IF-09`/`IF-10`); subprocess isolation is one adapter pattern; typed structured errors/resources instead of log-only truth; no vendor types in Linkport contract/ports | `04` plug-and-play, `00` compute, `06` isolation, `Q65`/`Q69`/`Q79`/`Q95` |
| Scheduler (`server/sched.go`) | Single host-local scheduler loop; bounded queue; ref-counted loaded runners; keep-alive/idle expiry; option-change reload; preflight memory checks; eviction and OOM retry; VRAM recovery wait | Host-local resource-aware scheduler with admission/quota/fairness/deadlines/cancel/backpressure; model weights shared read-only but per-agent session/KV/context/credentials isolated; auditable effective config; no central mission planner/global scheduler | `00`/`04`/`06`, `RT-05`/`06`/`08`/`14`–`16`/`42`/`44`, `Q73`/`Q97` |
| Device discovery (`discover/`, `ml/device.go`) | CPU/GPU/VRAM enumeration, backend/library deduplication, device validation, memory headroom, placement groups, explicit device assignment | Propose/consume explicit `ResourceBudget`/`ResourceLinkTimeProvider` reports; track free memory/headroom and backend duplicates; fail/degrade explicitly; no hardware-vendor assumptions in core | `00`/`06`, `RT-15`/`16`/`44`, `IF-07`, `Q42`/`Q56`/`Q89`/`Q96`/`Q106` |
| Model store/manifests (`manifest/`) | Content-addressed blobs; manifests with model/projector/adapter/template/system/license/params/config layers; manifest lists for runner/platform variants; verification/prune; runner preference selection | Local immutable artifact registry with hashes/provenance/license/version compatibility; explicit engine/platform selection and version/deprecation metadata; trusted update/egress controls; local-only registry (no global truth/registry) | `00`/`04`/`06`/`09`, `RT-03`/`18`/`28`/`45`, `IF-04`/`13`, `Q42`/`Q53`/`Q65`/`Q67`/`Q106` |
| Capability derivation (`server/images.go`, `server/model_list.go`) | Capabilities derived from config/GGUF/projector/template/parser/family and checked before scheduling; list and inference share the same capability source | Single live capability source of truth combining model metadata + runtime probes + `CapabilityManifest`/`ProfileDeclaration`; avoid listing/inference drift; honest closed/shallow refusal; check capability before admission | `04`/`09`, `RT-04`/`07`/`22`, `IF-04`, `Q65`/`Q69`/`Q107` |
| Rendering/parsing (`model/renderers`, `model/parsers`, `template`, `tools`, `thinking`, `middleware`) | Model-family-specific prompt/render/parse/tool/thinking/structured-output layers; OpenAI/Anthropic compatibility adapters at the API edge; option precedence (defaults → model → request) | Keep model-family rendering/parsing behind optional adapters, not runtime/engine core; record effective options/prompt and truncation/degradation; structured outputs/tools are optional/capability-gated; effectful tools still pass Linkport authority/constraint/mode gates; compatibility is an adapter, not the contract | `04`/`03`/`05`/`08`, `RT-09`/`21`/`24`/`31`/`39`/`45`, `ENG-02`/`06`, `IF-03`/`08`/`12`, `Q39`/`Q75`/`Q85`/`Q107`/`Q114` |
| Streaming/cancellation/concurrency (`server/routes.go`, `llm/llama_server.go`, `server/sched.go`) | Request context cancellation, slot semaphore, bounded queue, NDJSON/SSE streams, bounded stream buffers, partial/final timing metrics, disconnect cleanup | Explicit streaming/cancel/deadline/usage surface (`IF-03`); cancellation propagates to engine and session/KV; bounded frames/queues/backpressure; containment stop/cancel; no hidden cross-session slot sharing | `00`/`05`/`06`, `RT-14`/`37`/`42`, `ENG-03`, `IF-03`, `Q50`/`Q97` |
| Health/error/recovery (`llm/status.go`, `llm/llama_server.go`, `server/sched.go`) | Health states (loading/ready/no-slot/error), startup stall timeout, OOM classification, bounded retry/offload/evict-all recovery, process/job supervision | Typed health/error state machine and events; structured engine errors preferred over log-pattern inference; bounded audited recovery; containment/quarantine prevents restart until reset; fail closed | `00`/`04`/`06`/`09`, `RT-05`/`29`/`30`/`42`/`44`, `ENG-07`/`08`/`10`, `Q13`/`Q53` |
| Local API/security/observability (`server/auth.go`, `server/routes.go`, `server/inference_request_log.go`, `envconfig/`) | Loopback/local host and origin checks; CORS; auth for remote/registry; allowlisted remote hosts; debug request logging gated; secret-redacted env logging; structured logs/metrics | Local service binds local/secure by default; explicit auth/IPC permissions; no default prompt/context/ground-truth body logging; opt-in redacted bounded debug; one telemetry fan-in/correlation path; no pprof exposed by default; local API is a thin transport over Linkport/Quay composition | `06`/`07`/`08`/`09`, `RT-27`/`28`/`31`/`32`/`47`, `IF-06`/`12`/`16`, `Q5`/`Q53`/`Q66` |
| Remote/cloud/closed proxy (`server/routes.go`, `api/`) | Remote model proxy with model-name/remote metadata preservation, explicit allowlist, auth error handling, local/cloud toggle; OpenAI/Anthropic compatibility middleware | Closed/remote providers as engine adapters behind the same contract with closed/shallow capability honesty, explicit egress/credentials/retention policy, version pinning, no implicit cloud fallback, offline/DDIL behavior | `00`/`04`/`06`, `RT-01`/`17`/`28`/`34`, `IF-13`/`15`, `Q42`/`Q56`/`Q69`/`Q97`/`Q106` |
| Model creation/quantization (`create/`) | Staged pipeline: inventory → classify → plan → write blobs/config → manifest; pure planning separated from writer; collision checks; architecture transforms | Optional model artifact ingestion/verification pipeline with pure plan/validate/write stages, deterministic metadata, hash/signature verification, no untrusted auto-download; not required for initial runtime core | `00`/`06`/`09`, `RT-03`/`28`/`45`, `Q53`/`Q66` |
| Tests (`server/sched_test.go`, renderer/parser tests, integration/queue tests) | Unit tests with mock runners; golden rendering/parsing parity tests; concurrency/queue stress integration tests | Quay core tests must remain offline with mock engines/resources/clocks; engine-adapter conformance suite; fault injection (OOM/device/timeout/cancel); golden tests only if renderer/parser layer adopted; opt-in live adapter tests | `07`/`09`, `ENG-15`, `IF-14`, `RT-44`, `Q5`/`Q77`/`Q91` |

**Bottom line:** Ollama is most valuable as a source of *operational patterns* for a Go local runtime wrapper: process-isolated engine adapters, a host-local scheduler with explicit lifecycle/resource handling, immutable artifact manifests, capability-gated model metadata, a rendering/parsing adapter layer, robust streaming/cancellation, and strong test/conformance habits. Quay must not copy Ollama’s single-runner slot sharing, log-parsing-as-truth, model-family branches in core, default prompt-body debug logging, or cloud/hosted assumptions; DICE requires per-agent isolation, honest capability/closed-model handling, no global truth/central planner, containment, evaluator separation, and explicit policy/authority boundaries.

## 2. What Ollama is (architecture map)

Ollama’s main Go server is a composition of:

- **HTTP/API edge:** `server/routes.go`, `api/types.go`, `api/client.go`, `middleware/*` — native `/api/*`, OpenAI/Anthropic/Responses-compatible routes, structured streaming, model/tag/show/pull/push/create/delete/ps/status endpoints, host/origin/authorization middleware.
- **Host scheduler/lifecycle:** `server/sched.go`, `server/model.go`, `server/images.go` — request queue, loaded runner map, reference counts, keep-alive expiry, model reload/eviction, placement/resource checks, OOM/VRAM recovery.
- **Engine adapters:** `llm/server.go`, `llm/llama_server.go`, `llm/status.go`, `llm/model_split.go`, plus `mlxrunner/*` — a `LlamaServer` seam and concrete subprocess-based llama.cpp runner, health/streaming/error/resource handling, optional runner variants.
- **Model artifact store:** `manifest/*`, `fs/gguf/*`, `fs/safetensors/*`, `create/*`, `compatmigrate/*` — content-addressed blobs, manifests/manifest lists, format metadata, import/quantization pipeline.
- **Capabilities and model behavior:** `server/images.go` (`Model.Capabilities`, template/projector/family/parser checks), `model/renderers/*`, `model/parsers/*`, `template/*`, `tools/*`, `thinking/*`, `parser/*`, `format/*`.
- **Device/resource discovery:** `discover/*`, `ml/device.go` — CPU/GPU/VRAM discovery, GPU backend validation/deduplication, memory headroom, placement metadata.
- **Configuration/security/logging:** `envconfig/config.go`, `server/auth.go`, `server/inference_request_log.go`, `logutil/*`, `version/*`, `app/*` (desktop UI/updater).

This is a single-host local server/wrapper, not a DICE collective runtime: it has no per-agent role/control/session isolation model, no Linkport authority/constraint/mode gates, no evaluator ground-truth separation, no coordination/consensus, and no DICE partial-observability/no-shared-truth state model.

## 3. Transferable pattern details and Quay adaptation

### 3.1 Engine adapter and process isolation

Observed:

- `llm/server.go` defines a `LlamaServer` interface (load, ping/wait, completion/chat/embedding/tokenize/detokenize, close, memory/device/port/pid/health/context).
- `llm/llama_server.go` wraps the upstream `llama-server` binary as a subprocess communicating over loopback HTTP; it allocates a local port, passes model/context/batch/GPU/cache/template/grammar flags, polls `/health`, tracks loading stalls with a timeout, parses SSE streams with bounded buffers, and maps errors from health/logs.
- `llm/status.go` captures subprocess error lines and recognizes OOM-like messages from logs; `llm/llama_server.go` also parses log output to estimate total/VRAM usage and layer placement.
- Ollama can select between runner variants (for example llama.cpp vs MLX/safetensors) via manifests/manifest lists and runner preferences.

Quay adaptation:

- Adopt the **narrow engine interface + process boundary** pattern for the first reference llama.cpp adapter (`IF-09`, `ENG-13`), but keep the interface **Quay-owned and engine-neutral**: structured lifecycle, generate/stream/cancel/usage, live probes, session/turn/KV handles, resources, deep hooks, errors, determinism metadata (`IF-09`/`IF-10`, `ENG-01`..`ENG-15`).
- Use process/worker isolation and loopback/IPC transport as a **reference adapter implementation detail**; do not dictate it for all engines. Closed providers may be HTTP clients; non-neural/analytic adapters may be in-process; the contract must not leak transport/vendor types into Linkport `contract/`/`ports/`/`endpoint/`.
- Prefer **typed health/resource/error reports** from the engine adapter; log parsing may be a defensive fallback only and must be marked as estimated/unverified. Quay must not rely solely on regex OOM/VRAM parsing for Linkport resource/trust enforcement (`IF-07`, `RT-15`).
- Quay should expose **bounded stall/load watchdog, cancellation/deadline, partial/final status, and resource/health state** (loading/ready/no-slots/degraded/failed/contained) with structured events (`RT-05`, `RT-29`, `RT-42`, `ENG-07`/`08`/`10`).
- Do not assume a single runner architecture or model-family-specific CLI flags. Deep hooks/steering/KV/session mapping must be capability-probed and typed, not copied from a specific upstream server (`RT-20`, `RT-46`, `ENG-05`, `Q69`/`Q95`).

DICE alignment: layer `04` plug-and-play/vendor-agnostic agents, `00` compute/runtime substrate, `06` isolation/failure containment; `Q65`/`Q67`/`Q69`/`Q76`/`Q79`/`Q95`. **Adaptation warning:** Ollama’s runner/slot model is request-shared; Quay must prove per-agent/session KV/context/credential isolation rather than treating a shared runner as an agent boundary (`RT-06`, `RT-08`, `ENG-04`).

### 3.2 Host-local scheduler, lifecycle, and resources

Observed:

- `server/sched.go` runs separate pending/completed goroutines with channel queues; `OLLAMA_MAX_QUEUE` bounds pending requests (default 512) and returns `ErrMaxQueue` when full.
- `Scheduler.loaded` maps model/runtime keys to ref-counted `runnerRef`s. Requests increment/decrement refs; idle runners get keep-alive timers (`OLLAMA_KEEP_ALIVE`, default 5m); `keep_alive=0` unloads; max loaded models defaults to `3 × GPU count` (`OLLAMA_MAX_LOADED_MODELS`).
- One active model load at a time; pending requests wait for eviction/unload; eviction prefers idle runners then shortest duration; load preflight checks predicted memory against ~80% free memory; placement chooses GPU groups/backends and supports explicit CPU/GPU/thread/batch/context options.
- Reload checks compare model path, adapters/projectors, runner options, context shift, and ping health; context/batch defaults can be auto-sized from VRAM/context tiers; OOM handling reduces automatic context/batch once or evicts all other models and retries once; unload waits for VRAM recovery.
- `ps` exposes loaded model size, VRAM size, context length, runner, expiry; request options merge defaults/model defaults/request options and warn on deprecated options; effective context is clamped to model training context.

Quay adaptation:

- Retain the **host-local resource-aware scheduler** idea with a **bounded pending queue, admission control, per-agent/session quotas/fairness, priority/deadline/cancellation, streaming/backpressure, model/engine selection, keep-alive/idle expiry, restart/OOM/device recovery, and explicit degraded/fallback signaling** (`RT-05`/`06`/`14`–`17`/`42`/`44`).
- Model **weights** may be shared read-only across sessions; **KV/context/memory/credentials/role state** must remain per-agent/session (`RT-06`/`08`, `ENG-04`), unlike a generic request-shared runner. Quay needs an explicit session/KV isolation contract and tests even when multiple sessions share a model host.
- Make **effective configuration** explicit and auditable: option precedence, context/batch/quantization/device choices, truncation/clamping, auto-sizing, reloads, and fallback must emit events/assumption metadata (`RT-09`/`18`/`45`, `IF-13`). Do not silently clamp or change model behavior without a visible degraded/effective-config record.
- Do not copy simplistic heuristics as fixed requirements: Ollama’s `3 × GPU` default, shortest-duration eviction, 80% preflight threshold, VRAM-tier default contexts, and hard-coded timeouts are implementation heuristics, not DICE/Quay thresholds (`LP-CON-002`, `Q77`). Expose configurable policy and report actual usage; keep quotas/fairness/preemption policy owned by the runtime/host operator, not a central mission planner.
- Keep scheduler **local/host-scoped**; it must not become a global mission scheduler, coordination broker, or global truth store (`RT-01`, `LP-CON-001`, `Q73`). If Quay is later clustered, scheduling remains per-host with external coordination/policy, not a hidden central planner.
- Use typed health/resource state and Linkport resource/trust reporting rather than log sniffing; remember resource/trust reports can affect Linkport effectful-command enforcement (`IF-07`, `RT-15`/`42`/`47`).

DICE alignment: `00` compute/scale, `03` local state/context, `04` heterogeneous execution, `05` local control, `06` resilience/containment; `Q50`/`Q73`/`Q95`/`Q97`/`Q26`. **Adaptation warning:** Ollama’s keep-alive/eviction optimizes request latency; Quay must also protect quarantined/contained sessions, long-horizon role/context continuity, fairness, and audit/observability (`RT-26`/`42`).

### 3.3 Model store, manifests, and artifact compatibility

Observed:

- `manifest/` stores content-addressed blobs (`sha256` files) and manifests with typed layers (`model`, `projector`, `adapter`, `template`, `system`, `license`, `params`, `messages`, `json`, tensor layers) and config layers.
- Manifest lists/child manifests support runner/platform variants and runner preference (for example MLX vs llama.cpp); explicit runner selection and `format`/`runner`/requires metadata are supported; unreferenced blobs/directories are pruned with grace periods; split GGUFs and safetensors packs are supported.
- `server/model.go` reads config/GGUF/projector/template metadata into a `Model`; `create/` imports models through inventory → classify → plan → write blobs/config → manifest stages with separate tensor transforms/quantization policies and output-collision checks.

Quay adaptation:

- Adopt **immutable content-addressed artifacts + manifest/assumption metadata** for Quay’s local model/artifact registry (`RT-03`, `RT-45`, `IF-13`): model identity/version/hash, format/quantization, tokenizer/chat-template metadata, engine/runtime build, capability profile, license/provenance, resource envelope, compatibility/requirements, closed-provider version/deprecation notes.
- Keep **model/engine/platform variant selection explicit and auditable**: no silent downgrade or fallback to another runner/model when a capability or version is unavailable; unsupported versions/capabilities fail explicitly with structured errors (`RT-04`/`17`/`29`, `IF-13`).
- Apply **trusted update/supply-chain/egress controls**: local/hashed store, explicit approved update path, no untrusted auto-download, no implicit external calls (`RT-28`, `Q53`, `Q66`). Ollama’s registry/cloud pull path is a useful UX reference, not a DICE deployment assumption (offline/DDIL required; `Q97`).
- Keep the registry **local-only** and non-authoritative across agents/hosts; no global model registry/truth (`RT-03`, `Q73`, `LP-CON-003`). Capability-state discovery/fusion across a collective remains external coordination (`Q31`).
- The staged **plan → write/verify** model import pattern is a useful optional pattern for safe model ingestion/metadata verification, but model conversion/quantization is not required for Quay’s initial runtime core. If adopted, keep it isolated from the runtime core and preserve provenance/verification.
- Do not put model-family/vendor compatibility logic into runtime core; use metadata/adapters/plugins and explicit capability declarations.

DICE alignment: `00` compute/runtime, `04` open/closed heterogeneous models, `06` supply-chain/resilience, `09` registry/interoperability/reproducibility; `Q42`/`Q53`/`Q56`/`Q65`/`Q67`/`Q69`/`Q89`/`Q96`/`Q106`.

### 3.4 Capability derivation, profiles, and honesty

Observed:

- `server/images.go` derives a model’s capabilities from multiple sources: config, GGUF metadata, projectors, template, parser, model family, and filtering by architecture; `CheckCapabilities` runs before scheduling; model listing/show uses the same capability source as inference so they do not drift.
- Model details expose format/family/parameter/quantization/context/embedding length and runner; template/renderer selection and capability errors are explicit.
- Support for thinking/tools/vision/audio/embedding etc. is capability-checked with clear errors when unsupported; model list/show includes capability metadata.

Quay adaptation:

- Adopt the **single capability source of truth** principle: the runtime/engine binding must not let list/show/probe/inference claims drift (`RT-04`, `RT-07`, `RT-22`, `IF-04`). Combine static artifact metadata with **live runtime probes with evidence**; do not claim configured hooks are live-available.
- Use Linkport `CapabilityManifest`/`ProfileDeclaration` validation and live `CapabilityProber` constraints: declared capabilities only, one probe per declared capability, matching availability, reason/environment/checked_at, closed/shallow deep refusal (`IF-04`).
- Keep capability metadata **per service port/profile** where Quay backs multiple services; mixed profiles on one endpoint are allowed. Model-family metadata can suggest capabilities but runtime probes are authoritative for availability in the current environment.
- Expose limitations/unknowns honestly: context window/token-throughput/performance/resource-class metadata where supported; unavailable/unsupported operations return structured errors, never silent false capability claims (`RT-04`/`07`/`29`, `Q65`/`Q69`).

DICE alignment: `04` plug-and-play/heterogeneous access, `09` capability registry/conformance; `Q65`/`Q69`/`Q95`/`Q107`. **Adaptation warning:** Ollama’s heuristic-derived capabilities are useful for UX but not enough for DICE; capability probes must reflect live runtime/environment (`LP-REQ-003`) and closed/shallow must refuse deep internals.

### 3.5 Request rendering, parsing, options, and model-family behavior

Observed:

- Ollama has extensive model-family-specific Go renderers/parsers (`model/renderers`, `model/parsers`), template handling, tool-call parsing, thinking/reasoning tag parsing, multimodal media markers, structured output JSON/schema/grammar handling, logprobs, and prompt truncation/context shift.
- `api/types.go` defines options and defaults; server merges defaults → model defaults/options → request options; deprecated options warn; chat/generate request paths can return rendered-template debug info; providers’ OpenAI/Anthropic/Responses formats are translated in `middleware/*` at the API edge.
- Capabilities gate thinking/tools/vision/insert/etc.; unsupported model capabilities produce explicit errors.

Quay adaptation:

- Treat rendering/parsing as an **explicit optional adapter/layer at the runtime/binding edge**, not as engine-internal or Linkport-contract behavior (`IF-02`/`IF-09`, `ENG-02`/`06`). Define clearly who owns templating/chat formatting/tool parsing/structured-output compilation:
  - engine adapter owns model-specific tokenizer/template/grammar work where the engine requires it;
  - runtime/adaptor layer can own request normalization/rendering/parsing as a capability-gated plugin;
  - Linkport contract stays transport/model-neutral (effect/tool/action authority remains at Linkport gates).
- Support heterogeneous formats/modalities without hard-coding one vendor/API schema into Quay core. Compatibility adapters (OpenAI/Anthropic-like or provider-specific) belong at the outer binding/composition edge, not in Linkport `contract/`/`ports/`/`endpoint/` or engine contract (`IF-01`/`IF-09`, `RT-02`, `Q76`).
- Make option precedence and effective values explicit and recorded; reject/warn on deprecated/invalid options; never silently truncate/drop context or change prompts without a visible degradation event/assumption metadata (`RT-09`/`18`/`39`/`45`, `IF-13`). Context truncation/compaction is a runtime policy/control lever; keep it auditable.
- Treat structured outputs/tool-call parsing/thinking parsing as **optional/capability-gated** features; tool/action requests still route through Linkport simulation/authority/constraint/mode gates and Quay never executes external effects (`RT-24`, `IF-08`/`12`, `ENG-14`).
- Avoid hard-coding hundreds of model-family branches in Quay core; keep model-specific render/parser adapters behind metadata/selectable adapters and test them independently. If a model’s format/template is unknown, fail explicitly or report unsupported capability rather than inventing behavior.

DICE alignment: `04` heterogeneous LLM/VLM/VLA/modalities, `03` context management, `05` control/context levers, `07` reproducibility/observability, `08` authority for actions; `Q39`/`Q75`/`Q85`/`Q107`/`Q113`/`Q114`.

### 3.6 Streaming, cancellation, concurrency, and backpressure

Observed:

- Ollama uses a per-runner weighted semaphore for parallel slots, request contexts for cancellation, bounded request queues, NDJSON/SSE streaming (`streamResponse`/`waitForStream`), bounded scanner buffers, request disconnect cancellation, final-response ordering/delayed close, token-repeat abort, and partial/final timing metrics (`total_duration`, `load_duration`, `prompt_eval_count`, cached count, `eval_count`, durations, `DoneReason`).
- It supports `stream:false` responses and streaming; unsupported capability routes return explicit errors; heavy models queue or fail with busy errors when limits are exceeded.
- Runner subprocess streams can be closed/cancelled and health/status detects non-responsiveness; a stream without final response is an explicit error.

Quay adaptation:

- Implement the explicit **streaming/cancellation/usage surface** (`IF-03`, `ENG-03`, `RT-14`): incremental frames, partial/terminal status, cancellation/deadline, token usage/step counters, bounded frames/buffers, disconnect cleanup, and backpressure. Current Linkport `AgentBackend`/`ServiceProvider.Stream` are synchronous/batched; keep runtime-local first and decide optional Linkport extension explicitly.
- Ensure **cancellation propagates end-to-end** (client/control/timeout → runtime → engine → process/KV cleanup) and records partial/cancelled/error outcomes for observability/containment (`RT-14`/`26`/`37`/`42`, `ENG-03`/`10`). This is also required for containment stop/cancel.
- Apply bounded queues/backpressure and per-session/per-agent fairness/quotas/deadlines (`RT-14`/`16`, `RT-44`); do not let shared slots hide per-agent starvation or cross-agent resource contention. Record queue/slot/resource pressure observables (`RT-15`/`30`/`44`).
- Preserve final metrics/termination reasons accurately for DICE inference-step/timebase observability (`RT-37`/`39`/`45`, `Q50`). Avoid treating request latency/token throughput as the only scale metric; mission complexity/role coherence/context metrics are separate (`07`/`09`).
- Do not use token-repeat abort or other model-specific heuristics as a silent contract behavior; if enabled, make it an explicit configurable guard/policy hook with audit/observability, owned outside core defaults.

DICE alignment: `00` scale/concurrency, `05` interaction/control horizon, `06` containment/cancel, `09` telemetry; `Q50`/`Q72`/`Q73`/`Q97`.

### 3.7 Health, error mapping, and recovery

Observed:

- `llm/status.go` captures error phrases/OOM substrings from subprocess logs; `llm/llama_server.go` exposes health states (`Ready`, `NoSlotsAvailable`, `Launched`, `LoadingModel`, `NotResponding`, `Error`), startup stall timeout (`OLLAMA_LOAD_TIMEOUT`), process exit status handling, mmproj CPU offload retry, and error response extraction.
- `server/sched.go` handles OOM by reducing auto context/batch or evicting all other models and retrying once; it waits for VRAM recovery after unload; runtime OOM errors expire loaded runners; scheduler exposes errors/selective retry.
- `server/routes.go` maps scheduling/serving errors into HTTP statuses/messages; stream errors can be returned inline before/after content.

Quay adaptation:

- Establish a **typed health/error state machine** (`loading`, `ready`, `degraded`, `failed`, `contained/quarantined`, etc.) with structured errors mapped at the Linkport adapter boundary (`RT-05`/`29`, `ENG-07`/`08`/`10`, `IF-02`). Log parsing is at most a defensive adapter fallback, never the normative error/resource interface.
- Define **bounded, audited recovery policies** (restart, context/batch reduction, model fallback, OOM/thermal/device-loss handling) with explicit degraded signaling and no silent capability/data loss (`RT-17`/`29`/`42`, `ENG-08`/`10`). Recovery must emit events/timelines for DICE observability and audit (`RT-30`/`33`/`42`/`45`).
- Quarantine/containment must gate recovery/restart: a contained/rogue session must not silently restart or resume egress; explicit reset/re-registration required (`RT-26`/`42`, `IF-12`). This is stronger than Ollama’s availability-first restart behavior.
- Preserve failure/compromise/conflict/uncertainty signals and secret redaction; never expose raw subprocess logs containing secrets/context to agent-visible paths (`RT-27`/`31`, `Q53`).

DICE alignment: `00`/`06`/`09`, `Q11`/`Q13`/`Q53`. **Adaptation warning:** Ollama optimizes availability; Quay must balance availability with DICE containment/fail-closed/authenticity requirements.

### 3.8 Local API, authentication, egress, and observability

Observed:

- Ollama’s HTTP API has host/origin middleware that restricts loopback/private/local hostnames, CORS origin allowlists, optional auth (`OLLAMA_AUTH`), registry auth signing, and remote-host allowlists (`OLLAMA_REMOTES`/`OLLAMA_NO_CLOUD`).
- `server/inference_request_log.go` can write debug request bodies plus replay curl scripts to a temp directory (mode 0600) when explicitly enabled; env logging filters/redacts secret-like env vars; `slog` supports debug/trace; `server/routes.go` exposes default HTTP mux/pprof in Serve (noted as a TODO/security consideration in Ollama source).
- Model metadata/show caches exist (`model_caches.go`) to reduce repeated metadata work.

Quay adaptation:

- Quay is not a public OpenAI clone at its core. The host-local service (if used) is a **thin transport/composition adapter** over the Linkport-facing Quay binding/runtime; Linkport remains the contract (`IF-16`, `RT-34`). Bind loopback/private or Unix socket with explicit permissions/auth by default; require explicit configuration for remote access; constrain origins/hosts; do not expose unauthenticated pprof/debug endpoints by default (`RT-27`/`28`, `IF-16`, battlefield constraints).
- **Do not log prompt/context/credential/evaluator data by default.** Debug request-body logging must be opt-in, redacted, bounded-retention, and audited; never include evaluator-only/ground-truth data in agent-visible logs/telemetry (`RT-27`/`31`/`32`, `IF-06`). Prefer structured event/audit contracts with visibility labels and one fan-in correlation path.
- Keep closed/remote provider access behind explicit allowlists/config, egress policy, credential separation, and version/assumption records; no implicit cloud calls or automatic fallback to remote/cloud providers (`RT-01`/`17`/`28`, `IF-13`/`15`).
- If an HTTP/API compatibility layer is later desired for clients, keep it as an outer driving adapter separate from Linkport contract/ports and Quay engine contract; translate into Linkport/Quay types at the edge.

DICE alignment: `06`/`07`/`08`/`09`, `Q5`/`Q53`/`Q66`/`Q90`; boundaries: authority/policy external, evaluator ground truth isolated.

### 3.9 Remote/cloud/closed-provider proxy

Observed:

- Ollama can proxy requests to remote/cloud models configured with remote host/model, preserves original model name and remote metadata, checks remote allowlist/disabled state, handles auth/sign-in errors, and translates OpenAI/Anthropic-compatible endpoints.
- It treats cloud/remote as a first-class path alongside local runners, with CLI/API model references and model details indicating remote model/host.

Quay adaptation:

- Folder closed/remote providers into the **engine adapter contract** as a provider class with honest `closed_shallow` capability profile, no deep-hook assumptions, explicit model/version pinning, and provider-specific error/usage mapping (`IF-09`/`10`, `ENG-01`/`14`, `RT-07`/`20`, `Q69`/`Q95`).
- Make remote/cloud use **explicitly configured and policy-controlled**: egress allowlist, credentials in secret boundary, retention/data-handling policy, no implicit network egress from engine sessions, no automatic remote fallback in DDIL/contested settings (`RT-01`/`28`/`27`, `IF-15`, `Q97`).
- Preserve provenance/remote metadata in outputs/telemetry without leaking provider internals/credentials; map remote model versions/deprecations into the local registry/assumption bundle (`RT-03`/`18`/`45`, `IF-13`, `Q42`/`Q56`/`Q89`/`Q96`/`Q106`).
- Do not make cloud a prerequisite for core runtime behavior; closed providers are first-class but optional (`RT-01`, `Q42`/`Q56`).

DICE alignment: `00`/`04`/`06`/`07`; `Q42`/`Q56`/`Q65`/`Q69`/`Q76`/`Q89`/`Q96`/`Q97`/`Q106`.

### 3.10 Testing and conformance patterns

Observed:

- Scheduler unit tests use mock runners and synthetic GGUF fixtures, injectable functions, synthetic clocks/timeouts; renderer/parser packages have extensive golden/parity tests against publisher templates; API integration tests cover concurrency, max queue, model compatibility, tool loops, structured outputs, vision/audio, etc.
- Tests cover failure paths (load failure, wait failure, expiry, OOM recovery, queue saturation) and model metadata behavior.

Quay adaptation:

- Keep Quay core offline and deterministic with mock engines/testkit/injectable clock/resource/fault injectors, matching Linkport’s conformance discipline (`ENG-15`, `IF-14`, `RT-44`). Ollama’s live-model integration tests are useful as an **opt-in adapter/acceptance** pattern, not a core test requirement.
- Add engine-adapter conformance cases for lifecycle/load/health/probe honesty/streaming/cancel/usage/session isolation/KV snapshot/rollback/deep-hook metadata/error mapping/determinism/containment/visibility/closed refusal (`ENG-15`, `IF-14`).
- If Quay adopts rendering/parsing adapters, add golden/round-trip tests per declared model/template/format and negative tests for malformed/unusual tool/thinking/structured-output inputs; do not hard-code undocumented family assumptions.
- Add fault injection for OOM/device loss/timeout/hang/cancel/partial stream/queue saturation and verify bounded recovery/quarantine/observability (`RT-29`/`42`/`44`).
- Separate DICE simulation/observability evidence from production assurance and state `certification_claim: none` (`LP-CON-004`, `RT-33`).

DICE alignment: `07`/`09`/`06`, `Q5`/`Q77`/`Q91`, `LP-CON-004`.

### 3.11 Model creation/quantization pipeline (secondary)

Observed:

- `create/` uses an inventory → classify → plan → write blobs/config → manifest flow; planning is pure/separated from writing, with collision checks, pack/quantization transforms, config import, and verification hooks.
- `compatmigrate/` handles older model artifacts/format upgrades.

Quay adaptation:

- This is not required for Quay’s initial runtime/engine wrapper, but the **plan/validate-then-write** and **metadata/verification/provenance** ideas are useful if Quay later supports artifact import/creation: deterministic, audited, collision-checked, signed/hashed artifacts, never untrusted auto-download (`RT-03`/`28`/`45`, `Q53`).
- Keep any conversion/quantization tooling outside runtime core; it belongs to model tooling/adapters and must not become a policy/authority or P2P dependency.

## 4. Patterns to adopt, adapt, and reject

### Adopt (with Quay boundaries)

- Narrow engine adapter interface with isolated worker/subprocess capability and explicit lifecycle/health/stream/cancel/error mapping.
- Host-local resource-aware scheduler with bounded queues, keep-alive/idle expiry, admission/backpressure, OOM/device/restart recovery, and accurate effective-config reporting.
- Immutable content-addressed model artifacts + manifest/version/compatibility/provenance metadata; explicit runner/engine/platform selection.
- Single capability source of truth (artifact metadata + live probe) checked before admission; honest limitations and refusal.
- Optional model-family rendering/parsing/tool/thinking layer behind adapters, with explicit effective options and no silent truncation.
- Streaming/disconnect/cancellation propagation, bounded buffers, token/step/timing observability, and structured health states.
- Offline mock/injectable testing, fault injection, renderer/parser golden tests (if adopted), integration tests as opt-in validation.
- Local-only secure default binding/auth/origin checks and redacted logging as an operational baseline.

### Adapt carefully (DICE differences)

- **Shared runner/model host:** Ollama shares runner slots/request context; Quay must isolate per-agent/session KV/context/memory/credentials and quarantine state while sharing weights read-only.
- **Scheduler policy:** Ollama’s heuristics/eviction/context tiers are implementation choices; Quay needs configurable, auditable policy, no hard-coded notional thresholds, and no central mission planner.
- **Log-based inference:** Ollama extracts resources/errors partly from logs; Quay needs structured engine reports/errors with log parsing only as marked fallback.
- **Availability-first recovery:** Quay must fail closed, honor containment/quarantine, and emit audit/evidence before restart/fallback.
- **Renderers/parsers:** huge model-family code footprint; Quay should keep a metadata/adapter boundary and avoid vendor/family branches in core/Linkport contract.
- **Remote/cloud:** first-class closed providers are needed, but must be explicitly configured/allowed with egress/secret/version policy and no implicit fallback.
- **Debug/API surface:** useful local/API patterns, but Quay’s primary contract is Linkport; local service must be thin, secure, and avoid default prompt/body logging/pprof exposure.

### Reject / do not copy

- Copying Ollama code, model-family templates/parsers wholesale, or its exact runner CLI/log regexes.
- Treating a shared model runner/slot queue as sufficient per-agent isolation for DICE.
- Making Quay/PASO a cloud-hosted or global registry/central scheduler/global-truth system; assuming network/cloud availability.
- Allowing model-specific behavior/options to bypass Linkport capability, authority/constraint/mode, or telemetry/ground-truth boundaries.
- Logging prompts/context/credentials/evaluator data by default; returning raw engine/provider errors/credentials to agent-visible paths.
- Hard-coding DICE notional metrics/targets or Ollama hardware thresholds as fixed requirements.
- Automatically downloading/untrusted model artifacts or implicitly calling external providers.

## 5. Mapping to Quay requirements and roadmap

No new requirement IDs are proposed from this exploration; the useful patterns map onto existing Quay requirements and upcoming milestones:

- **M1 engine contract/runtime core:** inform `IF-09`/`IF-10`, `ENG-01..ENG-14`, `RT-02..RT-05`, `RT-07`: narrow engine interface, subprocess reference adapter, health/stall/cancel, typed errors/resources, live probes, effective config, session/turn/KV handles.
- **M2 Linkport binding/composition:** inform `IF-02`/`IF-16`, `RT-29`/`RT-34`/`RT-35`: structured error/visibility mapping, local service/composition security, explicit wiring, no API compatibility layer in contract.
- **M3 sessions/context/KV/memory/open-deep hooks:** inform `RT-08..13`, `RT-20`, `RT-37`/`38`/`41`/`46`, `ENG-04`/`05`, `IF-05`/`10`: per-agent KV/context isolation, snapshot/rollback/quarantine, context diagnostics, typed deep hooks, proxy/representation metadata; explicitly diverge from Ollama’s request-shared runner slots.
- **M4 control/telemetry/containment:** inform `RT-19`/`21`–`24`/`26`–`33`/`36`/`39`/`40`/`42`/`43`/`47`, `IF-06`–`08`/`11`/`12`: structured health/events, fan-in/redaction, containment stop/cancel/egress, model/authority gates, no prompt-body logging by default, structured trust/quarantine evidence.
- **M5 scheduling/resources/adapters/reproducibility:** inform `RT-14..18`/`44`/`45`, `ENG-08`, `IF-07`/`13`: host-local scheduler/resource accounting/keepalive/OOM/VRAM recovery, capacity/load harness, config/assumption bundle, llama.cpp/closed adapters, model store/manifest compatibility, service security.
- **M6 conformance/scenarios:** inform `ENG-15`, `IF-14`, `RT-33`/`44`: mock runner/scheduler tests, fault injection, renderer/parser round-trip tests if adopted, queue/backpressure/concurrency tests, observability/scale evidence, no certification overclaim.

## 6. Suggested open decisions to fold into future ADRs/tasks

1. Should Quay’s reference llama.cpp adapter use subprocess/loopback HTTP isolation (Ollama-style) or FFI/in-process, and how are per-session KV/context isolation and cancellation enforced across that boundary?
2. Where is model-specific rendering/parsing/tool/structured-output conversion owned (engine adapter vs optional runtime plugin vs outer compatibility adapter), and how is effective template/config recorded?
3. What local model artifact/manifest/registry format and compatibility metadata should Quay support (content-addressed blobs, manifest layers/lists, version/deprecation/license/provenance), and how are untrusted updates verified?
4. What local-service transport/auth/redaction/logging policy applies (loopback/Unix socket/mTLS, host/origin checks, no default pprof/prompt-body logs), and how are debug/evidence artifacts bounded/audited?
5. What resource/eviction/keep-alive/OOM/thermal policy is configurable vs fixed, and how is effective configuration reported to Linkport resource/trust enforcement without hard-coded notional thresholds?

These are candidates for the next ADR/design pass and are not yet resolved in the roadmap.

## 7. Ollama source reading list

Inspected at `f15458bf6` (`v0.40.24-rc2`):

- Server/scheduler: `server/sched.go`, `server/sched_test.go`, `server/routes.go`, `server/model.go`, `server/model_list.go`, `server/model_show_cache.go`, `server/model_caches.go`, `server/images.go`, `server/create.go`, `server/auth.go`, `server/inference_request_log.go`
- Engine/process wrapper: `llm/server.go`, `llm/llama_server.go`, `llm/status.go`, `llm/model_split.go`, `llm/llama_server_test.go`, `mlxrunner/*`
- Store/manifests/build: `manifest/*`, `fs/gguf/*`, `fs/safetensors/*`, `create/*`, `compatmigrate/*`
- Models/capabilities/rendering: `model/renderers/*`, `model/parsers/*`, `template/*`, `tools/*`, `thinking/*`, `parser/*`, `format/*`
- Device discovery: `discover/*`, `ml/device.go`
- API/compatibility: `api/types.go`, `api/client.go`, `middleware/*`
- Config/ops/tests: `envconfig/config.go`, `integration/concurrency_test.go`, `integration/max_queue_test.go`, `docs/development.md`

## Related Quay notes

- [Engine and Runtime Interfaces](../architecture/engine-and-runtime-interfaces.md)
- [Interface Requirements](../requirements/interface-requirements.md)
- [Runtime Requirements](../requirements/runtime-requirements.md)
- [Engine Requirements](../requirements/engine-requirements.md)
- [DICE Coverage Matrix](../program/dice-coverage-matrix.md)
- [Roadmap](../../ROADMAP.md)

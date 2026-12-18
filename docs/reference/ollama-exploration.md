---
title: Ollama Engineering Exploration
status: draft
tags: [quay, reference, ollama, architecture, engine, runtime, patterns, dice]
---

# Ollama Engineering Exploration

This note synthesizes engineering patterns observed in [Ollama](https://github.com/ollama/ollama) that can inform Quay’s runtime/engine wrapper design. It is a pattern exploration, not a code-copy plan: we adopt the architectural ideas and apply Quay’s own boundaries, requirements, and Linkport/DICE constraints.

**Observed revision:** Ollama `f15458bf6` (`v0.40.24-rc2`) at the time of review. Revision-sensitive areas include the dual chat/render paths, MLX on-disk KV caches, model-family capability heuristics, manifest lists/runner variants, and security/API middleware; re-check upstream before acting on exact implementation details.

**Terminology:** “Ollama runner process” refers to Ollama’s engine subprocess (for example `llama-server`); “Quay engine adapter” refers to Quay’s engine-neutral adapter boundary. They are analogous, not interchangeable: Quay’s adapter contract and isolation requirements are stricter than Ollama’s request-shared runner model.

**Related Quay notes:**

- [Engine and Runtime Interfaces](../architecture/engine-and-runtime-interfaces.md)
- [Interface Requirements](../requirements/interface-requirements.md)
- [Runtime Requirements](../requirements/runtime-requirements.md)
- [Engine Requirements](../requirements/engine-requirements.md)
- [DICE Coverage Matrix](../program/dice-coverage-matrix.md)
- [Roadmap](../../ROADMAP.md)

## 1. Executive summary

| Ollama area | Useful pattern to learn from | Quay adaptation / boundary | DICE anchor |
|---|---|---|---|
| Engine wrapper (`llm/server.go`, `llm/llama_server.go`) | Engine behind a narrow Go interface; upstream engine runs as isolated subprocess behind loopback HTTP; health/loading states, stall timeout, streaming/error handling; `--offline`/`--no-webui` and `Proxy: nil` egress hardening; per-runner randomized media markers | Quay-owned engine contract (`IF-09`/`IF-10`); subprocess isolation is one adapter pattern; typed structured errors/resources instead of log-only truth; minimal allowlisted subprocess environment; no vendor types in Linkport contract/ports | `04` plug-and-play, `00` compute, `06` isolation, `Q65`/`Q69`/`Q79`/`Q95` |
| Scheduler (`server/sched.go`) | Single host-local scheduler loop; bounded queue; ref-counted loaded runners; keep-alive/idle expiry; option-change reload; preflight memory checks; eviction and OOM retry; VRAM recovery wait | Host-local resource-aware scheduler with admission/quota/fairness/deadlines/cancel/backpressure; model weights shared read-only but per-agent session/KV/context/credentials isolated; auditable effective config; recovery blast radius policy; no central mission planner/global scheduler | `00`/`04`/`06`, `RT-05`/`06`/`08`/`14`–`16`/`42`/`44`, `Q73`/`Q97` |
| Device discovery (`discover/`, `ml/device.go`) | CPU/GPU/VRAM enumeration, backend/library deduplication, device validation, memory headroom, placement groups, explicit device assignment | Propose/consume explicit `ResourceBudget`/`ResourceLinkTimeProvider` reports; track free memory/headroom and backend duplicates; fail/degrade explicitly; no hardware-vendor assumptions in core | `00`/`06`, `RT-15`/`16`/`44`, `IF-07`, `Q42`/`Q56`/`Q89`/`Q96`/`Q106` |
| Model store/manifests (`manifest/`) | Content-addressed blobs; manifests with model/projector/adapter/template/system/license/params/messages/embed/draft/config layers; manifest lists for runner/platform variants; verification/prune; runner preference/selection; deprecation warnings | Local immutable artifact registry with hashes/provenance/license/version compatibility; explicit engine/platform variant selection and deprecation metadata; trusted update/egress controls; local-only registry (no global truth/registry) | `00`/`04`/`06`/`09`, `RT-03`/`18`/`28`/`45`, `IF-04`/`13`, `Q42`/`Q53`/`Q65`/`Q67`/`Q106` |
| Capability derivation (`server/images.go`, `server/model_list.go`) | Capabilities derived from config/GGUF/projector/template/parser/family and checked before scheduling; **public list/show intentionally narrows** (`publicCapabilities`) while serving uses `Capabilities`; template heuristics and name-based version hints | Explicit **declared vs effective** capability model; probes report both where they differ; heuristic/inferred capability marked with evidence and never the sole basis for a positive claim; listing/probing/inference must not overclaim or drift; closed/shallow deep refusal | `04`/`09`, `RT-03`/`04`/`07`/`22`, `IF-04`/`13`, `Q65`/`Q69`/`Q107` |
| Rendering/parsing (`model/renderers`, `model/parsers`, `template`, `tools`, `thinking`, `middleware`) | Model-family renderers/parsers/template/tool/thinking/structured-output layers; OpenAI/Anthropic/Responses compatibility adapters at API edge; option precedence; debug render; ~50 family files plus parity tests | Keep model-family rendering/parsing behind optional adapters, not runtime/engine core; explicit ownership split (engine template vs Go renderer vs `/apply-template`; grammar via request fields + Go fallback); record effective options/prompt and truncation/clamps; structured outputs/tools capability-gated; effectful tools still pass Linkport authority/constraint/mode gates | `04`/`03`/`05`/`08`, `RT-09`/`21`/`24`/`31`/`39`/`45`, `ENG-02`/`06`, `IF-03`/`08`/`12`, `Q39`/`Q75`/`Q85`/`Q107`/`Q114` |
| Streaming/cancellation/concurrency (`server/routes.go`, `llm/llama_server.go`, `server/sched.go`) | Request context cancellation, slot semaphore, bounded queue, NDJSON/SSE streams, bounded stream buffers, partial/final timing metrics, disconnect cleanup | Explicit streaming/cancel/deadline/usage surface (`IF-03`); cancellation propagates to engine and session/KV; bounded frames/queues/backpressure; prompt/KV/grammar caches session-scoped/opt-out; containment stop/cancel; no hidden cross-session slot/cache sharing | `00`/`05`/`06`, `RT-08`/`09`/`14`/`37`/`42`, `ENG-03`/`04`, `IF-03`, `Q50`/`Q97` |
| Health/error/recovery (`llm/server.go`, `llm/status.go`, `llm/llama_server.go`, `server/sched.go`) | Health states (loading/ready/no-slot/error), startup stall timeout, OOM classification, bounded retry/offload/evict-all recovery, process/job supervision; detected log-parse degradation warning | Typed health/error state machine and events; structured engine errors preferred over log-pattern inference; bounded audited recovery; attribution-safe error mapping; containment/quarantine prevents restart until reset; fail closed | `00`/`04`/`06`/`09`, `RT-05`/`29`/`30`/`42`/`44`, `ENG-07`/`08`/`10`, `Q13`/`Q53` |
| Local API/security/observability (`server/routes.go`, `server/auth.go`, `server/inference_request_log.go`, `envconfig/`) | Loopback host/origin checks (for loopback binds), optional client-side auth for remote flows, remote-host allowlist, gated debug request logging, secret-redacted env logging on key allowlist, structured logs/metrics; **gaps:** no inbound `/api/*` auth, permissive CORS defaults/wildcards, pprof default, unbounded request-body logs | Local service binds secure by default **with actual inbound authentication/permissions**; host/origin checks for all bind modes; no wildcard CORS/default pprof; no default prompt/context/ground-truth body logging; opt-in redacted bounded/rotated debug; one telemetry fan-in/correlation path; local API is a thin transport over Linkport/Quay composition | `06`/`07`/`08`/`09`, `RT-27`/`28`/`31`/`32`/`47`, `IF-06`/`12`/`16`, `Q5`/`Q53`/`Q66` |
| Remote/cloud/closed proxy (`server/routes.go`, `api/`) | Remote model proxy preserving model/remote metadata, explicit allowlist, disabled-cloud state with auditable source (`none/env/config/both`), auth error handling, OpenAI/Anthropic compatibility middleware | Closed/remote providers as engine adapters behind the same contract with closed/shallow capability honesty, explicit egress/credentials/retention policy, version pinning, no implicit cloud fallback, offline/DDIL behavior | `00`/`04`/`06`, `RT-01`/`17`/`28`/`34`, `IF-13`/`15`, `Q42`/`Q56`/`Q69`/`Q97`/`Q106` |
| Model creation/quantization (`create/`) | Staged pipeline: inventory → classify → plan → write blobs/config → manifest; pure planning separated from writer; collision checks; architecture transforms; `draft`/MTP artifacts | Optional model artifact ingestion/verification pipeline with pure plan/validate/write stages, deterministic metadata, hash/signature verification, no untrusted auto-download; not required for initial runtime core | `00`/`06`/`09`, `RT-03`/`28`/`45`, `Q53`/`Q66` |
| Tests (`server/sched_test.go`, renderer/parser tests, integration/queue tests) | Unit tests with mock runners; golden rendering/parsing parity tests; metadata-cache discipline; concurrency/queue stress integration tests | Quay core tests must remain offline with mock engines/resources/clocks; engine-adapter conformance suite; fault injection (OOM/device/timeout/cancel/prompt-cache bleed); golden tests only if renderer/parser layer adopted; opt-in live adapter tests | `07`/`09`, `ENG-15`, `IF-14`, `RT-44`, `Q5`/`Q77`/`Q91` |

**Bottom line:** Ollama is most valuable as a source of *operational patterns* for a Go local runtime wrapper: process-isolated engine adapters, a host-local scheduler with explicit lifecycle/resource handling, immutable artifact manifests, capability-gated model metadata with declared-vs-effective distinction, a rendering/parsing adapter layer, robust streaming/cancellation, and strong test/conformance habits. Quay must not copy Ollama’s shared runner slots/prompt/KV/grammar caches, log-parsing-as-truth, model-family branches in core, permissive local API defaults/debug body logging, or cloud/hosted assumptions; DICE requires per-agent isolation, honest capability/closed-model handling, no global truth/central planner, containment, evaluator separation, and explicit policy/authority boundaries.

## 2. What Ollama is (architecture map)

Ollama’s main Go server is a composition of:

- **HTTP/API edge:** `server/routes.go`, `api/types.go`, `api/client.go`, `middleware/*` — native `/api/*`, OpenAI/Anthropic/Responses-compatible routes, structured streaming, model/tag/show/pull/push/create/delete/ps/status endpoints, host/origin/auth middleware.
- **Host scheduler/lifecycle:** `server/sched.go`, `server/model.go`, `server/model_list.go`, `server/model_show_cache.go`, `server/images.go` — request queue, loaded runner map, reference counts, keep-alive expiry, model reload/eviction, placement/resource checks, OOM/VRAM recovery.
- **Engine adapters:** `llm/server.go`, `llm/llama_server.go`, `llm/status.go`, `llm/model_split.go`, plus `mlxrunner/*` — a `LlamaServer` seam and concrete subprocess-based llama.cpp runner, health/streaming/error/resource handling, optional runner variants.
- **Model artifact store:** `manifest/*`, `fs/gguf/*`, `fs/safetensors/*`, `create/*`, `compatmigrate/*` — content-addressed blobs, manifests/manifest lists, format metadata, import/quantization pipeline.
- **Capabilities and model behavior:** `server/images.go` (`Model.Capabilities`, `publicCapabilities`, template/projector/family/parser checks), `model/renderers/*`, `model/parsers/*`, `template/*`, `tools/*`, `thinking/*`, `parser/*`, `format/*`.
- **Device/resource discovery:** `discover/*`, `ml/device.go` — CPU/GPU/VRAM discovery, GPU backend validation/deduplication, memory headroom, placement metadata.
- **Configuration/security/logging:** `envconfig/config.go`, `server/auth.go`, `server/inference_request_log.go`, `logutil/*`, `version/*`, `app/*` (desktop UI/updater).

This is a single-host local server/wrapper, not a DICE collective runtime: it has no per-agent role/control/session isolation model, no Linkport authority/constraint/mode gates, no evaluator ground-truth separation, no coordination/consensus, and no DICE partial-observability/no-shared-truth state model.

## 3. Transferable pattern details and Quay adaptation

### 3.1 Engine adapter and process isolation

**Observed:**

- `llm/server.go` defines a `LlamaServer` interface: load, ping/wait, completion/chat/apply-chat-template/embedding/tokenize/detokenize, close, memory/VRAM-by-GPU/pid/port/device-info, `HasExited`, context length. Health/status enum (`Ready`, `NoSlotsAvailable`, `Launched`, `LoadingModel`, `NotResponding`, `Error`) lives in `llm/server.go`; `llm/status.go` is the log-capturing `StatusWriter`.
- `llm/llama_server.go` wraps the upstream `llama-server` binary as a subprocess communicating over loopback HTTP. It allocates a port (listen-`:0`-then-close with random fallback), sets `--offline` and `--no-webui`, uses a runner HTTP client with `Proxy: nil` and `DisableKeepAlives`, polls `/health`, detects load stalls with a timeout, parses SSE streams with bounded buffers, and maps errors from health/logs.
- Runner launch flags are deliberately minimal: GPU layers (`-ngl`) and threads (`-t`) are passed only when explicitly set (default `NumGPU=-1` lets `llama-server` auto-detect); context/batch/cache options are passed; Jinja/template is a startup toggle rather than a model-template CLI flag; grammar/JSON schema are request-body fields, not launch flags.
- `llm/status.go` captures error lines and OOM-like substrings from logs; `llm/llama_server.go` also parses log output to estimate total/VRAM/layer placement and explicitly warns when VRAM parsing found no buffer data (detected estimated/unverified state).
- **Secret/egress hazards:** the runner subprocess inherits `os.Environ()`; `filteredEnv` only redacts for logging via a key-substring allowlist. `statusErrorMessage` can append captured subprocess log text to API errors; stream-incomplete errors explicitly avoid attaching logs that may belong to another request. Media markers are randomized per runner to harden multimodal prompt handling.
- Ollama can select between runner variants (for example llama.cpp vs MLX/safetensors) via manifests/manifest lists and runner preferences.

**Quay adaptation:**

- Adopt the **narrow engine interface + process boundary** pattern for the first reference llama.cpp adapter (`IF-09`, `ENG-13`), but keep the interface **Quay-owned and engine-neutral**: structured lifecycle, generate/stream/cancel/usage, live probes, session/turn/KV handles, resources, deep hooks, errors, determinism metadata (`IF-09`/`IF-10`, `ENG-01`..`ENG-15`).
- Treat process/worker isolation and loopback/IPC transport as a **reference adapter implementation detail**; do not dictate it for all engines. Closed providers may be HTTP clients; non-neural/analytic adapters may be in-process; the contract must not leak transport/vendor types into Linkport `contract/`/`ports/`/`endpoint/`.
- **Minimal environment + egress hardening:** adapter-launched subprocesses should receive a minimal allowlisted environment, not the full host environment; never rely on log redaction as the secret boundary. Adopt/propose explicit offline/no-webui/no-proxy/no-keepalive modes where supported (`RT-27`/`28`, `IF-09`).
- **Typed truth over log parsing:** prefer structured health/resource/error reports from the engine adapter; log parsing may be a defensive fallback only and must be marked estimated/unverified. Do not rely solely on regex OOM/VRAM parsing for Linkport resource/trust enforcement (`IF-07`, `RT-15`).
- **Attribution-safe errors / units:** do not append shared-subprocess log text to a session/agent-visible error unless attribution is proven; deep-hook payloads must carry units/scale (e.g. log-probability vs probability) because a zero value is otherwise ambiguous (`RT-29`, `ENG-05`, `IF-10`).
- Quay should expose **bounded stall/load watchdog, cancellation/deadline, partial/final status, and resource/health state** (loading/ready/no-slots/degraded/failed/contained) with structured events (`RT-05`, `RT-29`, `RT-42`, `ENG-07`/`08`/`10`).
- Do not assume a single runner architecture or model-family-specific CLI flags. Deep hooks/steering/KV/session mapping must be capability-probed and typed, not copied from a specific upstream server (`RT-20`, `RT-46`, `ENG-05`, `Q69`/`Q95`).

DICE alignment: layer `04` plug-and-play/vendor-agnostic agents, `00` compute/runtime substrate, `06` isolation/failure containment; `Q65`/`Q67`/`Q69`/`Q76`/`Q79`/`Q95`. **Adaptation warning:** Ollama’s runner/slot model is request-shared; Quay must prove per-agent/session KV/context/prompt-cache/credential isolation rather than treating a shared runner as an agent boundary (`RT-06`, `RT-08`, `RT-09`, `ENG-04`, `ENG-12`).

### 3.2 Host-local scheduler, lifecycle, and resources

**Observed:**

- `server/sched.go` runs pending/completed loops with channel queues; `OLLAMA_MAX_QUEUE` bounds pending requests (default 512) and returns `ErrMaxQueue` when full.
- `Scheduler.loaded` is keyed by `schedulerModelKey`: model path, NUL-joined shard paths, manifest digest, digest, or name/short name—**not runner**; runner selection is filtered separately, so runner variants can be resident under distinct keys.
- Loaded runners are ref-counted; idle runners get keep-alive timers (`OLLAMA_KEEP_ALIVE`, default 5m; negative = infinite; zero = unload once the request completes). `OLLAMA_MAX_LOADED_MODELS` unset defaults to `3 × max(GPU count, 1)`, recomputed per pending request.
- One active model load at a time; pending requests wait for eviction/unload; eviction prefers idle runners then shortest duration; preflight memory checks use multiple heuristic thresholds (load preflight ~80% free, single-GPU fit ~80%, batch fit ~80%, mmap host-pressure ~80%, batch headroom ~75/60%, VRAM recovery ~75% convergence). Context auto-sizing uses a startup ladder (4k/32k/256k at 23/47 GiB total VRAM, computed once) and a separate OOM-reduction ladder (32k/4096); multimodal models have a minimum context floor.
- Reload checks compare adapters/projectors, effective runner options (with auto/auto normalized), context-shift capability, and `Ping`; model path is selected by the map key. Runtime OOM expires **all loaded runners** (cross-session availability blast radius), and unload waits for VRAM recovery (skipping CPU/Metal/iGPU; polling/convergence timeout).
- `numParallel` (`max(OLLAMA_NUM_PARALLEL,1)`, forced to 1 for non-completion non-MLX models) multiplies runner context (`NumCtx * numParallel`) and sets the slot semaphore capacity; launch-with-superset/enforce-per-request is used for context shift so differing clients can share a runner.
- `ps` exposes loaded model size, VRAM size, context length, runner, expiry; request options merge defaults/model defaults/request options and warn on deprecated options; effective context is clamped to model training context.

**Quay adaptation:**

- Retain the **host-local resource-aware scheduler** idea with a **bounded pending queue, admission control, per-agent/session quotas/fairness, priority/deadline/cancellation, streaming/backpressure, model/engine selection, keep-alive/idle expiry, restart/OOM/device recovery, and explicit degraded/fallback signaling** (`RT-05`/`06`/`14`–`17`/`42`/`44`).
- Model **weights** may be shared read-only across sessions; **KV/context/memory/credentials/role state** must remain per-agent/session (`RT-06`/`08`, `ENG-04`), unlike a generic request-shared runner. Ollama’s sharing also includes prompt/prefix caches, MLX persistent KV caches, and a process-global grammar cache; Quay must explicitly scope/disable/isolate these (`RT-08`/`09`/`12`/`42`, `ENG-04`/`12`).
- Make **effective configuration** explicit and auditable: option precedence, context/batch/quantization/device choices, truncation/clamping/discard policy, auto-sizing, parallel-slot × context multiplication, reloads, and fallback must emit events/assumption metadata (`RT-09`/`18`/`45`, `IF-13`). Do not silently clamp/change model behavior without a visible degraded/effective-config record.
- **Recovery blast radius is policy:** Ollama’s runtime OOM expires all loaded runners; Quay recovery actions with cross-session impact must be policy-gated, per-agent-accounted, and reported as availability events to affected sessions (`RT-15`/`16`/`42`). Prefer targeted recovery/quarantine where feasible; don’t evict unrelated/quarantined sessions silently.
- Do not copy simplistic heuristics as fixed requirements: `3 × GPU`, shortest-duration eviction, 80%/75% thresholds, VRAM-tier contexts, fixed timeouts, context floors, mmap heuristics are implementation choices, not DICE/Quay thresholds (`LP-CON-002`, `Q77`). Expose configurable policy and report actual usage; keep quotas/fairness/preemption policy runtime/host-owned, not a central mission planner.
- Keep scheduler **local/host-scoped**; it must not become a global mission scheduler, coordination broker, or global truth store (`RT-01`, `LP-CON-001`, `Q73`). If Quay is later clustered, scheduling remains per-host with external coordination/policy.
- Launch-with-superset/enforce-per-request is a useful pattern for effective-config/audit discipline, but Quay must record the effective per-request behavior and not hide restrictions.
- Use typed health/resource state and Linkport resource/trust reporting rather than log sniffing; resource/trust reports can affect Linkport effectful-command enforcement (`IF-07`, `RT-15`/`42`/`47`).

DICE alignment: `00` compute/scale, `03` local state/context, `04` heterogeneous execution, `05` local control, `06` resilience/containment; `Q50`/`Q73`/`Q95`/`Q97`. **Adaptation warning:** Ollama’s keep-alive/eviction optimizes request latency; Quay must also protect quarantined/contained sessions, long-horizon role/context continuity, fairness, and audit/observability (`RT-26`/`42`).

### 3.3 Model store, manifests, and artifact compatibility

**Observed:**

- `manifest/` stores content-addressed blobs (`sha256` files) and manifests with typed layers (`model`, `projector`, `adapter`, `template`, `system`, `license`, `params`, `messages`, `embed`, `draft`, `json`, tensor layers) and config layers.
- Manifest lists/child manifests support runner/platform variants and runner preference (for example MLX vs llama.cpp); explicit runner selection and `format`/`runner`/requires metadata are supported; unreferenced blobs/directories are pruned with grace periods; split GGUFs and safetensors packs are supported. Runtime deprecation warnings appear for features/model layers (for example LoRA adapters).
- `server/model.go` reads config/GGUF/projector/template metadata into a `Model`; `create/` imports models through inventory → classify → plan → write blobs/config → manifest stages with separate tensor transforms/quantization policies and output-collision checks. `model_show_cache.go` caches metadata with digest/config validity, overlay bypass, clone-at-boundary, namespace separation, and bounded refresh/staleness discipline.

**Quay adaptation:**

- Adopt **immutable content-addressed artifacts + manifest/assumption metadata** for Quay’s local model/artifact registry (`RT-03`, `RT-45`, `IF-13`): model identity/version/hash, format/quantization, tokenizer/chat-template metadata, engine/runtime build, capability profile, license/provenance, resource envelope, compatibility/requirements, **variant selection** (engine/platform variants with explicit preference/selection), **deprecation metadata**, closed-provider version/deprecation notes.
- Keep **model/engine/platform variant selection explicit and auditable**: no silent downgrade or fallback to another runner/model when a capability or version is unavailable; unsupported versions/capabilities fail explicitly with structured errors (`RT-04`/`17`/`29`, `IF-13`). Include `draft`/speculative-decoding artifacts and configuration in determinism/assumption records if adopted (`RT-45`, `ENG-09`).
- Apply **trusted update/supply-chain/egress controls**: local/hashed store, explicit approved update path, no untrusted auto-download, no implicit external calls (`RT-28`, `Q53`, `Q66`). Ollama’s registry/cloud pull path is a useful UX reference, not a DICE deployment assumption (offline/DDIL required; `Q97`).
- Keep the registry **local-only** and non-authoritative across agents/hosts; no global model registry/truth (`RT-03`, `Q73`, `LP-CON-003`). Capability-state discovery/fusion across a collective remains external coordination (`Q31`).
- The staged **plan → write/verify** model import pattern is useful for safe model ingestion/metadata verification, but model conversion/quantization is not required for Quay’s initial runtime core. If adopted, isolate it from runtime core and preserve provenance/verification.
- Metadata caching (if used) should follow Ollama’s discipline: keyed by model/runner/verbosity + digest/config validity, overlays/scoped variants bypass/mutate correctly, clone at boundaries, separate local/remote namespaces, bounded refresh/cooldown and cancellation-safe refresh; never let cached metadata become capability truth without live probes (`RT-04`, `IF-04`).
- Do not put model-family/vendor compatibility logic into runtime core; use metadata/adapters/plugins and explicit capability declarations.

DICE alignment: `00` compute/runtime, `04` open/closed heterogeneous models, `06` supply-chain/resilience, `09` registry/interoperability/reproducibility; `Q42`/`Q53`/`Q56`/`Q65`/`Q67`/`Q69`/`Q89`/`Q96`/`Q106`.

### 3.4 Capability derivation, profiles, and honesty

**Observed:**

- `server/images.go` derives capabilities from config, GGUF metadata, projectors, template, parser, model family, and architecture filtering; `CheckCapabilities` runs before scheduling.
- The source is **not a single truth shared with list/show**: `Model.publicCapabilities()` deliberately narrows what list/show expose (decision models expose `decision` plus declared/projector-backed vision/audio; inherited base-model media is stripped; comment: *“Serving still uses Capabilities.”*). Inference checks use `Capabilities()`.
- Template capability detection is substring-heuristic (`tools`, `tool_call`, `ipython`, `role'] == 'tool'`, call-ID markers), and `CheckCapabilities` can append model-name-based version hints (for example Qwen3/DeepSeek-R1). This is useful UX precedent but demonstrates heuristic capability can drift/false-positive.
- Model details expose format/family/parameter/quantization/context/embedding length and runner; template/renderer selection and capability errors are explicit.
- Thinking/tools/vision/audio/embedding etc. are capability-checked with clear errors when unsupported; model list/show includes capability metadata.

**Quay adaptation:**

- Model capabilities explicitly as **declared vs effective**: Linkport `CapabilityManifest`/`ProfileDeclaration` declares what the composition root registers; Quay live probes report actual serving capability with evidence. Where declared and effective differ (for example feature listed/declarable but unavailable in current runtime/environment, or only available on some sessions), probes must report both honestly and avoid claiming positive capability without live evidence (`RT-04`, `IF-04`).
- Any heuristic/inferred capability (from template text/family/name/artifact metadata) is **marked inferred with evidence**, is only a scheduling/UX hint, and is never the sole basis for a positive capability claim. Version checks must not rely on model-name hints; use model/engine version metadata (`RT-03`, `IF-13`).
- Use Linkport validation constraints: declared capabilities only, one probe per declared capability, matching availability, reason/environment/checked_at, closed/shallow deep refusal, per-service-port profiles/mixed profiles allowed (`IF-04`, `LP-REQ-001`/`002`/`003`).
- Expose limitations/unknowns honestly: context window/token-throughput/performance/resource-class metadata where supported; unavailable/unsupported operations return structured errors, never silent false capability claims (`RT-04`/`07`/`29`, `Q65`/`Q69`).
- Metadata caches must not bypass live probes/invalidations; `public`/listing views must not overclaim relative to effective serving behavior.

DICE alignment: `03`/`04`/`09`, `Q65`/`Q69`/`Q95`/`Q107`/`Q73`. **Adaptation warning:** Ollama’s heuristic capabilities are useful for UX but not sufficient for DICE; capability probes must reflect live runtime/environment (`LP-REQ-003`) and closed/shallow must refuse deep internals.

### 3.5 Request rendering, parsing, options, and model-family behavior

**Observed:**

- Ollama has extensive model-family renderers/parsers (`model/renderers`, `model/parsers`, template handling, tool-call parsing, thinking/reasoning tag parsing, multimodal media markers, structured-output JSON/schema/grammar handling, logprobs, truncation/context shift). The renderer/parser footprint is large (many family files plus publisher/Jinja parity tests), demonstrating why model-specific behavior must stay out of core/conformance contracts.
- Rendering/grammar ownership is a **three-way split**: Go renderers feed `/completion`; native GGUF chat templates feed `/v1/chat/completions`; `/apply-template` supports inspection; Jinja is toggled with a startup placeholder template (not a model-template CLI flag); grammar/JSON schema are request-body fields with a Go fallback grammar (`format:"json"`) and engine-derived GBNF for post-thinking formats.
- `api/types.go` defines options/defaults; server merges defaults → model defaults/options → request options; deprecated options warn; chat/generate can return rendered-template debug info; OpenAI/Anthropic/Responses formats are translated in `middleware/*` at the API edge.
- Prompt truncation is a real adapter-side middle-discard policy (keep prefix/suffix tokens; log warn), with silent clamps (`boundedNumPredict` caps open-ended generation at 10× context, `repeatLastN` remapping, minimum context floor). Capabilities gate thinking/tools/vision/insert/etc.; unsupported capabilities produce explicit errors.

**Quay adaptation:**

- Treat rendering/parsing as an **explicit optional adapter/layer at the runtime/binding edge**, not as engine-internal or Linkport-contract behavior (`IF-02`/`IF-09`, `ENG-02`/`06`). Define clear ownership:
  - engine adapter owns model-specific tokenizer/template/grammar work where the engine requires it;
  - runtime/adaptor layer may own request normalization/rendering/parsing as a capability-gated plugin;
  - Linkport contract stays transport/model-neutral (effect/tool/action authority remains at Linkport gates).
- Support heterogeneous formats/modalities without hard-coding one vendor/API schema into Quay core. Compatibility adapters (OpenAI/Anthropic-like or provider-specific) belong at the outer binding/composition edge, not in Linkport `contract/`/`ports/`/`endpoint/` or engine contract (`IF-01`/`IF-09`, `RT-02`, `Q76`).
- Make option precedence and effective values explicit and recorded; reject/warn on deprecated/invalid options; never silently truncate/drop context/clamp generation/prompts without a visible degradation event/assumption metadata including discard policy, kept/discarded token counts, and clamps (`RT-09`/`18`/`39`/`45`, `IF-13`). Context truncation/compaction is a runtime policy/control lever; keep it auditable.
- Treat structured outputs/tool-call parsing/thinking parsing as **optional/capability-gated** features; tool/action requests still route through Linkport simulation/authority/constraint/mode gates and Quay never executes external effects (`RT-24`, `IF-08`/`12`, `ENG-14`).
- Avoid hard-coding model-family branches in Quay core; keep model-specific render/parser adapters behind metadata/selectable adapters and test them independently. If a model’s format/template is unknown, fail explicitly or report unsupported capability rather than inventing behavior.

DICE alignment: `04` heterogeneous LLM/VLM/VLA/modalities, `03` context management, `05` control/context levers, `07` reproducibility/observability, `08` authority for actions; `Q39`/`Q75`/`Q85`/`Q107`/`Q113`/`Q114`.

### 3.6 Streaming, cancellation, caching, concurrency, and backpressure

**Observed:**

- Ollama uses a per-runner weighted semaphore for parallel slots, request contexts for cancellation, bounded request queues, NDJSON/SSE streaming (`streamResponse`/`waitForStream`), bounded scanner buffers, request disconnect cancellation, final-response ordering/delayed close, token-repeat abort, and partial/final timing metrics (`total_duration`, `load_duration`, `prompt_eval_count`, cached count, `eval_count`, durations, `DoneReason`).
- **Shared-state/cache mechanisms:** `CachePrompt: true` is hardcoded on every `/completion`; MLX has persistent on-disk conversation KV caches configurable by env (dir/size/TTL/policy, prune toggle); a process-global schema→grammar LRU cache is shared by every runner and never expires; a shared subprocess log stream is not inherently per-request attributable. These are concrete cross-session state/blast-radius paths.
- Parallel slots multiply context (`NumCtx * numParallel`) and the semaphore capacity; non-completion/non-MLX models serialize (`numParallel=1`). The runner subprocess inherits the full host environment (`os.Environ()`), which is a credential-exposure hazard.
- Usage semantics: `prompt_eval_count` includes cached tokens (`CacheN + PromptN`), with `PromptEvalCachedCount` the cached subset; `convertLogprobs` treats `logprob == 0` as unset and may substitute a probability, so logprob-vs-probability units can be ambiguous.
- It supports `stream:false` responses and streaming; unsupported capability routes return explicit errors; heavy models queue or fail with busy errors when limits are exceeded.
- Runner subprocess streams can be closed/cancelled; health/status detects non-responsiveness; a stream without final response is an explicit error.

**Quay adaptation:**

- Implement the explicit **streaming/cancellation/usage surface** (`IF-03`, `ENG-03`, `RT-14`): incremental frames, partial/terminal status, cancellation/deadline, token usage/step counters, bounded frames/buffers, disconnect cleanup, and backpressure. Current Linkport `AgentBackend`/`ServiceProvider.Stream` are synchronous/batched; keep runtime-local first and decide optional Linkport extension explicitly.
- **Session-scoped caches:** prompt/prefix KV cache reuse must be explicit, session-scoped, opt-out-able, with declared reuse scope and observable cache hits; on-disk KV checkpoints need retention/TTL/wipe/quarantine; engine-side grammar/schema caches shared across sessions must be a pure function of session-independent inputs or session-keyed, otherwise isolated/disabled (`RT-08`/`09`/`12`/`13`/`42`, `ENG-04`/`12`).
- Ensure **cancellation propagates end-to-end** (client/control/timeout → runtime → engine → process/KV/cache cleanup) and records partial/cancelled/error outcomes for observability/containment (`RT-14`/`26`/`37`/`42`, `ENG-03`/`10`).
- Apply bounded queues/backpressure and per-session/per-agent fairness/quotas/deadlines (`RT-14`/`16`, `RT-44`); do not let shared slots/caches hide per-agent starvation or cross-agent resource contention; record queue/slot/context multiplication/resource pressure observables (`RT-15`/`30`/`44`).
- Preserve final metrics/termination reasons accurately for DICE inference-step/timebase observability (`RT-37`/`39`/`45`, `Q50`); include cached-token semantics and logprob units/scale (`RT-37`, `IF-10`, `ENG-05`). Do not treat request latency/token throughput as the only scale metric.
- Do not use token-repeat abort or other model-specific heuristics as silent contract behavior; if enabled, make it explicit configurable guard/policy with audit/observability, owned outside core defaults.
- Minimize subprocess environment and disallow implicit network egress where supported (`--offline`, no proxy); do not propagate full host credentials (`RT-27`/`28`, `IF-09`).

DICE alignment: `00` scale/concurrency, `05` interaction/control horizon, `06` containment/cancel, `09` telemetry; `Q50`/`Q72`/`Q73`/`Q97`.

### 3.7 Health, error mapping, and recovery

**Observed:**

- Health states (`ServerStatus` enum in `llm/server.go`: `Ready`, `NoSlotsAvailable`, `Launched`, `LoadingModel`, `NotResponding`, `Error`) are polled via `/health`; `llm/status.go` is `StatusWriter` capturing error/OOM-like log lines (including broad substrings like `"failed to allocate"`, `"not enough memory"` that can false-positive on non-OOM failures).
- `llm/llama_server.go` implements startup stall timeout (`OLLAMA_LOAD_TIMEOUT`), process exit/status handling, mmproj CPU offload retry (OOM-only, projectors present, once, never for `gemma3n` where CPU offload corrupts image embeddings), and error response extraction. Log parsing is engineered for accounting (`--log-verbosity 4` etc.) and warns explicitly when VRAM buffer parsing fails; stream-incomplete errors avoid attaching logs that may belong to another request, while `statusErrorMessage` can append captured log text to API errors.
- `server/sched.go` handles OOM by reducing auto context/batch or evicting all other models and retrying once; runtime OOM expires all loaded runners; unload waits for VRAM recovery; scheduler exposes errors/selective retry.
- `server/routes.go` maps scheduling/serving errors into HTTP statuses/messages; stream errors can be returned inline before/after content.

**Quay adaptation:**

- Establish a **typed health/error state machine** (`loading`, `ready`, `degraded`, `failed`, `contained/quarantined`, etc.) with structured errors mapped at the Linkport adapter boundary (`RT-05`/`29`, `ENG-07`/`08`/`10`, `IF-02`). Log parsing is at most a defensive adapter fallback, never the normative error/resource interface, and must be marked estimated/unverified.
- **Attribution and secret safety:** do not append shared-subprocess log text to a session/agent-visible error unless attribution is proven; never return raw logs containing prompts/credentials/context/ground truth (`RT-27`/`29`/`31`, `IF-06`).
- Define **bounded, audited recovery policies** (restart, context/batch reduction, model fallback, OOM/thermal/device-loss handling) with explicit degraded signaling and no silent capability/data loss (`RT-17`/`29`/`42`, `ENG-08`/`10`). Recovery actions with cross-session impact must be policy-gated/per-agent-accounted and emit availability events (`RT-15`/`16`/`42`).
- Quarantine/containment must gate recovery/restart: a contained/rogue session must not silently restart or resume egress; explicit reset/re-registration required (`RT-26`/`42`, `IF-12`).
- Preserve failure/compromise/conflict/uncertainty signals and secret redaction; attach structured evidence, not raw logs (`RT-27`/`31`, `Q53`).

DICE alignment: `00`/`06`/`09`, `Q11`/`Q13`/`Q53`. **Adaptation warning:** Ollama optimizes availability; Quay must balance availability with DICE containment/fail-closed/authenticity requirements.

### 3.8 Local API, authentication, egress, and observability

**Observed:**

- Ollama’s HTTP API has host/origin middleware (`allowedHostsMiddleware`) that **only runs for loopback listener binds**; non-loopback listeners bypass the check. CORS config sets `AllowWildcard = true`, `AllowBrowserExtensions = true`, and default allowed origins include broad local/app/file schemes (not a strict allowlist).
- `server/auth.go` is registry token exchange (realm validation/signing), **not inbound local API authentication**; `OLLAMA_AUTH` is consumed by the client (`api/client.go`), and server handlers do not verify inbound `Authorization` for `/api/*`. There is optional client-side/remote auth behavior, not an authenticated local API.
- `server/routes.go` serves through `http.DefaultServeMux` with a TODO noting pprof is exposed by default. `server/inference_request_log.go` can write debug request bodies plus replay curl scripts to a temp directory (mode 0600) when explicitly enabled, but has no rotation/retention bound. Env logging redacts only secret-like keys via a key-substring allowlist.
- The runner subprocess inherits the full host environment (only logging is filtered); Ollama does use `--offline`/`--no-webui` and `Proxy: nil` on runner HTTP to reduce provider egress, and randomizes media markers per runner.
- Model metadata/show caches exist (`model_show_cache.go`) with digest/config validity, overlay bypass, clone boundaries, separate local/cloud namespaces, and bounded refresh/cooldown/cancellation-safe refresh; cloud disable status has an effective source (`none`/`env`/`config`/`both` in `envconfig`).

**Quay adaptation:**

- Quay is not a public OpenAI clone at its core. The host-local service (if used) is a **thin transport/composition adapter** over the Linkport-facing Quay binding/runtime; Linkport remains the contract (`IF-16`, `RT-34`). Bind loopback/private or Unix socket with explicit permissions and **actual inbound authentication/authorization** by default; require explicit configuration for remote access; constrain origins/hosts for all bind modes; no wildcard CORS/default pprof/debug endpoints (`RT-27`/`28`, `IF-16`, battlefield constraints).
- **Do not log prompt/context/credential/evaluator data by default.** Debug request-body logging must be opt-in, redacted, bounded/rotated-retention, and audited; no unbounded temp accumulation; never include evaluator-only/ground-truth data in agent-visible logs/telemetry (`RT-27`/`31`/`32`, `IF-06`).
- Use **minimal subprocess environments** and explicit egress controls; do not rely on log redaction for secrets; adopt `--offline`/no-webui/no-proxy where supported; keep provider credentials in a dedicated secret boundary (`RT-27`/`28`, `IF-09`).
- Keep closed/remote provider access behind explicit allowlists/config, egress policy, credential separation, and version/assumption records; no implicit cloud calls or automatic fallback to remote/cloud providers (`RT-01`/`17`/`28`, `IF-13`/`15`). Record effective cloud/egress configuration source for audit (`RT-45`).
- If an HTTP/API compatibility layer is later desired for clients, keep it as an outer driving adapter separate from Linkport contract/ports and Quay engine contract; translate into Linkport/Quay types at the edge.

DICE alignment: `06`/`07`/`08`/`09`, `Q5`/`Q53`/`Q66`/`Q90`; boundaries: authority/policy external, evaluator ground truth isolated. **Adaptation warning:** credit Ollama’s local-host/egress primitives as starting points, but do not assume they provide DICE-grade local-service security.

### 3.9 Remote/cloud/closed-provider proxy

**Observed:**

- Ollama can proxy requests to remote/cloud models configured with remote host/model, preserves original model name and remote metadata, checks remote allowlist/disabled state, handles auth/sign-in errors, and translates OpenAI/Anthropic-compatible endpoints. Cloud-disable effective source is auditable (`none`/`env`/`config`/`both`).
- It treats cloud/remote as a first-class path alongside local runners, with CLI/API model references and model details indicating remote model/host.

**Quay adaptation:**

- Folder closed/remote providers into the **engine adapter contract** as a provider class with honest `closed_shallow` capability profile, no deep-hook assumptions, explicit model/version pinning, and provider-specific error/usage mapping (`IF-09`/`10`, `ENG-01`/`14`, `RT-07`/`20`, `Q69`/`Q95`).
- Make remote/cloud use **explicitly configured and policy-controlled**: egress allowlist, credentials in secret boundary, retention/data-handling policy, no implicit network egress from engine sessions, no automatic remote fallback in DDIL/contested settings (`RT-01`/`28`/`27`, `IF-15`, `Q97`). Record effective config source/assumption audibly (`RT-45`).
- Preserve provenance/remote metadata in outputs/telemetry without leaking provider internals/credentials; map remote model versions/deprecations into the local registry/assumption bundle (`RT-03`/`18`/`45`, `IF-13`, `Q42`/`Q56`/`Q89`/`Q96`/`Q106`).
- Do not make cloud a prerequisite for core runtime behavior; closed providers are first-class but optional (`RT-01`, `Q42`/`Q56`).

DICE alignment: `00`/`04`/`06`/`07`; `Q42`/`Q56`/`Q65`/`Q69`/`Q76`/`Q89`/`Q96`/`Q97`/`Q106`.

### 3.10 Testing and conformance patterns

**Observed:**

- Scheduler unit tests use mock runners and synthetic GGUF fixtures, injectable functions, synthetic clocks/timeouts; renderer/parser packages have extensive golden/parity tests against publisher templates; API integration tests cover concurrency, max queue, model compatibility, tool loops, structured outputs, vision/audio, etc.
- Tests cover failure paths (load failure, wait failure, expiry, OOM recovery, queue saturation) and model metadata/cache behavior.

**Quay adaptation:**

- Keep Quay core offline and deterministic with mock engines/testkit/injectable clock/resource/fault injectors, matching Linkport’s conformance discipline (`ENG-15`, `IF-14`, `RT-44`). Ollama’s live-model integration tests are useful as an **opt-in adapter/acceptance** pattern, not a core test requirement.
- Add engine-adapter conformance cases for lifecycle/load/health/probe honesty/streaming/cancel/usage/session isolation/prompt-cache/KV scoping/deep-hook metadata and units/error mapping/determinism/containment/visibility/closed refusal (`ENG-15`, `IF-14`).
- If Quay adopts rendering/parsing adapters, add golden/round-trip tests per declared model/template/format and negative tests for malformed/unusual tool/thinking/structured-output inputs; do not hard-code undocumented family assumptions.
- Add fault injection for OOM/device loss/timeout/hang/cancel/partial stream/queue saturation/cross-session eviction blast radius/prompt-cache bleed/logprob unit ambiguity/declared-vs-effective capability drift (`RT-29`/`42`/`44`, `ENG-15`, `IF-14`).
- Separate DICE simulation/observability evidence from production assurance and state `certification_claim: none` (`LP-CON-004`, `RT-33`).

DICE alignment: `07`/`09`/`06`, `Q5`/`Q77`/`Q91`, `LP-CON-004`.

### 3.11 Model creation/quantization pipeline (secondary)

**Observed:**

- `create/` uses an inventory → classify → plan → write blobs/config → manifest flow; planning is pure/separated from writing, with collision checks, pack/quantization transforms, config import, and verification hooks; draft/speculative artifacts can be shipped as layers.
- `compatmigrate/` handles older model artifacts/format upgrades.

**Quay adaptation:**

- This is not required for Quay’s initial runtime/engine wrapper, but the **plan/validate-then-write** and **metadata/verification/provenance** ideas are useful if Quay later supports artifact import/creation: deterministic, audited, collision-checked, signed/hashed artifacts, never untrusted auto-download (`RT-03`/`28`/`45`, `Q53`).
- Keep any conversion/quantization tooling outside runtime core; it belongs to model tooling/adapters and must not become a policy/authority or P2P dependency.

## 4. Patterns to adopt, adapt, and reject

### Adopt (with Quay boundaries)

- Narrow engine adapter interface with isolated worker/subprocess capability and explicit lifecycle/health/stream/cancel/error mapping.
- Host-local resource-aware scheduler with bounded queues, keep-alive/idle expiry, admission/backpressure, OOM/device/restart recovery, and accurate effective-config reporting.
- Immutable content-addressed model artifacts + manifest/version/variant/compatibility/deprecation/provenance metadata; explicit runner/engine/platform selection.
- **Declared-vs-effective capability model** with artifact metadata + live probes, inferred capabilities marked with evidence, honesty and refusal.
- Optional model-family rendering/parsing/tool/thinking layer behind adapters, with explicit effective options and no silent truncation/clamps.
- Streaming/disconnect/cancellation propagation, session-scoped prompt/KV caches, bounded buffers, token/step/timing observability, and structured health states.
- Minimal subprocess environments, egress hardening primitives, attribution-safe error mapping, session-scoped/disabled shared caches.
- Offline mock/injectable testing, fault injection, renderer/parser golden tests (if adopted), metadata-cache discipline, integration tests as opt-in validation.
- Local-only secure default binding/authentication/origin checks, bounded redacted debug logging, and no default pprof/prompt-body exposure.

### Adapt carefully (DICE differences)

- **Shared runner/model host:** Ollama shares runner slots, prompt/prefix cache (`CachePrompt:true`), MLX on-disk KV caches, process-global grammar cache, shared subprocess stderr/environment, and global OOM eviction. Quay must isolate per-agent/session KV/context/memory/credentials/quarantine and treat weights-only sharing as the safe default (`RT-08`/`42`, `ENG-04`).
- **Scheduler policy:** Ollama’s heuristics/eviction/thresholds/context tiers/parallel slot multiplication are implementation choices; Quay needs configurable, auditable policy, no hard-coded notional thresholds, per-agent accounting for cross-session recovery blast radius, and no central mission planner.
- **Log-based inference:** Ollama extracts resources/errors partly from logs (with explicit degradation warning); Quay needs structured engine reports/errors with log parsing only as marked fallback.
- **Availability-first recovery:** Quay must fail closed, honor containment/quarantine, and emit audit/evidence before restart/fallback; recovery blast radius policy-controlled.
- **Renderers/parsers/grammar:** huge model-family code footprint; Quay should keep a metadata/adapter boundary and define three-way ownership (engine template vs Go renderer vs inspection/grammar) without vendor/family branches in core/Linkport contract.
- **Remote/cloud:** first-class closed providers are needed, but must be explicitly configured/allowed with egress/secret/version policy and no implicit fallback.
- **Debug/API surface:** useful local/API patterns, but Quay’s primary contract is Linkport; local service must be thin, authenticated, secure, and avoid default prompt/body logging/pprof exposure.
- **Logprob/usage semantics:** explicit units/scale and cached-token accounting are required for deep-hook/observability contracts.

### Reject / do not copy

- Copying Ollama code, model-family templates/parsers wholesale, or its exact runner CLI/log regexes.
- Treating a shared model runner/slot queue or shared prompt/KV/grammar cache as sufficient per-agent isolation for DICE.
- Making Quay/PASO a cloud-hosted or global registry/central scheduler/global-truth system; assuming network/cloud availability.
- Allowing model-specific behavior/options to bypass Linkport capability, authority/constraint/mode, or telemetry/ground-truth boundaries.
- Logging prompts/context/credentials/evaluator data by default; returning raw engine/provider errors/credentials to agent-visible paths; relying on key-substring log redaction for secrets; inheriting the full host environment into engine subprocesses.
- Hard-coding DICE notional metrics/targets or Ollama hardware thresholds as fixed requirements.
- Automatically downloading/untrusted model artifacts or implicitly calling external providers.

## 5. Mapping to Quay requirements and roadmap

No new requirement IDs are proposed from this exploration; the useful patterns map onto existing Quay requirements and upcoming milestones:

- **M1 engine contract/runtime core:** inform `IF-09`/`IF-10`, `ENG-01..ENG-14`, `RT-02`–`RT-05`, `RT-07`: narrow engine interface, subprocess reference adapter, health/stall/cancel, typed errors/resources, live probes, declared-vs-effective capability, effective config, session/turn/KV handles, minimal-env adapter obligation.
- **M2 Linkport binding/composition:** inform `IF-02`/`IF-16`, `RT-29`/`RT-34`/`RT-35`: structured error/visibility mapping, local service/composition security, explicit wiring, no API compatibility layer in contract.
- **M3 sessions/context/KV/memory/open-deep hooks:** inform `RT-08`–`RT-13`, `RT-20`, `RT-37`/`RT-38`/`RT-41`/`RT-46`, `ENG-04`/`ENG-05`, `IF-05`/`IF-10`: per-agent KV/context/prompt-cache/disk-KV isolation, snapshot/rollback/quarantine, context diagnostics, typed deep hooks with units/dtype, proxy/representation metadata; explicitly diverge from Ollama’s request-shared runner slots and caches.
- **M4 control/telemetry/containment:** inform `RT-19`/`RT-21`–`RT-24`/`RT-26`–`RT-33`/`RT-36`/`RT-39`/`RT-40`/`RT-42`/`RT-43`/`RT-47`, `IF-06`–`IF-08`/`IF-11`/`IF-12`: structured health/events, fan-in/redaction, containment stop/cancel/egress, model/authority gates, no prompt-body logging by default, structured trust/quarantine evidence, minimal env/attribution-safe errors.
- **M5 scheduling/resources/adapters/reproducibility:** inform `RT-14`–`RT-18`/`RT-44`/`RT-45`, `ENG-08`, `IF-07`/`IF-13`: host-local scheduler/resource accounting/keepalive/OOM/VRAM recovery, parallel slot × context accounting, cross-session recovery blast-radius policy, capacity/load harness, config/assumption bundle, llama.cpp/closed adapters, model store/manifest compatibility/variants/deprecation, service security.
- **M6 conformance/scenarios (implemented):** `ENG-15`, `IF-14`, `RT-33`/`RT-44`: offline conformance suite, mock runner/scheduler tests, fault injection (prompt-cache bleed/OOM blast-radius/logprob units/unattributed logs/capability drift), scenario 1–3 validation with deterministic external stubs, queue/backpressure/concurrency and security/visibility negatives, observability/scale evidence, no certification overclaim; renderer/parser golden tests remain conditional on adopting that layer.

## 6. Suggested open decisions to fold into future ADRs/tasks

1. Should Quay’s reference llama.cpp adapter use subprocess/loopback HTTP isolation (Ollama-style) or FFI/in-process, and how are per-session KV/context/prompt-cache/on-disk-checkpoint isolation and cancellation enforced across that boundary?
2. Where is model-specific rendering/parsing/tool/structured-output/grammar ownership (engine template vs Go renderer vs `/apply-template` inspection/outer compatibility adapter), and how is effective template/config/truncation recorded? Ollama’s three-way split is evidence, not a mandate.
3. What local model artifact/manifest/registry format and compatibility metadata should Quay support (content-addressed blobs, manifest layers/lists including `draft`/embed artifacts, variant selection, version/deprecation/license/provenance), and how are untrusted updates verified?
4. What local-service transport/auth/redaction/logging policy applies (actual inbound auth/mTLS/loopback/Unix socket, host/origin checks for all binds, no default pprof/prompt-body logs, bounded/rotated debug artifacts)?
5. What resource/eviction/keep-alive/OOM/thermal/parallel-slot/context-multiplication policy is configurable vs fixed, how is cross-session recovery blast radius controlled/accounted, and how is effective configuration reported to Linkport resource/trust enforcement without hard-coded notional thresholds?

These are candidates for the next ADR/design pass and are not yet resolved in the roadmap.

## 6a. M5 implementation decisions recorded in ADR-0003

The reference llama.cpp adapter uses the subprocess/loopback-HTTP boundary (no fork) with loopback-only transport, `Proxy: nil`, `DisableKeepAlives`, `--offline`/`--no-webui`, minimal allowlisted environment, discarded stdout/stderr, no default `-ngl`/`-t`, explicit-only context/batch/parallel options, disabled-by-default caches with session-keyed `(SessionID, MemoryScope)` opt-in, server/bridge chat-template path (no silent Go render), and an optional configured deep-hook bridge; grammar request-body/Go fallback and randomized multimodal markers remain documented extensions. The closed/shallow provider adapter uses an injected provider-neutral client, honest deep refusal, version/deprecation metadata, and no hidden egress/credentials. See [ADR-0003](../architecture/decisions/ADR-0003-engine-adapter-constraints.md).

## 7. Ollama source reading list

Inspected at `f15458bf6` (`v0.40.24-rc2`):

- Server/scheduler: `server/sched.go`, `server/sched_test.go`, `server/routes.go`, `server/model.go`, `server/model_list.go`, `server/model_show_cache.go`, `server/model_caches.go`, `server/images.go`, `server/create.go`, `server/auth.go`, `server/inference_request_log.go`
- Engine/process wrapper: `llm/server.go`, `llm/llama_server.go`, `llm/status.go`, `llm/model_split.go`, `llm/llama_server_test.go`, `mlxrunner/*`
- Store/manifests/build: `manifest/layer.go`, `manifest/manifest.go`, `manifest/paths.go`, `fs/gguf/*`, `fs/safetensors/*`, `create/*`, `compatmigrate/*`
- Models/capabilities/rendering: `model/renderers/*`, `model/parsers/*`, `template/*`, `tools/*`, `thinking/*`, `parser/*`, `format/*`
- Device discovery: `discover/*`, `ml/device.go`
- API/compatibility: `api/types.go`, `api/client.go`, `middleware/*`
- Config/ops/tests: `envconfig/config.go` (including KV-cache variables and `NoCloudSource`), `server/routes.go` host/CORS middleware, `integration/concurrency_test.go`, `integration/max_queue_test.go`, `docs/development.md`

## Appendix: source evidence anchors (load-bearing claims)

| Claim | Evidence at observed revision |
|---|---|
| Public capability narrowing vs serving capability | `server/images.go:170-186` (`publicCapabilities` comment), `:605` (`CheckCapabilities`), `server/model_list.go:210`, `server/routes.go:1981` |
| Template/name capability heuristics | `server/images.go:257-284`, `:640-645` |
| Local API auth gap / registry auth only | `server/auth.go:59-62`; `envconfig.UseAuth` consumed in `api/client.go:119,184`; no inbound `/api/*` auth in `server/` |
| Host check loopback-only; permissive CORS; default pprof | `server/routes.go:2355-2391`, `envconfig/config.go:86-109`, `server/routes.go:2399-2401`, `:2573-2592` |
| Runner flags: GPU/thread only explicit; Jinja toggle; grammar request body | `llm/llama_server.go:427-428`, `:463-477`, `:861-872`, `:1503-1525`, `:1776-1803`, `:2066-2110` |
| Egress/media hardening | `llm/llama_server.go:219-226`, `:427-428`, `:263-270`, `:1805-1823` |
| Scheduler key; max models; keep-alive semantics | `server/sched.go:145-169`, `:347-349`; `envconfig/config.go:129-144`; `sched.go:446-453` |
| Heuristic thresholds/context ladders | `server/sched.go:614`, `:1121`, `:943`, `:1292`, `:878-879`, `:1567`, `:974-983`; `server/routes.go:2629-2636` |
| Reload checks; slot/context multiplication; global OOM eviction; VRAM recovery wait | `server/sched.go:1458-1512`, `:565-572`, `:1719-1748`, `:1522-1580`; `llm/llama_server.go:429`, `:1058` |
| Shared prompt/KV/grammar caches; env inheritance | `llm/llama_server.go:1755`, `:1527-1604`, `:513`; `envconfig/config.go:222-234` |
| Log capture/redaction/attribution and degradation warning | `llm/status.go`; `llm/server.go:36-57`, `:123-149`; `llm/llama_server.go:1169-1177`, `:639-646`, `:1985-1987`, `:2006-2021` |
| Usage/logprob semantics | `llm/llama_server.go:1701-1706`, `:2025-2064` |
| Prompt truncation/clamps/min context floor | `llm/llama_server.go:309-352`, `:375-385`, `:124-145`; `server/sched.go:226-232` |
| Manifest layers/variant selection/deprecation | `manifest/layer.go:22-36`, `manifest/manifest.go` (`runnerPreferences`, manifest list selection); `llm/llama_server.go:447-450`, `server/model.go:68` |
| Metadata cache discipline/effective cloud config | `server/model_show_cache.go`; `envconfig/config.go:463-480` |
| Request-body debug logging unbounded | `server/inference_request_log.go` |

Back to [Reference Home](Home.md) · [Quay documentation](../Home.md)

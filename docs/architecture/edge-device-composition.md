---
title: Edge Device Composition — Single Binary, Config Manifests, and Hugging Face Models
status: active
tags: [quay, architecture, edge, deployment, huggingface, configuration, launcher]
---

# Edge Device Composition — Single Binary, Config Manifests, and Hugging Face Models

Design guidance for connecting a device (drone, laptop, submarine, vehicle, sensor node, relay) to the LatentLink system through one understandable entrypoint and one node configuration, while preserving the core Quay/Linkport/PASO boundaries and independent external product repos.

## 1. Core boundaries and `cmd/*` ownership

**Do not put every external product under `cmd/*` in Quay, Linkport, or PASO just because it can integrate with them.** That would turn the core repos into monoliths and break the distinction between:

- **Core products:** Quay (onboard inference runtime/engine seam), Linkport (local adaptor contract/endpoint/ports/conformance), PASO (P2P overlay/transport).
- **External products/services** integrated through ports/adapters: Muster (TA1), Helm (TA2), Mandate (authority/policy), Vouch (trust/revocation), Lookout (resilience/emergence monitoring), Sandtable (TA3 evaluation), Beacon (telemetry/audit), Bridge (mission/oversight UI), Drydock (model registry/supply chain), Governor, Keyring, Keel, etc.

### Dependency direction

```text
external product/service  →  Linkport/Quay/PASO public contracts/ports
                 adapter  →  maps external types to contract types
composition root / launcher  →  chooses concrete implementation
```

Not:

```text
Quay/Linkport core  →  imports Muster/Helm/Mandate/etc.
```

Quay/Linkport/PASO core must not import external product packages. External repos depend only on public contracts/ports/facades where needed and remain independently reusable.

### What belongs where

| Location | Owns |
|---|---|
| Quay `engine/`, `runtime/`, `adapters/` | Pure engine contract, onboard runtime, reference/real engine adapters, Linkport driving binding, composition constructors |
| Quay `cmd/quay` | Thin composition-root entrypoint for Quay itself (validate config, load model, run single-node/simple mode, no business logic) |
| Linkport `cmd/*` | Conformance CLI, simulation demo, reference composition roots for Linkport; never Quay runtime hosting/policy/transport |
| PASO `cmd/*` | Overlay daemon/simulator/reference entrypoints for PASO; never coordination/control/simulation semantics |
| External repo `cmd/<product>` | Standalone product binary for that external component (e.g. `cmd/muster`, `cmd/helm`, `cmd/drydock`) plus reusable packages |
| Suite/launcher repo `cmd/convoy` | Single user-facing edge-node entrypoint: config validation, wiring, v1 embedded providers (sidecar/remote only after a provider-protocol decision), supervision, model preparation coordination |
| Core reference adapters/mocks | Only where a contract needs a shipped reference implementation and tests (e.g. mock engine, llama.cpp adapter, closedprovider adapter) |

Recommended suite/launcher repo name: **`LatentLink/convoy`** (`cmd/convoy`). Quay/Linkport/PASO remain focused products; Convoy is the optional bundled node UX. External repos remain standalone because they each have their own `cmd/*` and reusable packages; Convoy is only one composition.

## 2. Single entrypoint vs single monolithic binary

**The single entrypoint/config vision makes sense. A single monolithic codebase does not.**

User experience target:

```bash
convoy validate --config node.yaml
convoy run --config node.yaml
```

Convoy owns the `validate`/`run` config-manifest UX. `cmd/quay` is currently a flag-based thin CLI with no subcommands or config file; adding a thin `quay --config` adapter is optional future work, not an existing capability.

```text
one node launcher / composition binary (Convoy)
  ├── embeds or talks to Quay runtime          (onboard inference)
  ├── embeds or talks to Linkport endpoint     (agent contract/local adaptor)
  ├── embeds or talks to PASO overlay          (P2P transport)
  ├── optionally embeds or supervises local sidecars:
  │     Muster (TA1), Helm (TA2), Mandate (policy), Vouch (trust),
  │     Beacon (telemetry), Drydock (model registry), etc.
  └── resolves config + model; validates, wires, supervises, shuts down
```

### Deployment forms

1. **Compiled single binary (with caveat)** — Convoy can import selected external Go product packages plus Quay/Linkport/PASO public APIs and produce one binary. This is practical only when the engine is in-process (custom engine adapter). The shipped Quay llama.cpp adapter runs `llama-server` as an out-of-process HTTP/subprocess engine, and Quay composition roots may not import third-party/vendor transport libraries, so a literal static binary does not include llama-server. The realistic edge artifact is a **bundle or OCI image** containing Convoy + llama-server/engine + prepared model files + config.
2. **Single entrypoint with sidecars** — Convoy launches/observes local sidecar binaries (or connects to remote services after a protocol exists). Best for independent release cycles, process isolation/crash containment, debugging, and reuse of standalone products unchanged.
3. **Hybrid** — embed small/essential providers; supervise or keep out-of-process heavy/optional providers (including llama-server).

**v1 integration constraint:** Linkport ports are currently in-process Go interfaces with no server/RPC surface. Several provider claims in earlier drafts were directionally wrong: control-apply is a Quay binding method (not a Linkport port), trust signals are host-local (`Host.ApplyTrustSignal*`), runtime-origin telemetry stays in the in-process telemetry hub (poll-only in v1; only endpoint events can go through the binding `EventSink` export path), and there is no remote trust/control administration protocol. Therefore **v1 provider modes are embedded-only**. `sidecar`/`remote` modes require an explicit versioned provider protocol/ADR (or the provider must be invoked through an existing port implemented in-process) before being declared supported.

### Order-0 contract decisions (prerequisites before external repos depend on them)

- **Linkport decisions:** rogue failure-signal type; coordination inbox/outbox and single-serialized-drainer convention; peer-identity↔payload binding; control-apply/control-result northbound path (or embedded-only decision); runtime-telemetry export seam (or embedded poller); typed deep-hook port (or embedded-only decision); provider wire protocol if sidecar/remote is ever wanted.
- **Quay decisions:** model-artifact spec (open question 26), explicit rule that `engine.ModelDescriptor` stays adapter-derived, and the node-config/model-artifact conversion contract between Drydock and Convoy/engine adapters.
- **PASO v0 scope:** implement transport plus the blocking Linkport-bridge gaps — identity binding (P2P-22), single coordination drainer (P2P-23), and quarantine=no-egress (P2P-24). PASO currently has documentation/planning only.
- **Convoy ownership:** owns the single coordination drainer loop and the quarantine/egress gate wiring in composition; Muster consumes CoordinationPort through the Linkport endpoint, never bypassing the bridge/evaluator-only refusal.

## 3. Node config manifest

The config is the sum of everything needed to bring up the node, but should be a **schema-versioned node manifest** that references providers and separates core settings from provider-specific settings — not a kitchen-sink of algorithm logic in core.

The authoritative node-manifest v1 schema is maintained in `LatentLink/convoy` at `docs/reference/node-manifest.md`. Drydock emits a `drydock-model/v1` model-artifact spec, **not** an `engine.ModelDescriptor`; the engine adapter constructs/owns the descriptor and Convoy validates it offline. Sketch reflecting that contract:

```yaml
version: v1
node:
  id: edge-07
  runtime:                         # maps to Quay runtime.Config; documented mapping/defaults owned by Convoy
    environment: field
    runtime_version: "1.0.0"
    parallel_slots: 1
    context_window_per_slot: 32768
    truncation_policy: prefix_keep
    prompt_cache_mode: default
    timebase: {id: runtime-utc}
    max_sessions: 128
    max_sessions_per_scope: 64
    session_idle_ttl: 0
    kv_checkpoint_dir: /var/lib/quay/kv
    kv_checkpoint_retention: 8
    kv_checkpoint_max_bytes: 16777216
    max_context_bytes: 4194304
    max_artifact_bytes: 4194304
    max_evicted_snapshots: 64
    max_evicted_snapshot_bytes: 8388608
    adapter_cancel_timeout: 5s
    trust_max_clock_skew: 5m
    containment_max_events: 0      # 0 normalizes to Quay default (not disabled)
    telemetry_retention: 1024
    max_concurrent_requests: 1
    max_queued_requests: 64
    per_session_max_concurrent: 0  # 0 = unset/no cap
    per_session_max_queued: 0      # 0 = unset/no cap
    fallback_models: {}
    recovery: {blast_radius: session, recent_window: 5m, auto_recover_on_failure: false, auto_recover_cooldown: 30s}

models:
  - id: scout-model
    version: "1.0.0"
    hash: sha256:...
    format: gguf                    # prepared artifact format; source may be safetensors
    profile: open_deep
    source: hf://org/model@<pinned-revision>  # Drydock resolves/prepares offline
    model_spec: /var/lib/quay/models/scout/spec.json  # drydock-model/v1; digest must match models[].hash
    engine:
      kind: llamacpp
      mode: subprocess              # subprocess | http_external (explicit)
      binary_path: /usr/local/bin/llama-server
      host: 127.0.0.1               # literal loopback required for subprocess
      port: 8080                    # required 1..65535; no silent default
      model_path: /var/lib/quay/models/scout/model.gguf
      # http_external uses base_url: http://127.0.0.1:<port> instead
      launch: {gpu_layers: 0, threads: 4, context_size: 32768, batch_size: 512, parallel_slots: 1, env_allowlist: [PATH, HOME]}
    context_window: 32768
    max_input_tokens: 8192
    modalities: [text]              # v1 text-only; VLM/VLA adapters are future work
    # capabilities/caches/tokenizer/template are adapter-derived/verified expectations, not arbitrary inputs
    resource_envelope:
      - {kind: memory, unit: bytes, limit: 4294967296, priority: 1}

agents:                            # one Linkport endpoint/binding per agent; optional shared host/handle
  - adaptor_id: edge-07
    agent_id: scout-agent
    profile: open_deep
    services: []

transport:
  paso:
    enabled: false                 # v1 laptop slice: disabled; PASO v0 required before enabling

providers:                         # v1: embedded-only until a versioned provider protocol exists
  coordination: {mode: embedded, config: ...}
  control:      {mode: embedded, config: ...}
  authority:    {mode: embedded, config: ...}
  trust:        {mode: embedded, config: ...}
  telemetry:    {mode: embedded, config: ...}
  evaluator:    {mode: embedded, config: ...}
  model_registry: {mode: embedded, config: ...}
```

**Validation:** `convoy validate` must construct the selected engine adapter offline, call the adapter-owned `Descriptor()`, and validate it (`engine.ModelDescriptor.Validate`) plus `adapter.Validate(ctx, descriptor)` and manifest sufficiency — with **no probes and no side effects**. Probe↔manifest agreement requires a loaded handle and runs during `run` after load/warm (or `validate --probe`, documented as loading the engine). `validate` must not accept a manifest that only partially fills required descriptor fields. Convoy must pass `adapter.Descriptor()` into `composition.Model{Adapter, Descriptor}` and enforce cross-artifact agreement (`drydock-model/v1`, spec digest/artifacts[].digest == `models[].hash` and resolved path). Capabilities/caches are adapter-derived validation expectations; e.g. `HTTPProtocol` reports `prompt_prefix` and `on_disk_kv_checkpoints` disabled, and session prompt/KV cache requires a validated partition transport. Quay `LoadModel` currently passes no device assignment and llama.cpp launch has no device flag, so `device` is not a supported current seam. Runtime config remains immutable after `NewHost`; changing it requires restart. `Governor` therefore consumes resource/health reports and uses lifecycle calls (`Load`/`WarmUp`/`Unload`/`RestartModel`/`Recover`) rather than mutating runtime config in place.

Config rules:

- **Schema version + strict validation:** reject unknown/misspelled fields; validate the whole graph before side effects; `validate --config` dry-run/print effective config.
- **Secrets are references, not inline values:** e.g. `secret_ref: keyring://...`; redact on output/logging; no prompts/secrets in logs.
- **Explicit provider modes:** v1 uses `embedded` only; `sidecar`/`remote` are reserved until a versioned provider protocol or port surface exists. Required providers fail closed if missing; optional providers degrade explicitly.
- **Effective config fingerprint:** record config hash/version/provider modes/model identity in telemetry/repro bundles.
- **Reload boundaries:** immutable startup fields (model, endpoint bind, identity) require restart; only safe fields reload later.
- **No policy/algorithm logic in config:** config selects providers and supplies parameters; Muster/Helm/Mandate own algorithms/policy.
- **Offline-safe defaults:** no implicit network egress; any model download or remote provider must be explicit.

## 4. Using models directly from Hugging Face

A Hugging Face model repo typically contains:

- `.safetensors` weights (often sharded)
- `config.json` / architecture metadata
- tokenizer files
- optional chat template
- optional multimodal projector/adapters/quantization variants
- license/model card/provenance

`.safetensors` is only a **weights container**. To run it a runtime also needs architecture/config/tokenizer/template plus a backend that can load that format on the target hardware. Current Quay llama.cpp adapter wraps `llama-server` and expects a llama.cpp-loadable artifact (typically GGUF); it does not natively load `.safetensors` directly.

### Recommended model path: Drydock resolution/preparation

`Drydock` (`LatentLink/drydock`) resolves a Hugging Face model spec and prepares a runtime-ready artifact:

1. Pin an HF repo revision/commit and verify hashes; validate `model.safetensors.index.json` and per-shard hashes/sizes, total-size/disk quotas, resume, gated-repo token handling, and LFS/Xet limits where applicable.
2. Fetch into local cache/mirror (online once, or side-loaded/DTN for DDIL); prefer existing verified GGUF/quantized repos when available.
3. Read architecture/config/tokenizer/template/license/provenance. Derive `TokenizerInfo`/`ChatTemplateInfo` from the **produced artifact** (HF template may live in `tokenizer_config.json` or `chat_template.jinja`; Quay applies templates only via the engine and has no silent Go fallback).
4. Select or produce runtime variant:
   - For llama.cpp: convert/quantize `.safetensors` → GGUF using a pinned Python conversion toolchain (`convert_hf_to_gguf.py` plus its pinned dependencies) and pinned `llama-quantize`; document supported architectures and air-gap/supply-chain limits.
   - For a runtime that natively supports `.safetensors`: prepare config/tokenizer/template and emit a load spec.
   - Export-based runtimes (ONNX Runtime/TensorRT/OpenVINO) require a conversion/export step, not direct loading.
5. Emit a **Drydock model-artifact spec** (version/hash/format/variant/tokenizer/template/provenance) + resolved local artifact path. Do **not** emit `engine.ModelDescriptor` directly: Quay descriptors remain adapter-owned and are validated by Convoy through the selected engine adapter.
6. Keep the original HF reference and conversion provenance; never silently change/download model or version at runtime; no fine-tuning/adaptation (Q24/Q25 open; fixed models Q95).

User UX can still be “point at HF repo/revision (or a local HF mirror directory) and start”: Convoy invokes Drydock preparation if needed, then Quay loads the resolved artifact. For offline devices, Drydock pre-populates a local cache; runtime config points at the pinned local model, with no network access.

### Direct `.safetensors` runtimes

If a deployment requires loading `.safetensors` directly without conversion, build a custom engine adapter over a runtime that natively loads safetensors (e.g. MLX or a custom C++/Rust/Go binding). ONNX Runtime/TensorRT/OpenVINO require export/conversion from safetensors. The adapter must implement the Quay `engine.Engine` contract and declare the exact format/device/capabilities. This is a custom engine project, not a small llama.cpp adapter tweak.

### Hugging Face rules in config

- `source: hf://<org>/<repo>@<revision>` must pin a revision/commit; avoid floating `main` at runtime.
- Separate **prepare/fetch** (network allowed) from **run** (no implicit network; default offline).
- Cache keyed by repo+revision+file hashes; verify before load; support local mirror/sneakernet bundles.
- Respect model license/usage metadata in Drydock; enforce policy in Mandate/authority, not Quay core. Closed-model versions/purpose-rights are separate from open-weight Drydock; DICE expects non-latest closed models (Q42/Q56/Q89/Q96/Q106) and fixed models (Q95).
- Record model/format/variant/hash/conversion provenance in Quay model descriptors and repro/telemetry.
- Large models/shards: verify all shards, disk quotas, resumable/offline transfer, rollback/cleanup.

## 5. Device profiles

**Scope caveat:** DICE is simulation-only and excludes physical platforms/real-world experiments/hardware/GFE (`Q8`, `Q17`, `Q32`, `Q42`; `docs/stack/Home.md`). Laptop/drone/submarine are product/field deployment profiles for LatentLink, not DICE-derived requirements. DICE expects heterogeneous LLM/VLM/VLA agents and small/efficient open-weight models plus heavy use of non-latest closed models; v1 of this stack is **text-only** (existing Quay reference adapters refuse non-text). VLM/VLA and multimodal adapters are future work.

### Laptop / workstation (developer/prosumer edge)

- Compute: CPU/GPU/Metal/CUDA, moderate memory.
- Model flow: HF repo → Drydock prepare/convert (GGUF or native runtime) → local cache.
- Runtime: Quay + llama.cpp adapter or custom local engine; Linkport single/multi agent; PASO optional (off unless peer networking needed).
- Providers: embedded/local v1 (Mandate/Vouch/Lookout/Helm/Beacon); remote/sidecar only after provider protocol decisions.
- Config: single model, modest context; `convoy run --config laptop.yaml`.
- UX: one binary, one config, local-only by default.

### Drone / SWaP-constrained edge

- Compute: limited CPU/GPU/NPU, thermal/power/battery, small quantized model.
- Model flow: Drydock approves quantized variant; offline cache; OTA/DTN updates only when explicit.
- Runtime: Quay with constrained engine adapter; Governor policy for VRAM/thermal/eviction; strict resource budgets/rollback.
- Transport: PASO sparse/radio links, store-forward, relays; intermittent connectivity.
- Safety: Mandate pre-authorized leases/constraints; Vouch trust/revocation; Lookout monitoring/detection; Helm local control; Quay containment/fallback; Bridge optional remote oversight (embedded v1).
- Config: tiny model, small sessions, strict limits, no server listener, optional local sidecars or embedded providers.

### Submarine / air-gapped or comms-denied platform

- Compute: local server rack/edge cluster; no internet; occasional mission update via sneakernet/DTN.
- Model flow: Drydock offline mirror/import bundle; pinned HF revisions converted/verified before mission; no runtime downloads.
- Runtime: Quay + local engine; Linkport endpoints per agent/service; PASO store-forward/partition-tolerant mesh.
- Providers: local/embedded Muster/Helm/Mandate/Vouch/Lookout/Beacon; pre-authorized leases and cached trust/revocation; Sandtable for pre-mission validation; Bridge for briefing/after-action sync when connected. Remote/sidecar modes require provider protocol decisions.
- Config: explicit offline mode, local artifact paths, long-lived sessions/checkpoints with encryption (Keel), strict egress/containment, buffered telemetry.
- Optimal UX: Convoy single binary package plus offline model cache and machine config; no reliance on remote services during operation.

## 6. Recommended optimal approach

1. **Keep Quay/Linkport/PASO as focused reusable core products** with thin own `cmd/*`; do not absorb external products.
2. **Create standalone external repos** with reusable packages and `cmd/<product>`; integrate through Linkport/Quay/PASO public boundaries.
3. **Create a Convoy launcher/distribution repo** for the user-facing “one entrypoint/one config” node experience; v1 is embedded-provider-only with a schema-validated node manifest, effective-config fingerprinting, and provider-protocol decisions before any sidecar/remote claim. Package as a bundle or OCI image when using out-of-process llama-server; a literal static binary requires an in-process custom engine adapter.
4. **Use Drydock as the Hugging Face model on-ramp**: pin revision/fetch/verify/convert (pinned toolchain; GGUF for llama.cpp) and emit a model-artifact spec + local artifact. Add a custom direct-safetensors engine only if genuinely required; descriptors remain adapter-derived.
5. **Start with a vertical slice:** Order-0 contract decisions (including PASO v0/bridge gaps), Drydock + Convoy + Quay/Linkport + llama.cpp adapter loading a prepared HF model on a laptop (text-only, embedded providers, no PASO). Then add Beacon, Mandate/Vouch/Lookout, Muster/Helm with single-drainer coordination, and defer Sandtable/Bridge and edge hardening until their prerequisites/seams are decided.
6. Keep `.safetensors`/HF preparation outside Quay core; Quay consumes descriptors/artifacts via engine adapters and never silently downloads models or phones home.

## 7. Related planning docs

- [External and Deployment Gaps](../planning/external-deployment-gaps.md)
- [External Component and Repository Map](../planning/external-component-map.md)
- [Seed docs for external repos](../planning/external-repos/Home.md)

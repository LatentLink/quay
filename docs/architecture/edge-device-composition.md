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
- **External products/services** integrated through ports/adapters: Muster (TA1), Helm (TA2), Mandate (authority/policy), Vouch (trust/revocation), Sandtable (TA3 evaluation), Beacon (telemetry/audit), Bridge (mission/oversight UI), Drydock (model registry/supply chain), Governor, Keyring, Keel, etc.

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
| Suite/launcher repo `cmd/convoy` | Single user-facing edge-node entrypoint: config validation, wiring, optional embedded/sidecar/remote providers, supervision, model preparation coordination |
| Core reference adapters/mocks | Only where a contract needs a shipped reference implementation and tests (e.g. mock engine, llama.cpp adapter, closedprovider adapter) |

Recommended suite/launcher repo name: **`LatentLink/convoy`** (`cmd/convoy`). Quay/Linkport/PASO remain focused products; Convoy is the optional bundled node UX. External repos remain standalone because they each have their own `cmd/*` and reusable packages; Convoy is only one composition.

## 2. Single entrypoint vs single monolithic binary

**The single entrypoint/config vision makes sense. A single monolithic codebase does not.**

User experience target:

```bash
convoy validate --config node.yaml
convoy run --config node.yaml
```

(For a focused single-model Quay node, `quay validate --config ...` / `quay run --config ...` can cover the simple path; Convoy handles the full node composition.)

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

1. **Compiled single binary** — Convoy imports selected external product packages plus Quay/Linkport/PASO and produces one Go binary. Best for embedded/edge devices where one artifact is easiest to deploy. Core Quay/Linkport/PASO still do not import external packages; only Convoy does.
2. **Single entrypoint with sidecars** — Convoy launches/observes local sidecar binaries (or connects to remote services). Best for independent release cycles, process isolation/crash containment, debugging, and reuse of standalone products unchanged.
3. **Hybrid** — embed small/essential providers; supervise or remotely connect to heavier/optional providers.

For contested edge devices, the likely optimal approach is **Convoy as a thin launcher with a small set of sidecars**, with a packaged bundle/OCI image and an option to compile stable defaults in for single-artifact deployment. Even when embedded, only the launcher imports external products.

## 3. Node config manifest

The config is the sum of everything needed to bring up the node, but should be a **schema-versioned node manifest** that references providers and separates core settings from provider-specific settings — not a kitchen-sink of algorithm logic in core.

```yaml
version: v1
node:
  id: edge-07
  environment: field
  runtime:
    parallel_slots: 1
    max_sessions: 128
    max_sessions_per_scope: 64
    adapter_cancel_timeout: 5s

models:
  - id: scout-model
    engine: llamacpp-http
    source: hf://org/model@rev       # resolved/prepared by Drydock
    format: safetensors              # source format; may convert for llama.cpp
    model_path: /var/lib/quay/models/scout/scout.gguf
    context_window: 32768
    max_input_tokens: 8192
    modalities: [text]
    hash: sha256:...
    tokenizer: {name: ..., version: ...}
    chat_template: {name: ..., version: ...}
    device: gpu0
    resources: {vram: ..., memory: ...}

linkport:
  adaptor_id: edge-07
  agent_id: scout-agent
  profile: open_deep
  services: []

transport:
  paso:
    listen: unix:///run/paso.sock
    peers: []
    store_forward: true

providers:
  coordination: {mode: embedded|sidecar|remote, endpoint: ..., config: ...}
  control:      {mode: sidecar|remote, endpoint: ...}
  authority:    {mode: remote, endpoint: ...}
  trust:        {mode: remote, endpoint: ...}
  telemetry:    {mode: sidecar, endpoint: ...}
  evaluator:    {mode: remote, endpoint: ...}
  model_registry: {mode: sidecar, endpoint: ...}
```

Config rules:

- **Schema version + strict validation:** reject unknown/misspelled fields; validate the whole graph before side effects; `validate --config` dry-run/print effective config.
- **Secrets are references, not inline values:** e.g. `secret_ref: keyring://...`; redact on output/logging; no prompts/secrets in logs.
- **Explicit provider modes:** `embedded`, `sidecar`, or `remote`; required providers fail closed if missing; optional providers degrade explicitly.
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

1. Pin an HF repo revision/commit and verify hashes.
2. Fetch into local cache/mirror (online once, or side-loaded/DTN for DDIL).
3. Read architecture/config/tokenizer/template/license/provenance.
4. Select or produce runtime variant:
   - For llama.cpp: convert/quantize `.safetensors` → GGUF using a pinned conversion pipeline.
   - For a runtime that natively supports `.safetensors`: prepare config/tokenizer/template and emit a descriptor/load config.
5. Emit a Quay-compatible model descriptor + resolved local artifact path + variant/hash.
6. Keep the original HF reference and conversion provenance; never silently change model/version at runtime.

User UX can still be “point at HF repo/revision (or a local HF mirror directory) and start”: Convoy invokes Drydock preparation if needed, then Quay loads the resolved artifact. For offline devices, Drydock pre-populates a local cache; runtime config points at the pinned local model, with no network access.

### Direct `.safetensors` runtimes

If a deployment requires loading `.safetensors` directly without conversion, build a custom engine adapter over a runtime that supports it (e.g. MLX, ONNX Runtime, TensorRT/OpenVINO export, custom C++/Rust/Go binding). The engine adapter must implement the Quay `engine.Engine` contract and declare the exact format/device/capabilities. This is a custom engine project, not a small llama.cpp adapter tweak.

### Hugging Face rules in config

- `source: hf://<org>/<repo>@<revision>` must pin a revision/commit; avoid floating `main` at runtime.
- Separate **prepare/fetch** (network allowed) from **run** (no implicit network; default offline).
- Cache keyed by repo+revision+file hashes; verify before load; support local mirror/sneakernet bundles.
- Respect model license/usage metadata in Drydock; enforce policy in Mandate/authority, not Quay core.
- Record model/format/variant/hash/conversion provenance in Quay model descriptors and repro/telemetry.
- Large models/shards: verify all shards, disk quotas, resumable/offline transfer, rollback/cleanup.

## 5. Device profiles

### Laptop / workstation (developer/prosumer edge)

- Compute: CPU/GPU/Metal/CUDA, moderate memory.
- Model flow: HF repo → Drydock prepare/convert (GGUF or native runtime) → local cache.
- Runtime: Quay + llama.cpp adapter or custom local engine; Linkport single/multi agent; PASO optional (off unless peer networking needed).
- Providers: many embedded/local (Mandate/Vouch/Helm/Beacon), remote optional.
- Config: single model, modest context; `convoy run --config laptop.yaml`.
- UX: one binary, one config, local-only by default.

### Drone / SWaP-constrained edge

- Compute: limited CPU/GPU/NPU, thermal/power/battery, small quantized model.
- Model flow: Drydock approves quantized variant; offline cache; OTA/DTN updates only when explicit.
- Runtime: Quay with constrained engine adapter; Governor policy for VRAM/thermal/eviction; strict resource budgets/rollback.
- Transport: PASO sparse/radio links, store-forward, relays; intermittent connectivity.
- Safety: Mandate pre-authorized leases/constraints; Vouch trust/revocation; Helm local control; Quay containment/fallback; Bridge optional remote oversight.
- Config: tiny model, small sessions, strict limits, no server listener, optional local sidecars or embedded providers.

### Submarine / air-gapped or comms-denied platform

- Compute: local server rack/edge cluster; no internet; occasional mission update via sneakernet/DTN.
- Model flow: Drydock offline mirror/import bundle; pinned HF revisions converted/verified before mission; no runtime downloads.
- Runtime: Quay + local engine; Linkport endpoints per agent/service; PASO store-forward/partition-tolerant mesh.
- Providers: local/embedded Muster/Helm/Mandate/Vouch/Beacon; pre-authorized leases and cached trust/revocation; Sandtable for pre-mission validation; Bridge for briefing/after-action sync when connected.
- Config: explicit offline mode, local artifact paths, long-lived sessions/checkpoints with encryption (Keel), strict egress/containment, buffered telemetry.
- Optimal UX: Convoy single binary package plus offline model cache and machine config; no reliance on remote services during operation.

## 6. Recommended optimal approach

1. **Keep Quay/Linkport/PASO as focused reusable core products** with thin own `cmd/*`; do not absorb external products.
2. **Create standalone external repos** with reusable packages and `cmd/<product>`; integrate through Linkport/Quay/PASO public boundaries.
3. **Create a Convoy launcher/distribution repo** for the user-facing “one binary/one config” node experience; support embedded, sidecar, and remote provider modes, with config schema validation and effective-config fingerprinting.
4. **Use Drydock as the Hugging Face model on-ramp**: pin/revision/cache/verify/convert (e.g. GGUF for llama.cpp) and emit model descriptors/artifacts. Add a custom safetensors-loading engine only if direct loading is genuinely required.
5. **Start with a vertical slice:** Convoy + Drydock + Quay/Linkport + llama.cpp adapter loading a prepared HF model on a laptop; then add Mandate/Vouch/Beacon, Muster/Helm, Sandtable/Bridge, and edge hardening (Governor/Keyring/Keel/Bollard).
6. Keep `.safetensors`/HF preparation outside Quay core; Quay consumes descriptors/artifacts via engine adapters and never silently downloads models or phones home.

## 7. Related planning docs

- [External and Deployment Gaps](../planning/external-deployment-gaps.md)
- [External Component and Repository Map](../planning/external-component-map.md)
- [Seed docs for external repos](../planning/external-repos/Home.md)
- [External component map](../planning/external-component-map.md)

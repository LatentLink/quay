---
title: Convoy — Single-Binary Node Launcher and Config Manifest
status: seed
tags: [latentlink, convoy, seed, launcher, composition, configuration, edge, huggingface]
---

# Convoy — Single-Binary Node Launcher and Config Manifest

**Suggested repo:** `LatentLink/convoy` · **standalone entrypoint:** `cmd/convoy`  
**Tagline:** User-facing edge-node entrypoint: one binary/node config that validates, resolves/prepares models, wires Quay/Linkport/PASO and optional embedded/sidecar/remote providers, and supervises lifecycle.

> Seed doc to move into `convoy/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

Composition/distribution layer over Quay (`00`/`04`), Linkport (`04`/local adaptor), PASO (`01`), and external providers; not a DICE algorithm layer.

## Mission

- Provide `convoy validate`/`convoy run` (and related subcommands) over a schema-versioned node manifest.
- Resolve/prepare Hugging Face models through Drydock, wire selected external providers in embedded/sidecar/remote modes, supervise sidecars/health/restart/shutdown, and expose one coherent deployment experience for laptop, drone, submarine, and other edge devices.

## Non-goals / boundaries

- No external algorithms in Convoy; no inference engine/runtime implementation; no policy/ROE (Mandate), coordination/control (Muster/Helm), simulation (Sandtable), trust logic (Vouch), or ground truth.
- Do not make Quay/Linkport/PASO core import external product packages; only launcher/composition root imports/wires them.
- Do not silently download models or phone home at runtime; no unvalidated sidecar command execution.

## Integration points

- Quay public/runtime facade, engine adapters, composition; Linkport contract/ports/endpoint; PASO public transport/daemon; external product public packages via embedded build or sidecar/remote process protocol; Drydock model preparation; Keyring/Keel/Governor/Beacon/Bollard optional providers.
- `cmd/convoy` launcher binary; `internal/wiring/`, `config/` schema/validation, `models/` Drydock integration, `providers/` embedded/sidecar/remote, `packaging/` single binary/OCI/bundle.

## Concerns

- Config schema/version/defaults/unknown-field rejection, effective-config fingerprint, secret refs/redaction, provider dependency/startup order/fail-closed semantics, sidecar supervision/health/restart, local IPC/auth, model HF source/preparation/offline cache, .safetensors vs converted GGUF, device profiles (laptop/drone/submarine), resource limits, offline/DDIL operation, clean shutdown.

## Standalone / prosumer reuse

- One-command local AI node on a laptop/home server: HF model resolution → local Quay/Linkport endpoint → optional local sidecars; later multi-device LAN/mesh via PASO.

## Initial repo layout

- `cmd/convoy/`; `config/` (schema/validate/effective), `wiring/` (Quay/Linkport/PASO/providers), `providers/` (embedded/sidecar/remote), `supervisor/`, `packaging/`, `docs/` seeded from this doc + the Quay edge-device composition design.

## Initial work items / acceptance

- Write node-manifest schema v1 and validation/effective-config output; define provider mode interfaces and required/optional startup graph.
- Build laptop vertical slice: config `source: hf://...` → Drydock prepare → Quay+llama.cpp → Linkport endpoint → `convoy run` summary; `validate` dry-run.
- Add sidecar supervisor/health/shutdown and remote provider mode; test failure/rollback/secret-redaction/offline behavior.
- Add device profile presets/docs (laptop, drone, submarine) and packaging (single binary + sidecar bundle/OCI).

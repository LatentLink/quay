---
title: Convoy — Single-Binary Node Launcher and Config Manifest
status: seed
tags: [latentlink, convoy, seed, launcher, composition, configuration, edge, huggingface]
---

# Convoy — Single-Binary Node Launcher and Config Manifest

**Suggested repo:** `LatentLink/convoy` · **standalone entrypoint:** `cmd/convoy`  
**Tagline:** User-facing edge-node entrypoint: one entrypoint/node config that validates, resolves/prepares models, wires Quay/Linkport and v1 embedded providers, and supervises lifecycle/package deployment.

**DICE relationship:** Deployment/composition launcher (single entrypoint/node-config UX); not a DICE algorithm layer.

> Seed doc to move into `convoy/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

Deployment/composition launcher over Quay (`00`/`04`), Linkport (`04`/local adaptor), PASO (`01`, once v0 exists), and external providers; not a DICE algorithm layer. Owns the single coordination drainer loop and quarantine/egress gate wiring in composition.

## Mission

- Provide `convoy validate`/`convoy run` (and related subcommands) over a schema-versioned **node manifest v1** (`models[]`, `agents[]`, complete `runtime.Config` mapping, providers embedded-only in v1).
- Resolve/prepare Hugging Face models through Drydock; construct selected engine adapter offline during `validate` and validate its adapter-owned `ModelDescriptor` + probe↔manifest agreement; own single coordination drainer and egress-gate wiring; expose one coherent deployment experience for laptop, drone, submarine, and other edge devices.
- Package edge deployments as a bundle/OCI image (Convoy + engine server + model + config); a literal static binary only makes sense with an in-process engine adapter.

## Non-goals / boundaries

- No external algorithms in Convoy; no inference engine/runtime implementation; no policy/ROE (Mandate), coordination/control (Muster/Helm), simulation (Sandtable), trust logic (Vouch), monitoring (Lookout), or ground truth.
- Do not make Quay/Linkport/PASO core import external product packages; only launcher/composition root imports/wires them.
- Do not silently download models or phone home at runtime; no unvalidated sidecar command execution. v1 is **embedded-only**; sidecar/remote modes require a versioned provider protocol/ADR; PASO is disabled until PASO v0/bridge gaps exist; text-only models in v1.
- Do not bypass the Linkport endpoint/bridge for coordination, evaluator-only refusal, or quarantine=no-egress.

## Integration points

- Quay public/runtime facade, engine adapters, composition; Linkport contract/ports/endpoint (in-process interfaces); PASO public transport/daemon only after PASO v0; external product public packages embedded in v1; Drydock model preparation; Keyring/Keel/Governor/Beacon/Bollard optional. Known v1 limits: control-apply is a Quay binding method not a port, trust signals are host-local `Host.ApplyTrustSignal*`, runtime telemetry is poll-only (endpoint EventSink export is available); sidecar/remote require Order-0 provider protocol decisions.
- `cmd/convoy` launcher; `internal/wiring/`, `config/` (node-manifest schema owner), `models/` Drydock integration, `providers/` embedded v1 (sidecar/remote reserved), `supervisor/`, `packaging/` bundle/OCI (single binary only with in-process engine).

## Concerns

- Config schema/version/defaults/unknown-field rejection, effective-config fingerprint, secret refs/redaction, required provider fail-closed semantics, model HF source/preparation/offline cache, `.safetensors`→GGUF conversion/toolchain vs custom native-safetensors engine, descriptor validation via engine adapter, device profiles (laptop/drone/submarine; product scope not DICE-derived), resource limits, offline/DDIL operation, clean shutdown, bundle/OCI packaging.

## Standalone / prosumer reuse

- One-command local AI node on a laptop/home server: HF model resolution → local Quay/Linkport endpoint → optional local sidecars; later multi-device LAN/mesh via PASO.

## Initial repo layout

- `cmd/convoy/`; `config/` (schema/validate/effective), `wiring/` (Quay/Linkport/PASO/providers), `providers/` (embedded/sidecar/remote), `supervisor/`, `packaging/`, `docs/` seeded from this doc + the Quay edge-device composition design.

## Initial work items / acceptance

- Write node-manifest v1 schema with `models[]`, `agents[]`, complete `runtime.Config` mapping, explicit engine mode (`subprocess`/`http_external`), embedded-only provider config, and effective-config output; ensure `validate` constructs engine adapter offline and validates descriptor/probes.
- Build laptop vertical slice: config `source: hf://...` → Drydock prepare → Quay+llama.cpp → Linkport endpoint → `convoy run` JSON summary; embedded-only, no PASO, text-only; add fixture-based tests.
- Fix single-binary claim: package bundle/OCI (Convoy + llama-server + model + config) unless using an in-process custom engine adapter.
- After Order-0 provider/PASO/control/trust/telemetry protocol decisions, add supervisor/sidecar/remote modes and device presets (laptop/drone/submarine; no physical-platform DICE claim).

---
title: Drydock — Model Registry and Hugging Face On-Ramp
status: seed
tags: [latentlink, drydock, seed, huggingface, safetensors, model-registry, supply-chain]
---

# Drydock — Model Registry and Hugging Face On-Ramp

**Suggested repo:** `LatentLink/drydock` · **standalone entrypoint:** `cmd/drydock`  
**Tagline:** Local model artifact registry and Hugging Face preparation pipeline: pin, fetch, verify, convert, cache, and emit Quay model descriptors.

> Seed doc to move into `drydock/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

`00`/`04`/`09` model supply chain and deployment; supplies Quay engine adapters and Convoy configs.

## Mission

- Resolve Hugging Face model references/revisions (and local mirrors), fetch/cache safely, verify hashes/signatures/licenses, select variants, convert/quantize to runtime formats (e.g. safetensors→GGUF for llama.cpp), and emit Quay-compatible model descriptors/artifact paths.
- Support offline/DTN/air-gapped preparation bundles, local caches, rollback/retention, and direct-safetensors runtimes where supported.

## Non-goals / boundaries

- No inference runtime itself (Quay/engine adapters), no policy/ROE (Mandate), no orchestration/coordination/control, no simulation/evaluator.
- `.safetensors` is weights only; architecture/config/tokenizer/template must be resolved too; do not silently download at runtime.

## Integration points

- Quay model descriptors/adapters (model path/format/variant/hash); Convoy config `source: hf://...` preparation; Keyring for HF tokens/credentials; Keel for local storage/encryption; Mandate for license/purpose policy; Beacon for provenance audit.
- `cmd/drydock` standalone; reusable `registry/`, `hf/`, `convert/`, `cache/`, `verify/`, `descriptor/` packages; integration adapter for Quay/Convoy.

## Concerns

- Pinning revisions, sharded safetensors, config/tokenizer/chat template, conversion fidelity/quantization, license/provenance, offline/sneakernet/DTN updates, cache integrity/size, rollback, credentials/rate limits, supply-chain security.

## Standalone / prosumer reuse

- Personal local-model manager/registry for llama.cpp/HF models: download/verify/convert/quantize/cache, LAN model cache, model cards/provenance, offline bundles.

## Initial repo layout

- `cmd/drydock/`; `registry/`, `hf/`, `cache/`, `verify/`, `convert/gguf/`, `convert/native/`, `descriptor/`, `bundle/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Implement HF repo/revision resolver with pinned commit, file hash verification, local cache layout, and offline mirror/bundle.
- Implement config/tokenizer/template extraction and safetensors→GGUF conversion (pinned tool) plus descriptor emission for Quay llama.cpp adapter.
- Add variant/quantization selection, provenance/license metadata, cache retention/rollback, and no-network runtime guarantee.
- Integrate Convoy config `hf://` workflow and Quay model load; add fixture-based tests without live network.

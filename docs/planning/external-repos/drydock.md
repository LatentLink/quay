---
title: Drydock — Model Registry and Hugging Face On-Ramp
status: seed
tags: [latentlink, drydock, seed, huggingface, safetensors, model-registry, supply-chain]
---

# Drydock — Model Registry and Hugging Face On-Ramp

**Suggested repo:** `LatentLink/drydock` · **standalone entrypoint:** `cmd/drydock`  
**Tagline:** Local model artifact registry and Hugging Face preparation pipeline: pin, fetch, verify, convert, cache, and emit Drydock model-artifact specs + resolved local artifacts.

**DICE relationship:** Deployment/productization extra (Hugging Face model on-ramp); not a DICE mandate — Q79 assigns agent/model provisioning to TA3 and Q95 fixes underlying models.

> Seed doc to move into `drydock/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

Deployment/productization extra around `00`/`04`/`09` model supply chain; not a DICE mandate. Q79 assigns agent/model provisioning to the TA3 performer; Q95 fixes underlying models. Supplies model-artifact specs/resolved artifacts to Convoy/Quay engine adapters.

## Mission

- Resolve Hugging Face model references/revisions (and local mirrors), pin revisions, validate `model.safetensors.index.json`/per-shard hashes and sizes, fetch/cache safely, verify licenses/signatures where available, select variants, and convert/quantize to runtime formats (e.g. `.safetensors` → GGUF for llama.cpp via pinned `convert_hf_to_gguf.py` dependencies + pinned `llama-quantize`).
- Prefer existing verified GGUF/quantized HF repos when available; support offline/DTN/air-gapped preparation bundles, local caches, gated-repo/LFS/Xet token handling, resume/disk quotas, rollback/retention, and direct-safetensors runtimes where a runtime supports them.
- Emit a **Drydock model-artifact spec** (version/hash/format/variant/tokenizer/template/provenance) + resolved local artifact path. Do **not** emit `engine.ModelDescriptor` directly: Quay descriptors remain adapter-owned; Convoy/selected engine adapter constructs and validates the descriptor.

## Non-goals / boundaries

- No inference runtime itself (Quay/engine adapters), no policy/ROE (Mandate), no orchestration/coordination/control, no simulation/evaluator.
- No fine-tuning/adaptation (Q24/Q25 remain open; Q95 fixed models); no atomic/closed-model purpose-rights enforcement (Mandate/Chart/deployment policy); no DICE model-provisioning ownership (TA3).
- `.safetensors` is weights only; architecture/config/tokenizer/template must be resolved too; do not silently download at runtime. v1 supports text models only; VLM/VLA multimodal projectors are future work.

## Integration points

- Convoy/Quay engine adapters consume Drydock artifact specs/resolved local artifacts; **descriptors stay adapter-derived** and `convoy validate` constructs the adapter offline to validate. Convoy config `source: hf://...` preparation; Keyring for HF tokens/credentials; Keel for local storage/encryption; Mandate for license/purpose policy; Beacon for provenance audit.
- `cmd/drydock` standalone; reusable `registry/`, `hf/`, `convert/`, `cache/`, `verify/`, `descriptor/` packages; integration adapter for Quay/Convoy.

## Concerns

- Pinning revisions, sharded safetensors/index verification, config/tokenizer/chat-template honesty (HF template may be in `tokenizer_config.json` or `chat_template.jinja`; derive tokenizer/template metadata from the produced artifact), conversion fidelity/quantization/architecture coverage, pinned Python/GGUF toolchain and air-gap/supply-chain risk, license/provenance, offline/sneakernet/DTN updates, cache integrity/size, rollback, gated-repo tokens/LFS/Xet limits.

## Standalone / prosumer reuse

- Personal local-model manager/registry for llama.cpp/HF models: download/verify/convert/quantize/cache, LAN model cache, model cards/provenance, offline bundles.

## Initial repo layout

- `cmd/drydock/`; `registry/`, `hf/`, `cache/`, `verify/`, `convert/gguf/`, `convert/native/`, `descriptor/`, `bundle/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Implement HF repo/revision resolver with pinned commit, index/shard hash+size verification, local cache layout, resume/quota, and offline mirror/bundle.
- Implement config/tokenizer/template extraction from the produced artifact and safetensors→GGUF conversion with pinned Python toolchain + `llama-quantize`; document supported architectures and air-gap toolchain packaging; prefer existing GGUF repos.
- Emit Drydock model-artifact spec + resolved artifact/variant; add provenance/license metadata, cache retention/rollback, and no-network runtime guarantee.
- Integrate Convoy config `hf://` workflow and Quay llama.cpp adapter config; add fixture-based tests without live network and verify adapter-derived descriptors.

---
title: Sounding — Optional Open-Weight Deep-Hook Bridge
status: seed
tags: [latentlink, sounding, seed, deep-hooks, activations, steering, llm, extra]
---

# Sounding — Optional Open-Weight Deep-Hook Bridge

**Suggested repo:** `LatentLink/sounding` · **standalone entrypoint:** `cmd/sounding`  
**Tagline:** Optional deep-hook protocol/reference bridge exposing open-weight logits, activations, KV state, embeddings, and steering to Helm/Linkport integrations.

**DICE relationship:** Generic productization/extra (optional open-weight deep-hook bridge); not required for DICE baseline or closed models. v1 must choose direction: engine adapter/deep bridge vs local toolkit; `engine.DeepHookProvider` is implemented by engine adapters, Linkport has no typed northbound deep-hook port yet, and embedded Helm already uses `Host.DeepHook`/engine provider.

> Seed doc to move into `sounding/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

`04`/`05` optional deep-hook extension; bridges open-weight model internals to control/experimentation.

## Mission

- Provide a local deep-hook protocol/reference bridge/toolkit for open-weight model internals: logits/logprobs, activations, embeddings, KV inspect/restore, steering apply/inspect with shape/dtype/units/session/turn metadata and session isolation.
- v1 choice: implement as an engine-side `DeepHookBridge`/adapter companion (or local toolkit) used by embedded Helm via Quay `Host.DeepHook`/engine `DeepHookProvider`. A northbound Linkport typed deep-hook port remains an Order-0 decision and is not claimed today.

## Non-goals / boundaries

- Not required for closed models or DICE baseline; closed APIs remain standard agentic frameworks without deep access (Q69).
- No model runtime training/weights redistribution, no policy/control algorithms (Helm), no coordination/simulation/policy; deep levers are candidate approaches not mandated architecture.

## Integration points

- Quay `engine.DeepHookProvider` contract and optional llama.cpp/custom engine `DeepHookBridge`; embedded Helm uses `Host.DeepHook` (no northbound port exists yet); optional Linkport typed deep-hook port only after Order-0 decision; Sandtable for evaluation; Sounding `cmd/sounding` optional local toolkit/bridge.
- For local IPC/binary tensors prefer Unix socket/gRPC/shared memory; avoid JSON/HTTP for large tensors; online per-token vs pre-generation steering semantics must be decided with Helm/Quay.

## Concerns

- Huge tensor payloads/latency/bandwidth (favor local/embedded), dtype/shape/units/scale validation, session/turn isolation, layer/subspace/strength semantics, per-token online vs pre-generation application, quantization effects, reproducibility, secret/weights security, ensuring closed models fail closed.

## Standalone / prosumer reuse

- Local open-weight introspection/steering toolkit for tinkering/research: logit lens, activation steering, role-vector experiments, KV inspection, visualizers/CLI.

## Initial repo layout

- `cmd/sounding/`; `protocol/`, `tensor/`, `steer/`, `kv/`, `adapters/quay/`, `adapters/linkport/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Decide direction (engine adapter/bridge vs local toolkit) and deep-hook transport/semantics (pre-generation vs online per-token) with Quay/Helm; define binary tensor metadata framing/limits.
- Implement local engine-side bridge/toolkit for an open-weight engine (llama.cpp bridge/custom runtime) with session-scoped activation/logit/steering/KV inspection.
- Add conformance/negative tests for session isolation, shape/unit/dtype validation, closed-model refusal, and sandbox/permission boundaries.

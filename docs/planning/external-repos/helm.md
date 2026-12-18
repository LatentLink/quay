---
title: Helm — TA2 Local Control and Role Coherence
status: seed
tags: [latentlink, helm, seed, dice, ta2, control, alignment, steering]
---

# Helm — TA2 Local Control and Role Coherence

**Suggested repo:** `LatentLink/helm` · **standalone entrypoint:** `cmd/helm`  
**Tagline:** Per-agent local inference control: role coherence/alignment, uncertainty/semantic entropy, intervention/fallback policy, and guarantee-contract exchange.

> Seed doc to move into `helm/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

`05` (TA2), wrapping `04`; reads `03` context/memory; receives coordination expectations from Muster/`02`; sends interventions/fallback to `04`; telemetry to `07`/`09`; failure signals to `06`; mission constraints from `08`.

## Mission

- Implement a model-agnostic local controller supporting both open-weight models (activation/steering/context/memory levers where available) and closed models (standard agentic APIs, proxy models, UQ/semantic entropy via repeated queries).
- Produce truthful control outcomes (`recorded` vs `applied` vs unsupported/fallback), guarantee-contract metadata, and auditable interventions.
- Expose configurable controller policies without embedding them in Quay core.

## Non-goals / boundaries

- No Quay/Linkport core control algorithms, no model runtime/engine loading, no coordination/planning (Muster), no authority/ROE policy (Mandate), no ground truth/evaluator (Sandtable).
- Do not assume closed models expose activations, logits, KV, or weights (Q69).

## Integration points

- Linkport `LocalControlPort`/`ControlMessage`; Quay binding `ApplyControl`, Quay runtime control mechanics and `GuaranteeMetadata`; open-weight deep hooks through Quay embedded `engine.DeepHookProvider` or optional Sounding bridge; closed providers through standard agentic adapters.
- Expose `cmd/helm`; integrate via Linkport/Quay public contracts, not core imports.

## Concerns

- Long-horizon role coherence, alignment vs cognitive agility, uncertainty/semantic entropy, adversarial perturbation, open-weight activation steering/role vectors vs closed proxy/UQ, intervention/fallback semantics, fixed models with adaptor memory, no cross-model transfer guarantee.

## Standalone / prosumer reuse

- Local LLM persona/role consistency for self-hosted assistants, multi-agent home assistant guardrails/fallback, local-model steering and context/memory experiments.

## Initial repo layout

- `cmd/helm/`; `controller/`, `policy/` (configurable strategies), `openweight/`, `closedmodel/`, `guarantee/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define controller/expectation/guarantee interfaces compatible with Linkport ControlMessage and Quay GuaranteeMetadata.
- Implement baseline role/guarantee state + intervention/fallback flow against Quay mock/llama adapters; add truthful outcome tests.
- Add open-weight lever adapter (via Quay deep hooks/Sounding) and closed-model proxy/UQ adapter; test long-horizon multi-turn behavior and disconnection fallback.
- Integrate with Muster expectations and Sandtable evaluation.

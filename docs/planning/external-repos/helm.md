---
title: Helm — TA2 Local Control and Role Coherence
status: seed
tags: [latentlink, helm, seed, dice, ta2, control, alignment, steering]
---

# Helm — TA2 Local Control and Role Coherence

**Suggested repo:** `LatentLink/helm` · **standalone entrypoint:** `cmd/helm`  
**Tagline:** Per-agent local inference control: role coherence/alignment, uncertainty/semantic entropy, intervention/fallback policy, and guarantee-contract exchange.

**DICE relationship:** DICE `05`/`12` (TA2) external responsibility (local controller, role coherence/alignment); guarantee-contract schema owner.

> Seed doc to move into `helm/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

DICE `05` (TA2), wrapping `04`; reads `03` context/memory; receives coordination expectations from Muster/`02`; sends interventions/fallback to `04`; telemetry to `07`/`09`; failure signals to `06`; mission constraints from `08`. Owns the guarantee-contract schema (`guarantee/`) and role evolution/refinement/peer-consensus reputation/complementary-representation & other-agent modeling work (Q92–Q94); Q10/Q7/Q113 analytic/hybrid substrates via Muster/Linkport backends.

## Mission

- Implement a model-agnostic local controller supporting both open-weight models (activation/steering/context/memory levers where available) and closed models (standard agentic APIs, proxy models, UQ/semantic entropy via repeated queries).
- Produce truthful control outcomes (`recorded` vs `applied` vs unsupported/fallback), guarantee-contract metadata/schema (owner: Helm `guarantee/`; DICE treats it as open research), and auditable interventions.
- Expose configurable controller policies without embedding them in Quay core; support open-weight deep levers in embedded mode via Quay `Host.DeepHook`/engine `DeepHookProvider` or later Sounding bridge.

## Non-goals / boundaries

- No Quay/Linkport core control algorithms, no model runtime/engine loading, no coordination/planning (Muster), no authority/ROE policy (Mandate), no ground truth/evaluator (Sandtable).
- Do not assume closed models expose activations, logits, KV, or weights (Q69).

## Integration points

- Linkport `LocalControlPort`/`ControlMessage`; **control-apply is a Quay binding method (`ApplyControl`), not a Linkport port**; v1 embedded Helm calls the binding/runtime facade in-process. A sidecar/remote Helm requires an Order-0 northbound control-apply/control-result port/protocol decision.
- Quay runtime control mechanics and `GuaranteeMetadata`; open-weight deep hooks through embedded `Host.DeepHook`/engine `DeepHookProvider` (or Sounding after direction decision); closed providers through standard agentic adapters. Expose `cmd/helm`; integrate via public contracts, not core imports.

## Concerns

- Long-horizon role coherence, alignment vs cognitive agility, uncertainty/semantic entropy, adversarial perturbation, open-weight activation steering/role vectors vs closed proxy/UQ, intervention/fallback semantics, fixed models with adaptor memory, no cross-model transfer guarantee.

## Standalone / prosumer reuse

- Local LLM persona/role consistency for self-hosted assistants, multi-agent home assistant guardrails/fallback, local-model steering and context/memory experiments.

## Initial repo layout

- `cmd/helm/`; `controller/`, `policy/` (configurable strategies), `openweight/`, `closedmodel/`, `guarantee/` (guarantee-contract schema owner), `representation/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define controller/expectation/guarantee interfaces and **own guarantee-contract schema** compatible with Linkport ControlMessage and Quay GuaranteeMetadata.
- Implement baseline role/guarantee state + intervention/fallback flow against Quay mock/llama adapters in embedded mode (binding ApplyControl); add truthful outcome tests.
- Add open-weight lever adapter (via Quay deep hooks/Sounding) and closed-model proxy/UQ adapter; test long-horizon multi-turn behavior and disconnection fallback.
- Integrate with Muster expectations and Sandtable evaluation.

---
title: Chart — Cross-Product Schemas and Interoperability Registry
status: seed
tags: [latentlink, chart, seed, schemas, idl, interoperability, extra]
---

# Chart — Cross-Product Schemas and Interoperability Registry

**Suggested repo:** `LatentLink/chart` · **standalone entrypoint:** `cmd/chart`  
**Tagline:** Optional versioned schema/IDL and compatibility registry for cross-product contracts, telemetry, reproducibility, and node configs.

**DICE relationship:** Generic productization/extra (optional cross-product schema registry); not a DICE requirement. Ownership split: node-manifest schema is owned by Convoy `config/`; Linkport contract schemas are owned by Linkport; Chart only owns schemas that genuinely need one shared cross-product package and must not become a central bottleneck.

> Seed doc to move into `chart/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

`09` observability/audit/interoperability; optional productization shared package.

## Mission

- Maintain versioned JSON Schema/IDL, compatibility rules, validation fixtures/tooling, and generated types where needed across LatentLink products.
- Serve as a shared source only for schemas that genuinely need cross-product interoperability (telemetry/repro export, evaluator reports, cross-language config fragments) without freezing every internal Quay type or duplicating Linkport contract schemas/Convoy node manifest ownership.

## Non-goals / boundaries

- No runtime algorithms, no inference/engine implementation, no policy/control/simulation/transport; not a replacement for Linkport contract schemas where Linkport already owns the contract.
- Do not over-schema internal implementation types.

## Integration points

- Linkport contract/schema, Quay repro/telemetry/node-config schemas, Beacon/Convoy/Bridge/Drydock generated types; schema validation tests in consuming repos.
- `cmd/chart` schema validator/generator; reusable Go/Python/etc packages or schema bundle.

## Concerns

- Versioning/backward-forward compatibility, schema drift, generation checks, cross-language validation, avoiding central bottleneck, deciding ownership per schema, security/size limits, offline validation.

## Standalone / prosumer reuse

- Developer interoperability tooling/schema validator; not a consumer product.

## Initial repo layout

- `cmd/chart/`; `schemas/`, `codegen/`, `validate/`, `compat/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Inventory schemas currently owned by Linkport/Quay/Convoy and identify only true cross-product contracts (telemetry/repro/report envelopes, shared model/descriptor fragments); do not take over node manifest or Linkport contract schemas.
- Choose generation/validation tooling, add compatibility fixtures/checks, integrate into CI.
- Publish generated packages/bundles for consuming repos.

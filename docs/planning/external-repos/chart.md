---
title: Chart — Cross-Product Schemas and Interoperability Registry
status: seed
tags: [latentlink, chart, seed, schemas, idl, interoperability, extra]
---

# Chart — Cross-Product Schemas and Interoperability Registry

**Suggested repo:** `LatentLink/chart` · **standalone entrypoint:** `cmd/chart`  
**Tagline:** Optional versioned schema/IDL and compatibility registry for cross-product contracts, telemetry, reproducibility, and node configs.

> Seed doc to move into `chart/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

`09` observability/audit/interoperability; optional productization shared package.

## Mission

- Maintain versioned JSON Schema/IDL, compatibility rules, validation fixtures/tooling, and generated types where needed across LatentLink products.
- Serve as single source for cross-party schemas that genuinely need interoperability (node manifest, telemetry export, repro bundle, evaluator reports, model descriptors) without freezing every internal Quay type.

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

- Inventory schemas currently owned by Linkport/Quay and identify only true cross-product contracts (node manifest, telemetry/repro/report envelopes, model descriptor).
- Choose generation/validation tooling, add compatibility fixtures/checks, integrate into CI.
- Publish generated packages/bundles for consuming repos.

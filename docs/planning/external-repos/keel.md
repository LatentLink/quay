---
title: Keel — Data-at-Rest, Retention, and Compaction Policy
status: seed
tags: [latentlink, keel, seed, dice, storage, encryption, retention, deployment]
---

# Keel — Data-at-Rest, Retention, and Compaction Policy

**Suggested repo:** `LatentLink/keel` · **standalone entrypoint:** `cmd/keel`  
**Tagline:** Deployment storage/crypto policy layer for local snapshots, KV checkpoints, and reproducibility artifacts.

**DICE relationship:** Deployment/operator responsibility (data-at-rest encryption/retention/compaction); not a DICE core runtime function. `runtime/kv` is internal and Quay has no pluggable storage port; v1 should use filesystem/block-level encryption with documented invariants preserving Quay cache disposable/quarantinable and quarantine-marker semantics.

> Seed doc to move into `keel/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

`03` state/context/memory with `06` security and `09` audit/repro; deployment storage layer around Quay local files.

## Mission

- Provide deployment storage/encryption/retention/compaction policy for Quay snapshots, KV checkpoints, repro JSON, and related local state.
- Support crypto-erase/wipe, key rotation, quota enforcement, retention classes, and secure offline edge storage without changing Quay state semantics; preserve disposable/quarantinable cache invariants and quarantine markers.
- v1: filesystem/block-level encryption/retention around Quay paths (no pluggable store); snapshot/KV/repro stable wire formats remain deployment/open decisions, not invented by Keel.

## Non-goals / boundaries

- No inference runtime, no trust/revocation service (Vouch), no policy/ROE (Mandate), no training/ground truth.
- Do not impose a stable snapshot wire format for internal types unless Chart/contracts decide it.

## Integration points

- Quay public facade session/KV/snapshot/repro surfaces (`Session.Save/Load/List/Quarantine/WipeKVCheckpoints`, `Snapshot`/`RedactedSnapshot`, `Host.TakeEvictedSnapshot`); runtime `kv` package is internal. Convoy local storage config; Keyring key refs; Beacon audit; Vouch trust if device loss; Mandate retention policy.
- `cmd/keel` storage service/CLI or reusable package; adapters at deployment filesystem layer; adding a Quay storage port requires a separate ADR.

## Concerns

- Device loss/capture, classification, encryption at rest, crypto-erase/wipe, retention/compaction, quotas, key rotation/offline keys, performance on constrained storage, audit trail.

## Standalone / prosumer reuse

- Encrypted local state and retention manager for home servers/edge devices, secure erase/backup bundles, privacy-oriented storage policies.

## Initial repo layout

- `cmd/keel/`; `store/`, `crypto/`, `retention/`, `compact/`, `bundle/`, `adapters/quay/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define deployment storage envelope/encryption/retention interfaces and key-ref integration with Keyring.
- Implement filesystem/block-backed encrypted storage, crypto-erase, retention/quota/compaction policy preserving Quay quarantine/cache invariants; test fixtures.
- Integrate Quay KV/snapshot/repro paths and offline/edge constraints; test corruption/tamper/restore handling; document open wire-format policy.

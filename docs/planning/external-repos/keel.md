---
title: Keel — Data-at-Rest, Retention, and Compaction Policy
status: seed
tags: [latentlink, keel, seed, dice, storage, encryption, retention, deployment]
---

# Keel — Data-at-Rest, Retention, and Compaction Policy

**Suggested repo:** `LatentLink/keel` · **standalone entrypoint:** `cmd/keel`  
**Tagline:** Deployment storage/crypto policy layer for local snapshots, KV checkpoints, and reproducibility artifacts.

> Seed doc to move into `keel/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

`03` state/context/memory with `06` security and `09` audit/repro; deployment storage layer around Quay local files.

## Mission

- Provide pluggable storage/encryption/retention/compaction policy for Quay snapshots, KV checkpoints, repro JSON, and related local state.
- Support crypto-erase/wipe, key rotation, quota enforcement, retention classes, and secure offline edge storage without changing Quay state semantics.

## Non-goals / boundaries

- No inference runtime, no trust/revocation service (Vouch), no policy/ROE (Mandate), no training/ground truth.
- Do not impose a stable snapshot wire format for internal types unless Chart/contracts decide it.

## Integration points

- Quay `runtime/kv` checkpoints, session snapshots, repro files; Convoy local storage config; Keyring key refs; Beacon audit; Vouch trust if device loss; Mandate retention policy.
- `cmd/keel` storage service/CLI or reusable package; adapters at deployment filesystem layer.

## Concerns

- Device loss/capture, classification, encryption at rest, crypto-erase/wipe, retention/compaction, quotas, key rotation/offline keys, performance on constrained storage, audit trail.

## Standalone / prosumer reuse

- Encrypted local state and retention manager for home servers/edge devices, secure erase/backup bundles, privacy-oriented storage policies.

## Initial repo layout

- `cmd/keel/`; `store/`, `crypto/`, `retention/`, `compact/`, `bundle/`, `adapters/quay/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define storage envelope/encryption/retention interfaces and key-ref integration with Keyring.
- Implement file-backed encrypted storage, crypto-erase, retention/quota/compaction policy with test fixtures.
- Integrate Quay KV/snapshot/repro paths and offline/edge constraints; test corruption/tamper/restore handling.

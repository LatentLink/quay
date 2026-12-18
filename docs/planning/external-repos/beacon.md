---
title: Beacon — Telemetry, Audit, and Reproducibility Sink
status: seed
tags: [latentlink, beacon, seed, dice, telemetry, audit, observability, reproducibility]
---

# Beacon — Telemetry, Audit, and Reproducibility Sink

**Suggested repo:** `LatentLink/beacon` · **standalone entrypoint:** `cmd/beacon`  
**Tagline:** External telemetry/audit/reproducibility export sink and wire adapter for edge nodes and collectives.

> Seed doc to move into `beacon/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE role / stack

`09` observability/audit/interoperability; consumes events from all layers; supports `07` evaluation and `08` after-action review.

## Mission

- Provide external telemetry/audit sink, durable/offline-buffered collection, correlation/provenance/visibility handling, redaction verification, and export adapters for Quay/Linkport events and repro bundles.
- Support disconnected/DTN export, bounded local buffering, metrics/audit plugins, and after-action views without becoming global truth or leaking ground truth/secrets.

## Non-goals / boundaries

- No agent-visible ground truth, no policy/control algorithms, no inference runtime; Quay/Linkport own local fan-in/event generation, Beacon owns external sink/format/collection.
- No universal stable schema for every internal type; schema productization belongs to Chart/contracts where needed.

## Integration points

- Quay `runtime/telemetry.Hub` optional exporter and repro bundles; Linkport `EventSink`/`AuditPort`; PASO store-forward for offline export; Sandtable consumes exported metrics; Vouch/Mandate audit events; Bridge after-action views.
- `cmd/beacon` standalone; reusable collector/exporter/schema packages.

## Concerns

- Secret/prompt redaction, visibility separation, correlation/timebase/provenance, bounded retention/drop accounting, offline buffering/size limits, classification/privacy, scale at many agents, audit integrity, not treating telemetry as truth.

## Standalone / prosumer reuse

- Local-first observability/audit dashboard for homelab models and edge devices, privacy-preserving offline logs, local SIEM/after-action reports.

## Initial repo layout

- `cmd/beacon/`; `collector/`, `sink/`, `buffer/`, `export/`, `schema/`, `adapters/quay/`, `adapters/linkport/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define event/audit/repro export envelope (versioned) and local spool/buffer format.
- Implement local file/sqlite/stdout sink and Quay/Linkport adapters with redaction/visibility checks.
- Add offline/DTN export batch/ack/retry and retention/drop policy; test no secret leakage.
- Integrate Sandtable metrics and Bridge views.

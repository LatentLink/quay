---
title: Beacon — Telemetry, Audit, and Reproducibility Sink
status: seed
tags: [latentlink, beacon, seed, dice, telemetry, audit, observability, reproducibility]
---

# Beacon — Telemetry, Audit, and Reproducibility Sink

**Suggested repo:** `LatentLink/beacon` · **standalone entrypoint:** `cmd/beacon`  
**Tagline:** External telemetry/audit/reproducibility export sink and wire adapter for edge nodes and collectives.

**DICE relationship:** DICE `09` external responsibility (external telemetry/audit/reproducibility export sink); metric definitions stay in Sandtable/`07`.

> Seed doc to move into `beacon/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

DICE `09` observability/audit/interoperability external telemetry/audit/repro export sink; consumes events from all layers; supports `07` evaluation and `08` after-action review. Metric definitions remain in Sandtable/`07`; Beacon only collects/exports.

## Mission

- Provide external telemetry/audit sink, durable/offline-buffered collection, correlation/provenance/visibility handling, redaction verification, and export adapters for Quay/Linkport events and repro bundles.
- Support disconnected/DTN export, bounded local buffering, collection/audit plugins (not metric definitions), and after-action views without becoming global truth or leaking ground truth/secrets.
- v1 integration limits: Quay runtime-origin events live in the in-process telemetry hub exposed via `Host.Telemetry()` (poll-only; `runtime` subpackages are internal); only endpoint events can use the binding `EventSink` exporter today. Runtime-origin export needs an Order-0 telemetry seam decision; v1 may use an embedded poller + endpoint EventSink.

## Non-goals / boundaries

- No agent-visible ground truth, no policy/control algorithms, no inference runtime, no metric definitions (Sandtable/`07` owns them); Quay/Linkport own local fan-in/event generation, Beacon owns external sink/format/collection.
- No universal stable schema for every internal type; schema productization belongs to Chart/contracts where needed.

## Integration points

- Quay `Host.Telemetry()` poll surface/optional endpoint exporter and repro bundles (runtime-origin export seam pending); Linkport `EventSink`/`AuditPort`; PASO store-forward for offline export; Sandtable consumes exported data and owns metric definitions; Vouch/Mandate/Lookout audit events; Bridge after-action views.
- `cmd/beacon` standalone; reusable collector/exporter/schema packages; embedded v1 or offline sink; sidecar/remote requires provider protocol decision.

## Concerns

- Secret/prompt redaction, visibility separation, correlation/timebase/provenance, bounded retention/drop accounting, offline buffering/size limits, classification/privacy, scale at many agents, audit integrity, not treating telemetry as truth.

## Standalone / prosumer reuse

- Local-first observability/audit dashboard for homelab models and edge devices, privacy-preserving offline logs, local SIEM/after-action reports.

## Initial repo layout

- `cmd/beacon/`; `collector/`, `sink/`, `buffer/`, `export/`, `schema/`, `adapters/quay/`, `adapters/linkport/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define event/audit/repro export envelope (versioned) and local spool/buffer format; coordinate schema ownership with Chart/contracts.
- Implement local file/sqlite/stdout sink, `Host.Telemetry()` embedded poller + Linkport EventSink/AuditPort adapters with redaction/visibility checks; flag runtime-origin export seam pending.
- Add offline/DTN export batch/ack/retry and retention/drop policy; test no secret leakage.
- Integrate Sandtable metrics and Bridge views.

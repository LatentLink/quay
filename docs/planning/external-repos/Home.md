---
title: External Repo Seed Docs
status: active
tags: [quay, planning, external, repositories, seed, latentlink]
---

# External Repo Seed Docs

Prepared seed documents for each external/standalone LatentLink repository recommended in [External Component and Repository Map](../external-component-map.md) and [External and Deployment Gaps](../external-deployment-gaps.md). Drydock, Convoy, Beacon, Mandate, Vouch, and Lookout seed docs have been migrated to their repository docs vaults (see Migrated repos below). Remaining `<repo>.md` files are seeds for future repos and are written to be copied into `<repo>/docs/Home.md` or `docs/overview.md`.

Design guidance for the single-entrypoint/node-config/Hugging Face edge-device direction is in [Edge Device Composition](../../architecture/edge-device-composition.md). Frontier validation of these proposals (conditional before corrections) identified the Order-0 contract decisions and v1 embedded-only/provider/PASO/HF constraints reflected below.

## Migration convention

- For future repos: copy one `<repo>.md` per repo into `<repo>/docs/Home.md` (or `docs/overview.md`), preserving YAML frontmatter/tags. Drydock/Convoy/Beacon/Mandate/Vouch/Lookout are already migrated and their seeds removed.
- Rewrite references to Quay/Linkport/PASO docs to public URLs or repo-relative links in the new vault.
- Keep Quay as runtime/engine core, Linkport as contract/endpoint core, PASO as transport core; each external repo owns its own `cmd/<repo>` and reusable packages.
- Do not move external algorithms/services into Quay/Linkport/PASO core packages.
- Each seed doc states its **DICE relationship** (DICE-required external / deployment-operator / productization extra) and v1 integration constraints.

## Recommended work order

| Order | Repo(s) | Why / dependency | Notes / prerequisites |
|---|---|---|---|
| 0 | Existing Quay/Linkport/PASO contracts (no new repo) | **Blocking contract decisions before consumers depend on them:** Linkport decisions for rogue failure-signal type; coordination inbox/outbox + single-serialized-drainer convention; peer-identity↔payload binding; control-apply/control-result northbound path (or embedded-only decision); runtime-telemetry export seam (or embedded poller); typed deep-hook port (or embedded-only decision); provider wire protocol if sidecar/remote is ever wanted. Quay ADR for model-artifact spec (OQ-26) + descriptors stay adapter-derived. PASO v0 scope: transport + identity binding (P2P-22) + single drainer (P2P-23) + quarantine=no-egress (P2P-24) + Linkport bridge. | **v1 is embedded-provider-only**; linkport ports are in-process Go interfaces, not RPC. Muster consumes CoordinationPort through the Linkport endpoint; Convoy owns the single coordination drainer loop and egress gate. PASO currently docs/planning only. |
| 1 | `LatentLink/drydock` + `LatentLink/convoy` (**migrated**; docs in each repo `docs/`) | Vertical laptop slice: HF source → Drydock pin/fetch/verify/convert/cache → Quay/Linkport + llama.cpp on a prepared model → Convoy node manifest validate/run. Drydock first; Convoy skeleton can build alongside against fixtures. | Text-only v1, embedded providers, no PASO, explicit engine mode (`http_external`/`subprocess`), offline prepare/run split; literal single binary requires in-process engine — otherwise package bundle/OCI (Convoy + llama-server + model + config). |
| 2 | `LatentLink/beacon` (**migrated**; docs in repo `docs/`) | Observability/audit sink early so subsequent components are testable and after-action/eval data exists. | After runtime-telemetry export seam decision; v1 may be embedded poller + endpoint `EventSink` export; metric definitions stay in Sandtable. |
| 3 | `LatentLink/mandate`, `LatentLink/vouch`, `LatentLink/lookout` (**migrated**; docs in each repo `docs/`) | Authority/policy/leases, trust/revocation/quarantine, and failure/compromise/rogue + emergence/drift/entropy monitoring are needed before autonomous/effectful operation and untrusted peers. | Embedded v1; Mandate implements southbound `AuthorityPort`/`ConstraintEvaluator` (endpoint owns `AuthorityGatePort`/`ModePort`, lease storage/matching/fallback); Vouch pushes trust signals into Quay scope via `adapters/quay` (Quay enforces atomicity/skew/recovery guards; credential status limited to Linkport enum); Lookout polls Quay runtime telemetry/Linkport `TelemetryPort`/`AuditEvents` (Beacon owns external event-sink/export slot; `EmitFailureSignal` does not invoke containment; Convoy composition forward or Order-0 seam); remote provider protocols deferred. |
| 4 | [`muster`](muster.md) + [`helm`](helm.md) | DICE TA1+TA2 are intended to be integrated/co-designed (Q30/Q61); build coordination + local control as a paired track against in-process plugs/fake peers and a single drainer. | Guarantee-contract schema owned by Helm `guarantee/`; Muster consumes `CoordinationPort` through Linkport endpoint; shared-plan/context sync schema owned by Muster with Linkport/Quay local state; analytic/hybrid substrates via Muster/Linkport backends. |
| 5 | [`sandtable`](sandtable.md) + [`bridge`](bridge.md) (deferred start) | Evaluation and human oversight after PASO v0/scale runtime/control-authority UX prerequisites; fixture/scenario and CLI/API integration work can start earlier. | Sandtable owns scalable simulation runtime/worker pool/testbed and ground truth; DICE Q50 inference-step horizons, `runtime.CompareReproBundles`, TA3 teaming constraints; Bridge UI/API with operator auth/audit/offline queue. |
| 6 | Deployment hardening: [`keyring`](keyring.md), [`keel`](keel.md), [`governor`](governor.md), [`bollard`](bollard.md) | Narrow v1 scopes until Quay seams exist: Keyring host-level secrets/refs (per-agent injection needs Quay scope seam); Keel filesystem/block encryption preserving Quay cache/quarantine invariants; Governor via lifecycle/resource reports (runtime config immutable); Bollard OS/service/IPC/auth wrapper (Convoy owns config/schema/wiring/packaging). | Sequence by target device urgency; no duplicate config/provider ownership. |
| 7 | Optional/extras: [`sounding`](sounding.md), [`curtain`](curtain.md), [`chart`](chart.md), [`conduit`](conduit.md) | Only on concrete triggers: deep hooks (engine adapter vs northbound port vs local toolkit decision), dedicated evaluator channel, cross-product schemas, direct P2P service streaming (needs service-frame + incremental stream contracts). | Do not block core vertical slice; extras stay non-DICE/optional. |

## Migrated repos

Seed docs removed from this directory after frontier validation; docs now live in each repository's `docs/` vault (treat links as local checkout paths until published):

| Repo | Docs location | Notes |
|---|---|---|
| `LatentLink/drydock` | `drydock/docs/` | Migrated from `drydock.md`; frontier-validated with corrections; model-artifact spec/Convoy integration + HF/Drydock docs |
| `LatentLink/convoy` | `convoy/docs/` | Migrated from `convoy.md`; frontier-validated with corrections; node-manifest reference/Convoy docs |
| `LatentLink/beacon` | `beacon/docs/` | Migrated from `beacon.md`; frontier-validated with corrections; telemetry/audit/repro sink docs |
| `LatentLink/mandate` | `mandate/docs/` | Migrated from `mandate.md`; frontier-validated with corrections; authority/policy/lease provider direction, endpoint obligations, traceability |
| `LatentLink/vouch` | `vouch/docs/` | Migrated from `vouch.md`; frontier-validated with corrections; trust/revocation/quarantine, required `adapters/quay`, credential-status enum |
| `LatentLink/lookout` | `lookout/docs/` | Migrated from `lookout.md`; frontier-validated with corrections; monitoring/detection, EventSink ownership, failure-signal propagation, deferred Beacon adapter |

## Repo seed docs

| Repo | Seed doc | DICE relationship / category |
|---|---|---|
| `LatentLink/muster` | [`muster.md`](muster.md) | DICE `02` external TA1 coordination/planning/consensus |
| `LatentLink/helm` | [`helm.md`](helm.md) | DICE `05`/`12` external TA2 local controller |
| `LatentLink/sandtable` | [`sandtable.md`](sandtable.md) | DICE `07` external TA3 simulation/evaluation/ground truth |
| `LatentLink/bridge` | [`bridge.md`](bridge.md) | DICE `08` external human mission/oversight UI |
| `LatentLink/keyring` | [`keyring.md`](keyring.md) | Deployment/operator credentials |
| `LatentLink/keel` | [`keel.md`](keel.md) | Deployment/operator data-at-rest/retention |
| `LatentLink/governor` | [`governor.md`](governor.md) | Deployment/operator device resource policy |
| `LatentLink/bollard` | [`bollard.md`](bollard.md) | Deployment/operator node service wrapper |
| `LatentLink/sounding` | [`sounding.md`](sounding.md) | Generic productization/extra |
| `LatentLink/curtain` | [`curtain.md`](curtain.md) | Generic productization/extra |
| `LatentLink/chart` | [`chart.md`](chart.md) | Generic productization/extra |
| `LatentLink/conduit` | [`conduit.md`](conduit.md) | Generic productization/extra |

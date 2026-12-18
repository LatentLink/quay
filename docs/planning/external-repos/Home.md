---
title: External Repo Seed Docs
status: active
tags: [quay, planning, external, repositories, seed, latentlink]
---

# External Repo Seed Docs

Prepared seed documents for each external/standalone LatentLink repository recommended in [External Component and Repository Map](../external-component-map.md) and [External and Deployment Gaps](../external-deployment-gaps.md). Each file is written to be copied into its future repo's `docs/` vault (`<repo>/docs/Home.md` or `docs/overview.md`), then links rewritten to that repo's own docs.

Design guidance for the single-binary/node-config/Hugging Face edge-device direction is in [Edge Device Composition](../../architecture/edge-device-composition.md).

## Migration convention

- Copy one `<repo>.md` per repo into `<repo>/docs/Home.md` (or `docs/overview.md`), preserving YAML frontmatter/tags.
- Rewrite references to Quay/Linkport/PASO docs to public URLs or repo-relative links in the new vault.
- Keep Quay as runtime/engine core, Linkport as contract/endpoint core, PASO as transport core; each external repo owns its own `cmd/<repo>` and reusable packages.
- Do not move external algorithms/services into Quay/Linkport/PASO core packages.

## Recommended work order

| Order | Repo | Why / dependency | Parallel notes |
|---|---|---|---|
| 0 | Existing Quay/Linkport/PASO contracts | Finalize DICE-derived inference-engine requirements (open/closed/deep access, model formats), node-config/provider interfaces, and Hugging Face model descriptor path before building consumers. | Keep core boundaries; no new repo required yet. |
| 1 | [`drydock`](drydock.md) | Hugging Face model on-ramp is the first concrete user need: pin/fetch/verify/config/tokenizer/convert/cache/descriptor. Everything model-centric depends on resolved artifacts/descriptors. | Start `beacon` in parallel if desired; use fixtures/offline cache tests. |
| 2 | [`convoy`](convoy.md) | Build the walking single-binary/node-config vertical slice early: `hf://`/Drydock → Quay model load → Linkport endpoint → config validation/run. Proves the device UX and provider modes before adding algorithms. | Minimal skeleton; complete after providers mature. |
| 3 | [`beacon`](beacon.md) | Early observability/audit sink makes every later component debuggable and provides after-action/eval data. | Can start alongside drydock/convoy. |
| 4 | [`mandate`](mandate.md) + [`vouch`](vouch.md) | Authority/policy/leases and trust/revocation/quarantine are needed before autonomous/effectful edge operation or untrusted peer integration. | Work as a security/authority pair; integrate with Linkport gates and Convoy config. |
| 5 | [`muster`](muster.md) + [`helm`](helm.md) | DICE TA1+TA2 are intended to be integrated/co-designed (Q30/Q61); coordination expectations and local control guarantees must align. Build the autonomy pair together. | Parallel pair; integrate through Linkport ports/Quay binding and Beacon. |
| 6 | [`sandtable`](sandtable.md) | Evaluate the collective and ground-truth separation once a minimal Muster/Helm loop runs; can start scenario/fixture work earlier. | Integrate Linkport/Quay/PASO; add evaluator channel `curtain` only if needed. |
| 7 | [`bridge`](bridge.md) | Human mission/oversight UI and optional approval/notification workflow after core APIs stabilize. | Can start CLI/API integration earlier; validate offline/DDIL UX. |
| 8 | Deployment hardening: [`keyring`](keyring.md), [`keel`](keel.md), [`governor`](governor.md), [`bollard`](bollard.md) | Device/field hardening: secrets, encrypted storage/retention, thermal/VRAM/eviction policy, optional node service/supervisor. `keyring`/`keel` before field/secure deployments; `governor` before constrained drone/edge targets; `bollard` if a long-running service wrapper is needed. | Parallelizable; sequence by target device urgency. |
| 9 | Optional/extras: [`sounding`](sounding.md), [`curtain`](curtain.md), [`chart`](chart.md), [`conduit`](conduit.md) | Only on concrete triggers: open-weight deep steering, dedicated evaluator channel, cross-product schema needs, direct P2P service streaming. | Do not let extras block core node vertical slice. |

## Repo seed docs

| Repo | Seed doc | Primary category |
|---|---|---|
| `LatentLink/drydock` | [`drydock.md`](drydock.md) | Model supply chain / Hugging Face on-ramp |
| `LatentLink/convoy` | [`convoy.md`](convoy.md) | Single-binary launcher / node config |
| `LatentLink/beacon` | [`beacon.md`](beacon.md) | Telemetry/audit/repro export |
| `LatentLink/mandate` | [`mandate.md`](mandate.md) | Authority/policy/ROE/leases |
| `LatentLink/vouch` | [`vouch.md`](vouch.md) | Trust/revocation/quarantine/attestation |
| `LatentLink/muster` | [`muster.md`](muster.md) | TA1 coordination/planning/consensus |
| `LatentLink/helm` | [`helm.md`](helm.md) | TA2 local controller/role coherence |
| `LatentLink/sandtable` | [`sandtable.md`](sandtable.md) | TA3 simulation/evaluation/ground truth |
| `LatentLink/bridge` | [`bridge.md`](bridge.md) | Human mission/oversight UI |
| `LatentLink/keyring` | [`keyring.md`](keyring.md) | Per-agent credential broker |
| `LatentLink/keel` | [`keel.md`](keel.md) | Data-at-rest/retention policy |
| `LatentLink/governor` | [`governor.md`](governor.md) | Device resource/thermal/VRAM policy |
| `LatentLink/bollard` | [`bollard.md`](bollard.md) | Optional node service/supervisor |
| `LatentLink/sounding` | [`sounding.md`](sounding.md) | Optional deep-hook bridge |
| `LatentLink/curtain` | [`curtain.md`](curtain.md) | Optional evaluator-only channel |
| `LatentLink/chart` | [`chart.md`](chart.md) | Optional cross-product schemas |
| `LatentLink/conduit` | [`conduit.md`](conduit.md) | Optional P2P service-port streaming |


---
title: Conduit — Optional Direct P2P Service-Port Transport
status: seed
tags: [latentlink, conduit, seed, p2p, service, streaming, paso, extra]
---

# Conduit — Optional Direct P2P Service-Port Transport

**Suggested repo:** `LatentLink/conduit` · **standalone entrypoint:** `cmd/conduit`  
**Tagline:** Optional future transport for direct P2P service-port calls/remote streaming over PASO, beyond coordination/mediated messaging.

**DICE relationship:** Generic productization/extra (optional P2P service-port transport); not required for DICE scenarios 1–3. Linkport currently has no incremental streaming (ServiceProvider.Stream returns a collected slice; AgentBackend is synchronous) and no service-frame route (P2P-11): remote streaming requires two new contracts.

> Seed doc to move into `conduit/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

`01`/`04`/`09` future contract/transport extension; sits between Linkport service ports and PASO.

## Mission

- Define and implement an optional Linkport service-frame routing/streaming contract over PASO (discovery/identity/backpressure/authorization/visibility) for remote service calls or streaming when explicitly required.
- Keep onboard/local inference primary and avoid making DICE scenarios depend on remote streaming.

## Non-goals / boundaries

- Not required for DICE scenarios 1–3; no coordination/control/policy algorithms; no inference runtime; no bypass of Linkport authority/trust/containment gates; no service-port/P2P coupling in Quay/Linkport core.
- PASO remains transport-only; does not assume PASO v0 or Linkport service-frame/incremental-stream contracts exist yet.

## Integration points

- New optional Linkport service-frame route/contract/port extension; PASO streaming/backpressure/identity/security; Quay service implementation via Linkport/SDK if needed; Mandate/Vouch/Quay containment gates on remote egress.
- `cmd/conduit` optional proxy/bridge; reusable transport adapter package.

## Concerns

- Sparse/DDIL links, bandwidth/latency, authorization/visibility, stream backpressure/cancel, service discovery/identity, egress/containment policy, sync vs async semantics, failure/retry/idempotency, security surface.

## Standalone / prosumer reuse

- LAN/mesh inference/service sharing between personal devices, offline home compute clusters, local remote-tool/service access.

## Initial repo layout

- `cmd/conduit/`; `frame/`, `stream/`, `transport/paso/`, `bridge/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Write a design decision/trigger showing a concrete scenario not met by local service ports/coordination messaging.
- Define service-frame route contract + Linkport incremental streaming contract (two new contracts; P2P-11 service-frame route); implement PASO transport after v0 with cancellation/backpressure/authorization tests.
- Integrate containment/egress gates and benchmark against local-primary assumptions.

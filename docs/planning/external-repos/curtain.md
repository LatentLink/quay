---
title: Curtain — Optional Evaluator-Only Channel and Isolation
status: seed
tags: [latentlink, curtain, seed, evaluator, ground-truth, isolation, extra]
---

# Curtain — Optional Evaluator-Only Channel and Isolation

**Suggested repo:** `LatentLink/curtain` · **standalone entrypoint:** `cmd/curtain`  
**Tagline:** Optional dedicated evaluator-only channel/isolation mechanism separating TA3 ground truth and evaluation traffic from agent-visible paths.

**DICE relationship:** Generic productization/extra (optional evaluator-only channel mechanism); ground-truth separation itself is a cross-cutting DICE requirement. v1 must not assume a remote channel protocol exists; Linkport visibility/Quay AgentSession boundaries remain primary until a channel contract is decided.

> Seed doc to move into `curtain/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

`07`/`09` separation mechanism; optional contract/port extension; supports Sandtable/TA3 evaluator.

## Mission

- Provide an optional secure evaluator-only channel/transport and identity separation for ground truth, scenario internals, and evaluator telemetry between TA3/Sandtable and endpoints/runtimes.
- Enforce evaluator auth, visibility boundary, and isolation; never expose evaluator data to agents.

## Non-goals / boundaries

- Ground-truth separation itself is a cross-cutting requirement enforced in Quay/Linkport/Sandtable; Curtain is an optional mechanism, not a base DICE requirement.
- No inference runtime, no simulation semantics, no policy/control.

## Integration points

- Linkport contract/port extension if a true dedicated channel is chosen; Quay `AgentSession`/visibility boundaries and evaluator-only audit/telemetry surfaces; Sandtable ground-truth store/evaluator; Beacon audit; PASO transport only after v0.
- `cmd/curtain` optional evaluator gateway/local authenticated channel; remote channel deferred pending contract decision; reusable channel/auth package.

## Concerns

- Strong agent/evaluator isolation, evaluator authentication/key management, no leakage through telemetry/output/context, channel availability under partition, auditability, avoiding duplicate transport where visibility labels suffice.

## Standalone / prosumer reuse

- Niche developer/benchmark tooling for local AI evaluation isolation, separating ground-truth test fixtures from agent sandboxes.

## Initial repo layout

- `cmd/curtain/`; `channel/`, `auth/`, `isolation/`, `adapters/sandtable/`, `adapters/quay/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define threat model and decide whether a dedicated channel is needed versus existing visibility/evaluator-only surfaces.
- Implement local authenticated evaluator channel/stream and leakage negative tests against Quay AgentSession/Linkport visibility.
- Integrate with Sandtable and optional PASO transport.

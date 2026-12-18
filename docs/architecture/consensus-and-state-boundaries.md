---
title: Consensus and State Boundaries
status: draft
tags: [quay, architecture, consensus, state, memory, dice]
---

# Consensus and State Boundaries

## 1. Consensus

DICE explicitly associates **fault-tolerant/Byzantine consensus** and robust information fusion with **TA1 coordination / layer `02`**:

- `§07` slide 9 names “fault-tolerant consensus for resilient fusion of context in the presence of conflicting information and compromised agents” under peer-to-peer coordination.
- `§08` lists Byzantine fault-tolerant consensus among candidate TA1 approaches; the slide calls candidate approaches illustrative, not sufficient or mandated.
- `§09` cites consensus methods as more robust than vote/debate under false/malicious information, while warning about limited scalability on simple missions.
- `§15` places robust consensus and scaled consensus mechanisms in the coordination phase evolution.

**Validation decision (DICE-derived boundary):** consensus belongs in **external coordination/control components** that consume Linkport’s northbound plugs. Linkport implements neither consensus/coordination algorithms nor policy — its `ports.CoordinationPort` and `ports.LocalControlPort` are local queues/plugs — and the inference runtime implements no consensus. The runtime should provide local queue/messaging hooks, provenance/conflict/taint signals, local storage of received artifacts, and telemetry so an external coordination component can perform consensus/fusion.

Capability-state discovery/fusion is likewise a coordination-layer (`02`) obligation (`Q31`); runtime exposes honest local registry/probe surfaces and implements no discovery/assignment, and PASO transports/caches provenance-labeled capability summaries without interpreting them as truth.

DICE also treats emergent competition and mechanism-gaming by blackbox newcomers as possible collective behaviors (`§07`; `Coverage Matrix`); scenarios/controllers must not assume purely cooperative peers. Policy-level resilience includes routing around compromised agents (`Q13`) as an external policy/coordination decision, not an overlay trust assertion. Optional self-selected subteams/liaisons (`Q98`) are ordinary peer coordination roles, never a hard-coded central master or global authority.

“No central planner” is anchored by `LP-CON-001`, which applies the peer-to-peer-only requirement to the plugged-in coordination component and leaves `Q37`/`Q38` open. TA3 centralized-orchestrator baseline experiments (`§13`) and expected hybrid final systems (`§15`) remain valid experiment/deployment settings and do not require a master node in Linkport or Quay.

## 2. Global team-view memory

**DICE-derived constraints:** agents have partial observability and are not aware of the full collective state (`Q73`); bandwidth limits prevent a coherent single shared world model; there is no shared truth (`§03` slide 5; `Q72`/`Q73`; stack `03`); agents exchange **shared plan and context** peer-to-peer, which must coexist with partial observability; local decisions use each agent’s local observation/world model. Shared plan/context schema/synchronization and capability-state fusion are DICE-in-scope (`§03`; stack `03`; `Q31`).

**Engineering synthesis decision:** the runtime must **not** maintain an authoritative “global view of the team,” central shared memory, or globally consistent world model. It must provide:

- local per-agent memory/context spaces with provenance, confidence, freshness, visibility, and invalidation;
- local projections/caches of received shared plan/context artifacts, clearly marked partial/untrusted/stale, scoped to an agent/session;
- snapshot/rollback/quarantine/wipe support;
- interfaces for external coordination/control components to read/write/validate shared artifacts.

This preserves distributed decision-making, avoids a central shared-truth bottleneck, and keeps the runtime from becoming a hidden central coordinator. A “team view” may exist only as an explicitly external, optional, provenance-tagged projection; it is not a source of truth.

## Related notes

- [Overview and composition](overview.md)
- [Runtime requirements](../requirements/runtime-requirements.md)
- [DICE alignment](../program/dice-alignment.md)
- [PASO DICE alignment](https://github.com/LatentLink/paso/blob/main/docs/program/dice-alignment.md)

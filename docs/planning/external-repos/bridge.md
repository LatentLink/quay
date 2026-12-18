---
title: Bridge — Human Mission, Oversight, and Approval Console
status: seed
tags: [latentlink, bridge, seed, dice, human-interface, oversight, mission, approval]
---

# Bridge — Human Mission, Oversight, and Approval Console

**Suggested repo:** `LatentLink/bridge` · **standalone entrypoint:** `cmd/bridge`  
**Tagline:** External mission/oversight application and controller for high-level human intent, authority actions, notifications, approvals, and after-action views.

**DICE relationship:** DICE `08` external responsibility (human mission/oversight interface); notification/approval workflow UI is an optional productization feature.

> Seed doc to move into `bridge/docs/Home.md` (or `docs/overview.md`) when the repo is created; rewrite cross-repo references to that repo's documentation vault.

## DICE relationship / stack

DICE `08` mission/application/oversight, touching `02`/`05`/`06`/`09`; UI/controller is external. Human interaction is primarily high-level mission assignment with autonomous execution (Q3/Q90); approval/notification workflow UI is an optional productization feature, not a Quay/Linkport requirement. v1 integrates embedded Linkport APIs; sidecar/remote requires provider protocol decision.

## Mission

- Provide human/command mission assignment, objective/constraint/delegation submission, oversight/after-action views, override/abort/contain/failure-containment actions, and optional notification/approval/break-glass workflows.
- Integrate through in-process Linkport authority/control/failure-containment ports (embedded v1) and Beacon audit/telemetry; never become a central planner or continuous remote-control loop. Sidecar/remote control requires an Order-0 control-apply/protocol decision; no remote notification daemon in Quay/Linkport.

## Non-goals / boundaries

- No runtime engine/model hosting, no policy decision authority (Mandate owns policy; Bridge submits/requests), no coordination/control algorithms (Muster/Helm), no ground truth/evaluator (Sandtable).
- Approval/notification workflow UI is optional application feature; DICE expects high-level mission assignment and autonomous execution (Q3/Q90).

## Integration points

- Linkport `AuthorityPort`/`AuthorityGatePort`/`LocalControlPort`/`FailureContainmentPort` and `FailureContainmentReleasePort`; Quay `Override`/`Abort`/`Contain` hooks via endpoint/binding; Beacon telemetry/audit; PASO command link when connected; Mandate policies/leases; Vouch trust status.
- `cmd/bridge` standalone (CLI/TUI/local web/API per deployment); no Quay/Linkport core imports.

## Concerns

- High-level mission vs continuous intervention, latency/disconnected operation, authentication/authorization of operators, break-glass/approval audit, avoiding central-planner bypass of local autonomy, after-action review, UX for degraded/rover/submarine links.

## Standalone / prosumer reuse

- Home robot/agent fleet console, local mission dashboard for self-hosted agents, optional approval/notification UI for home automation, personal device oversight.

## Initial repo layout

- `cmd/bridge/`; `console/`, `api/`, `workflow/`, `auditview/`, `adapters/linkport/`; `docs/` seeded from this doc.

## Initial work items / acceptance

- Define mission/oversight/command models and Linkport adapter for authority/control/containment actions.
- Implement minimal CLI/local UI to submit mission intents/constraints, view status/audit, abort/override/contain, and display Beacon events.
- Add optional approval/notification workflow with operator auth/audit and offline queue semantics.
- Integrate with Mandate leases and Vouch trust display.

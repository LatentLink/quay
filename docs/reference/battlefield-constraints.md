---
title: Battlefield and Transition Constraints
status: draft
tags: [quay, reference, battlefield, deployment, constraints]
---

# Battlefield and Transition Constraints

These are **not DICE program requirements**; they are transition/deployment requirements derived from battlefield conditions and Linkport/edge constraints. DICE-derived anchors are noted where applicable.

- **DDIL/air-gapped local operation:** offline model store, local sessions, deterministic degraded mode; optional store-forward sync. (DICE comms-degraded/denied anchor: `Q97`; offline-first specific is synthesis.)
- **Edge resource reality:** thermal/power/battery/GPU-memory aware admission and preemption; model tiering/fallback; queue/deadline visibility. (Scale/compute context: stack `00`; synthesis.)
- **Tamper and compromise resistance:** process isolation, least-privilege credentials, model/artifact hash verification, signed/approved update bundles, no untrusted downloads, redacted telemetry. (DICE failure/leakage anchors: `§06`, `Q53`; supply-chain/egress is synthesis; closed-purpose-rights pointer `Q66`.)
- **Action safety and modes:** no direct tool/network/actuator execution from engine; all effectful actions traverse Linkport authority/constraint gates; explicit abort/containment latch; `simulation|rehearsal|shadow|live` visibility and no live effectors in non-live modes. (DICE tool/physical risk + Linkport `LP-REQ-025`/`026`/`027` proposals; synthesis deployment rule.)
- **Tempo and availability:** fast warm/cold start, streaming, cancellation, watchdog/restart, bounded crash recovery, explicit failure signaling. (Synthesis.)
- **Human control:** mission intent/high-level human authority external; runtime exposes control/override/abort hooks and audit; no continuous human micromanagement assumed. (DICE `Q3`/`Q90`; runtime interface is synthesis — see RT-36.)
- **Timebase/clock integrity:** explicit local timebase and degradation reporting under DDIL. (Linkport `ResourceLinkTimeProvider`/`Timebase`; synthesis.)
- **Data handling and provenance:** classification/handling, model-weight provenance/licensing, local audit retention. (DICE `Q18`/`Q66`; synthesis.)
- **Authority unreachable/abort path:** runtime must not override Linkport fail-closed/explicit-denial semantics; abort/stop path must remain usable even if authority is unavailable. (Linkport authority/containment semantics; synthesis.)
- **Interoperability:** stable adapter contract for multiple engines/providers; model/runtime metadata normalization; no vendor lock-in. (DICE `Q65`/`Q79`; synthesis.)
- **Testability:** deterministic mock/reference engine, controllable clocks/resources/fault injection for conformance/simulation; per-rule probes and negative tests. (Linkport conformance model; synthesis.)

## Related notes

- [Linkport mapping and gaps](linkport-mapping.md)
- [Runtime requirements](../requirements/runtime-requirements.md)
- [Engine requirements](../requirements/engine-requirements.md)

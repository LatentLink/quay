---
title: DICE Coverage Matrix
status: draft
tags: [quay, program, dice, coverage, traceability, runtime, engine]
---

# DICE Coverage Matrix

Re-assessment of Quay’s engineering spec against the DICE Proposers’ Day briefing, all 16 section notes, the Q&A clarifications, and the 10-layer DICE stack/coverage matrix. It identifies DICE requirements, properties, and concepts associated with the inference/runtime stack, maps them to Quay requirements/docs, and records gaps/decisions. It is engineering traceability, not a claim that DICE mandates Quay or Linkport.

Upstream source: <https://github.com/LatentLink/latentlink-dice> (`docs/stack/`, `dice-vault/DICE/`). Status terms: **Covered** (existing/new Quay requirement/architecture maps it), **Partial** (some aspect mapped; noted gap), **External/Boundary** (owned outside Quay/Linkport/PASO), **Open/BAA-dependent** (unresolved or notional).

## 1. Inference/runtime stack scope

Primary DICE layers for Quay: **`00` Compute & Scale Runtime**, **`03` State/Context/Memory**, **`04` Agent Execution/Inference**, **`05` Local Control/Alignment (TA2)** — with cross-cutting **`06` Resilience/Trust/Controlled Emergence**, **`07` Evaluation/Digital Society (TA3)**, and **`09` Observability/Audit/Interoperability**. Quay interfaces with **`01` P2P/Communication** (Linkport bridge/PASO) and plugs for **`02` Coordination/Agreement (TA1)**; **`08` Mission/Application** policy/authority stays external.

## 2. DICE requirements/properties → Quay coverage

### 2.1 Collective properties, operating model, and constraints

| DICE requirement / concept | Source | Layer | Quay coverage / mapping | Assessment / gap action |
|---|---|---|---|---|
| Scalable, adaptable, resilient, plug-and-play collective | `§03`; stack `04`/`05`/`06` | 03/04/05/06 | DICE properties table (`dice-alignment.md`); RT-01/06/10/16/17/20/29; ENG-13/14/15 | Covered; scale/adaptation/resilience observables expanded in RT-33/37/42/44. |
| Heterogeneous multi-vendor LLM/VLM/VLA; open-weight + closed APIs; non-latest closed versions; efficient small open models; no parameter-count limit; mixed pretrained + analytic/non-ML; Phase-1 portability assumptions (`Q67`); homogeneous assumptions allowed if described (`Q82`); analytic/non-ML substrates (`Q10`/`Q111`) | `§03`/`§04`; `Q7`/`Q10`/`Q43`/`Q47`/`Q65`/`Q67`/`Q69`/`Q75`/`Q79`/`Q82`/`Q95`/`Q107`/`Q111`/`Q113`/`Q42`/`Q56`/`Q89`/`Q96`/`Q106` | 00/04 | RT-02/03/04/07/17/20/45/46; ENG-01/05/06/12/15; IF-04/09; model registry/version/deprecation notes | Covered; interface contract explicitly separates engine adapters and closed/shallow refusal; portability/heterogeneity assumptions recorded as vendor-agnostic adapter requirements. |
| Underlying models fixed; adaptor-controlled memory; fine-tuning (`Q24`/`Q25`) unresolved | `Q95`; `Q24`/`Q25` | 03/04/05 | RT-03/10/11/12/41; ENG-12; open question 10; DICE alignment notes | Covered as constraint/open tension; docs do not resolve fine-tuning. |
| Workflow-free dynamic missions; rapid decentralized decisions/reconfiguration; adaptive roles | `§01`/`§04`/`§05`/`§15`/`§16` | 02/04/05/08 | RT-05/09/14/17/40; adaptation/fallback; composition roots; control hooks | Covered at runtime mechanics/hooks; coordination/role algorithms external. |
| Human mission intent/high-level assignment; no continuous intervention; remain under control; override/abort; policy/ROE external | `§02`; `§08`; `§12`; `Q3`/`Q6`/`Q90` | 08/05 | RT-24/36; IF-12; DICE properties table; battlefield constraints | Covered; mission/policy/authority services external. |
| Contested, degraded, comms-limited/denied environments; offline operation | `§03`; `Q72`/`Q73`/`Q97` | 01/06 | RT-01; battlefield constraints; Linkport link-state metadata; PASO external | Covered in Quay boundary; transport/DTN owned PASO; runtime offline-first synthesis. |
| Simulation-only evaluation; no physical platforms/hardware; no GFE compute; coarse-grained simulation acceptable; physical/social/cyber domains | `§13`–`§15`; `Q8`/`Q17`/`Q32`/`Q42`/`Q56`/`Q89`/`Q96`/`Q99`/`Q106`/`Q108`/`Q114` | 00/07 | RT-07/18/24/28/31/44/45; ENG-01/06/09; IF-08; budget/resource notes | Covered; TA3 simulation/ground truth external; no hardware/compute assumptions. |
| DoW-relevant use cases; TA3 general approach via specific use cases; planning + execution; abstract sensors/actuators; TA3-defined input modalities; simulated human agents possible | `Q34`/`Q36`/`Q55`/`Q85`/`Q108`/`Q114`; `§13` | 04/07/08 | RT-24/07; ENG-06; IF-08; simulation/action boundary; architecture scenarios | Covered; runtime does not own simulation semantics/use cases. |
| No centralized planner/global truth/global ledger/trustless token economics; sparse/partial observability; no all-to-all; no shared world model | `§03`; `§08`; `Q37`/`Q38`/`Q72`/`Q73`; stack Home | 01/02/03 | Overview boundaries; consensus/state doc; RT-01/10/11/41; PASO/Linkport docs | Covered; `Q37`/`Q38` remain open; runtime no global memory/planner. |
| Agent architecture independent of inter-agent communication constraints (`Q76`); non-ML local-rule substrates allowed (`Q10`) | `Q10`/`Q76` | 01/02/04 | RT-02/07/19/34; IF-01/15; Terms/boundaries | Covered; runtime transport-neutral and substrate-agnostic. |

### 2.2 Compute & Scale Runtime (`00`)

| DICE requirement / concept | Source | Quay coverage / mapping | Assessment / gap action |
|---|---|---|---|
| Scale targets: 500→5K→100K agents; 5K→50K→1M interactions; failures 20% benign→20% Byzantine→33%; recovery O(N²)→O(N log N)→O(N); role coherence 1K→1K adversarial→10K adversarial steps; domains Physical+Social→+Cyber; notional/TA3-revisable; counts correspond to formal evaluation settings | `§14`; `Q26`/`Q50`/`Q77`; `LP-CON-002` | RT-14/15/16/18/33/37/44/45; DICE alignment notional notes; architecture options | Covered as notional observability/scale targets (not hard-coded thresholds); added RT-44 capacity/load diagnostics and RT-37 inference-step accounting. |
| Communication/interaction scaling O(N²)→O(N log N)→O(N); spanning-tree path; Phase 1 all-pairs benign, Phase 2 robustness, Phase 3 scale; existing sim ~2k–5k vs 100K | `§13`–`§15`; `§14` transcript | PASO docs for topology/P2P; Quay RT-16/34/44/45; PASO external | External to Quay runtime beyond scale/capacity/non-assumption; docs cross-link PASO. |
| Model inference/runtime substrate; compute budgeting/profiling/resource accounting; resource telemetry/capacity diagnostics; worker/session scheduling | Stack `00`; `§13`–`§15`; `Q42`/`Q56`/`Q77`/`Q89`/`Q96`/`Q106` | RT-05/06/14/15/16/18/29/30/44/45; ENG-07/08/09; IF-07/13 | Covered; added runtime/engine configuration/reproducibility bundle (RT-45) and capacity/load harness hooks (RT-44). |
| Efficient heterogeneous inference; non-latest closed model version/deprecation; model/version/hash/license/resource envelope | Stack `00`/`04`; `Q42`/`Q56`/`Q89`/`Q96`/`Q106` | RT-03/04/15/18/45; IF-04/13; model registry notes | Covered; closed version pinning/deprecation explicit. |
| Deterministic/reproducible simulation/runtime configurations where possible; hardware/precision assumptions | `§13`–`§15`; `Q77`/`Q91` | RT-18/32/45; ENG-09; IF-13 | Covered; non-determinism/precision reported, TA3 owns experiment reproducibility. |
| Per-agent cost drivers (weights, event/audit retention, unbounded queues) and host-local scale efficiency | Stack `00`; composition pattern | RT-16/30/44; architecture overview | Covered; host-local runtime scale not process-per-agent microservices. |

### 2.3 State / Context / Memory (`03`)

| DICE requirement / concept | Source | Quay coverage / mapping | Assessment / gap action |
|---|---|---|---|
| Partial observability; partially synchronized world models; bandwidth limits; no shared truth; local decisions; shared plan/context exchanged peer-to-peer | `§03`; `§07`; `Q72`/`Q73`; stack `03` | Overview; consensus/state doc; RT-10/11/38/41; PASO/Linkport docs | Covered; local-only state/projections, no global truth. |
| Per-agent local memory/context; observation/evidence records with provenance/confidence; shared plan/context artifacts/projections; consistency/incompleteness; invalidation/versioning/rollback/snapshot | Stack `03`; `§10`; `Q31`/`Q53`/`Q73`/`Q95` | RT-08/09/10/11/12/13/25/38/41; ENG-04; IF-05 | Covered after adding RT-38 diagnostics and RT-41 observation/evidence/shared-artifact substrate; Linkport memory API gap recorded. |
| Hierarchical memory/context engineering as candidate local-control lever | `§10`; `§11`; stack `03`/`05` | RT-09/10/11/12/19/40; candidate lever notes | Covered; strategy pluggable, runtime owns physical context/KV mechanics. |
| Context inconsistency/incompleteness as TA2 condition/metric; stale/contaminated context invalidation without central coordination | `§10`; stack `03`/`05` | RT-25/38/41; RT-33 observables; consensus/state doc | Covered; raw diagnostics/evidence exposed; construct `03`, measurement contract `07`, collection schema `09`. |
| Fixed underlying models; learning/adaptation via adaptor-controlled memory; Q24/Q25 tension | `Q95`; `Q24`/`Q25` | RT-03/10/11/12/41; ENG-12; open question 10 | Covered; no hidden model training; Q24/Q25 remains open. |
| Snapshot/rollback/quarantine/wipe/entropy-release levers | `§06`; `§10`; `Q11` | RT-12/26/42; ENG-04 | Covered; periodic entropy release timing/algorithm external controller. |

### 2.4 Agent Execution / Inference (`04`) and local adaptor

| DICE requirement / concept | Source | Quay coverage / mapping | Assessment / gap action |
|---|---|---|---|
| Foundation models LLM/VLM/VLA; agents wrap models with roles/memory/tools; diverse roles/expertise; vendor-agnostic plug-and-play; external TA3-provided agents; no agent construction | `§03`/`§04`/`§07`; `Q24`/`Q25`/`Q47`/`Q65`/`Q75`/`Q79`/`Q107` | RT-02/03/04/07/08/20; ENG-01/02/06/12/14; architecture options; terms | Covered; runtime wraps/serves agents/engines, not an agent-construction framework. |
| Local adaptor per agent: interfaces one agent, controls it, mediates inter-agent conversation; coordination + local inference control components | `§03`; `§07`; `Q24`/`Q25` | Overview terms; DICE local-adaptor vs Linkport plugs interpretation; Linkport mapping; IF-11 | Covered as deliberate Linkport plugs boundary; inbound-only mediation limitation recorded; outbound route open. |
| Open/deep vs closed/shallow access; closed models standard agentic framework only, no deep internals; honest capability probes/manifests; proxy/UQ for closed | `§10`/`§11`; `Q65`/`Q69`/`Q95` | RT-04/07/20/46; ENG-03/04/05/06/15; IF-04/10; linkport mapping | Covered; live probe/evidence and typed deep-hook gaps explicit. |
| TA3-provided abstract sensors/actuators; planning + execution in simulation; tool/action interfaces; TA3 input modalities; no physical platform assumption | `§13`; `Q85`/`Q108`/`Q114` | RT-24; ENG-06; IF-08; scenario pipeline; Linkport SimulationProvider | Covered; runtime does not own simulation/actuator semantics or execute effects. |
| Attention quadratic context cost; autoregressive hallucination under ambiguous/contradictory info | `§05` | RT-09/25/38; engine requirements; no hallucination elimination promise | Covered; explicit context budgets and uncertainty/conflict metadata; no overclaim. |
| Agent architecture and communication constraints uncoupled (`Q76`); no parameter limit (`Q43`); mixed pretrained + analytic agents (`Q7`/`Q113`); non-ML local-rule substrates (`Q10`); variant analytic/pretrained scope (`Q111`) | `Q7`/`Q10`/`Q43`/`Q76`/`Q111`/`Q113` | RT-02/07; ENG-01/06/14; IF-15; terms | Covered; runtime/engine transport-neutral, non-ML-capable; Q111 remains BAA-deferred scope context. |

### 2.5 Local Control / Alignment (`05`)

| DICE requirement / concept | Source | Quay coverage / mapping | Assessment / gap action |
|---|---|---|---|
| Local controller for single agent over long horizon; role coherence + mission alignment under uncertainty/adversarial perturbations; model-agnostic for open + closed models | `§10`; `Q11`/`Q24`/`Q25`/`Q50`/`Q69`/`Q95` | RT-08/19/20/21/22/23/36/40; IF-11; control hooks/guarantee metadata | Covered; controller algorithms external; runtime exposes state/hooks/observables. |
| Balance constraining behavior with cognitive agility/novel courses of action; avoid deterministic/single-choice collapse | `§10`/`§12`; `Q11` | RT-19/21/40/43; DICE properties table | Covered after adding RT-43 diversity/novelty/agility observables and RT-40 role lifecycle. |
| Candidate levers: activation steering, hierarchical memory/context engineering, UQ/semantic entropy; role vectors/negation/reinforcement/subspace; single-request vs multi-turn limitation | `§10`/`§11`; `Q65`/`Q69`/`Q92`/`Q94`/`Q95` | RT-09/20/21/40/43/46; ENG-05; IF-10; open question 9 | Covered as candidate/optional levers; multi-turn validation remains open; deep-hook metadata/typed surface added. |
| Platonic representation hypothesis/cross-model representation alignment; proxy control for closed models; complementary representations/self-assessment/learning/imitation | `§11`; `Q92`–`Q94` | RT-20/46; ENG-05; IF-10; open DICE property notes | Covered after adding RT-46; no cross-model transfer/stability guarantee; proxy/representation metadata explicit. |
| TA2 metrics: role coherence length in inference steps, attack strength, context inconsistency/incompleteness; time horizon in inference steps; coherence/variance degradation under interaction | `§10`/`§14`; `Q50` | RT-33/37/38/39/43; IF-06; RT-22 | Covered after adding RT-37 inference-step tracking, RT-38 context diagnostics, RT-39 attack/prompt provenance; metric constructs `05`/`07`. |
| Coordination↔control coupling: expectations/invariance properties ↔ guarantee contract; joint local adaptor; peer monitoring/control trust open | `§12`; `§07`; `Q30`/`Q61`/`Q64` | RT-19/22/23/36/40; IF-11; consensus/state doc; open question 5 | Covered as interface/hook/metadata; guarantee schema and trust assumptions open; control/coordination algorithms external. |
| Role discovery/realignment/refinement, peer consensus reputation (Phase 2/3) | `§15` | RT-40 (role/control-target lifecycle); IF-11; open question; consensus/state doc | Covered as runtime state/hooks support; algorithms/reputation external. |
| Controlled emergence: stochastic/statistical bounds, bounded coherence/alignment, not deterministic single outcome; periodic entropy release/external control | `§06`; `Q4`/`Q11` | RT-12/19/21/33/40/43; ENG-12; consent/state doc | Covered; controller algorithms external; observables raw. |

### 2.6 Resilience / Trust / Controlled Emergence (`06`)

| DICE requirement / concept | Source | Quay coverage / mapping | Assessment / gap action |
|---|---|---|---|
| Failure, compromise, rogue, conflicting information benign/malicious, broken link, agent drop-offs, adversarial attacks on local models/information (not network infrastructure); adaptive governance/attack assumptions stated by proposals (`Q28`) | `§03`/`§05`/`§06`; `Q13`/`Q15`/`Q28`/`Q53`/`Q80`/`Q97` | RT-06/25/26/29/42/47; Linkport failure signals/containment; PASO link state external | Covered for runtime/engine; network transport/route policy external (`Q53`/`Q13`); rogue signal gap remains in Linkport; Q28 attack-assumption field recorded as external input/requirements context. |
| Compromise cascade/infectious spread; measurable containment expectations; policy/substrate/instrumentation resilience levels | `§05`; `Q13` | RT-06/26/42; IF-08/12; DICE alignment; open monitoring/trust | Covered after adding RT-42 measurable containment/isolation/recovery evidence; route/policy external. |
| Integrity/provenance/taint checks; conflicting-information guards; stale/contaminated context invalidation | `§03`/`§05`/`§06`; `Q53` | RT-25/38/41; IF-10; consensus/state doc | Covered; fusion/consensus policy external `02`. |
| Drift/entropy/alignment/coherence loss; emergent misbehavior/private language/API key leakage; collective amplification of injected/ambiguous info; drift vs human-influenced | `§06`; `Coverage Matrix` | RT-12/27/30/31/39/43/45; DICE properties; scenario edge cases | Covered after adding RT-39 prompt/control/human provenance and RT-43 observables; secret/API-key boundary exists (RT-27). |
| Trust lineage/revocation/recoverability, attestation, peer monitoring/control, open governance | `Q6`/`Q27`/`Q49`/`Q93`; `§12` | RT-25/42/47; IF-07; open question 15 | Partial/Open/BAA-dependent; runtime exposes evidence/quarantine only; trust/attestation policy external. |
| Phase 1 benign vs Phase 2 adversarial robustness; failure/compromise injection via TA3 | `Q26`; `§13` | RT-31/39/42/45; RT-44 harness; TA3 external | Covered as observability/repro hooks; injection/scenarios/ground truth TA3 external. |

### 2.7 Evaluation / Digital Society (`07`) and Observability / Audit / Interoperability (`09`)

| DICE requirement / concept | Source | Quay coverage / mapping | Assessment / gap action |
|---|---|---|---|
| Simulation environment/scenarios physical/social/cyber; distributed info gathering; ambiguous/contradictory evidence; elicit collaboration/competition/collusion; experiments 1–3; perturbation/attack injection; baselines; open evaluation/reproducibility | `§13`–`§15`; `Q4`/`Q5`/`Q26`/`Q34`/`Q36`/`Q55`/`Q77`/`Q85`/`Q91`/`Q108`/`Q114` | RT-24/30/31/33/39/42/44/45; IF-06/08; DICE alignment/stack placement; scenario docs | External TA3 semantics/ground truth; Quay supplies execution observables, config/repro metadata, simulation boundary, no ground-truth leakage. |
| Metrics: MSR, time to recover to original MSR, post-adaptation performance, role coherence length, attack strength, context inconsistency/incompleteness, #agents/#interactions/#failures/#compromises, mission complexity (task graph/density/diameter), emergent teaming/new adaptation novelty | `§05`/`§08`/`§10`/`§13`/`§14` | RT-30/31/32/33/37/38/39/42/43/44/45; IF-06; current status | Covered as local observable/evidence support; metric constructs/measurement owned `02`/`03`/`05`/`06`/`07`/`09`; mission-level metrics external. |
| Ground-truth separation; dedicated evaluator-only channel; drift vs autonomous attribution; no operational certification/DICE validation overclaim | `§06`/`§13`–`§15`; `Q4`/`Q5`/`Q77`/`Q91`; `LP-REQ-011` synthesis | RT-31/39/45; IF-06/08; Linkport mapping (no evaluator channel gap); `LP-CON-004` | Covered as guard/gap; ground-truth ownership open; dedicated evaluator channel not modeled. |
| Capability/agent registry; interface/schema conformance; assumption/config registry; reproducibility packaging; cross-vendor interoperability evidence; audit/provenance store; remote attestation/closed purpose-rights records | Stack `09`; `Q6`/`Q7`/`Q13`/`Q24`/`Q25`/`Q47`/`Q49`/`Q53`/`Q62`/`Q65`/`Q66`/`Q69`/`Q77`/`Q79`/`Q91`/`Q95`/`Q107` | RT-03/04/18/22/30/32/33/45/47; ENG-13/15; IF-04/06/07/13/14 | Covered with RT-45 config/assumption/repro bundle, RT-47 trust/purpose-rights evidence, and M6 implemented ENG-15/IF-14 engine/runtime conformance; remote attestation and trust policy remain open. |
| Per-session inference-step/timebase; interaction/turn counts/depth; sparsity/isolation pathology (84.6% single-agent submolts/0.5% depth≥2); competition/mechanism-gaming observables | `§06`/`§08`/`§10`/`§14`; `Coverage Matrix` | RT-33/37/39/43; PASO docs for sparse interaction observables | Covered; Quay emits local runtime observables; collective/network topology metrics PASO/TA3. |

### 2.8 Mission / Application (`08`) and external boundaries

| DICE requirement / concept | Source | Quay coverage / mapping | Assessment / gap action |
|---|---|---|---|
| Human high-level mission/objective; remain under control; no continuous intervention; mission-level guarantee/assurance; override/abort; after-action/audit | `§01`/`§02`/`§08`/`§12`/`§15`/`§16`; `Q3`/`Q6`/`Q11`/`Q34`/`Q55`/`Q90` | RT-24/32/36; IF-12; DICE alignment; battlefield constraints | Covered; authority/policy/mission logic external; runtime accepts context/exposes hooks/audit. |
| DoW use cases; hybrid workflow + decentralized final systems; use-case criteria; transition readiness | `§15`/`§16`; `Q34`/`Q55` | DICE alignment/options; open questions; roadmap M6 scenario validation | Covered as context; Quay not mission application/use-case owner. |
| TA1 coordination/consensus/capability-state fusion; TA2 controller/UQ algorithms; TA3 simulation/metrics/ground truth; policy/authority; P2P/PASO transport; Linkport contract/conformance | `§07`–`§16`; stack boundaries | Overview/consensus doc; Linkport mapping; PASO docs; ROADMAP/TASKS boundaries | External/Boundary; Quay does not implement these or collapse them into runtime/contract. |

## 2.9 M5 implementation evidence notes

M5 implements the runtime-side mechanics for these traced requirements without changing ownership boundaries: host-local scheduler/admission/backpressure (`RT-14`), resource accounting/capacity/overload diagnostics (`RT-15`/`RT-44`/`RT-45`), weights-only sharing with isolated sessions/caches and policy-gated recovery blast radius/per-agent accounting (`RT-16`/`RT-42`), explicit model/fallback/degraded selection and reproducibility bundles (`RT-17`/`RT-18`/`RT-45`), and reference llama.cpp/closed-provider adapters (`ENG-01`–`ENG-14`/`IF-09`). DICE notional scale metrics, coordination/control algorithms, TA3 ground truth, policy/authority, and PASO routing remain external; no operational-certification claim is made (`LP-CON-004`).

## 2.10 M6 conformance, scenario, and hardening evidence notes

M6 adds local validation evidence without changing DICE metric/ground-truth ownership or making an operational-certification claim (`certification_claim: none`, `LP-CON-004`). The nine Linkport `conformance/dice` observables map to Quay runtime/binding surfaces as follows; Linkport’s `conformance/dice` suite remains canonical for its coordination plug/endpoint checks, and Quay does not duplicate that harness:

| `conformance/dice` observable | Quay mapping / local evidence |
|---|---|
| `session_identity_stable_turns` | Per-session identity-stable interaction turns in `generation_completed` telemetry and `Session.Metrics`; treated only as a local identity-stability turn count, **not** DICE role-coherence-length measurement (renamed from the earlier turn-count proxy `role_coherence_steps`). |
| `interaction_turns` | `Session.Metrics` step/turn counters and generation telemetry `interaction_depth`/`turn_count` across repeated interactions. |
| `session_correlated_events` | Bounded fan-in telemetry hub filtered by session/correlation ID across runtime + endpoint sources. |
| `local_memory_roundtrips` | Session artifact put/get and binding Linkport `MemoryStore` write/read with provenance; local-only/no global truth. |
| `control_messages` | Linkport `LocalControlPort`/`ControlMessage` queue send/receive plus binding `ApplyControl` state recording; outcomes distinguish `recorded` state from `applied` real effects and `unsupported` interventions (H2). |
| `control_telemetry_events` | Runtime `control_event` telemetry with evaluator visibility and control outcome/hook metadata. |
| `sparse_peer_messages` | Linkport single-peer coordination plug/scenario transport explicit `peer://` message kept local/non-broadcast; not P2P peer-delivery validation. |
| `failure_signals_emitted` | Endpoint `EmitFailureSignal` plus binding `ApplyFailureSignal` into runtime `failure_signal` telemetry/timeline without inferring containment policy. |
| `containment_events` | Endpoint containment audit/health hook paired with binding `ApplyContainment` into runtime `containment_event`, reversible scope/session containment, and `EgressAllowed=false` (H2). |

Scenario 1–3 conformance tests use an in-memory mock PASO transport (explicit single-peer sends, partition/reconnect store-forward), deterministic authority/constraint/control/coordinator/simulation stubs, Linkport endpoints, Quay binding/runtime, and mock open/deep + closed/shallow engines. They validate partition/DDIL reachability, containment/stop/cancel/egress, competitive/gaming claims verified against public probes, prompt/perturbation provenance, context conflict/staleness/unverified diagnostics, effectful gates, and ground-truth separation locally; TA1/TA2/TA3 algorithms, ground truth, PASO implementation, live model validation, and deployment policy remain external/open. Security/visibility/version negatives verify secret/API-key redaction (including `[]byte`/`map[string]string` payloads), evaluator-only artifacts excluded from agent-visible state, no ground truth in agent-visible context/output/telemetry, and version-drift/trust/containment fail-closed behavior. Behavioral engine cache reporting currently covers the prompt cache; KV/grammar-cache scoping is declaration-checked plus runtime-tested, with engine-level behavioral observability tracked as open question 36.


## 2.11 Post-M6 audit remediation requirements (H0 decisions)

The 2026-12-18 full systems/DICE audit and H0 decisions ([ADR-0004](../architecture/decisions/ADR-0004-post-m6-assurance-semantics.md), [audit traceability](../planning/audit-traceability.md)) added requirements for properties that were previously declared but not mechanically enforced. Implementation status is tracked in the traceability ledger; all canonical H1–H5 remediation rows are closed as `fixed`, `external-boundary`, or `deferred` with explicit triggers per [Audit Traceability](../planning/audit-traceability.md); this table records requirement mapping.

| Audit finding / DICE gap | New requirement(s) | DICE trace | Primary remediation phase |
|---|---|---|---|
| `AUD-L3`/`AUD-D3` control record vs applied actuation | RT-48 | `§05`/`§07`/`§09` | H2 |
| `AUD-L4`/`AUD-E1`/`AUD-D1` agent/scope containment | RT-49 | `§03`/`§06` | H2 |
| `AUD-L6`/`AUD-P3` context assembly on shipped path | RT-50 | `§03`/`§05` | H2 |
| `AUD-L8`/`AUD-B4`/`AUD-D5` trust scope/skew/refusal | RT-51 | `§06`/`§09` | H3 |
| `AUD-L10`/`AUD-R3`/`AUD-D6` session lifecycle/bounded stocks | RT-52 | `§00`/`§03`/`§06` | H3 |
| `AUD-L11` mechanical evaluator/agent visibility boundary | RT-53 | `§07`/`§09` | H2 |
| `AUD-L5`/`AUD-E2`/`AUD-D7` reversible containment/release vs wipe | RT-54 | `§03`/`§06` | H2 |
| `AUD-L1`/`AUD-L2`/`AUD-D2` cache partition receipt/claim-vs-enforced | ENG-16 | `§03`/`§04`/`§09` | H1 |
| `AUD-E6`/`AUD-D4` unknown resource usage distinct from `0` | ENG-17 | `§00`/`§06` | H1 |
| Direct endpoint containment pairing/scope and non-destructive release | IF-17, IF-18 (accepted H4 Linkport amendments) | `§06`/`§09` | H4 |
| Redaction degradation (`AUD-E3`), prompt-cache effective config (`AUD-L7`), deadlines (`AUD-L9`), telemetry reservations (`AUD-R1`), recovery dynamics (`AUD-R2`/`E5`), closed-provider errors (`AUD-E4`), conformance declaration-vs-enforcement (`AUD-L2`/`B3`/`B5`/`P4`), shared host (`AUD-P2`) | existing RT/ENG requirements strengthened under H1–H3 | `§00`–`§09` | H1–H3 |

External/deployment items remain external; no DICE thresholds are hard-coded and `certification_claim: none` remains.

**H4 implementation note:** external/deployment gap registry expanded with DICE layers/touchpoints/owners/triggers/audit links/boundary classification; optional thin `cmd/quay` composition-root CLI implemented (mock/llamacpp-http, explicit wiring/no daemon/no network listener); accepted Linkport IF-17/IF-18 containment propagation/release implemented locally (Linkport `13ae054`/`787228a`/`3e103d7`, gates passed) with optional Quay binding hooks; Linkport is published; Quay pins `v0.0.0-20261218153052-9533559aafb6` and wires composition `Options.Containment`. See [Verification Evidence](../planning/evidence.md) H4 entry.


**H3 implementation note:** scoped trust evidence with future-skew rejection/re-anchor/refusal telemetry and non-valid credential recovery refusal (`RT-51`); session close/TTL/capacity eviction with bounded context/artifact/KV stocks and snapshot continuity plus active/recent recovery blast radius (`RT-52`); binding default deadlines/priority and HTTP timeout (`AUD-L9`); protected telemetry event retention with separate eviction counter (`AUD-R1`); deterministic auto-recovery drain/notification and cooldown (`AUD-R2`/`E5`); closed-provider structured error classes (`AUD-E4`); explicit shared-host composition with per-scope trust boundaries (`AUD-P2`/`RT-51`). See [Verification Evidence](../planning/evidence.md) H3 entry.


**H2 implementation note:** control outcomes now distinguish recorded state, applied real fallback/abort effects, and unsupported interventions (`RT-48`); scope-level containment/egress/wipe/isolation covers all agent-scope sessions and future sessions (`RT-49`); containment/release is reversible and distinct from quarantine/wipe with data-preserving `ReleaseQuarantine` (`RT-54`); atomic `GenerateWithContext` is used by binding `Interact` with default stale/tainted hygiene and explicit conflict resolution (`RT-50`); `runtime.AgentSession` provides a narrow mechanical agent view (`RT-53`). See [Verification Evidence](../planning/evidence.md) H2 entry and [Audit Traceability](../planning/audit-traceability.md).


**H1 implementation note:** cache reports now carry explicit enforced partition receipts and the reference HTTP transport refuses unproven session-scoped cache (`ENG-16`); unknown resource usage is explicit and the Linkport binding fails closed with `RESOURCE_USAGE_UNKNOWN` (`ENG-17`); runtime prompt-cache config and redaction degradation are observable; conformance includes negative-mutant implementing-layer evidence and `composition.Bundle.RevalidateProbes` triggers post-start drift checks. See [Verification Evidence](../planning/evidence.md) 2026-12-18 H1 entry and [Audit Traceability](../planning/audit-traceability.md).


## 3. Completeness assessment and changes made

The prior Quay spec covered the main DICE properties, stack placement, heterogeneous/open/closed access, sessions/context/memory, control hooks, containment, and Linkport gaps, but re-reading the DICE source exposed gaps that are now closed or explicitly tracked:

1. Added **runtime requirements RT-37..RT-47** for inference-step/timebase accounting, context consistency/incompleteness diagnostics, perturbation/attack and prompt/human-influence provenance, role/control-target lifecycle, observation/evidence and shared-plan artifacts, measurable compromise-containment evidence, diversity/novelty observability, capacity/load diagnostics, configuration/reproducibility bundles, proxy/representation and other-agent local modeling, and trust/identity/quarantine/purpose-rights evidence.
2. Strengthened **engine requirements** (`ENG-03..06`, added `ENG-15`) for streaming/usage/cancellation, session-local KV snapshot/rollback/wipe/quarantine, typed representation/proxy/deep-hook metadata, TA3 modality limits, and a vendor-independent engine-adapter conformance suite.
3. Added canonical **interface requirements `IF-01..IF-16`** and an explicit [Engine and Runtime Interfaces](../architecture/engine-and-runtime-interfaces.md) design specifying Linkport southbound binding, engine adapter contract, deep-hook payloads, control/guarantee interface, telemetry fan-in, resource/trust mapping, simulation/authority/mode boundary, conformance, deployment, and P2P boundaries.
4. Added [ROADMAP.md](../../ROADMAP.md) and [TASKS.md](../../TASKS.md) with milestone ordering, requirement assignment, dependencies, exit gates, slices, and active task queue; added verification evidence log [Evidence](../planning/evidence.md).
5. Updated linkport mapping, architecture/planning/open questions, and DICE alignment links so Quay’s runtime/engine spec is traceable to DICE sources and Linkport contracts.

Remaining gaps are deliberately external/open rather than missing runtime requirements:

- TA1 coordination/consensus/capability fusion; TA2 controller/UQ/guarantee-contract algorithms; TA3 simulation/scenarios/metrics/ground truth; policy/ROE/authority; PASO overlay transport/routing.
- Open/BAA-dependent: fixed models vs fine-tuning (`Q95` vs `Q24`/`Q25`), hybrid local-centralization (`Q37`/`Q38`), attack-model details, simulation fidelity, trust lineage/attestation/governance, notional metric definitions, ground-truth/evaluator-only channel ownership, Linkport contract extension decisions (streaming/typed hooks/live-probe fields/telemetry emission/identity binding/quarantine egress), and guarantee-contract schema.

## Related notes

- [DICE Alignment](dice-alignment.md)
- [Source Index](source-index.md)
- [Interface Requirements](../requirements/interface-requirements.md)
- [Runtime Requirements](../requirements/runtime-requirements.md)
- [Engine Requirements](../requirements/engine-requirements.md)
- [Roadmap](../../ROADMAP.md)
- [Post-M6 remediation roadmap](../../ROADMAP-POST-M6.md)
- [ADR-0004: Post-M6 assurance semantics](../architecture/decisions/ADR-0004-post-m6-assurance-semantics.md)

---
title: External Component and Repository Map
status: active
tags: [quay, planning, dice, external, architecture, repositories, edge]
---

# External Component and Repository Map

Companion to [External and Deployment Gaps](external-deployment-gaps.md). It describes how external DICE-stack components map onto the Linkport/Quay/PASO architecture, where they integrate, whether they should be standalone reusable repositories/packages, and how they could be reused outside defense applications.

```text
Mission / oversight UI, TA3 simulation, TA1 coordinator, TA2 controller,
authority/policy, trust/revocation, evaluator, telemetry/audit sink
                         │  northbound ports / contracts / events
                  Linkport endpoint per agent/node
                         │  Quay southbound binding
              Quay runtime + engine adapters on device
                         │
              device OS / hardware / secure storage
                         │
                  PASO overlay between devices
        (sparse, partitioned, store-forward, identity-bound)
```

On a contested edge deployment, devices are disconnected, intermittent, bandwidth-limited, heterogeneous, and potentially captured or compromised. External services must therefore run as local sidecars or degrade via pre-authorized leases, cached evidence, local fallback, and DTN store-forward. Quay owns onboard inference/runtime mechanics; Linkport owns the local adaptor contract/endpoint; PASO owns transport between devices. None of the external components below belongs in Quay or Linkport core.

Names below are repository/module proposals for the LatentLink organization; check name availability before creating remotes. Existing products remain `LatentLink/linkport`, `LatentLink/quay`, and `LatentLink/paso`. Per-repo seed docs/work order are in [external-repos/Home.md](external-repos/Home.md); Drydock/Convoy/Beacon docs now live in their repository `docs/` vaults; the single-binary/device/Hugging Face direction is in [Edge Device Composition](../architecture/edge-device-composition.md). Frontier validation corrections: v1 integrations are **embedded/in-process only** until provider protocols/ports are decided; Linkport ports are Go interfaces, control-apply is a Quay binding method, trust signals are host-local, and runtime-origin telemetry has no export seam yet.

## Recommended repository portfolio

| Proposed repo / package | Owns | DICE stack | Integrates through | Standalone / prosumer reuse |
|---|---|---|---|---|
| `LatentLink/muster` (`github.com/LatentLink/muster`) | TA1 coordination, planning, task decomposition, conflict fusion/consensus | `02` with `01` | Linkport `CoordinationPort`/P2P bridge, PASO transport, Quay local state | Local multi-agent/home-lab planning, distributed auction/task coordination, offline mesh collectives |
| `LatentLink/helm` | TA2 local controller, role coherence/alignment, UQ/semantic entropy, intervention/fallback policy; guarantee-contract schema owner | `05`, `04`, `12` | Linkport `LocalControlPort`/`ControlMessage`, Quay binding `ApplyControl`/`GuaranteeMetadata` (embedded v1) | Local LLM persona/role controllers, multi-agent home assistant consistency, fallback guardrails |
| `LatentLink/sandtable` | TA3 simulation/evaluation, scenarios, metrics definition, ground truth, adversarial injection, scalable simulation runtime/worker pool/testbed | `07` | Linkport simulation ports, Quay simulation boundary/telemetry/repro, PASO v0 simulation | Local model/agent benchmarks and reproducible experiments, game AI/robotics sandboxes |
| `LatentLink/mandate` | Authority/ROE/policy/constraint/mode decisions and authorization leases | `08`, `06` | Linkport `AuthorityPort`/`ConstraintEvaluator`/`ModePort` gates | Local permission/policy engine for home automation and self-hosted agents, tool-use authorization, offline leases |
| `LatentLink/vouch` | Trust lineage/revocation/quarantine/recoverability and trust-evidence protocol; optional attestation module | `06`, `09` | Pushes trust signals into Quay `Host.ApplyTrustSignalForScope` (embedded v1); Quay binding emits `TrustProvider`/`TrustEvidence` northbound | Homelab device trust/revocation, local PKI/device identity, self-hosted attestation |
| `LatentLink/lookout` | Failure/compromise/rogue detection, emergence/drift/entropy monitoring, conflict/provenance guards | `06`, `09` | Linkport failure-signal/event/audit surfaces, Quay telemetry/containment, Vouch/Mandate, Beacon | Local multi-agent drift/anomaly/secret-leak monitoring for homelab fleets |
| `LatentLink/beacon` | External telemetry/audit/repro export sink and wire adapter | `09` | Quay `Host.Telemetry()` poll surface/endpoint exporter (runtime export seam pending), Linkport `EventSink`/`AuditPort` | Local-first observability/audit dashboard for homelab models and edge devices |
| `LatentLink/bridge` | Human mission/oversight console/controller (embedded v1); optional notification/approval workflow UI | `08` | Linkport authority/control/failure-containment APIs (in-process), Beacon views, Quay hooks | Home robot/agent fleet console, local mission dashboard, approval/notification UI |
| `LatentLink/drydock` | Local model artifact registry/Hugging Face on-ramp: pin/fetch/verify/convert/cache; emits model-artifact specs (not Quay descriptors) | `00`, `04`, `09` (deployment/productization extra) | Convoy/Quay engine adapters consume artifact spec/path; descriptors stay adapter-owned | Personal local-model manager/registry for llama.cpp, quantization/variant verification, LAN model cache |
| `LatentLink/convoy` | Single entrypoint/node manifest v1, wiring, package/sidecar lifecycle; single coordination drainer/egress gate | deployment/composition launcher | Quay/Linkport/PASO public APIs; embedded v1 providers; Drydock model prep | One-command local AI node on laptop/home server; edge bundle/OCI |
| `LatentLink/governor` | Keep-alive/thermal/VRAM/power resource policy adapter (v1 via reports/lifecycle; runtime config immutable) | `00` (deployment/operator) | Quay `Health`/`Resources`/`CapacityReport`/lifecycle/recovery APIs, engine reports | GPU/CPU/VRAM/thermal/battery manager for local AI rigs and edge boxes |
| `LatentLink/keyring` | Host-level credential broker/secret references (per-agent isolation deferred to a Quay scope seam) | `06` (deployment/operator) | Quay public secret/redaction facade + engine allowlisted env, external secret providers | Homelab credential broker, secret rotation/injection |
| `LatentLink/keel` | Data-at-rest encryption/retention/compaction policy for local snapshots/KV/repro | `03`, `06`, `09` (deployment) | Quay KV/snapshot/repro storage, external KMS/storage | Encrypted local state and retention policy for home edge devices/servers |
| `LatentLink/bollard` | Optional OS-level node service/daemon/IPC/auth wrapper (Convoy owns config/packaging) | deployment/operator | Quay `composition`/`cmd/quay`, Linkport endpoint | Self-hosted node service for home servers and edge boxes |
| `LatentLink/curtain` | Optional dedicated evaluator-only channel/isolation mechanism | `07`, `09` (extra) | Linkport contract/port extension, TA3 evaluator/Sandtable | Local AI benchmark/eval isolation; developer/benchmark tooling |
| `LatentLink/chart` | Optional shared cross-product schema/IDL package (not node manifest/Linkport contract owner) | `09` (extra) | Shared telemetry/repro/report envelopes; Linkport/Convoy own their own schemas | Cross-tool schema validation; developer interoperability |
| `LatentLink/conduit` | Optional direct P2P service-port transport/remote streaming over PASO | `01`, `04` (extra) | Linkport service-frame contract extension, PASO streaming/backpressure | LAN/mesh inference sharing between personal devices; offline home clusters |
| `LatentLink/sounding` | Optional open-weight deep-hook bridge/local toolkit (engine bridge first; northbound port undecided) | `04`, `05` (extra) | Quay engine `DeepHookBridge`/`engine.DeepHookProvider`/embedded `Host.DeepHook`; Linkport northbound port requires Order-0 decision | Local open-weight model introspection/steering toolkit (logit lens, activation steering, KV inspection) |

Existing repos: `LatentLink/paso` owns stack `01` transport/overlay; `LatentLink/linkport` owns the local adaptor contract/endpoint; `LatentLink/quay` owns the onboard runtime/engine wrapper.

## DICE-stack external responsibilities

### Coordination / consensus / planning / capability fusion — stack `02` (TA1), with `01`

- **Integration:** Linkport `CoordinationPort`/endpoint queue + mediation bridge; PASO v0 wire/identity/egress gate via Linkport bridge; Quay session memory/shared-plan partial artifacts. Muster consumes CoordinationPort through the Linkport endpoint; **Convoy/composition owns the single serialized drainer loop**; no direct PASO adapter bypassing bridge/evaluator-only refusal. Muster owns shared-plan/context schema + cross-node consistency/invalidation with Linkport/Quay local state and supports analytic/hybrid non-ML substrates (Q10/Q7/Q113).
- **Standalone/reusable:** Yes — standalone coordinator service/library, recommended `LatentLink/muster`; algorithms can be pluggable packages (auction/contract-net, distributed planning, conflict-fusion/Byzantine-consensus candidates).
- **Concerns:** Partial observability, partition/replanning, coordination overhead at scale, corrupted/Byzantine information, no central planner/global truth, mapping mission intent to task graphs, role/task expectations to controllers.
- **DICE/battlefield role:** Distributed mission brain over sparse edge nodes. Replans locally when links/nodes fail; no fixed master. “Consensus” means fault-tolerant conflict fusion/coordination under partial view, not blockchain/token consensus.
- **Other prosumer uses:** Local multi-agent home-lab planning/coordination, distributed task auctions among personal devices, offline mesh coordination experiments.

### Local controller / TA2 algorithms — stack `05` (TA2), `04`, `12`

- **Integration:** Linkport `LocalControlPort`/`ControlMessage`; **control-apply is a Quay binding method (`ApplyControl`), not a Linkport port**; embedded v1 Helm uses binding/runtime facade in-process; sidecar/remote requires an Order-0 northbound control-apply/control-result port decision. Quay runtime control mechanics/outcomes and `GuaranteeMetadata`; no control policy in Quay.
- **Standalone/reusable:** Yes — standalone controller service/library, recommended `LatentLink/helm`; **Helm owns guarantee-contract schema**; role evolution/refinement/peer-consensus reputation/complementary representation/other-agent modeling also assigned to Helm (Q92–Q94).
- **Concerns:** Long-horizon role coherence, alignment vs agility, uncertainty/semantic entropy, adversarial perturbation, open-weight steering vs closed-model proxy/UQ, fallback/safe mode, authority bounds.
- **DICE/battlefield role:** Keeps individual edge agents coherent/mission-aligned during long missions and disconnection; open-weight levers and closed-model standard APIs both first-class; candidate approaches not mandated.
- **Other prosumer uses:** Persona/role consistency for local assistant fleets, home multi-agent fallback/guardrails, local-model steering experiments.

### Simulation environment / TA3 ground truth / metrics / adversarial injection — stack `07`

- **Integration:** Linkport simulation ports; Quay simulation boundary, raw telemetry, repro bundles and load harness; PASO simulation after v0; TA3 owns scenarios, evaluator, ground truth, metric definitions, and **scalable simulation runtime/worker pool/sparse transport testbed** (Quay load harness is single-host). DICE teaming constraints (TA3 excluded from TA1/TA2 Q9/Q59/Q63/Q68/Q71; common sim env TA3-provided Q5/Q91) apply.
- **Standalone/reusable:** Yes — standalone evaluation platform, recommended `LatentLink/sandtable`, with reusable scenario/benchmark/scale packages. Repro limits: per-generation applied/degradation not yet in repro bundles, llama.cpp nondeterminism declared not eliminated, no frozen schema; Q50 inference-step horizons and `runtime.CompareReproBundles` audits required.
- **Concerns:** Scale, deterministic/reproducible experiments, ambiguous/conflicting evidence, failure/attack injection, ground-truth isolation, metric definitions (MSR, recovery, role coherence, mission complexity), open evaluation, notional targets.
- **DICE/battlefield role:** Synthetic wargaming/test range for the collective without live platforms; exercises comms loss/attack/recovery; never leaks ground truth into agent-visible paths.
- **Other prosumer uses:** Local model/agent benchmarks, reproducible experiment harnesses, robotics/game-AI sandboxes.

### PASO P2P / overlay transport — stack `01`

- **Integration:** Linkport P2P bridge transports opaque coordination/mediation frames; PASO provides discovery, sparse neighbors, partition-aware routing, DTN/store-forward, relays, peer identity binding, fault injection; Quay supplies link-state callbacks and egress/containment handoff.
- **Standalone/reusable:** Already standalone at `LatentLink/paso`.
- **Concerns:** Sparse topology/bandwidth budgets, broken links/partitions, store-forward, peer identity/attribution, reply-to/idempotency/duplicate suppression, route exclusion/egress, no central master/global registry.
- **DICE/battlefield role:** Comms fabric across contested/disconnected edge devices; forwards stored messages when links return; routes around failed/contained peers; prevents Quay/Linkport from becoming a global broker/planner.
- **Other prosumer uses:** Offline/LAN mesh messaging between personal devices, store-forward home networks, local-first peer apps.

### Policy / ROE / authority / constraint / mode decisions — stack `08` / `06`

- **Integration:** Linkport `AuthorityPort`/`AuthorityGatePort`/`ConstraintEvaluator`/`ModePort` and effectful gates; composition wires providers; Quay never decides policy.
- **Standalone/reusable:** Yes — external authority/policy service or deployment policy engine, recommended `LatentLink/mandate`; policy/leases reusable as packages.
- **Concerns:** Mission intent, delegation/authority chains, ROE/constraints, shadow/live separation, authorization leases, offline authorization, override/abort, fail-closed behavior, audit.
- **DICE/battlefield role:** Represents command intent/ROE/authority at the edge; gates enforce locally when disconnected via pre-authorized leases; human abort/override remains possible.
- **Other prosumer uses:** Local permission/policy engine for home automation and self-hosted agents, tool/action authorization, guest/parental policies, offline capability leases.

### Ground-truth separation and evaluator integration — stack `07` / `09`

- **Integration:** Quay mechanical `AgentSession` view vs full evaluator/audit `Session`; Linkport event visibility contract; external TA3 evaluator consumes evaluator-only telemetry/audit.
- **Standalone/reusable:** Evaluator/ground truth belongs to `sandtable`; separation is a cross-cutting requirement. Optional dedicated channel implementation is `LatentLink/curtain`; not a Quay core product.
- **Concerns:** No leakage of ground truth/scenario/metric internals; mechanical enforcement; evaluator authentication; provenance/audit; ability to evaluate without agent gaming.
- **DICE/battlefield role:** Keeps test/evaluation/after-action trustworthy under contested networks; evaluator data may use a separate management channel or offline collection.
- **Other prosumer uses:** Local benchmark isolation for AI experiments; developer harness separation (niche).

### Trust lineage / revocation / quarantine / recoverability and trust-evidence protocol — stack `06` / `09`

- **Integration:** Quay public trust-signal/evidence methods (host/scoped `ApplyTrustSignal*`/`TrustEvidence*`), refusal telemetry, skew bounds, recovery/release guards (Quay enforces atomicity/fail-closed/skew/recovery blocking); Quay binding emits northbound Linkport `TrustProvider`/`TrustEvidence`; Vouch pushes signals into `Host.ApplyTrustSignalForScope` embedded v1; remote trust admin API does not exist yet (Order-0 decision).
- **Standalone/reusable:** Yes — standalone trust/revocation service/protocol, recommended `LatentLink/vouch`; optional attestation module inside Vouch (Q49 boilerplate/open candidate, not DICE base requirement).
- **Concerns:** Trust lineage, revocation/quarantine, recoverability, stale evidence under partition, per-agent/binding scoping, credential status, unreliable/misaligned agents, recovery only after trusted evidence, BAA/policy dependency.
- **DICE/battlefield role:** Fences revoked, compromised, or misaligned edge nodes; supports controlled recovery; local cached/expired evidence and fail-closed guards keep operation safe under comms loss.
- **Other prosumer uses:** Homelab device trust/revocation, local PKI/device identity, self-hosted attestation for personal devices/IoT.

### External telemetry / reproducibility export sink and wire format — stack `09`

- **Integration:** Quay `Host.Telemetry()` poll surface/optional endpoint exporter and repro bundles (runtime-origin export seam pending); Linkport `EventSink`/`AuditPort`; external collector/audit store/wire adapter; egress subject to containment; offline buffering/DTN; metric definitions stay Sandtable/`07`.
- **Standalone/reusable:** Yes — external sink/collector/observability product, recommended `LatentLink/beacon`; reusable exporter/schema packages.
- **Concerns:** Secret/prompt redaction, visibility separation, correlation/timebase/provenance, bounded retention/drops, offline buffering/classification, scale, telemetry is not global truth.
- **DICE/battlefield role:** After-action review, assurance, anomaly detection, evaluation collection for disconnected edge nodes; sensitive prompt/model data stays redacted or local.
- **Other prosumer uses:** Local-first observability/audit dashboard for homelab models/devices, privacy-preserving offline logs.

### Failure/compromise/rogue detection and emergence/drift monitoring — stack `06` / `09`

- **Integration:** Consumes Linkport events/audit/failure signals, Quay telemetry/containment/trust, Beacon export, and optionally PASO peer/link events after v0; emits failure/compromise/rogue/uncertainty/conflict signals through Linkport endpoint/Quay containment (rogue type pending Linkport extension), trust/quarantine evidence/recommendations to Vouch/Mandate, and monitoring telemetry to Beacon. Embedded v1; no containment/policy execution.
- **Standalone/reusable:** Yes — standalone monitor/detector library/service, recommended `LatentLink/lookout`; detection/monitoring algorithms external to Quay/Linkport.
- **Concerns:** False positives/negatives, sparse/partitioned observation, adversarial evasion, role/emergence drift baselines, provenance/secret hygiene, alert storms, no global truth, evidence explainability, mapping detections to FailureSignal/containment without overclaiming detection certainty.
- **DICE/battlefield role:** Monitors failure/compromise/rogue conditions and controlled-emergence indicators across edge collectives; feeds containment/trust/policy/after-action loops; does not decide policy.
- **Other prosumer uses:** Local multi-agent drift/anomaly/secret-leak monitoring for homelab AI fleets.

### Rogue failure-signal type extension — stack `06`

- **Integration:** Linkport `contract.FailureSignal` enum/validators/schemas/events; Quay `runtime/containment` `RecordFailureSignal`/containment timeline; binding mapping; PASO transports opaque frames. Today rogue is represented as compromise + details.
- **Standalone/reusable:** No standalone product; a small Linkport contract extension plus tests/conformance. Detection logic is owned by Lookout/controller work.
- **Concerns:** Compatibility/versioning, distinct routing/containment/trust policy for rogue vs compromise, no false confidence in detection, policy outside Quay.
- **DICE/battlefield role:** Rogue agents are a DICE `06` failure mode; distinct signal helps external monitors/authorities trigger containment/recovery consistently across the collective.
- **Other prosumer uses:** Not a consumer feature; only relevant to multi-agent trust/containment tooling.

### Human mission / oversight interface — stack `08`

- **Integration:** External command/operations console/controller calls Linkport authority/control/failure-containment ports; Quay exposes `Override`/`Abort`/`Contain` hooks; PASO links command nodes to endpoints when connected.
- **Standalone/reusable:** Yes — separate mission/command/oversight application, recommended `LatentLink/bridge`; deployment-specific, not a Quay daemon.
- **Concerns:** High-level mission assignment vs continuous intervention (DICE Q3/Q90), authority/authentication, latency/disconnection, after-action views, avoiding central-planner bypass of local autonomy.
- **DICE/battlefield role:** Commander/operator sets mission intent, ROE, constraints, oversight views; edge collective executes autonomously; interface is occasional connected command channel.
- **Other prosumer uses:** Home robot/agent fleet console, local mission dashboard, optional approval/notification UI for self-hosted agents.

## Deployment and operator responsibilities

### Host-local service transport / auth / logging (conditional)

- **Integration:** Deployment wrapper around Quay `composition`/`cmd/quay` or host agent service; Linkport endpoint library-first; Quay CLI currently has no listener.
- **Standalone/repo:** Deployment-specific wrapper/sidecar; if productized as a node service, `LatentLink/bollard`.
- **Concerns:** Loopback/Unix socket, auth/mTLS, origin/CORS, no pprof/prompt logs, rotation; DICE Q53 focuses attacks on local models/information, not network infrastructure.
- **Prosumer reuse:** Self-hosted local node service security for home/edge devices.

### Credential storage / secret references (per-agent isolation deferred)

- **Integration:** Quay public secret/redaction facade (`Host.RegisterSecret`/`runtime.SecretBoundary`, host-wide) + engine `LaunchConfig.EnvAllowlist`/minimal env (process-wide); no per-agent credential seam exists today — v1 is host-level secret references; per-agent isolation needs a future Quay scope-scoped credential seam. Vouch owns trust/credential status/revocation, not secret storage.
- **Standalone/repo:** Yes — external secret manager/agent, recommended `LatentLink/keyring` (host-level v1).
- **Concerns:** Rotation, offline availability, redaction/leakage prevention, least privilege; shared-host per-agent isolation deferred.
- **Prosumer reuse:** Homelab credential broker, per-service secret injection/rotation.

### Live `llama.cpp` compatibility / resource-device mapping / SSE-usage-error detail

- **Integration:** Quay `adapters/driven/engine/llamacpp` loopback HTTP/subprocess Protocol; upstream llama.cpp external binary; live validation opt-in.
- **Standalone/repo:** Adapter is a reusable `quay` package; no separate core repo; upstream build/validation tooling stays external.
- **Concerns:** Edge hardware heterogeneity, quantization/context limits, resource reporting, version drift, streaming/cancel/usage, loopback/offline operation.
- **Prosumer reuse:** Local llama.cpp deployments on laptops/desktops/home servers; already via Quay adapter.

### Keep-alive / thermal / VRAM eviction policy integration

- **Integration:** Quay public facade (`Health`/`Resources`/`CapacityReport`/lifecycle/`Recover`/`SelectModel`/`EffectiveConfig`) and engine reports; runtime config is immutable after `NewHost`, so v1 Governor acts through reports/lifecycle/containment, not config mutation; external policy adapter decides keep-alive/prewarm/evict/fallback.
- **Standalone/repo:** Yes — device/engine resource governor, recommended `LatentLink/governor`.
- **Concerns:** SWaP/thermal/power limits, multi-model load, cold-start latency, OOM recovery, fairness, configurable local policy without notional thresholds.
- **Prosumer reuse:** GPU/CPU/VRAM/thermal/battery manager for local AI rigs/edge boxes.

### Data-at-rest encryption / retention / compaction

- **Integration:** Quay public KV/snapshot/repro surfaces (`Session.Save/Load/List/Quarantine/WipeKVCheckpoints`, `Snapshot`/`RedactedSnapshot`, `Host.TakeEvictedSnapshot`); `runtime/kv` is internal with no pluggable storage port; v1 Keel uses filesystem/block-level encryption preserving disposable/quarantinable cache and quarantine-marker invariants; snapshot/KV/repro stable wire formats remain open/deployment.
- **Standalone/repo:** Yes — secure storage/KMS/retention layer, recommended `LatentLink/keel`.
- **Concerns:** Device loss/capture, crypto-erase/wipe, retention/compaction, key rotation, classification, offline keys, quarantine marker preservation.
- **Prosumer reuse:** Encrypted local state and retention policy for home edge devices/servers.

### Cross-repo version/tag maintenance and GitHub/CI hardening

- **Integration:** `go.mod` pins Linkport; workflows/CI enforce checks; release/operator process.
- **Standalone/repo:** Not a product repo; organization `.github`/release tooling or operator practice.
- **Concerns:** Reproducible builds, dependency/supply-chain integrity, vulnerability scanning, controlled updates for air-gapped/edge deployments.
- **Prosumer reuse:** None direct; engineering best practice.

## Generic productization / extras

### Stable external wire schemas

- **Integration:** `09` interoperability across `03`/`04`/`05`; Linkport contract/schema/repro/telemetry; optional separate schema/IDL package.
- **Standalone/repo:** Optional `LatentLink/chart` only for genuinely shared cross-product schemas; Linkport owns its contract schemas, Convoy owns node-manifest schema; not every internal Quay type needs a frozen schema.
- **Concerns:** Cross-vendor/TA3 interop vs agile internal types; guarantee schema open TA1/TA2 research; snapshot format/encryption deployment policy.
- **Prosumer reuse:** Developer/schema-validation tooling, not a consumer product.

### Typed deep-hook outbound Linkport port

- **Integration:** `engine.DeepHookProvider` is implemented by engine adapters (llama.cpp supports optional `DeepHookBridge`), not a northbound port; embedded Helm already uses `Host.DeepHook`. Optional `sounding` should be an engine-side deep bridge/local toolkit first; a northbound Linkport typed deep-hook port is an Order-0 decision.
- **Standalone/repo:** Optional `LatentLink/sounding`; direction (engine adapter bridge vs local toolkit vs new northbound port) must be chosen before implementation.
- **Concerns:** Open-weight steering/logits/KV for TA2; closed models first-class; payload size/latency/security favors local/onboard use; no cross-model transfer guarantee.
- **Prosumer reuse:** Local open-weight introspection/steering toolkit (logit lens, activation steering, KV inspection).

### Dedicated evaluator-only channel implementation

- **Integration:** `07`/`09` separation mechanism; Linkport contract/port extension; TA3 harness component.
- **Standalone/repo:** Optional `LatentLink/curtain`; ground-truth separation stays in Sandtable/Quay/Linkport boundaries.
- **Concerns:** Evaluator authentication/key management, isolation, no agent access; optional mechanism, not base requirement.
- **Prosumer reuse:** Local benchmark/eval isolation tooling (niche).

### Direct P2P service-port calls / remote streaming

- **Integration:** `01`/`04`/`09`; Linkport currently has no incremental streaming (`ServiceProvider.Stream` collected slice; `AgentBackend` sync) and no service-frame route (P2P-11); requires two new contracts plus PASO v0. Quay transport-neutral.
- **Standalone/repo:** Optional future `LatentLink/conduit`.
- **Concerns:** Sparse/DDIL links, bandwidth/latency, authorization/visibility, stream backpressure, discovery/identity. Onboard inference remains primary; remote streaming is speculative and not needed for scenarios 1–3.
- **Prosumer reuse:** LAN/mesh inference sharing between personal devices, offline home compute clusters.

### Remote attestation protocol

- **Integration:** `06`/`09`; external verifier/device agent; evidence feeds Vouch trust evidence → Quay trust signals (not directly replacing Quay binding `TrustProvider`).
- **Standalone/repo:** Module under `LatentLink/vouch` (`vouch/attest`) or separate hardware-specific attestation service; not a Quay core feature.
- **Concerns:** Root of trust/hardware heterogeneity, key/revocation/offline verification, privacy; Q49 is boilerplate-only/open candidate, optional/BAA-dependent.
- **Prosumer reuse:** Self-hosted device integrity/attestation for homelab/IoT (advanced).

### Closed-model purpose-rights records

- **Integration:** `04`/`08`/`09` deployment/legal metadata; Quay descriptor provenance/license; external governance/registry and policy/authority enforcement.
- **Standalone/repo:** Metadata schema in `drydock`/`chart`; enforcement in `mandate`; no separate runtime repo needed.
- **Concerns:** Vendor terms, controlled/classified use, data-handling restrictions, audit evidence; Q66 BAA/deployment policy.
- **Prosumer reuse:** Personal model license/usage metadata manager (limited).

### Local model artifact registry / content-addressed pull / variants / verification

- **Integration:** `00`/`04`/`09` model supply chain; external registry/artifact store; Drydock emits artifact spec/resolved local artifact; Convoy/engine adapter constructs/owns Quay descriptor.
- **Standalone/repo:** Yes — `LatentLink/drydock`.
- **Concerns:** Edge distribution over DDIL/sneakernet/DTN, content-addressed integrity, signed manifests, license/provenance, rollback, constrained storage.
- **Prosumer reuse:** Personal local-model manager/registry for llama.cpp, quantization/variant verification, LAN model cache.

### Notification / approval / break-glass workflow UI

- **Integration:** `08`/`09`; external UI/workflow service calls Linkport authority/control/containment APIs; Quay hooks.
- **Standalone/repo:** Part of `LatentLink/bridge` (optional workflow module); no separate Quay daemon.
- **Concerns:** Latency/disconnection makes per-action approval a poor fit; high-level mission assignment/autonomy expected; break-glass requires strong auth/audit.
- **Prosumer reuse:** Optional approval/notification UI for self-hosted agents/home automation; normal app/controller feature.

### Broader `cmd/quay` service / IPC / auth hardening

- **Integration:** Deployment/composition root around Quay embedded runtime; `cmd/quay` is intentionally a thin no-listener CLI; Convoy owns node config/packaging/wiring, Bollard optional OS daemon/service/IPC/auth wrapper.
- **Standalone/repo:** Optional `LatentLink/bollard`; requires separate security plan/ADR for any network exposure.
- **Concerns:** Headless edge lifecycle/restart, local IPC security, auth, resource limits, observability, service integration with Linkport/PASO.
- **Prosumer reuse:** Self-hosted node agent/service for home servers/edge boxes.

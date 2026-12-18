# Quay

<p align="center">
  <img src="assets/images/quay-banner.svg" alt="Quay" width="100%">
</p>

<p align="center"><strong>A DICE-aligned local inference runtime and engine seam for Linkport adaptors.</strong></p>

Quay provides the onboard runtime and engine substrate behind Linkport's southbound provider ports: model/session lifecycle, resource-aware scheduling, heterogeneous open/closed engine adapters, control and containment hooks, and bounded telemetry.

Quay is a LatentLink research project informed by DARPA DICE-aligned program requirements. Conformance and validation evidence is local verification only — not operational certification or DICE program simulation validation.

## How it fits

- **Linkport** defines the vendor-agnostic Local Adaptor Contract, ports, endpoint, and conformance harness. Quay implements runtime/engine concerns behind Linkport's southbound ports.
- **Quay** owns the pure `engine/` contract, runtime host/session state, reference engine adapters (`mock`, `llama.cpp`, `closedprovider`), Linkport driving binding, explicit composition constructors, and an optional thin `cmd/quay` CLI.
- **PASO** owns external P2P/overlay transport. **Convoy** is the node launcher/composition repository that stitches Quay, Linkport, PASO, Drydock, and external providers together for end-to-end edge deployments. Quay can also be embedded directly through `composition/` and the `runtime` facade.
- **External products** — coordination (Muster), local control (Helm), policy/authority (Mandate), trust (Vouch), monitoring (Lookout), evaluation (Sandtable), telemetry sink (Beacon), model preparation (Drydock), and mission UI (Bridge) — remain independent repositories wired through public contracts/ports, never imported into Quay core.

## Capabilities

- **Engine-neutral runtime:** lifecycle, live probes, capabilities, tokenize/chat-template, generation/streaming/cancel, usage/errors, prompt-cache receipts, resources/health, and optional typed deep hooks.
- **Sessions and state:** per-agent/session scoped context, memory, artifact and KV state; snapshots/rollback/quarantine/wipe; atomic `GenerateWithContext`; mechanical agent/evaluator visibility.
- **Scheduling and resilience:** bounded admission/queues/quotas/deadlines/cancellation, capacity diagnostics, recovery policy, explicit fallback, reversible containment/release, active-work cancellation, and egress handoff.
- **Assurance boundaries:** truthful control outcomes (`recorded`/`applied`/`unsupported`), fail-closed unknown resources, scoped trust evidence, redaction degradation telemetry, bounded event retention, and explicit evaluator/agent separation.

## Quick start

Requirements: Go 1.27.5+ (module floor `go 1.27.5`) and [Task](https://taskfile.dev) v3.55.0.

```bash
# Run the thin mock-backed CLI
go run ./cmd/quay -engine mock -prompt "hello"
task demo:quay

# Run local quality gates
task check
task cover
task vuln
```

`cmd/quay` is a thin host-local composition root — no daemon or network listener. See [Usage Examples](docs/architecture/usage-examples.md) for shared-host, containment, context, trust, lifecycle, and adapter examples.

## Documentation

Documentation is an Obsidian-style vault under [`docs/`](docs/Home.md), organized by area:

- [Architecture](docs/architecture/Home.md) — ports and adapters, engine/runtime interfaces, composition, scenarios, edge-device composition.
- [Requirements](docs/requirements/Home.md) — `RT-*`, `ENG-*`, and `IF-*` requirements.
- [Reference](docs/reference/Home.md) — Linkport mapping, battlefield constraints, Ollama exploration.
- [Program](docs/program/Home.md) — DICE alignment, coverage matrix, source index.
- [Planning](docs/planning/Home.md) — current status, open questions, evidence, external repo seeds/maps, audit closure.
- [Usage Examples](docs/architecture/usage-examples.md) — practical CLI/API examples for post-M6 features.

Canonical planning lives in [`ROADMAP.md`](ROADMAP.md), [`ROADMAP-POST-M6.md`](ROADMAP-POST-M6.md), and [`TASKS.md`](TASKS.md).

## What Quay is not

Quay is not the Local Adaptor Contract or conformance harness (Linkport), a coordinator/planner or local controller, a policy/ROE/authority service, a P2P overlay (PASO), a model registry/converter (Drydock), a simulation/evaluation platform (Sandtable), a server daemon, or an operational certification claim.

## Contributing

Read [`AGENTS.md`](AGENTS.md) for repository rules and quality gates, and [`SECURITY.md`](SECURITY.md) for vulnerability reporting. Upstream research context: <https://github.com/LatentLink/latentlink-dice>.

## License

[MIT](LICENSE) © LatentLink

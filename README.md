# Quay

<p align="center">
  <img src="assets/images/quay-banner.svg" alt="Quay — local inference runtime and engine seam" width="100%">
</p>

<p align="center"><strong>Local inference runtime and engine seam behind Linkport.</strong></p>

Quay is the onboard runtime and engine substrate that Convoy composes behind Linkport's southbound provider ports: engine-neutral lifecycle, sessions and state, resource-aware scheduling, adapters, and control/containment/trust/telemetry mechanics. Local conformance and validation evidence is verification only — not operational certification or DICE program simulation validation.

## Packages

| Package | Role |
|---|---|
| [`engine/`](engine/) | Engine-neutral interfaces, descriptors, generation/tokenization, and optional deep hooks |
| [`runtime/`](runtime/) | Host/session state, memory/KV, scheduling/resources, control/containment, trust/security, telemetry, recovery, and repro |
| [`composition/`](composition/) | Public constructors for Quay hosts/runtimes and Linkport bindings used by Convoy |
| [`adapters/driven/engine/llamacpp/`](adapters/driven/engine/llamacpp/) | Production llama.cpp engine adapter (`mock`/`closedprovider` for dev/tests) |
| [`adapters/driving/linkport/`](adapters/driving/linkport/) | Quay binding implementing Linkport southbound provider behavior |
| [`cmd/quay/`](cmd/quay/) | Thin host-local composition-root CLI (no daemon or network listener) |

## Quick start

```bash
# Run the thin mock-backed CLI
go run ./cmd/quay -engine mock -prompt "hello"

# Run local quality gates
task check
task cover
```

## Documentation

Start at the [documentation vault](docs/Home.md) — architecture, requirements, program/DICE alignment, reference, and planning.

Canonical Status: [ROADMAP.md](ROADMAP.md) · [ROADMAP-POST-M6.md](ROADMAP-POST-M6.md) · [TASKS.md](TASKS.md) · [SECURITY.md](SECURITY.md)

## License

[MIT](LICENSE) © LatentLink

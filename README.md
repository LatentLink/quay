# Quay

Local, DICE-aligned inference runtime and engine wrapper for Linkport adaptors — model/session lifecycle, resource-aware scheduling, heterogeneous open/closed engines, control hooks, containment, and telemetry.

- Documentation: [`docs/Home.md`](docs/Home.md)
- Architecture: [`docs/architecture/ports-and-adapters.md`](docs/architecture/ports-and-adapters.md) and [`ADR-0001`](docs/architecture/decisions/ADR-0001-ports-and-adapters.md)
- Conformance: offline engine/runtime suite in [`conformance/`](conformance/doc.go) (`task check`; local validation evidence only, no operational certification claim)
- Roadmap: [`ROADMAP.md`](ROADMAP.md)
- Task queue: [`TASKS.md`](TASKS.md)
- Post-M6 audit remediation: [`ROADMAP-POST-M6.md`](ROADMAP-POST-M6.md) and [`docs/planning/audit-traceability.md`](docs/planning/audit-traceability.md)

Related repositories:
- [Linkport](https://github.com/LatentLink/linkport) — Local Adaptor Contract, ports, endpoint, and conformance harness
- [PASO](https://github.com/LatentLink/paso) — external Partition-Aware Sparse Operation P2P/overlay

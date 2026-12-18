# AGENTS.md — Quay

## Purpose

Quay is a DICE-aligned local inference runtime and engine wrapper for Linkport adaptors. It is a separate repository/product: Linkport remains the contract and conformance harness, and Quay implements runtime/engine concerns behind Linkport’s southbound provider ports.

Documentation is an Obsidian-style vault under [`docs/`](docs/Home.md), organized by area: [Architecture](docs/architecture/Home.md), [Requirements](docs/requirements/Home.md), [Program](docs/program/Home.md), [Reference](docs/reference/Home.md), and [Planning](docs/planning/Home.md). Canonical planning is in [ROADMAP.md](ROADMAP.md) (milestones, status, dependencies, exit gates) and [TASKS.md](TASKS.md) (active agent task queue); verification evidence is in [docs/planning/evidence.md](docs/planning/evidence.md). P2P/overlay docs (PASO P2P/overlay topology, `P2P-*` requirements, transport scenarios) live in the separate PASO repository: <https://github.com/LatentLink/paso>.

## Source of truth and reading order

1. `README.md`
2. `ROADMAP.md` — canonical milestone sequence, status, requirement assignment, dependencies, exit gates
3. `docs/Home.md`
4. Requirements: [runtime](docs/requirements/runtime-requirements.md) (`RT-*`), [engine](docs/requirements/engine-requirements.md) (`ENG-*`), [interface](docs/requirements/interface-requirements.md) (`IF-*`)
5. `TASKS.md` — active task queue (read policies and pick/claim tasks)
6. [Engine and Runtime Interfaces](docs/architecture/engine-and-runtime-interfaces.md), [Overview and Composition](docs/architecture/overview.md), [Scenario Pipeline](docs/architecture/scenario-pipeline.md), [Open/Deep Scenarios](docs/architecture/open-deep-scenarios.md)
7. [DICE Coverage Matrix](docs/program/dice-coverage-matrix.md), [DICE Alignment](docs/program/dice-alignment.md), [Linkport Mapping](docs/reference/linkport-mapping.md), [Battlefield Constraints](docs/reference/battlefield-constraints.md), [Ollama Exploration](docs/reference/ollama-exploration.md)
8. [Planning: Evidence](docs/planning/evidence.md), [Open Questions](docs/planning/open-questions.md), [Architecture Options](docs/planning/architecture-options.md)
9. Upstream sources: <https://github.com/LatentLink/latentlink-dice>, <https://github.com/LatentLink/linkport>, <https://github.com/LatentLink/paso>

## Tooling baseline

Requirements: Go 1.27.5+ (module floor `go 1.27.5`; includes the Go stdlib fix for `GO-2026-7038`) and [Task](https://taskfile.dev) v3.55.0.

```bash
task check        # fmt, tidy, vet, lint, test -race, build, workflows, docs links
task test:race    # race detector, shuffle, no cache
task cover        # coverage profile + threshold (75%; skipped while no Go statements exist)
task vuln         # govulncheck -test ./...
task fmt          # gofmt + goimports
task workflows    # actionlint
task docs:links   # Markdown link/item checks + checker tests
task tools        # install pinned tools into .bin
task clean        # remove .bin and coverage artifacts
```

CI runs the same baseline plus vulnerability scanning and gated CodeQL/dependency review/Scorecard workflows. On private repositories, Advanced Security workflows skip unless the repository variable `ENABLE_ADVANCED_SECURITY=true` is set.

## Roadmap and task workflow

- Read `ROADMAP.md` for milestone order, current position, requirement assignment, dependencies, and exit gates.
- Read `TASKS.md` policies and pick/claim a task before implementing; keep task IDs stable.
- Use task metadata: `ID`, `Tags`, `Milestone`, `Details`, `Files`, `Acceptance`, `Verification`, `Blocked by`, `Blocked`.
- Remove completed task blocks from `TASKS.md` after verification; history remains in git.
- Record verification evidence in `docs/planning/evidence.md`; update `ROADMAP.md` status/current position when milestone state changes.
- Update requirements and [DICE coverage matrix](docs/program/dice-coverage-matrix.md) when behavior/requirements change.
- Do not mark a task or milestone complete without passing acceptance/verification.
- Keep requirement IDs (`RT-*`, `ENG-*`, `IF-*`) stable and assigned to one primary milestone in `ROADMAP.md`.

## Working conventions

- Keep the repository on the `go.mod` toolchain floor; do not add newer language/library features without raising the floor intentionally.
- Use the Taskfile for local quality checks; do not add a Makefile.
- Use standard Markdown relative links and keep docs free of local machine paths; `task docs:links` validates links.
- Organize `docs/` as an Obsidian-style vault: YAML frontmatter (`title`, `status`, `tags`), area `Home.md` hubs, and standard relative Markdown links. Do not commit `.obsidian/` workspace state, environment files, or build artifacts.
- Keep Quay boundaries separate from Linkport: no Linkport contract/ports/policy/coordination algorithms in this repo unless an explicit architecture decision says otherwise.
- Keep P2P/overlay transport/routing/discovery out of Quay and Linkport core; PASO owns external P2P concerns. Engine/vendor types must not leak into Linkport contract/ports/endpoint.
- Keep runtime/engine conformance, Linkport contract conformance, DICE simulation evidence, and production assurance/operational certification claims distinct (`LP-CON-004`); do not hard-code DICE notional thresholds (`LP-CON-002`).
- Record engineering decisions and implementation requirements as the architecture is planned; update this file and `docs/` when boundaries or commands change.

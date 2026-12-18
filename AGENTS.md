# AGENTS.md — Quay

## Purpose

Quay is a DICE-aligned local inference runtime and engine wrapper for Linkport adaptors. It is a separate repository/product: Linkport remains the contract and conformance harness, and Quay implements runtime/engine concerns behind Linkport’s southbound provider ports.

Documentation is an Obsidian-style vault under [`docs/`](docs/Home.md), organized by area: [Architecture](docs/architecture/Home.md), [Requirements](docs/requirements/Home.md), [Program](docs/program/Home.md), [Reference](docs/reference/Home.md), and [Planning](docs/planning/Home.md). Canonical planning is in [ROADMAP.md](ROADMAP.md) (milestones, status, dependencies, exit gates) and [TASKS.md](TASKS.md) (active agent task queue); verification evidence is in [docs/planning/evidence.md](docs/planning/evidence.md). P2P/overlay docs (PASO P2P/overlay topology, `P2P-*` requirements, transport scenarios) live in the separate PASO repository: <https://github.com/LatentLink/paso>.

## Source of truth and reading order

1. `README.md`
2. `ROADMAP.md` — canonical milestone sequence, status, requirement assignment, dependencies, exit gates; post-M6 remediation is in `ROADMAP-POST-M6.md` with closure in `docs/planning/audit-traceability.md`
3. `docs/Home.md`
4. Requirements: [runtime](docs/requirements/runtime-requirements.md) (`RT-*`), [engine](docs/requirements/engine-requirements.md) (`ENG-*`), [interface](docs/requirements/interface-requirements.md) (`IF-*`)
5. `TASKS.md` — active task queue (read policies and pick/claim tasks)
6. [Ports and Adapters Architecture](docs/architecture/ports-and-adapters.md), [ADR-0001](docs/architecture/decisions/ADR-0001-ports-and-adapters.md), [ADR-0002](docs/architecture/decisions/ADR-0002-engine-runtime-boundary.md), [Engine and Runtime Interfaces](docs/architecture/engine-and-runtime-interfaces.md), [Overview and Composition](docs/architecture/overview.md), [Scenario Pipeline](docs/architecture/scenario-pipeline.md), [Open/Deep Scenarios](docs/architecture/open-deep-scenarios.md)
7. [DICE Coverage Matrix](docs/program/dice-coverage-matrix.md), [DICE Alignment](docs/program/dice-alignment.md), [Linkport Mapping](docs/reference/linkport-mapping.md), [Battlefield Constraints](docs/reference/battlefield-constraints.md), [Ollama Exploration](docs/reference/ollama-exploration.md)
8. [Planning: Evidence](docs/planning/evidence.md), [Open Questions](docs/planning/open-questions.md), [Architecture Options](docs/planning/architecture-options.md)
9. Upstream sources: <https://github.com/LatentLink/latentlink-dice>, <https://github.com/LatentLink/linkport>, <https://github.com/LatentLink/paso>

## Tooling baseline

Requirements: Go 1.27.5+ (module floor `go 1.27.5`; includes the Go stdlib fix for `GO-2026-7038`) and [Task](https://taskfile.dev) v3.55.0.

```bash
task check        # fmt, tidy, vet, lint, lint:smoke, archtest, test -race, build, workflows, docs links
task lint:smoke   # depguard rule smoke fixtures (forbidden + sanctioned imports)
task archtest     # architecture dependency-rule test (go list import graph)
task test:race    # race detector, shuffle, no cache
task cover        # coverage profile + threshold (75%)
task vuln         # govulncheck -test ./...
task fmt          # gofmt + goimports
task workflows    # actionlint
task docs:links   # Markdown link/item checks + checker tests
task run:quay     # thin cmd/quay CLI (CLI_ARGS after --; pass -h for flags)
task demo:quay    # mock-backed cmd/quay smoke run with a sample prompt
task run:quay:llamacpp # loopback llama.cpp HTTP run (QUAY_BASE_URL required)
task tools        # install pinned tools into .bin
task clean        # remove .bin and coverage artifacts
```

CI runs the same baseline plus vulnerability scanning and gated CodeQL/dependency review/Scorecard workflows. On private repositories, Advanced Security workflows skip unless the repository variable `ENABLE_ADVANCED_SECURITY=true` is set.

## Ports and adapters dependency rules

Quay follows the Ports and Adapters (Hexagonal) architecture defined in [ADR-0001](docs/architecture/decisions/ADR-0001-ports-and-adapters.md) and [Ports and Adapters Architecture](docs/architecture/ports-and-adapters.md), adapted from Linkport `AGENTS.md` and Linkport `ADR-0001`. Planned package layout:

```text
engine/                          # Quay-owned pure engine contract + driven port
runtime/                         # core hexagon; public facade + runtime subpackages
adapters/
  driving/linkport/              # Linkport southbound binding -> runtime facade (driving adapter)
  driven/engine/
    mock/                        # shipped reference mock engine adapter
    llamacpp/                    # reference llama.cpp engine adapter
    closedprovider/              # closed/shallow provider adapter
conformance/                     # separate offline conformance hexagon (M6)
  harnessports/                  # engine-only Host/DeepHookHost driver ports
testkit/                         # test-only fakes/fixtures
composition/                     # explicit library composition constructors (wiring only)
cmd/quay/                        # optional thin host-local composition-root executable
tools/archtest/                  # dependency-rule test
```

Dependency directions (enforced by `tools/archtest/` and `.golangci.yml` depguard):

- **`engine/`** imports only the standard library and its own pure subpackages. No runtime, Linkport, adapter, conformance, testkit, transport, or vendor imports.
- **`runtime/`** imports only the standard library, `engine/`, and runtime subpackages. It never imports Linkport, `adapters/`, `conformance/`, `testkit/`, `composition/`, `cmd/`, or vendor/transport libraries. Outside packages import only the `runtime` public facade, not `runtime/...` implementation subpackages. Runtime tests may import `testkit/` and the shipped mock adapter (`adapters/driven/engine/mock/`); production may not.
- **`adapters/driving/linkport/`** imports the standard library, Linkport `contract`/`ports`, `engine/`, and the `runtime` facade; production files never import Linkport `endpoint`/`conformance`/adapters/testkit, runtime subpackages, driven adapters, `testkit/`, `composition/`, `cmd/`, or vendor libraries (tests may import their own package, `testkit/`, the shipped mock adapter, and Linkport `testkit`). Linkport’s southbound ports are Quay’s northbound caller boundary; this binding is a driving adapter. Manifest/profile/service registration belongs to composition roots.
- **`adapters/driven/engine/*`** imports the standard library, `engine/`, and provider vendor/protocol libraries; production files never import `runtime/`, Linkport, driving adapters, conformance, testkit, composition, cmd, or another adapter’s internals; tests may import their own package, `testkit/`, and sibling/published driven adapters. Vendor types/errors are mapped at the adapter boundary. `mock/` is the shipped reference adapter.
- **Published driven engine adapter import boundary (O0-23):** composition roots such as Convoy may import published Quay driven engine adapters (`adapters/driven/engine/llamacpp` in production; `mock` in tests only) together with `runtime`/`engine`/`composition` public packages; do not move those adapters behind `internal/`, break their published package paths, or make them depend on runtime subpackages/vendor transports.
- **`conformance/harnessports/`** imports only the standard library, `engine/`, and harnessports packages. **`conformance/`** production code imports standard library, `engine/`, and conformance packages; never runtime internals, production adapters, testkit, or Linkport. Conformance test files may wire the `runtime` facade, published reference adapters, `testkit/`, and Linkport public `contract`/`ports`/`endpoint` for subject wiring/end-to-end scenarios, never runtime internals.
- **`testkit/`** imports standard library, `engine/`, and `conformance/harnessports/`; implements public test-only fakes/fixtures. Production `engine/`, `runtime/`, adapter, and conformance code never imports `testkit/`; only tests/composition tests/cmd wire it. M6 adds `testkit.Host` implementing the engine-facing harness host ports alongside the scripted `testkit.Engine`. Use external `<pkg>_test` packages where needed to avoid cycles.
- **`composition/`** and **`cmd/*`** are composition roots: explicit constructors/flags/wiring/exit codes only; import standard library, Quay public packages (`engine/`, `runtime` facade only, adapters, `composition/`, `testkit/` for cmd), and Linkport public `contract`/`ports`/`endpoint`; never runtime subpackages, `conformance/`, `tools/`, third-party transport/vendor libraries, business logic, or package globals. `composition/` production is not imported by core/adapters/conformance production/testkit; `composition/` tests may import `testkit/`; `cmd/*` is not imported by any package. `tools/archtest/` is authoritative for exact `runtime` facade enforcement; depguard also encodes it with `$`/prefix rules.
- **`tools/`** imports standard library/tools only; the module-root documentation package imports standard library only (enforced by `tools/archtest/`). Cross-boundary violations are architecture defects unless an ADR changes the rule.

Keep ports purposeful: add a public interface only where a real multiple-implementer or independent-conformance seam exists; do not wrap internal helpers or create `pkg/`/deep `internal/` layer trees. Build from the inside out (`engine/` → `runtime/` → mock/testkit → conformance → real driven adapters → driving adapter/composition). Core tests must remain offline; no live models or network.

## Roadmap and task workflow

- Read `ROADMAP.md` for milestone order, current position, requirement assignment, dependencies, and exit gates.
- Read `TASKS.md` policies and pick/claim a task before implementing; keep task IDs stable.
- Use task metadata: `ID`, `Tags`, `Milestone`, `Details`, `Files`, `Acceptance`, `Verification`, `Blocked by`, `Blocked`.
- Remove completed task blocks from `TASKS.md` after verification; history remains in git.
- Record verification evidence in `docs/planning/evidence.md`; update `ROADMAP.md`/`ROADMAP-POST-M6.md` status/current position when milestone/task state changes; keep audit findings closed in `docs/planning/audit-traceability.md`.
- Update requirements and [DICE coverage matrix](docs/program/dice-coverage-matrix.md) when behavior/requirements change.
- Do not mark a task or milestone complete without passing acceptance/verification.
- Keep requirement IDs (`RT-*`, `ENG-*`, `IF-*`) stable and assigned to one primary milestone in `ROADMAP.md`.

## Working conventions

- Keep the repository on the `go.mod` toolchain floor; do not add newer language/library features without raising the floor intentionally.
- Use the Taskfile for local quality checks; do not add a Makefile.
- Use standard Markdown relative links and keep docs free of local machine paths; `task docs:links` validates links.
- Organize `docs/` as an Obsidian-style vault: YAML frontmatter (`title`, `status`, `tags`), area `Home.md` hubs, and standard relative Markdown links. Do not commit `.obsidian/` workspace state, environment files, or build artifacts.
- Keep Quay boundaries separate from Linkport: Linkport contract/ports are imported only by the driving binding and composition roots/tests; `runtime/` and `engine/` stay Linkport-independent. No Linkport contract/ports/policy/coordination algorithms in this repo unless an explicit architecture decision says otherwise.
- Keep P2P/overlay transport/routing/discovery out of Quay and Linkport core; PASO owns external P2P concerns. Engine/vendor types must not leak into Linkport contract/ports/endpoint.
- Keep runtime/engine conformance, Linkport contract conformance, DICE simulation evidence, and production assurance/operational certification claims distinct (`LP-CON-004`); do not hard-code DICE notional thresholds (`LP-CON-002`).
- Record engineering decisions and implementation requirements as the architecture is planned; update this file and `docs/` when boundaries or commands change.

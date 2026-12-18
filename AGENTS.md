# AGENTS.md — Quay

## Purpose

Quay is a DICE-aligned local inference runtime and engine wrapper for Linkport adaptors. It is a separate repository/product: Linkport remains the contract and conformance harness, and Quay implements runtime/engine concerns behind Linkport’s southbound provider ports.

Documentation is an Obsidian-style vault under [`docs/`](docs/Home.md), organized by area: [Architecture](docs/architecture/Home.md), [Requirements](docs/requirements/Home.md), [Program](docs/program/Home.md), [Reference](docs/reference/Home.md), and [Planning](docs/planning/Home.md). Architecture and implementation planning are intentionally pending. P2P/overlay docs (PASO P2P/overlay topology, `P2P-*` requirements, transport scenarios) live in the separate PASO repository: <https://github.com/LatentLink/paso>.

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

## Working conventions

- Keep the repository on the `go.mod` toolchain floor; do not add newer language/library features without raising the floor intentionally.
- Use the Taskfile for local quality checks; do not add a Makefile.
- Use standard Markdown relative links and keep docs free of local machine paths; `task docs:links` validates links.
- Organize `docs/` as an Obsidian-style vault: YAML frontmatter (`title`, `status`, `tags`), area `Home.md` hubs, and standard relative Markdown links. Do not commit `.obsidian/` workspace state, environment files, or build artifacts.
- Keep Quay boundaries separate from Linkport: no Linkport contract/ports/policy/coordination algorithms in this repo unless an explicit architecture decision says otherwise.
- Record engineering decisions and implementation requirements as the architecture is planned; update this file and `docs/` when boundaries or commands change.

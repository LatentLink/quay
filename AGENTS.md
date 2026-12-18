# AGENTS.md — Quay

## Purpose

Quay is a DICE-aligned local inference runtime and engine wrapper for Linkport adaptors. It is a separate repository/product: Linkport remains the contract and conformance harness, and Quay implements runtime/engine concerns behind Linkport’s southbound provider ports.

The current engineering requirements draft is in [`docs/dice-inference-runtime-and-engine.md`](docs/dice-inference-runtime-and-engine.md). The composition/deployment pattern and open/deep scenario validation (including P2P/overlay expectations and current-vs-proposed status) are in [`docs/composition-pattern-and-scenario-validation.md`](docs/composition-pattern-and-scenario-validation.md). The PASO (Partition-Aware Sparse Operation) P2P/overlay topology requirements and DICE stack (`00`–`09`) responsibility mapping are in [`docs/p2p-overlay-topology-and-dice-mapping.md`](docs/p2p-overlay-topology-and-dice-mapping.md). Architecture and implementation planning are intentionally pending.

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
- Do not commit editor/workspace state, environment files, or build artifacts.
- Keep Quay boundaries separate from Linkport: no Linkport contract/ports/policy/coordination algorithms in this repo unless an explicit architecture decision says otherwise.
- Record engineering decisions and implementation requirements as the architecture is planned; update this file and `docs/` when boundaries or commands change.

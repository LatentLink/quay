# Third-party agent skills

Vendored for OpenCode discovery from `.agents/skills/`:

## Go skills

- `use-modern-go` — from [JetBrains/go-modern-guidelines](https://github.com/JetBrains/go-modern-guidelines), Apache-2.0. CLI version in `scripts/VERSION`: `v0.1.1`. See `use-modern-go/LICENSE`.
- `go` — from [spf13/go-skills](https://github.com/spf13/go-skills), MIT, plugin version `1.1.0`. See `go/LICENSE`.

## Systems thinking skills

- `systems-thinking-audit` — from [yusufshid/systems-thinking-audit](https://github.com/yusufshid/systems-thinking-audit), MIT. See `systems-thinking-audit/LICENSE`.
- `systems-thinking-leverage` — from [lyndonkl/claude](https://github.com/lyndonkl/claude), MIT. See `systems-thinking-leverage/LICENSE`.
- `thinking-cynefin` — from [accelerate-data/agent-thinking-skills](https://github.com/accelerate-data/agent-thinking-skills), MIT. See `thinking-cynefin/LICENSE`.

Notes for Linkport agents:

- Only the `go` skill (not its sibling skills such as `cobra-viper`, `go-release`, `go-spec-reviewer`, `wails`, `fileflow-pathologize`, or `afero`) is vendored. References to those siblings in `go/SKILL.md` are upstream guidance for other optional skills.
- `go/.claude-plugin/plugin.json` is an upstream Claude-specific artifact; it is inert under OpenCode.
- The `go` skill references `references/version-index.md` directly; other deep-dive references in `go/references/` are: `concurrency.md`, `experimental.md`, `generics.md`, `http.md`, `language.md`, `logging.md`, `stdlib.md`, and `testing.md`.
- Systems thinking skills are for design/architecture/audit reasoning; they do not replace Linkport requirements, ADRs, or source-grounded evidence.

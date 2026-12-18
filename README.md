# Quay

Local, DICE-aligned inference runtime and engine wrapper for Linkport adaptors — model/session lifecycle, resource-aware scheduling, heterogeneous open/closed engines, control hooks, containment, and telemetry.

- Documentation: [`docs/Home.md`](docs/Home.md)
- Architecture: [`docs/architecture/ports-and-adapters.md`](docs/architecture/ports-and-adapters.md) and [`ADR-0001`](docs/architecture/decisions/ADR-0001-ports-and-adapters.md)
- Conformance: offline engine/runtime suite in [`conformance/`](conformance/doc.go) (`task check`; local validation evidence only, no operational certification claim)
- Roadmap: [`ROADMAP.md`](ROADMAP.md)
- Task queue: [`TASKS.md`](TASKS.md)
- Post-M6 audit remediation: [`ROADMAP-POST-M6.md`](ROADMAP-POST-M6.md) and [`docs/planning/audit-traceability.md`](docs/planning/audit-traceability.md)
- Usage examples: [`docs/architecture/usage-examples.md`](docs/architecture/usage-examples.md) — CLI, shared host, scope containment/release, atomic context generation, `AgentSession`, scoped trust, session lifecycle/quota recovery, cache/resource behavior, timeouts, telemetry, and conformance gates
- Final validation record: [`docs/planning/audits/2026-12-18-h5-validation.md`](docs/planning/audits/2026-12-18-h5-validation.md)

## Post-M6 feature highlights

- Optional thin `cmd/quay` composition-root CLI (`-engine mock|llamacpp-http`, prompt, JSON summary; no daemon/network listener).
- Reversible scope/session containment and data-preserving quarantine release; active-work-safe scope wipe.
- Atomic `Host.GenerateWithContext` context assembly/hygiene/ContextRefs/conflict handling and mechanical `runtime.AgentSession` agent view.
- Explicit cache-partition receipts (reference HTTP session cache refused), unknown-resource fail-closed enforcement, scoped/fail-closed trust evidence, bounded session/KV/artifact quotas with snapshot-retained eviction, configurable binding/HTTP timeouts, protected telemetry classes, and recovery drain/notification/cooldown.
- Linkport optional containment propagation/release extensions are implemented, pushed (`13ae054`/`787228a`/`3e103d7`/`9533559`), pinned in Quay (`v0.0.0-20261218153052-9533559aafb6`), and wired into composition `Options.Containment`.

## Running `cmd/quay`

`cmd/quay` is an optional thin host-local composition-root CLI over the embedded runtime. It does not start a daemon or listen on a port; it constructs the explicit runtime/model/Linkport endpoint composition, prints one JSON summary, and shuts down.

```bash
# Taskfile shortcuts
task run:quay -- -engine mock -adaptor-id agent-a -agent-id agent-a
task demo:quay

# Direct invocation
go run ./cmd/quay -engine mock -adaptor-id agent-a -agent-id agent-a
go run ./cmd/quay -engine mock -prompt "hello"

# Loopback llama.cpp HTTP server (base URL must be a literal loopback IP)
go run ./cmd/quay \
  -engine llamacpp-http \
  -base-url http://127.0.0.1:8080 \
  -model-id llama-local -model-version 1.0.0 -model-hash sha256:model \
  -prompt "hello"

# Or via Taskfile with environment variables
QUAY_BASE_URL=http://127.0.0.1:8080 QUAY_PROMPT="hello" task run:quay:llamacpp
```

Example output:

```json
{"status":"ready","engine":"mock","adaptor_id":"agent-a","agent_id":"agent-a","model_id":"quay-mock"}
{"status":"completed","engine":"mock","adaptor_id":"agent-a","agent_id":"agent-a","model_id":"quay-mock","output":"mock response: hello"}
```

The summary reports composition status (`ready` or `completed`), selected engine, Linkport manifest adaptor/agent IDs, model descriptor ID, and the single-prompt output when provided. Errors go to stderr with exit code `2` for invalid usage/configuration and `1` for runtime/startup/interaction failure. This is a smoke-level proof of runtime composition and endpoint interaction, not a server, metrics endpoint, or operational certification.

Related repositories:
- [Linkport](https://github.com/LatentLink/linkport) — Local Adaptor Contract, ports, endpoint, and conformance harness
- [PASO](https://github.com/LatentLink/paso) — external Partition-Aware Sparse Operation P2P/overlay

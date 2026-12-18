---
title: Architecture and Implementation Options
status: draft
tags: [quay, planning, options, architecture, implementation]
---

# Architecture and Implementation Options

DICE requires no particular runtime wrapper or engine product; this note is engineering synthesis. DICE expects agent instances to be supplied by the TA3 performer (`Q79`), and generic runtime choices are not a DICE-derived layer (stack `00` is a capability layer, not a product choice).

| Option | Strengths | Costs / risks |
|---|---|---|
| **All-in-one Ollama-style runtime with embedded engine** | Simple single-binary UX, model management, fast start, good local/edge packaging; can bundle llama.cpp and serve local sessions. | Tight coupling to one engine/release cadence; harder to support heterogeneous engines and closed providers; larger attack surface/process boundary; deep hooks may require forks. |
| **Fork llama.cpp + fork runtime** | Maximum control over low-level hooks/performance; can tailor kernel/engine behavior. | High maintenance, upstream drift, C++/build/security burden, GPU/model compatibility tracking; risks DICE heterogeneity and team focus. |
| **Custom runtime wrapper over pluggable engines (including llama.cpp) — recommended** | Keeps engine-neutral seam, supports local/closed/vLLM/other engines, isolates process failures, exposes DICE control/telemetry/security hooks, and preserves upstream updates; optional bundled llama.cpp build for edge UX. | Requires defining a clean engine adapter and packaging story; low-level hooks need a thin FFI/subprocess bridge or minimal upstream contribution. |

**Recommendation:** build the **runtime wrapper first** with a narrow, strong engine-adapter seam and a reference llama.cpp adapter. Keep llama.cpp upstream (do not fork both) unless a required low-level capability cannot be reached through its stable interface; if a fork/patch is required, isolate it as a thin engine adapter and keep the patch set minimal/upstreamable. Provide an optional “bundled” distribution (single binary/package with embedded llama.cpp) for battlefield/edge ease without making the runtime architecture engine-specific.

**Package architecture decision:** Quay applies Ports and Adapters (Hexagonal) with a pure `engine/` contract/driven port, `runtime/` core hexagon, `adapters/driving/linkport/` driving binding, `adapters/driven/engine/*` driven adapters, a separate `conformance/` hexagon (`conformance/harnessports/`), test-only `testkit/`, and explicit `composition/`/`cmd/quay/` wiring; see [Ports and Adapters Architecture](../architecture/ports-and-adapters.md) and [ADR-0001](../architecture/decisions/ADR-0001-ports-and-adapters.md).

**Name:** **Quay** (`github.com/LatentLink/quay` repository), because a quay is the local landing/serving point at a port; it is short, distinct from the contract/harness, and keeps Linkport boundary clear. Avoid `linkport-runtime` if that implies the runtime is part of Linkport itself.

## Related notes

- [Ports and adapters architecture](../architecture/ports-and-adapters.md)
- [ADR-0001: Ports and Adapters Architecture](../architecture/decisions/ADR-0001-ports-and-adapters.md)
- [Overview and composition](../architecture/overview.md)
- [Runtime requirements](../requirements/runtime-requirements.md)
- [Engine requirements](../requirements/engine-requirements.md)
- [Open questions and decisions](open-questions.md)

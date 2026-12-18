---
title: "ADR-0001: Ports and Adapters Architecture"
status: accepted
tags: [quay, adr, architecture, ports, adapters]
---

# ADR-0001: Ports and Adapters Architecture

- **Status:** Accepted (validated by frontier architecture review; enforcement smoke tests included)
- **Date:** 2026-12-18
- **Deciders:** LatentLink
- **Related:** [Ports and Adapters Architecture](../ports-and-adapters.md), [Engine and Runtime Interfaces](../engine-and-runtime-interfaces.md), [Interface Requirements](../../requirements/interface-requirements.md), [ROADMAP.md](../../../ROADMAP.md), [TASKS.md](../../../TASKS.md), [AGENTS.md](../../../AGENTS.md), Linkport `AGENTS.md` (Ports and adapters dependency rules; Hexagonal build-from-core-outwards guide) and Linkport `ADR-0001`

## Context

Quay is a local inference runtime/engine wrapper that sits behind Linkport’s southbound provider ports. It must support heterogeneous engines (open/deep, closed/shallow, mock/analytic), keep runtime state isolated per session/agent, and remain replaceable without letting Linkport contract, engine/vendor, or deployment concerns leak into the wrong layer.

Linkport’s `AGENTS.md` and `ADR-0001` establish Ports and Adapters (Hexagonal) rules for Linkport: pure contract/ports, a technology-free core, driving/driven adapters, a separate conformance hexagon, test-only testkit, explicit composition roots, and enforced dependency rules (`depguard` + `tools/archtest`). Quay’s planning docs referenced package paths (`engine/`, `runtime/`, `adapters/engine/...`, `linkportadapter/`, `conformance/`, `testkit/`) but did not define Quay’s own hexagon, dependency directions, adapter roles, or enforcement. Because implementation has not started, this is the right point to fix the layout before M1 code locks it in.

## Decision

Adopt Ports and Adapters for Quay as specified in [Ports and Adapters Architecture](../ports-and-adapters.md), with the following package layout and dependency directions:

```text
engine/                          # pure Quay engine contract + driven port
runtime/                         # core hexagon (public facade + runtime subpackages)
adapters/
  driving/
    linkport/                    # Linkport southbound binding -> Quay runtime facade
  driven/
    engine/
      mock/                      # shipped reference mock engine
      llamacpp/                  # reference llama.cpp adapter
      closedprovider/            # closed/shallow provider adapter
conformance/
  harnessports/                  # separate conformance hexagon ports
testkit/                         # test-only fakes/fixtures/assertions
composition/                     # explicit library composition constructors (wiring only)
cmd/quay/                        # optional thin host-local composition-root executable
tools/archtest/                  # dependency-rule checker
```

Key rules:

1. **`engine/`** is pure: standard library and its own subpackages only. It defines Quay’s engine contract and driven port; it never imports `runtime`, Linkport, adapters, conformance, testkit, or vendor/protocol libraries.
2. **`runtime/`** is the core hexagon: standard library, `engine/`, and runtime subpackages only. It never imports Linkport, adapters, conformance, testkit, composition, cmd, or vendor libraries. Outside packages use only the exact `runtime` public facade; runtime tests may import `testkit/` and the shipped mock adapter.
3. **`adapters/driving/linkport/`** is a driving adapter. It imports Linkport `contract`/`ports`, `engine/`, and the `runtime` facade; it maps Linkport requests/results/errors/capabilities and never imports Linkport `endpoint`/`conformance`/adapters/testkit or concrete engine adapters. Linkport’s southbound provider ports are Quay’s northbound caller boundary.
4. **`adapters/driven/engine/*`** are driven adapters. They import `engine/` plus provider/vendor/protocol libraries only; never `runtime/`, Linkport, driving adapters, conformance, testkit, composition, or cmd.
5. **`conformance/`** is a separate hexagon with `conformance/harnessports/`. Production conformance code imports `engine/` and conformance packages; a subject-agnostic conformance testdriver (if needed) lives under `conformance/` and depends only on harnessports/engine. Tests may wire the `runtime` facade, published reference adapters, `testkit/`, and Linkport public packages for subject wiring/end-to-end scenarios, never runtime internals.
6. **`testkit/`** is test-only, may import `engine/` and `conformance/harnessports/`, and is never imported by production `engine/`, `runtime/`, adapter, or conformance code. M1 testkit needs only `engine/` fakes; harness fakes land with M6.
7. **`composition/` and `cmd/*`** are composition-root only: explicit wiring/configuration; no business logic, no global singletons; they import the `runtime` facade only (never subpackages), no `conformance/`/`tools/` in production, and no third-party transport/vendor libraries. `composition/` tests and `cmd/*` may wire `testkit/`. They own Linkport manifest/`ProfileDeclaration`/service registration and endpoint wiring.
8. **Enforcement:** `.golangci.yml` depguard rules, `tools/check_depguard.py` (run by `task lint:smoke`), and `tools/archtest/` (run by `task archtest` and `task check`) enforce these package-level and module-level rules, including exact runtime-facade imports. Violations are architecture defects unless a later ADR changes them.

Deliberate adaptations from Linkport:

- Linkport remains the northbound contract/conformance project; Quay does not duplicate its contract/JSON schemas or conformance harness. Quay’s `engine/` is a Go-native orchestration contract.
- Quay does not introduce a separate root `ports/`/`contract/` split: `engine/` is the public boundary for multiple engine adapters and conformance, and the `runtime` facade is the driving surface for the single runtime core.
- `adapters/driven/engine/mock/` is the shipped reference mock engine; `testkit/` is test-only.
- `composition/` provides importable wiring helpers for embedding Quay in external Linkport composition roots; `cmd/quay/` is an optional thin executable over the same wiring.
- `testkit/` may import `conformance/harnessports/` in addition to `engine/` (test-only fakes of conformance ports); driving adapters never import harnessports, and a subject-agnostic conformance driver lives under `conformance/` instead of `adapters/driving/`.

## Consequences

### Positive

- Runtime core and engine contract stay free of Linkport, vendor, transport, and deployment coupling.
- Engine adapters and conformance can be replaced/added without changing runtime core; driving Linkport changes stay at the binding boundary.
- Dependency-rule enforcement prevents erosion as packages are added.
- Offline mock/fake testing and a separate conformance hexagon are designed in from M1.

### Negative / risks

- More explicit packages and wiring than a monolithic runtime; risk of port/package proliferation if new packages are added without a real seam.
- `runtime` public facade must remain stable while implementation subpackages evolve.
- A separate `composition/` package is a deliberate deviation from Linkport’s `cmd/*`-only wiring; it must stay wiring-only and be guarded against business logic.

## Alternatives considered

- **Layered Clean Architecture folders (`service/`, `repository/`, `controller/`)** — rejected: duplicates Go package concepts and encourages framework-style layers.
- **Monolithic runtime with engine adapters inside `runtime/`** — rejected: couples vendor/process mechanics to core and blocks independent engine adapters/conformance.
- **Only `linkportadapter/` wrapper without Quay’s own hexagon** — rejected: leaves engine/runtime coupling and test seams undefined as adapters land.
- **Copy Linkport’s full `contract/`+`schemas/` structure into Quay** — rejected: Quay is not the northbound contract and has no external wire schema yet; avoid duplicate contract ownership.

## Implementation and tracking

This decision establishes the package layout and dependency rules before M1 implementation. Exact Go types/signatures, concurrency/lifecycle/error conventions, and runtime/engine boundary details remain the M1 `q1-engine-adr` task; implementation tasks and gates in [ROADMAP.md](../../../ROADMAP.md) and [TASKS.md](../../../TASKS.md) reference the layout above. Evidence is recorded in [Verification Evidence](../../planning/evidence.md).

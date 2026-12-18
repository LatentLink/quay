---
title: Ports and Adapters Architecture
status: active
tags: [quay, architecture, ports, adapters, hexagonal, dependencies]
---

# Ports and Adapters Architecture

Quay applies the same Ports and Adapters (Hexagonal) discipline Linkport uses, adapted to Quay’s role as a runtime/engine wrapper rather than a contract and conformance project. The upstream pattern is recorded in Linkport’s `AGENTS.md` sections **Ports and adapters dependency rules** and **Hexagonal build-from-core-outwards guide**, and in Linkport `ADR-0001` (`docs/core/decisions/ADR-0001-ports-and-adapters.md`). Quay’s decision is [ADR-0001](decisions/ADR-0001-ports-and-adapters.md).

## 1. Inside and outside

```text
Linkport endpoint / northbound plugs / authority / simulation (outside Quay)
        │  Linkport southbound provider ports
        ▼
adapters/driving/linkport        driving adapter: Linkport → Quay runtime public API
        │  Quay runtime public API
        ▼
runtime/                         core hexagon: host lifecycle, registry, sessions/context/KV/memory,
                                 probes/profiles, resources/scheduling, control-hook mechanics,
                                 containment, telemetry, assumptions
        │  engine/ driven port
        ▼
adapters/driven/engine/*         driven adapters: mock, llama.cpp, closed/shallow provider
        │  vendor / process / IPC / FFI / API
        ▼
engine/provider
```

Supporting hexagons and composition:

```text
conformance/                     separate conformance hexagon
  harnessports/                  subject/driver, report/evidence, clock/version ports
testkit/                         test-only fakes/fixtures (never production)
composition/                     explicit library composition constructors (wiring only)
cmd/quay/                        optional thin host-local composition-root executable
tools/archtest/                  dependency-rule checker
```

### Component roles

| Component | Owns | Must not own / import |
|---|---|---|
| `engine/` | Quay-owned pure engine contract and driven port: descriptors, requests/results, lifecycle/generation/stream/cancel/probe types, session/context/KV handles, optional deep-hook types, resource/determinism metadata, structured errors, engine adapter interfaces | Runtime core, Linkport contract/ports, adapters, conformance, testkit, vendor/protocol libraries |
| `runtime/` | Core hexagon: per-instance host lifecycle, registry/probes/profiles, sessions/context/KV/memory, scheduling/resources, control-hook mechanics, containment, telemetry, assumptions; public runtime facade for driving callers | Linkport contract/ports/endpoint, engine adapters, conformance, testkit, composition/cmd, vendor/transport libraries; package-global mutable state |
| `adapters/driving/linkport/` | Driving adapter implementing Linkport southbound provider ports against the Quay runtime public facade; request/result/error/capability mapping; visibility/isolation preservation | Linkport `endpoint`/`conformance`/adapters/testkit, Quay driven adapters, runtime subpackages, composition/cmd, vendor libraries; manifest/profile/service registration (composition-root work) |
| `adapters/driven/engine/*` | Driven adapters implementing `engine/` ports for mock, llama.cpp, closed/shallow, or analytic engines; provider/process/IPC/FFI/API mechanics; anti-corruption mapping into `engine/` types/errors | `runtime`, Linkport packages, driving adapters, conformance, testkit, composition/cmd, another adapter’s internals |
| `conformance/` | Separate offline engine/runtime conformance hexagon: `harnessports/` (`Host`/`DeepHookHost`/`EngineSubject`), `RunEngineSuite`/`RunHostSuite`, reports/checks; drives subjects through public `engine/` and harness ports (implemented M6) | Runtime internals, production adapter imports, testkit in production files, Linkport conformance duplication, certification claims |
| `testkit/` | Test-only fakes/fixtures/assertions implementing public engine/harness ports | Any production import; runtime core, Linkport core/types, concrete adapters |
| `composition/` | Explicit library constructors wiring runtime, concrete adapters, Linkport public packages, telemetry/authority/resource/trust providers, and PASO boundary injection | Business logic, policy/coordination/control algorithms, global singletons; must not be imported by core/adapters/conformance production code |
| `cmd/quay/` | Optional thin host-local composition-root executable (flags, wiring, exit codes) | Business logic, third-party transport/vendor libraries, global wiring |
| `tools/archtest/` | Dependency-rule test using `go list` import graph; pairs with `.golangci.yml` depguard | Runtime, adapters, Linkport, third-party libraries |

`adapters/driven/engine/mock/` is a **shipped reference mock engine adapter**, importable by conformance tests and composition roots; it is not imported by runtime core. `testkit/` remains test-only and is not a substitute for the shipped mock adapter.

## 2. Dependency rules

These directions are enforced by `tools/archtest/` and `.golangci.yml` depguard (via `task archtest`, `task lint:smoke`, and `task check`). `tools/archtest/` is authoritative for exact package/facade imports (for example the exact `runtime` root and module-root package); depguard mirrors most rules but matches byte prefixes and file globs against absolute paths, and is smoke-tested against temporary fixtures by `tools/check_depguard.py`. Avoid naming subdirectories under `adapters/` (or elsewhere) `engine`, `runtime`, `adapters`, `conformance`, `testkit`, `composition`, `cmd`, or `tools`, and keep the checkout path free of those directory names; `TestModuleRootPathSafeForDepguardGlobs` fails fast if an ancestor triggers depguard whole-repo false positives. `tools/archtest/` runs `go list -e -json ./...` for the host plus linux/darwin/windows GOOS; depguard analyzes the default build context. Files behind custom build tags are not enumerated automatically—run the gate with matching `GOOS`/build tags when introducing them. Generated files are excluded from depguard by golangci-lint’s standard generated exclusion, but `tools/archtest/` still checks their import graph. A conformance CLI executable under `cmd/` would require an ADR/rule change because `cmd/*` currently does not import `conformance/`. A violation is an architecture defect unless an ADR explicitly changes the rule.

1. **`engine/`** imports only the standard library and its own pure subpackages (if any). It defines the Quay-owned engine contract and driven port; no `runtime`, Linkport, adapter, conformance, testkit, transport, or vendor imports.
2. **`runtime/`** imports only the standard library, `engine/`, and runtime subpackages. It never imports Linkport, `adapters/`, `conformance/`, `testkit/`, `composition/`, `cmd/`, or vendor/transport libraries. Outside packages import only the `runtime` public facade, not `runtime/...` implementation subpackages. Runtime tests may import `testkit/` and the shipped reference mock adapter (`adapters/driven/engine/mock/`); production may not.
3. **`adapters/driving/linkport/`** imports the standard library, Linkport `contract`/`ports`, Quay `engine/`, and the `runtime` public facade. It maps provider/runtime results and failures into Linkport contract semantics and never exposes engine/vendor types. Production files do not import third-party/vendor libraries, Linkport `endpoint`, Linkport `conformance`/adapters/testkit, Quay driven adapters, runtime subpackages, `testkit/`, `composition/`, or `cmd/`; adapter test files may import their own package, `testkit/`, the shipped mock adapter (`adapters/driven/engine/mock/`), and Linkport `testkit` for offline binding tests.
    - Other `adapters/driving/*` adapters (for example a future local IPC transport) import the standard library, Quay `engine/`, the `runtime` public facade, and optional third-party transport libraries only; they never import Linkport packages, runtime subpackages, driven adapters, conformance, testkit, composition, or cmd.
4. **`adapters/driven/engine/*`** imports the standard library, `engine/`, and vendor/protocol libraries needed by that provider. Production files never import `runtime/`, Linkport packages, driving adapters, `conformance/`, `testkit/`, `composition/`, `cmd/`, or another adapter’s internals. Adapter test files may import their own package and sibling/published adapter packages under `adapters/driven/` (prefer an external `<pkg>_test` package to avoid cycles); they never import runtime core or Linkport. Vendor DTOs, errors, and lifecycle objects are mapped at the adapter boundary.
5. **`adapters/`** root is documentation only and imports no Quay packages.
6. **`conformance/harnessports/`** imports the standard library, `engine/`, and harnessports-local packages only. **`conformance/`** production files import the standard library, `engine/`, and conformance packages only; they never import runtime internals, production adapters, `testkit/`, or Linkport packages. A conformance-local subject-agnostic testdriver (if needed, under `conformance/`) depends only on `conformance/harnessports/`/`engine/`; conformance tests wire the runtime public facade into it (Go structural interfaces), so production conformance need not import runtime and runtime need not import conformance. Conformance **test files** may wire the `runtime` public facade, the published reference adapters enumerated in `tools/archtest/`/depguard (`adapters/driven/engine/{mock,llamacpp,closedprovider}`, `adapters/driving/linkport`), `testkit/`, and Linkport public `contract`/`ports`/`endpoint` for subject-wiring and end-to-end scenario tests; they never reach into runtime internals. Conformance does not duplicate Linkport contract conformance or claim operational certification.
7. **`testkit/`** imports the standard library, `engine/`, and `conformance/harnessports/` only; it may implement those public ports (the harnessports dependency is a deliberate Quay adaptation for fakes of conformance ports). Production `engine/`, `runtime/`, adapter, and conformance files must never import `testkit/`. Only tests, `composition/` tests, and `cmd/*` wire it. M6 lands `testkit.Host` implementing the harness host ports; `testkit.Engine` remains the scripted engine fake. Where importing `testkit/` would create a cycle, tests use an external `<pkg>_test` package.
8. **`composition/`** and **`cmd/*`** are composition roots. They import the standard library, Quay public packages (`engine/`, the `runtime` public facade only, concrete adapters/binding and `composition/`; `cmd/*` may also wire `testkit/`), and Linkport public `contract`/`ports`/`endpoint` packages; they never import runtime subpackages, `conformance/`, or `tools/`, do not import third-party transport/vendor libraries (those stay in adapters), and contain only explicit constructors/flags/wiring/exit-code mapping. `composition/` production is not imported by core, adapters, conformance production code, or testkit; `composition/` tests may import `testkit/`; `cmd/*` is not imported by any package. Composition roots own manifest/`ProfileDeclaration`/service registration and endpoint wiring; no global singletons or service locators.
9. **`tools/archtest/`** imports the standard library and tools-local packages only. **`tools/`** imports stdlib/tools only; the module-root documentation package imports stdlib only (no Quay or Linkport packages). Both are enforced by `tools/archtest/` (depguard has no reliable root-file pattern).
10. **External modules:** only `adapters/driving/linkport/` and composition roots/tests may import Linkport public packages; `runtime/`, `engine/`, driven adapters, conformance production code, and testkit must remain Linkport-independent. Only driven adapters and (where explicitly justified) non-Linkport transport driving adapters may import vendor/protocol libraries; the Linkport binding imports no third-party/vendor libraries. Driving adapters do not import `conformance/harnessports/`; conformance subject/driver adapters live under `conformance/` unless a later ADR creates a distinct adapter.

## 3. Linkport patterns retained and Quay adaptations

### Retained Linkport patterns

- **Dependency inversion:** `runtime` consumes the `engine/` port; engine adapters depend inward on `engine/`; `runtime` never imports concrete adapters.
- **Driving vs driven:** Linkport drives Quay through `adapters/driving/linkport/`; Quay drives engines through `adapters/driven/engine/*`.
- **Anti-corruption boundary:** Linkport DTOs/errors and vendor DTOs/errors never leak across the engine seam; map at each adapter.
- **Multiple-implementer public boundary:** `engine/` is a public package because multiple engine adapters and the independent conformance suite must agree without importing runtime internals.
- **Test doubles are adapters:** deterministic mock engine behind `engine/`; test-only fakes in `testkit/`.
- **Separate conformance hexagon:** `conformance/` drives subjects through public contracts and harness ports; it does not import runtime internals or become runtime hosting.
- **Explicit lifecycle/state ownership:** one runtime host instance owns its registry/session/KV/memory/control/containment/telemetry state; no package-global mutable state or hidden wiring.
- **Port/error conventions:** long-running/effectful methods honor `context.Context` deadlines/cancellation; structured errors; concurrency/idempotency documented; no opaque panics.
- **No port explosion:** add an interface only at a real boundary (multiple implementers, external subject, or independent conformance); do not wrap every internal helper.
- **No hidden orchestration:** coordination/control algorithms, policy/ROE, application/evaluation semantics, and P2P transport stay outside Quay core.
- **Enforcement:** `tools/archtest/` and `.golangci.yml` depguard run in `task check`/CI; architecture drift is a defect.

### Deliberate Quay adaptations / deviations

1. **Quay is not the northbound contract.** Linkport owns the normative contract, ports, endpoint, and schema. Quay does not add a `schemas/` tree or duplicate Linkport contract types; Quay’s engine contract is Go-native until a concrete external/wire need is decided.
2. **No separate root `ports/`/`contract/` split for Quay.** `engine/` is Quay’s public engine boundary (contract + driven port), and the `runtime` package exposes the driving facade for Quay’s single core. Narrow internal interfaces are added only where a real seam appears; this avoids port explosion while preserving dependency inversion.
3. **The Linkport binding is a driving adapter.** Linkport’s southbound provider port is Quay’s northbound caller boundary. Only `adapters/driving/linkport/` (and composition/tests) import Linkport; `runtime` and `engine` stay Linkport-independent.
4. **Shipped mock vs testkit.** `adapters/driven/engine/mock/` is a shipped reference adapter; `testkit/` holds test-only fakes/fixtures. Testkit may implement `conformance/harnessports/` (Linkport’s testkit imports its `contract`/`ports` only); this is a deliberate adaptation for test-only fakes of the Quay conformance hexagon’s ports.
5. **Portable composition constructors.** `composition/` provides importable wiring helpers in addition to the optional `cmd/quay` binary because external Linkport composition roots must embed Quay. Both are composition-root-only; neither contains business logic.
6. **Runtime implementation subpackages are private to the core.** External callers use the `runtime` facade; `tools/archtest/` restricts outside imports to the exact `runtime` root.
7. **Conformance subject wiring stays inside `conformance/`.** Unlike Linkport’s `adapters/driving/testdriver` (which may import `conformance/harnessports/`), Quay driving adapters never import harnessports; a subject-agnostic conformance driver lives within `conformance/` and conformance tests wire the runtime public facade via Go structural interfaces.

## 4. Build order and milestone mapping

Build from the inside out; do not start with transports, vendor adapters, or deployment wiring:

1. **`engine/` contract + driven port** (M1): pure types/interfaces/errors; no runtime or vendor imports.
2. **`runtime/` core use cases** (M1, expanded M3–M5): lifecycle/registry/probes, sessions/context/KV/memory, resources/scheduling, control-hook mechanics, telemetry/containment; tests against the port and in-memory fakes.
3. **`adapters/driven/engine/mock/` + `testkit/`** (M1): reference mock adapter and test-only helpers; offline core tests.
4. **`conformance/` separate hexagon (M6 implemented):** public-port conformance, fault injection, scenario/hardening tests, no runtime internals.
5. **Driven real adapters** (`adapters/driven/engine/llamacpp/`, `closedprovider/`, M5): vendor/process/API mechanics behind `engine/`.
6. **Driving adapter + composition roots** (`adapters/driving/linkport/`, `composition/`, optional `cmd/quay/`, M2/M5): wire Linkport endpoint/ports, runtime, adapters, and external boundaries explicitly.
7. **Walking skeleton for every new capability:** engine contract/types → runtime use case → engine port implementation/mock → offline tests → conformance case → composition/Linkport binding wiring.

Milestone gates and requirement assignments remain canonical in [ROADMAP.md](../../ROADMAP.md); active work is in [TASKS.md](../../TASKS.md).

## 5. Anti-patterns to reject

- Starting with HTTP/IPC/transport, vendor adapters, or `cmd/quay` before the engine contract and runtime behavior exist.
- `runtime`/`engine` importing Linkport, concrete adapters, conformance, testkit, composition, cmd, or vendor libraries.
- Engine adapters importing `runtime` or Linkport; driving adapters importing Linkport `endpoint` or concrete engine adapters.
- Exposing vendor types, raw vendor errors, or Linkport DTOs through `engine/` or runtime internals.
- Putting policy/ROE/coordination/control algorithms, simulation semantics, or ground truth in Quay core.
- Package globals, hidden service locators, or implicit constructors instead of explicit runtime instances and composition wiring.
- Tests that require live models/network for core behavior; conformance that reaches into runtime internals.
- Duplicating Linkport’s contract/conformance harness instead of binding to its public packages.

## Related notes

- [ADR-0001: Ports and Adapters Architecture](decisions/ADR-0001-ports-and-adapters.md)
- [Overview and Composition](overview.md)
- [Engine and Runtime Interfaces](engine-and-runtime-interfaces.md)
- [Interface Requirements](../requirements/interface-requirements.md)
- [Linkport Mapping and Gaps](../reference/linkport-mapping.md)
- [Roadmap](../../ROADMAP.md)

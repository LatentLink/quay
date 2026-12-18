---
title: "ADR-0003: Reference Engine Adapter Constraints (llama.cpp and Closed Provider)"
status: accepted
tags: [quay, adr, architecture, engine, adapter, llamacpp, closedprovider, m5]
---

# ADR-0003: Reference Engine Adapter Constraints (llama.cpp and Closed Provider)

- **Status:** Accepted
- **Date:** 2026-12-18
- **Deciders:** LatentLink
- **Related:** [ADR-0002](ADR-0002-engine-runtime-boundary.md), [Ollama Exploration](../../reference/ollama-exploration.md), [Engine and Runtime Interfaces](../engine-and-runtime-interfaces.md), [Runtime Requirements](../../requirements/runtime-requirements.md), [Engine Requirements](../../requirements/engine-requirements.md), [Roadmap](../../../ROADMAP.md)

## Context

M5 adds the two reference real engine adapters behind Quay’s pure `engine/` driven port: a local llama.cpp adapter and a closed/shallow provider adapter. The [Ollama Engineering Exploration](../../reference/ollama-exploration.md) identified useful operational patterns and specific constraints that must not be copied blindly (shared runner slots/caches, full host environment inheritance, log-parsing as truth, silent context/option clamps, and unattributed log text in errors). This ADR records the chosen reference boundary and the verified constraints for each adapter. Neither adapter adds vendor types to `engine/` or Linkport.

## Decision

### 1. llama.cpp reference adapter (`adapters/driven/engine/llamacpp/`)

- **No fork; thin isolated bridge.** `llama.cpp` remains upstream. Quay defines a small `Protocol` boundary behind the engine adapter; the reference implementation uses a loopback-only HTTP bridge to an upstream `llama-server` and an optional subprocess launcher boundary. Fake protocols and loopback `httptest` servers keep core tests offline; live-server tests are opt-in and skipped unless explicitly configured.
- **Loopback-only, egress-hardened transport.** `NewHTTPProtocol` accepts only `http`/`https` URLs whose host is a literal loopback IP (no hostname resolution or `localhost`) with no userinfo/query/fragment/path; its HTTP transport sets `Proxy: nil`, `DisableKeepAlives: true`, and refuses redirects (`http.ErrUseLastResponse`). The subprocess launch boundary uses `--offline` and `--no-webui` and requires a literal loopback IP host binding.
- **No silent option defaults/clamps.** The launcher passes `--model`, loopback `--host`, `--port`, `--offline`, and `--no-webui`; `-ngl` and `-t` appear only when explicitly configured (no default GPU-layer/thread flags); `--ctx-size`, `--batch-size`, and `--parallel` appear only when explicitly configured. The adapter does not clamp context/output/options; engine-reported degradation/config records remain the source of effective behavior.
- **Minimal subprocess environment.** Subprocesses receive only explicitly allowlisted environment keys (sorted, never the full host environment). Upstream stdout/stderr are discarded and never appended to structured errors; HTTP status/transport errors map to safe structured messages without upstream body/log text.
- **Capability honesty.** Generation, health, and resources are declared available; streaming, tokenization, and chat templates are declared only when configured; deep hooks are declared only for explicitly configured deep-hook kinds backed by an optional `DeepHookBridge`, otherwise declared unavailable with a reason. The adapter validates that descriptor identity matches configuration and rejects open/deep over-claims. Non-text modalities are refused by the reference adapters (no silent text placeholders).
- **Cache/session isolation (amended by ADR-0004).** Prompt/prefix and KV caches are disabled by default. The adapter derives a session key from `(SessionID, MemoryScope)` plus a cache key including model identity/hash and `KVHandle` for bridge requests, but the reference `*HTTPProtocol` transport does **not** transmit that partition key; only non-HTTP `Protocol` implementations that implement the cache receipt can enforce session-scoped prompt caching. Per [ADR-0004](ADR-0004-post-m6-assurance-semantics.md), the reference llama.cpp adapter refuses `SessionScopedPromptCache` on `*HTTPProtocol` and declares prompt cache disabled honestly instead of fabricating effective cache scope; a future HTTP partition transport must transmit and prove the key. `PromptCacheDisabled` requests disable cache reuse. On-disk KV checkpoints and grammar/schema caches are disabled. No cross-session cache or KV state is shared by the adapter.
- **Template/grammar ownership.** Chat templates use the engine/bridge chat-template path (`/apply-template`); there is no silent Go-renderer fallback. Grammar/schema request-body fields plus a Go fallback remain an open engine-contract extension; the current adapter exposes no fake grammar surface.
- **Media markers.** Randomized media markers apply where multimodal media markers are implemented; the current reference adapter is text-first by default and does not claim a multimodal marker protocol. This remains explicit future work when multimodal bridge support is added.
- **Version/failure honesty.** The HTTP bridge sends a configured model identity, requires responses/streams to report the same served model, fails closed on model/version drift or omission, and maps a strict allowlisted structured error enum (`out_of_memory`/`oom`, `device_lost`/`device_error`, capacity/slot signals) without copying free-text upstream messages/logs; other OOM/device classifications remain adapter/bridge responsibility. Non-HTTP `Protocol` implementations must report served model identity and pinned version on results/streams. Deterministic metadata and non-determinism notices are carried in the descriptor/result.

### 2. Closed/shallow provider adapter (`adapters/driven/engine/closedprovider/`)

- Wraps an injected standard agentic API `Client` behind `engine.Engine`; it creates no network client, reads no credentials, imports only the standard library and `engine/`, rejects non-text inputs, and never copies raw provider error text/causes into structured errors.
- Allows only `closed_shallow` descriptors, never implements `engine.DeepHookProvider`, declares deep capabilities unavailable, reports configured version/deprecation/license/provenance metadata, and fails closed when provider model version is omitted or drifts (including streaming terminal reports).
- Maps structured client errors/resources/health honestly and refuses device assignment or tokenization/template operations the shallow surface does not expose.

### 3. Testing and boundaries

- Both adapters have offline unit tests with injected protocols/clients and loopback `httptest`; llama.cpp live-server coverage is opt-in.
- Adapters import only the standard library and `engine/`; vendors/protocol mechanics never leak into `engine/`, `runtime/`, Linkport, or other adapters.
- Tests validate loopback restriction, no full environment inheritance, no `-ngl`/`-t` by default, explicit option forwarding, cache/session key isolation, capability/deep refusal, version drift, structured error sanitization, and streaming/usage mapping, without claiming operational certification.

## Consequences

### Positive

- Reference adapters are testable offline and keep Quay engine-neutral and Linkport-independent.
- Security/egress/isolation constraints from the Ollama exploration are enforced in code and tests rather than only documented.

### Negative / open

- Live `llama-server` HTTP compatibility (chat completion/SSE details, resource/device reporting, usage totals) must be verified against a pinned upstream build; the current opt-in live test only checks health/readiness, and the HTTP protocol reports empty resource/device data as unknown/empty baseline (not `0` usage; see ADR-0004/ENG-17).
- Session-scoped prompt cache over the reference HTTP protocol is refused/honestly disabled pending a validated partition transport/receipt (ADR-0004/ENG-16).
- Grammar/schema request-body ownership and randomized multimodal media markers remain follow-up decisions/extensions; non-text inputs are refused by the reference adapters until then.
- Effective per-generation `AppliedGeneration`/degradation records remain in `GenerationResult`/telemetry; reproducing them inside the reproducibility bundle and a stable external wire field-name schema remain follow-ups.
- Endpoint-format nuances (finish-reason/usage chunk placement) should be rechecked when the live test is expanded.

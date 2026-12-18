// Package conformance is Quay's separate, vendor-independent engine/runtime
// conformance hexagon. Production code imports only the standard library,
// engine/, and conformance packages; it makes no operational-certification or
// DICE program-validation claim. The test suite runs offline against mock and
// reference adapters via harnessports engine-only driver surfaces.
//
// Some driver checks encode Quay conformance-suite policy that goes beyond the
// minimal validation in engine/ (for example explicit logits units, determinism
// metadata equality with the descriptor, declared-vs-effective probe honesty,
// NOT_FOUND for unknown cancel requests, and structured error hygiene). Those
// checks are intentional Quay policy for reference adapters and are surfaced in
// the report; adopting them as engine contract rules would require an explicit
// engine/ADR change. Error-hygiene checks are heuristic (multi-line/known raw-log
// detail keys) rather than a full upstream-output sanitizer.
//
// The engine contract currently exposes behavioral cache reporting only for the
// prompt cache; KV/grammar/on-disk cache scope declarations are validated here
// and KV isolation is exercised at the runtime facade, while engine-level
// behavioral KV/grammar cache observability remains a tracked contract gap.
// Prompt-cache checks enforce no cross-session reuse, consistent scope reporting,
// and disabled-cache semantics; cache hits are not mandated because cache reuse
// and hit reporting are implementation-defined/optional across bridges.
package conformance

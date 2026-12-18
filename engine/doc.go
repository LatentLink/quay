// Package engine defines Quay's engine-neutral adapter contract and driven
// port.
//
// The package is pure: it imports only the standard library and contains no
// runtime, Linkport, adapter, conformance, testkit, transport, or vendor types.
// Adapters that launch subprocesses must pass a minimal allowlisted environment
// rather than inheriting the full host environment, and must not append
// unattributed subprocess log text to session/agent-visible errors.
package engine

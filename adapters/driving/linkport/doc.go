// Package linkport is Quay's driving adapter to Linkport's southbound provider
// ports. It maps Linkport contract requests onto the runtime public facade and
// maps runtime/engine failures back into Linkport structured errors.
//
// The package imports Linkport contract/ports, Quay engine, and the runtime
// public facade only. It must not import Linkport
// endpoint/conformance/adapters/testkit, concrete engine adapters, runtime
// implementation subpackages, composition, cmd, or vendor libraries.
package linkport

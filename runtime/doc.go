// Package runtime is Quay's core runtime hexagon facade.
//
// A Host instance owns its model registry, lifecycle state, sessions,
// resources, probes, and telemetry context. The package imports only the
// standard library, engine/, and runtime subpackages; it never imports
// Linkport, adapters, conformance, testkit, composition, cmd, or vendor code.
package runtime

// Package composition provides explicit library composition constructors that
// wire a Quay runtime host, an engine adapter, the Linkport driving adapter,
// and a Linkport endpoint. It owns manifest/profile construction and service
// registration, which are composition-root responsibilities rather than
// binding or runtime responsibilities.
//
// The package is wiring-only: it contains no business logic, policy/authority
// decisions, coordination/control algorithms, global singletons, or
// transport/vendor libraries. Callers supply engine adapters, optional
// authority/telemetry/memory/simulation ports, and service providers
// explicitly.
package composition

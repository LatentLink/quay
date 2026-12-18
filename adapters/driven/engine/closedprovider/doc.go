// Package closedprovider is Quay's reference closed/shallow provider engine
// adapter. It wraps an injected standard agentic API client behind the
// engine-neutral contract, never assumes model internals, refuses deep hooks,
// maps version/deprecation/resource/error metadata explicitly, and imports only
// the standard library and engine/.
package closedprovider

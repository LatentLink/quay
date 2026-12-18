package composition

import (
	"context"
	"time"

	"github.com/LatentLink/linkport/contract"
	"github.com/LatentLink/linkport/ports"

	binding "github.com/LatentLink/quay/adapters/driving/linkport"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

// Model binds one engine adapter to the model descriptor it declares.
type Model struct {
	Adapter    engine.Engine
	Descriptor engine.ModelDescriptor
}

// Identity overrides the Linkport manifest and profile declaration identity
// fields that composition would otherwise derive from the model descriptor.
type Identity struct {
	AdaptorID        string
	AgentID          string
	AgentClass       string
	Version          string
	ManifestVersion  string
	AccessProfile    string
	SupportedModes   []string
	Limitations      []string
	Tools            []contract.CapabilityManifestTool
	SimulationIO     contract.CapabilityManifestSimulationIO
	MemoryContextOps []string
	ControlHooks     []string
}

// Service is a Quay-backed Linkport service port registered by the
// composition root through Linkport's ServiceRegistryPort.
type Service struct {
	Descriptor contract.ServiceDescriptor
	Provider   ports.ServiceProvider
}

// Config describes one embedded Quay host and its Linkport endpoint wiring.
type Config struct {
	Runtime runtime.Config
	Model   Model
	// Host and Handle optionally share an existing runtime host/model load
	// across multiple agents/composition bundles (weights-only sharing while
	// each binding retains isolated session/trust scope). Nil Host creates and
	// owns a fresh host; nil Handle loads/warms the model on the shared host or
	// reuses its current loaded handle. Callers own a shared host lifecycle.
	Host   *runtime.Host
	Handle engine.ModelHandle

	// Identity optionally overrides derived manifest/profile identity fields.
	// It is ignored where Manifest or Profile are supplied explicitly.
	Identity Identity
	// Manifest and Profile optionally replace the derived Linkport manifest
	// and profile declaration. Supplied values are still validated against the
	// engine access profile and the binding's live capability probes.
	Manifest *contract.CapabilityManifest
	Profile  *contract.ProfileDeclaration

	Now         func() time.Time
	Generation  engine.GenerationConfig
	Cache       engine.CacheRequest
	Source      string
	Version     string
	Environment string
	Trust       binding.TrustConfig

	// LinkState and Timebase optionally delegate link/time reporting to an
	// external edge/PASO provider. Nil callbacks use the binding's explicit
	// local defaults.
	LinkState func(context.Context) (contract.LinkState, error)
	Timebase  func(context.Context) (contract.Timebase, error)

	// Optional southbound provider ports owned by external components or later
	// milestones. Unset ports are left unwired rather than faked; MemoryStore
	// defaults to the binding's runtime-backed local memory store.
	MemoryStore        ports.MemoryStore
	SimulationProvider ports.SimulationProvider
	EventSink          ports.EventSink
	Authority          ports.AuthorityPort
	Constraints        ports.ConstraintEvaluator
	Services           []Service

	RequiredContractVersion string
	RetentionLimit          int
}

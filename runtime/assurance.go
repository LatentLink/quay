package runtime

import (
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/security"
	"github.com/LatentLink/quay/runtime/telemetry"
)

// Public facade aliases for telemetry, trust, and security types.
type (
	TelemetryEvent  = telemetry.Event
	TelemetryFilter = telemetry.Filter
	TelemetryHub    = telemetry.Hub
	TrustEvidence   = security.TrustEvidence
	TrustSignal     = security.TrustSignal
	SecretBoundary  = security.SecretBoundary
	Redactor        = security.Redactor
)

const (
	TelemetryVisibilityAgent     = telemetry.VisibilityAgent
	TelemetryVisibilityEvaluator = telemetry.VisibilityEvaluator
	TelemetrySourceRuntime       = telemetry.SourceRuntime
	TelemetrySourceEndpoint      = telemetry.SourceEndpoint

	TrustSignalQuarantine       = security.TrustSignalQuarantine
	TrustSignalRevocation       = security.TrustSignalRevocation
	TrustSignalCredentialStatus = security.TrustSignalCredentialStatus
	TrustSignalIdentity         = security.TrustSignalIdentity
	TrustSignalAttestation      = security.TrustSignalAttestation
)

// TelemetryStats is a read-only snapshot of host telemetry retention/drop
// counters for operator/evaluator polling without mutable hub access.
type TelemetryStats struct {
	Retained         int
	Retention        int
	Evicted          uint64
	ProtectedEvicted uint64
	Dropped          uint64
	Sequence         uint64
}

// ExternalProvenance records externally supplied perturbation/attack/prompt/
// control/human-influence metadata. Quay records it; it does not inject,
// detect, or own metric definitions/ground truth.
type ExternalProvenance struct {
	Kind        string
	Source      string
	Fingerprint string
	Confidence  *float64
	Notes       string
	ObservedAt  time.Time
	Visibility  string
	Provenance  engine.Provenance
}

// GuaranteeMetadata is machine-readable runtime/model capability and guarantee
// metadata for controller/coordination guarantee contracts. It records
// capabilities/limitations rather than deciding policy.
type GuaranteeMetadata struct {
	RuntimeVersion          string
	Environment             string
	Timebase                Timebase
	ParallelSlots           int
	ContextWindowPerSlot    int
	EffectiveContextTokens  int
	TruncationPolicy        string
	PromptCacheMode         engine.PromptCacheMode
	KVCheckpointPersistence string
	KVCheckpointRetention   int
	TelemetryRetention      int
	Model                   engine.ModelDescriptor
	ControlHooks            []string
	Isolation               []string
	Limitations             []string
	ResourceEnvelope        []engine.ResourceBudget
	Caches                  engine.CacheDeclaration
	Determinism             engine.DeterminismInfo
}

// SessionIsolation is local isolation evidence for one session (never includes
// secret values or artifact payloads).
type SessionIsolation struct {
	Ref                SessionRef
	ContainmentState   ContainmentState
	EgressAllowed      bool
	ActiveRequests     int
	ContextEntries     int
	AgentArtifacts     int
	EvaluatorArtifacts int
	KVCheckpoints      int
	ContextQuarantined bool
	MemoryQuarantined  bool
	KVQuarantined      bool
}

// IsolationReport is a local host operational report over open sessions.
type IsolationReport struct {
	GeneratedAt            time.Time
	Timebase               Timebase
	Sessions               []SessionIsolation
	ContainedSessions      []SessionRef
	ContainedScopes        []string
	EgressBlockedSessions  []SessionRef
	BlastRadius            int
	DroppedTelemetryEvents uint64
	EvictedTelemetryEvents uint64
	Notes                  []string
}

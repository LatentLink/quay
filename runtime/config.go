package runtime

import (
	"fmt"
	"maps"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/containment"
	"github.com/LatentLink/quay/runtime/kv"
	"github.com/LatentLink/quay/runtime/measure"
	"github.com/LatentLink/quay/runtime/recovery"
	"github.com/LatentLink/quay/runtime/resources"
	"github.com/LatentLink/quay/runtime/telemetry"
)

// Config is the host-local runtime configuration. It contains policy values
// supplied by the composition root, not DICE notional thresholds.
type Config struct {
	Environment           string
	RuntimeVersion        string
	ParallelSlots         int
	ContextWindowPerSlot  int
	TruncationPolicy      string
	PromptCacheMode       engine.PromptCacheMode
	Timebase              measure.Timebase
	KVCheckpointDir       string
	KVCheckpointRetention int
	TelemetryRetention    int
	ContainmentMaxEvents  int

	// Local resource/lifecycle/trust bounds (configurable local policy, not
	// DICE notional thresholds). Zero values normalize to safe defaults.
	TrustMaxClockSkew       time.Duration
	TrustSignalVerifier     func(TrustSignal) error
	MaxSessions             int
	MaxSessionsPerScope     int
	SessionIdleTTL          time.Duration
	AdapterCancelTimeout    time.Duration
	KVCheckpointMaxBytes    int
	MaxContextBytes         int
	MaxArtifactBytes        int
	MaxEvictedSnapshots     int
	MaxEvictedSnapshotBytes int

	// Admission/scheduling policy (host-local; configurable, not DICE
	// notional thresholds).
	MaxConcurrentRequests   int
	MaxQueuedRequests       int
	PerSessionMaxConcurrent int
	PerSessionMaxQueued     int
	FallbackModels          map[engine.ModelID]engine.ModelID
	Recovery                RecoveryPolicy
}

// DefaultConfig returns safe embedded defaults with no implicit egress or
// hidden learning.
func DefaultConfig() Config {
	return Config{
		Environment:             "local",
		RuntimeVersion:          "dev",
		ParallelSlots:           1,
		TruncationPolicy:        "prefix_keep",
		PromptCacheMode:         engine.PromptCacheDefault,
		Timebase:                measure.Timebase{ID: "runtime-utc"},
		KVCheckpointRetention:   kv.DefaultRetention,
		TelemetryRetention:      telemetry.DefaultRetention,
		ContainmentMaxEvents:    containment.DefaultMaxEvents,
		TrustMaxClockSkew:       5 * time.Minute,
		MaxSessions:             128,
		MaxSessionsPerScope:     64,
		SessionIdleTTL:          0, // auto TTL eviction disabled by default (explicit policy opt-in)
		AdapterCancelTimeout:    5 * time.Second,
		KVCheckpointMaxBytes:    16 << 20,
		MaxContextBytes:         4 << 20,
		MaxArtifactBytes:        4 << 20,
		MaxEvictedSnapshots:     64,
		MaxEvictedSnapshotBytes: 8 << 20,
		MaxQueuedRequests:       DefaultMaxQueuedRequests,
		Recovery:                recovery.DefaultPolicy(),
	}
}

func normalizeConfig(c Config) Config {
	defaults := DefaultConfig()
	if c.Environment == "" {
		c.Environment = defaults.Environment
	}
	if c.RuntimeVersion == "" {
		c.RuntimeVersion = defaults.RuntimeVersion
	}
	if c.ParallelSlots == 0 {
		c.ParallelSlots = defaults.ParallelSlots
	}
	if c.TruncationPolicy == "" {
		c.TruncationPolicy = defaults.TruncationPolicy
	}
	if c.PromptCacheMode == "" {
		c.PromptCacheMode = defaults.PromptCacheMode
	}
	if c.Timebase.ID == "" {
		c.Timebase = defaults.Timebase
	}
	if c.KVCheckpointRetention == 0 {
		c.KVCheckpointRetention = defaults.KVCheckpointRetention
	}
	if c.TelemetryRetention == 0 {
		c.TelemetryRetention = defaults.TelemetryRetention
	}
	if c.ContainmentMaxEvents == 0 {
		c.ContainmentMaxEvents = defaults.ContainmentMaxEvents
	}
	if c.TrustMaxClockSkew == 0 {
		c.TrustMaxClockSkew = defaults.TrustMaxClockSkew
	}
	if c.MaxSessions == 0 {
		c.MaxSessions = defaults.MaxSessions
	}
	if c.MaxSessionsPerScope == 0 {
		c.MaxSessionsPerScope = defaults.MaxSessionsPerScope
	}
	if c.MaxSessions > 0 && c.MaxSessionsPerScope > c.MaxSessions {
		c.MaxSessionsPerScope = c.MaxSessions
	}
	if c.AdapterCancelTimeout == 0 {
		c.AdapterCancelTimeout = defaults.AdapterCancelTimeout
	}
	if c.KVCheckpointMaxBytes == 0 {
		c.KVCheckpointMaxBytes = defaults.KVCheckpointMaxBytes
	}
	if c.MaxContextBytes == 0 {
		c.MaxContextBytes = defaults.MaxContextBytes
	}
	if c.MaxArtifactBytes == 0 {
		c.MaxArtifactBytes = defaults.MaxArtifactBytes
	}
	if c.MaxEvictedSnapshotBytes == 0 {
		c.MaxEvictedSnapshotBytes = defaults.MaxEvictedSnapshotBytes
	}
	if c.MaxConcurrentRequests == 0 {
		c.MaxConcurrentRequests = c.ParallelSlots
	}
	if c.Recovery.BlastRadius == "" {
		c.Recovery.BlastRadius = recovery.BlastRadiusSession
	}
	if c.Recovery.RecentWindow == 0 {
		c.Recovery.RecentWindow = 5 * time.Minute
	}
	if c.Recovery.AutoRecoverCooldown == 0 {
		c.Recovery.AutoRecoverCooldown = 30 * time.Second
	}
	if c.FallbackModels != nil {
		c.FallbackModels = maps.Clone(c.FallbackModels)
	}
	return c
}

// Validate checks configuration invariants.
func (c Config) Validate() error {
	if c.Environment == "" {
		return invalid("config.validate", "environment", "must not be empty")
	}
	if c.RuntimeVersion == "" {
		return invalid("config.validate", "runtime_version", "must not be empty")
	}
	if c.ParallelSlots <= 0 {
		return invalid("config.validate", "parallel_slots", "must be positive")
	}
	if c.ContextWindowPerSlot < 0 {
		return invalid("config.validate", "context_window_per_slot", "must be non-negative")
	}
	if c.TruncationPolicy == "" {
		return invalid("config.validate", "truncation_policy", "must not be empty")
	}
	if !c.PromptCacheMode.Valid() {
		return invalid("config.validate", "prompt_cache_mode", fmt.Sprintf("unknown prompt cache mode %q", c.PromptCacheMode))
	}
	switch c.TruncationPolicy {
	case "prefix_keep", "middle_discard", "priority":
	default:
		return invalid("config.validate", "truncation_policy", fmt.Sprintf("unknown truncation policy %q", c.TruncationPolicy))
	}
	if err := c.Timebase.Validate(); err != nil {
		return invalid("config.validate", "timebase", err.Error())
	}
	if c.KVCheckpointRetention < 0 {
		return invalid("config.validate", "kv_checkpoint_retention", "must be non-negative")
	}
	if c.TelemetryRetention < 0 {
		return invalid("config.validate", "telemetry_retention", "must be non-negative")
	}
	if c.ContainmentMaxEvents < 0 {
		return invalid("config.validate", "containment_max_events", "must be non-negative")
	}
	if c.TrustMaxClockSkew < 0 {
		return invalid("config.validate", "trust_max_clock_skew", "must be non-negative")
	}
	if c.MaxSessions < 0 {
		return invalid("config.validate", "max_sessions", "must be non-negative")
	}
	if c.MaxSessionsPerScope < 0 {
		return invalid("config.validate", "max_sessions_per_scope", "must be non-negative")
	}
	if c.SessionIdleTTL < 0 {
		return invalid("config.validate", "session_idle_ttl", "must be non-negative")
	}
	if c.AdapterCancelTimeout < 0 {
		return invalid("config.validate", "adapter_cancel_timeout", "must be non-negative")
	}
	if c.KVCheckpointMaxBytes < 0 {
		return invalid("config.validate", "kv_checkpoint_max_bytes", "must be non-negative")
	}
	if c.MaxContextBytes < 0 {
		return invalid("config.validate", "max_context_bytes", "must be non-negative")
	}
	if c.MaxArtifactBytes < 0 {
		return invalid("config.validate", "max_artifact_bytes", "must be non-negative")
	}
	if c.MaxEvictedSnapshots < 0 {
		return invalid("config.validate", "max_evicted_snapshots", "must be non-negative")
	}
	if c.MaxEvictedSnapshotBytes < 0 {
		return invalid("config.validate", "max_evicted_snapshot_bytes", "must be non-negative")
	}
	if c.MaxConcurrentRequests <= 0 {
		return invalid("config.validate", "max_concurrent_requests", "must be positive")
	}
	if c.MaxQueuedRequests < 0 {
		return invalid("config.validate", "max_queued_requests", "must be non-negative")
	}
	if c.PerSessionMaxConcurrent < 0 {
		return invalid("config.validate", "per_session_max_concurrent", "must be non-negative")
	}
	if c.PerSessionMaxQueued < 0 {
		return invalid("config.validate", "per_session_max_queued", "must be non-negative")
	}
	if err := c.Recovery.Validate(); err != nil {
		return invalid("config.validate", "recovery", err.Error())
	}
	if err := validateFallbackModels(c.FallbackModels); err != nil {
		return invalid("config.validate", "fallback_models", err.Error())
	}
	return nil
}

func validateFallbackModels(fallbacks map[engine.ModelID]engine.ModelID) error {
	for from, to := range fallbacks {
		if from == "" || to == "" {
			return fmt.Errorf("fallback model ids must not be empty")
		}
		if from == to {
			return fmt.Errorf("model %q cannot fall back to itself", from)
		}
	}
	for from := range fallbacks {
		seen := map[engine.ModelID]bool{from: true}
		current := from
		for {
			next, ok := fallbacks[current]
			if !ok {
				break
			}
			if seen[next] {
				return fmt.Errorf("fallback cycle includes model %q", next)
			}
			seen[next] = true
			current = next
		}
	}
	return nil
}

// EffectiveConfig is the normalized configuration recorded by the runtime.
// These fields are recorded, not enforced, except for the fixed safety
// boundary flags; admission/context/cache enforcement is configured separately.
type EffectiveConfig struct {
	Environment             string
	RuntimeVersion          string
	ParallelSlots           int
	ContextWindowPerSlot    int
	EffectiveContextTokens  int
	TruncationPolicy        string
	PromptCacheMode         engine.PromptCacheMode
	Timebase                measure.Timebase
	KVCheckpointPersistence string
	KVCheckpointRetention   int
	TelemetryRetention      int
	ContainmentMaxEvents    int
	TrustMaxClockSkew       time.Duration
	MaxSessions             int
	MaxSessionsPerScope     int
	SessionIdleTTL          time.Duration
	AdapterCancelTimeout    time.Duration
	KVCheckpointMaxBytes    int
	MaxContextBytes         int
	MaxArtifactBytes        int
	MaxEvictedSnapshots     int
	MaxEvictedSnapshotBytes int
	MaxConcurrentRequests   int
	MaxQueuedRequests       int
	PerSessionMaxConcurrent int
	PerSessionMaxQueued     int
	FallbackModels          map[engine.ModelID]engine.ModelID
	Recovery                RecoveryPolicy
	FixedModels             bool
	HiddenLearning          bool
	EgressAllowed           bool
}

// Effective normalizes and validates c and computes the effective context
// multiplication across parallel slots.
func (c Config) Effective() (EffectiveConfig, error) {
	normalized := normalizeConfig(c)
	if err := normalized.Validate(); err != nil {
		return EffectiveConfig{}, err
	}
	total, err := resources.EffectiveContextTokens(normalized.ParallelSlots, normalized.ContextWindowPerSlot)
	if err != nil {
		return EffectiveConfig{}, invalid("config.validate", "parallel_slots * context_window_per_slot", err.Error())
	}
	persistence := "memory"
	if normalized.KVCheckpointDir != "" {
		persistence = "disk"
	}
	return EffectiveConfig{
		Environment:             normalized.Environment,
		RuntimeVersion:          normalized.RuntimeVersion,
		ParallelSlots:           normalized.ParallelSlots,
		ContextWindowPerSlot:    normalized.ContextWindowPerSlot,
		EffectiveContextTokens:  total,
		TruncationPolicy:        normalized.TruncationPolicy,
		PromptCacheMode:         normalized.PromptCacheMode,
		Timebase:                normalized.Timebase,
		KVCheckpointPersistence: persistence,
		KVCheckpointRetention:   normalized.KVCheckpointRetention,
		TelemetryRetention:      normalized.TelemetryRetention,
		ContainmentMaxEvents:    normalized.ContainmentMaxEvents,
		TrustMaxClockSkew:       normalized.TrustMaxClockSkew,
		MaxSessions:             normalized.MaxSessions,
		MaxSessionsPerScope:     normalized.MaxSessionsPerScope,
		SessionIdleTTL:          normalized.SessionIdleTTL,
		AdapterCancelTimeout:    normalized.AdapterCancelTimeout,
		KVCheckpointMaxBytes:    normalized.KVCheckpointMaxBytes,
		MaxContextBytes:         normalized.MaxContextBytes,
		MaxArtifactBytes:        normalized.MaxArtifactBytes,
		MaxEvictedSnapshots:     normalized.MaxEvictedSnapshots,
		MaxEvictedSnapshotBytes: normalized.MaxEvictedSnapshotBytes,
		MaxConcurrentRequests:   normalized.MaxConcurrentRequests,
		MaxQueuedRequests:       normalized.MaxQueuedRequests,
		PerSessionMaxConcurrent: normalized.PerSessionMaxConcurrent,
		PerSessionMaxQueued:     normalized.PerSessionMaxQueued,
		FallbackModels:          maps.Clone(normalized.FallbackModels),
		Recovery:                normalized.Recovery,
		FixedModels:             true,
		HiddenLearning:          false,
		EgressAllowed:           false,
	}, nil
}

// Option configures a Host.
type Option func(*Host)

// WithConfig sets the runtime configuration.
func WithConfig(config Config) Option {
	return func(h *Host) {
		h.config = config
	}
}

// WithClock sets the clock used for runtime session/measurement/diagnostic
// timestamps. Nil leaves the default time.Now.
func WithClock(now func() time.Time) Option {
	return func(h *Host) {
		if now != nil {
			h.now = now
		}
	}
}

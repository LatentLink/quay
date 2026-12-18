package runtime

import (
	"fmt"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/containment"
	"github.com/LatentLink/quay/runtime/kv"
	"github.com/LatentLink/quay/runtime/measure"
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
}

// DefaultConfig returns safe embedded defaults with no implicit egress or
// hidden learning.
func DefaultConfig() Config {
	return Config{
		Environment:           "local",
		RuntimeVersion:        "dev",
		ParallelSlots:         1,
		TruncationPolicy:      "prefix_keep",
		PromptCacheMode:       engine.PromptCacheDefault,
		Timebase:              measure.Timebase{ID: "runtime-utc"},
		KVCheckpointRetention: kv.DefaultRetention,
		TelemetryRetention:    telemetry.DefaultRetention,
		ContainmentMaxEvents:  containment.DefaultMaxEvents,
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
	return nil
}

// EffectiveConfig is the normalized configuration recorded by the runtime.
// These M1 fields are recorded, not enforced, except for the fixed safety
// boundary flags; admission/context/cache enforcement lands in later milestones.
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
	total := 0
	if normalized.ContextWindowPerSlot > 0 {
		maxInt := int(^uint(0) >> 1)
		if normalized.ParallelSlots > maxInt/normalized.ContextWindowPerSlot {
			return EffectiveConfig{}, invalid("config.validate", "parallel_slots * context_window_per_slot", "overflows int")
		}
		total = normalized.ParallelSlots * normalized.ContextWindowPerSlot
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

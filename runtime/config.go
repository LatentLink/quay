package runtime

import (
	"fmt"

	"github.com/LatentLink/quay/engine"
)

// Config is the host-local runtime configuration. It contains policy values
// supplied by the composition root, not DICE notional thresholds.
type Config struct {
	Environment          string
	RuntimeVersion       string
	ParallelSlots        int
	ContextWindowPerSlot int
	TruncationPolicy     string
	PromptCacheMode      engine.PromptCacheMode
}

// DefaultConfig returns safe embedded defaults with no implicit egress or
// hidden learning.
func DefaultConfig() Config {
	return Config{
		Environment:      "local",
		RuntimeVersion:   "dev",
		ParallelSlots:    1,
		TruncationPolicy: "prefix_keep",
		PromptCacheMode:  engine.PromptCacheDefault,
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
	return nil
}

// EffectiveConfig is the normalized configuration recorded by the runtime.
// These M1 fields are recorded, not enforced, except for the fixed safety
// boundary flags; admission/context/cache enforcement lands in later milestones.
type EffectiveConfig struct {
	Environment            string
	RuntimeVersion         string
	ParallelSlots          int
	ContextWindowPerSlot   int
	EffectiveContextTokens int
	TruncationPolicy       string
	PromptCacheMode        engine.PromptCacheMode
	FixedModels            bool
	HiddenLearning         bool
	EgressAllowed          bool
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
	return EffectiveConfig{
		Environment:            normalized.Environment,
		RuntimeVersion:         normalized.RuntimeVersion,
		ParallelSlots:          normalized.ParallelSlots,
		ContextWindowPerSlot:   normalized.ContextWindowPerSlot,
		EffectiveContextTokens: total,
		TruncationPolicy:       normalized.TruncationPolicy,
		PromptCacheMode:        normalized.PromptCacheMode,
		FixedModels:            true,
		HiddenLearning:         false,
		EgressAllowed:          false,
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

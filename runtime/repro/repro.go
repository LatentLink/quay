// Package repro defines the local runtime/engine configuration and assumption
// manifest (reproducibility bundle) with explicit export/import, validation,
// comparison/audit, and generation-request replay helpers. It records
// execution metadata only and makes no TA3 experiment or certification claim.
package repro

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	json "encoding/json/v2"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/resources"
)

// SchemaVersion identifies the reproducibility bundle schema.
const SchemaVersion = "quay-repro/v1"

// RuntimeConfig records effective runtime configuration.
type RuntimeConfig struct {
	Environment               string
	RuntimeVersion            string
	TruncationPolicy          string
	TimebaseID                string
	TimebaseMonotonic         bool
	PromptCacheMode           engine.PromptCacheMode
	ParallelSlots             int
	ContextWindowPerSlot      int
	EffectiveContextTokens    int
	KVCheckpointPersistence   string
	KVCheckpointRetention     int
	TelemetryRetention        int
	ContainmentMaxEvents      int
	TrustMaxClockSkewNanos    int64
	MaxSessions               int
	MaxSessionsPerScope       int
	SessionIdleTTLNanos       int64
	AdapterCancelTimeoutNanos int64
	KVCheckpointMaxBytes      int
	MaxContextBytes           int
	MaxArtifactBytes          int
	MaxEvictedSnapshots       int
	MaxEvictedSnapshotBytes   int
	MaxConcurrentRequests     int
	MaxQueuedRequests         int
	PerSessionMaxConcurrent   int
	PerSessionMaxQueued       int
	RecoveryBlastRadius       string
	AutoRecoverOnFailure      bool
	RecoveryRecentWindowNanos int64
	AutoRecoverCooldownNanos  int64
	FixedModels               bool
	HiddenLearning            bool
	EgressAllowed             bool
}

// HardwareAssumptions records engine-reported devices/precision assumptions.
type HardwareAssumptions struct {
	Devices          []engine.DeviceInfo
	Precision        string
	Assumptions      []string
	ResourceEnvelope []engine.ResourceBudget
}

// SamplingConfig records generation sampling/seed parameters.
type SamplingConfig struct {
	Temperature float64
	TopP        float64
	TopK        int
	MaxTokens   int
	Stop        []string
	Seed        *int64
}

// ContextConfig records context/truncation/effective configuration.
type ContextConfig struct {
	ContextWindowPerSlot   int
	EffectiveContextTokens int
	TruncationPolicy       string
	PromptCacheMode        engine.PromptCacheMode
}

// KVConfig records KV persistence/retention and cache declaration.
type KVConfig struct {
	Persistence string
	Retention   int
	Cache       engine.CacheDeclaration
}

// CacheConfig records declared cache scope and effective prompt-cache modes.
type CacheConfig struct {
	Declaration        engine.CacheDeclaration
	RuntimePromptCache engine.PromptCacheMode
	RequestPromptCache engine.PromptCacheMode
}

// SpeculativeConfig records speculative-decoding/draft declarations. An empty
// Enabled with no DraftArtifacts means no draft configuration is declared.
type SpeculativeConfig struct {
	Enabled        bool
	DraftModelID   engine.ModelID
	DraftArtifacts []engine.ArtifactVariant
	Notes          string
}

// Fallback records one configured model fallback edge.
type Fallback struct {
	From engine.ModelID
	To   engine.ModelID
}

// Bundle is a self-contained local runtime/model/engine reproducibility record.
type Bundle struct {
	SchemaVersion string
	CreatedAt     time.Time
	Runtime       RuntimeConfig
	Model         engine.ModelDescriptor
	Engine        engine.Info
	Hardware      HardwareAssumptions
	Sampling      SamplingConfig
	Context       ContextConfig
	KV            KVConfig
	Cache         CacheConfig
	Speculative   SpeculativeConfig
	Fallbacks     []Fallback
	Limitations   []string
	Notes         []string
}

// Validate checks bundle invariants and effective-config consistency.
func (b Bundle) Validate() error {
	if b.SchemaVersion != SchemaVersion {
		return fmt.Errorf("repro: schema_version %q must be %q", b.SchemaVersion, SchemaVersion)
	}
	if b.CreatedAt.IsZero() {
		return errors.New("repro: created_at must be set")
	}
	if b.Runtime.Environment == "" {
		return errors.New("repro: runtime environment must not be empty")
	}
	if b.Runtime.RuntimeVersion == "" {
		return errors.New("repro: runtime version must not be empty")
	}
	if b.Runtime.ParallelSlots <= 0 {
		return errors.New("repro: parallel_slots must be positive")
	}
	if b.Runtime.ContextWindowPerSlot < 0 {
		return errors.New("repro: context_window_per_slot must be non-negative")
	}
	effective, err := resources.EffectiveContextTokens(b.Runtime.ParallelSlots, b.Runtime.ContextWindowPerSlot)
	if err != nil {
		return fmt.Errorf("repro: effective context: %w", err)
	}
	if b.Runtime.EffectiveContextTokens != effective {
		return fmt.Errorf("repro: runtime effective_context_tokens %d does not match %d", b.Runtime.EffectiveContextTokens, effective)
	}
	if b.Context.ContextWindowPerSlot != b.Runtime.ContextWindowPerSlot ||
		b.Context.EffectiveContextTokens != effective ||
		b.Context.TruncationPolicy != b.Runtime.TruncationPolicy ||
		b.Context.PromptCacheMode != b.Runtime.PromptCacheMode {
		return errors.New("repro: context block must match runtime configuration")
	}
	if !b.Runtime.PromptCacheMode.Valid() {
		return fmt.Errorf("repro: invalid prompt_cache_mode %q", b.Runtime.PromptCacheMode)
	}
	if b.Runtime.TrustMaxClockSkewNanos < 0 || b.Runtime.MaxSessions < 0 || b.Runtime.MaxSessionsPerScope < 0 || b.Runtime.SessionIdleTTLNanos < 0 || b.Runtime.AdapterCancelTimeoutNanos < 0 ||
		b.Runtime.KVCheckpointMaxBytes < 0 || b.Runtime.MaxContextBytes < 0 || b.Runtime.MaxArtifactBytes < 0 || b.Runtime.MaxEvictedSnapshots < 0 || b.Runtime.MaxEvictedSnapshotBytes < 0 ||
		b.Runtime.RecoveryRecentWindowNanos < 0 || b.Runtime.AutoRecoverCooldownNanos < 0 {
		return errors.New("repro: runtime resource/lifecycle/trust bounds must be non-negative")
	}
	if b.Cache.RuntimePromptCache != b.Runtime.PromptCacheMode {
		return errors.New("repro: cache runtime prompt mode must match runtime configuration")
	}
	if b.Cache.RequestPromptCache != "" && !b.Cache.RequestPromptCache.Valid() {
		return fmt.Errorf("repro: invalid request prompt_cache_mode %q", b.Cache.RequestPromptCache)
	}
	if err := b.Model.Validate(); err != nil {
		return fmt.Errorf("repro: model: %w", err)
	}
	if err := b.Engine.Validate(); err != nil {
		return fmt.Errorf("repro: engine: %w", err)
	}
	for i, budget := range b.Hardware.ResourceEnvelope {
		if err := budget.Validate(); err != nil {
			return fmt.Errorf("repro: hardware resource_envelope[%d]: %w", i, err)
		}
	}
	for i, device := range b.Hardware.Devices {
		if device.ID == "" {
			return fmt.Errorf("repro: hardware devices[%d] id must not be empty", i)
		}
	}
	config := b.Sampling.GenerateConfig()
	if err := config.Validate(); err != nil {
		return fmt.Errorf("repro: sampling: %w", err)
	}
	for i, artifact := range b.Speculative.DraftArtifacts {
		if err := artifact.Validate(); err != nil {
			return fmt.Errorf("repro: speculative draft_artifacts[%d]: %w", i, err)
		}
	}
	for i, fallback := range b.Fallbacks {
		if fallback.From == "" || fallback.To == "" {
			return fmt.Errorf("repro: fallbacks[%d] must have non-empty from/to", i)
		}
		if fallback.From == fallback.To {
			return fmt.Errorf("repro: fallbacks[%d] cannot fall back to itself", i)
		}
	}
	if err := b.KV.Cache.Validate(); err != nil {
		return fmt.Errorf("repro: kv cache declaration: %w", err)
	}
	if err := b.Cache.Declaration.Validate(); err != nil {
		return fmt.Errorf("repro: cache declaration: %w", err)
	}
	return nil
}

// GenerateConfig returns the engine generation config representing sampling.
func (s SamplingConfig) GenerateConfig() engine.GenerationConfig {
	config := engine.GenerationConfig{
		Temperature: s.Temperature,
		TopP:        s.TopP,
		TopK:        s.TopK,
		MaxTokens:   s.MaxTokens,
		Stop:        slices.Clone(s.Stop),
	}
	if s.Seed != nil {
		config.Seed = new(*s.Seed)
	}
	return config
}

// Marshal serializes the bundle as JSON.
func (b Bundle) Marshal() ([]byte, error) {
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(b)
}

// Unmarshal parses and validates a JSON bundle.
func Unmarshal(data []byte) (Bundle, error) {
	var bundle Bundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		return Bundle{}, fmt.Errorf("repro: decode bundle: %w", err)
	}
	if err := bundle.Validate(); err != nil {
		return Bundle{}, err
	}
	return bundle, nil
}

// AuditResult reports comparison/audit differences without mutating state.
type AuditResult struct {
	Compatible  bool
	Differences []string
}

// Compare audits expected against actual runtime/model/engine assumptions.
// Timestamps and free-form notes are ignored.
func Compare(expected, actual Bundle) AuditResult {
	var diffs []string
	check := func(name string, want, got any) {
		if !reflect.DeepEqual(want, got) {
			diffs = append(diffs, name)
		}
	}
	check("runtime.environment", expected.Runtime.Environment, actual.Runtime.Environment)
	check("runtime.runtime_version", expected.Runtime.RuntimeVersion, actual.Runtime.RuntimeVersion)
	check("runtime.truncation_policy", expected.Runtime.TruncationPolicy, actual.Runtime.TruncationPolicy)
	check("runtime.timebase_id", expected.Runtime.TimebaseID, actual.Runtime.TimebaseID)
	check("runtime.timebase_monotonic", expected.Runtime.TimebaseMonotonic, actual.Runtime.TimebaseMonotonic)
	check("runtime.prompt_cache_mode", expected.Runtime.PromptCacheMode, actual.Runtime.PromptCacheMode)
	check("runtime.parallel_slots", expected.Runtime.ParallelSlots, actual.Runtime.ParallelSlots)
	check("runtime.context_window_per_slot", expected.Runtime.ContextWindowPerSlot, actual.Runtime.ContextWindowPerSlot)
	check("runtime.effective_context_tokens", expected.Runtime.EffectiveContextTokens, actual.Runtime.EffectiveContextTokens)
	check("runtime.kv_checkpoint_persistence", expected.Runtime.KVCheckpointPersistence, actual.Runtime.KVCheckpointPersistence)
	check("runtime.kv_checkpoint_retention", expected.Runtime.KVCheckpointRetention, actual.Runtime.KVCheckpointRetention)
	check("runtime.telemetry_retention", expected.Runtime.TelemetryRetention, actual.Runtime.TelemetryRetention)
	check("runtime.containment_max_events", expected.Runtime.ContainmentMaxEvents, actual.Runtime.ContainmentMaxEvents)
	check("runtime.max_concurrent_requests", expected.Runtime.MaxConcurrentRequests, actual.Runtime.MaxConcurrentRequests)
	check("runtime.max_queued_requests", expected.Runtime.MaxQueuedRequests, actual.Runtime.MaxQueuedRequests)
	check("runtime.per_session_max_concurrent", expected.Runtime.PerSessionMaxConcurrent, actual.Runtime.PerSessionMaxConcurrent)
	check("runtime.per_session_max_queued", expected.Runtime.PerSessionMaxQueued, actual.Runtime.PerSessionMaxQueued)
	check("runtime.recovery_blast_radius", expected.Runtime.RecoveryBlastRadius, actual.Runtime.RecoveryBlastRadius)
	check("runtime.auto_recover_on_failure", expected.Runtime.AutoRecoverOnFailure, actual.Runtime.AutoRecoverOnFailure)
	check("runtime.recovery_recent_window", expected.Runtime.RecoveryRecentWindowNanos, actual.Runtime.RecoveryRecentWindowNanos)
	check("runtime.auto_recover_cooldown", expected.Runtime.AutoRecoverCooldownNanos, actual.Runtime.AutoRecoverCooldownNanos)
	check("runtime.trust_max_clock_skew", expected.Runtime.TrustMaxClockSkewNanos, actual.Runtime.TrustMaxClockSkewNanos)
	check("runtime.max_sessions", expected.Runtime.MaxSessions, actual.Runtime.MaxSessions)
	check("runtime.max_sessions_per_scope", expected.Runtime.MaxSessionsPerScope, actual.Runtime.MaxSessionsPerScope)
	check("runtime.session_idle_ttl", expected.Runtime.SessionIdleTTLNanos, actual.Runtime.SessionIdleTTLNanos)
	check("runtime.adapter_cancel_timeout", expected.Runtime.AdapterCancelTimeoutNanos, actual.Runtime.AdapterCancelTimeoutNanos)
	check("runtime.kv_checkpoint_max_bytes", expected.Runtime.KVCheckpointMaxBytes, actual.Runtime.KVCheckpointMaxBytes)
	check("runtime.max_context_bytes", expected.Runtime.MaxContextBytes, actual.Runtime.MaxContextBytes)
	check("runtime.max_artifact_bytes", expected.Runtime.MaxArtifactBytes, actual.Runtime.MaxArtifactBytes)
	check("runtime.max_evicted_snapshots", expected.Runtime.MaxEvictedSnapshots, actual.Runtime.MaxEvictedSnapshots)
	check("runtime.max_evicted_snapshot_bytes", expected.Runtime.MaxEvictedSnapshotBytes, actual.Runtime.MaxEvictedSnapshotBytes)
	check("runtime.fixed_models", expected.Runtime.FixedModels, actual.Runtime.FixedModels)
	check("runtime.hidden_learning", expected.Runtime.HiddenLearning, actual.Runtime.HiddenLearning)
	check("runtime.egress_allowed", expected.Runtime.EgressAllowed, actual.Runtime.EgressAllowed)

	check("model.id", expected.Model.ID, actual.Model.ID)
	check("model.version", expected.Model.Version, actual.Model.Version)
	check("model.hash", expected.Model.Hash, actual.Model.Hash)
	check("model.format", expected.Model.Format, actual.Model.Format)
	check("model.quantization", expected.Model.Quantization, actual.Model.Quantization)
	check("model.engine_build", expected.Model.EngineBuild, actual.Model.EngineBuild)
	check("model.profile", expected.Model.Profile, actual.Model.Profile)
	check("model.context_window", expected.Model.ContextWindow, actual.Model.ContextWindow)
	check("model.max_input_tokens", expected.Model.MaxInputTokens, actual.Model.MaxInputTokens)
	check("model.modalities", expected.Model.Modalities, actual.Model.Modalities)
	check("model.tokenizer", expected.Model.Tokenizer, actual.Model.Tokenizer)
	check("model.chat_template", expected.Model.ChatTemplate, actual.Model.ChatTemplate)
	check("model.license", expected.Model.License, actual.Model.License)
	check("model.provenance", expected.Model.Provenance, actual.Model.Provenance)
	check("model.artifacts", expected.Model.Artifacts, actual.Model.Artifacts)
	check("model.deprecation", expected.Model.Deprecation, actual.Model.Deprecation)
	check("model.determinism", expected.Model.Determinism, actual.Model.Determinism)
	check("model.capabilities", expected.Model.Capabilities, actual.Model.Capabilities)
	check("model.caches", expected.Model.Caches, actual.Model.Caches)
	check("model.resource_envelope", expected.Model.ResourceEnvelope, actual.Model.ResourceEnvelope)

	check("engine.name", expected.Engine.Name, actual.Engine.Name)
	check("engine.version", expected.Engine.Version, actual.Engine.Version)
	check("engine.build", expected.Engine.Build, actual.Engine.Build)
	check("engine.contract_version", expected.Engine.ContractVersion, actual.Engine.ContractVersion)

	if !devicesEqual(expected.Hardware.Devices, actual.Hardware.Devices) {
		diffs = append(diffs, "hardware.devices")
	}
	check("hardware.precision", expected.Hardware.Precision, actual.Hardware.Precision)
	check("hardware.assumptions", expected.Hardware.Assumptions, actual.Hardware.Assumptions)
	check("hardware.resource_envelope", expected.Hardware.ResourceEnvelope, actual.Hardware.ResourceEnvelope)

	if !samplingEqual(expected.Sampling, actual.Sampling) {
		diffs = append(diffs, "sampling")
	}
	check("context", expected.Context, actual.Context)
	check("kv", expected.KV, actual.KV)
	check("cache", expected.Cache, actual.Cache)
	check("speculative", expected.Speculative, actual.Speculative)
	check("fallbacks", expected.Fallbacks, actual.Fallbacks)
	check("limitations", expected.Limitations, actual.Limitations)

	slices.Sort(diffs)
	return AuditResult{Compatible: len(diffs) == 0, Differences: diffs}
}

// ApplyToGenerateRequest reconstructs sampling/cache settings onto a request
// for replay without changing model/session/input identity.
func (b Bundle) ApplyToGenerateRequest(request engine.GenerateRequest) (engine.GenerateRequest, error) {
	if err := b.Validate(); err != nil {
		return engine.GenerateRequest{}, err
	}
	request.Config = b.Sampling.GenerateConfig()
	promptCache := b.Cache.RequestPromptCache
	if promptCache == "" {
		promptCache = b.Runtime.PromptCacheMode
	}
	request.Cache.PromptCache = promptCache
	return request, nil
}

func devicesEqual(a, b []engine.DeviceInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Name != b[i].Name || a[i].Kind != b[i].Kind || !maps.Equal(a[i].Attributes, b[i].Attributes) {
			return false
		}
	}
	return true
}

func samplingEqual(a, b SamplingConfig) bool {
	if a.Temperature != b.Temperature || a.TopP != b.TopP || a.TopK != b.TopK || a.MaxTokens != b.MaxTokens || !slices.Equal(a.Stop, b.Stop) {
		return false
	}
	if (a.Seed == nil) != (b.Seed == nil) {
		return false
	}
	return a.Seed == nil || *a.Seed == *b.Seed
}

// SortFallbacks sorts fallback edges deterministically.
func SortFallbacks(fallbacks []Fallback) {
	slices.SortFunc(fallbacks, func(a, b Fallback) int {
		if c := cmp.Compare(a.From, b.From); c != 0 {
			return c
		}
		return cmp.Compare(a.To, b.To)
	})
}

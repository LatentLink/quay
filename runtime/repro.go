package runtime

import (
	"context"
	"fmt"
	"slices"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/loadharness"
	"github.com/LatentLink/quay/runtime/repro"
)

// Public facade aliases for reproducibility and load-harness types.
type (
	ReproBundle        = repro.Bundle
	ReproAuditResult   = repro.AuditResult
	LoadHarnessConfig  = loadharness.Config
	LoadHarnessReport  = loadharness.Report
	LoadHarnessSubject = loadharness.Subject
)

// UnmarshalReproBundle parses and validates a JSON reproducibility bundle.
func UnmarshalReproBundle(data []byte) (ReproBundle, error) {
	return repro.Unmarshal(data)
}

// CompareReproBundles audits expected against actual bundles.
func CompareReproBundles(expected, actual ReproBundle) ReproAuditResult {
	return repro.Compare(expected, actual)
}

// RunLoadHarness runs a deterministic local load scenario over this host.
func (h *Host) RunLoadHarness(ctx context.Context, cfg LoadHarnessConfig) (LoadHarnessReport, error) {
	return loadharness.Run(ctx, h, cfg)
}

// ReproBundle exports a local configuration/assumption reproducibility bundle
// for a loaded model handle. Per-request sampling/seed/cache are captured by
// ReproBundleForRequest.
func (h *Host) ReproBundle(ctx context.Context, handle engine.ModelHandle) (repro.Bundle, error) {
	return h.reproBundle(ctx, handle, nil)
}

// ReproBundleForRequest exports a reproducibility bundle including the given
// request's sampling/seed/cache settings for replay/audit.
func (h *Host) ReproBundleForRequest(ctx context.Context, request engine.GenerateRequest) (repro.Bundle, error) {
	if err := request.Validate(); err != nil {
		return repro.Bundle{}, err
	}
	return h.reproBundle(ctx, request.ModelHandle, &request)
}

func (h *Host) reproBundle(ctx context.Context, handle engine.ModelHandle, request *engine.GenerateRequest) (repro.Bundle, error) {
	if err := engine.ContextError(ctx, "repro_bundle"); err != nil {
		return repro.Bundle{}, err
	}
	id, entry, ok := h.lookupHandle(handle)
	if !ok {
		return repro.Bundle{}, engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "repro_bundle",
			fmt.Sprintf("model handle %q is not loaded", handle), engine.WithDetail("handle", string(handle)))
	}
	resourceReport, err := h.resourcesReport(ctx, handle, false)
	if err != nil {
		return repro.Bundle{}, err
	}
	effective := h.effective
	descriptor := cloneDescriptor(entry.descriptor)
	sampling := engine.GenerationConfig{}
	promptCache := effective.PromptCacheMode
	if request != nil {
		sampling = request.Config
		promptCache = effectivePromptCacheMode(effective.PromptCacheMode, request.Cache.PromptCache)
	}
	samplingConfig := repro.SamplingConfig{
		Temperature: sampling.Temperature,
		TopP:        sampling.TopP,
		TopK:        sampling.TopK,
		MaxTokens:   sampling.MaxTokens,
		Stop:        slices.Clone(sampling.Stop),
	}
	if sampling.Seed != nil {
		samplingConfig.Seed = new(*sampling.Seed)
	}
	fallbacks := make([]repro.Fallback, 0, len(effective.FallbackModels))
	for from, to := range effective.FallbackModels {
		fallbacks = append(fallbacks, repro.Fallback{From: from, To: to})
	}
	repro.SortFallbacks(fallbacks)
	draftArtifacts := make([]engine.ArtifactVariant, 0)
	for _, artifact := range descriptor.Artifacts {
		if artifact.Kind == "draft" {
			draftArtifacts = append(draftArtifacts, artifact)
		}
	}
	speculative := repro.SpeculativeConfig{
		Enabled:        false,
		DraftArtifacts: draftArtifacts,
		Notes:          "draft artifacts are recorded for reproducibility; speculative decoding execution is engine-internal and not claimed enabled by the runtime",
	}
	if len(draftArtifacts) > 0 {
		speculative.DraftModelID = engine.ModelID(draftArtifacts[0].ID)
	} else {
		speculative.Notes = "no draft/speculative artifact declared"
	}
	limitations := []string{}
	if metadata, err := h.GuaranteeMetadata(id); err == nil {
		limitations = slices.Clone(metadata.Limitations)
	}
	notes := []string{
		"local reproducibility metadata only; TA3 owns experiment reproducibility and ground truth",
		"no operational certification or DICE program-validation claim",
	}
	if descriptor.Determinism.NonDeterminismNotice != "" {
		notes = append(notes, descriptor.Determinism.NonDeterminismNotice)
	}
	if descriptor.Deprecation.Deprecated {
		notes = append(notes, "model is marked deprecated: "+descriptor.Deprecation.Message)
	}
	bundle := repro.Bundle{
		SchemaVersion: repro.SchemaVersion,
		CreatedAt:     h.now().UTC(),
		Runtime: repro.RuntimeConfig{
			Environment:               effective.Environment,
			RuntimeVersion:            effective.RuntimeVersion,
			TruncationPolicy:          effective.TruncationPolicy,
			TimebaseID:                effective.Timebase.ID,
			TimebaseMonotonic:         effective.Timebase.Monotonic,
			PromptCacheMode:           effective.PromptCacheMode,
			ParallelSlots:             effective.ParallelSlots,
			ContextWindowPerSlot:      effective.ContextWindowPerSlot,
			EffectiveContextTokens:    effective.EffectiveContextTokens,
			KVCheckpointPersistence:   effective.KVCheckpointPersistence,
			KVCheckpointRetention:     effective.KVCheckpointRetention,
			TelemetryRetention:        effective.TelemetryRetention,
			ContainmentMaxEvents:      effective.ContainmentMaxEvents,
			TrustMaxClockSkewNanos:    int64(effective.TrustMaxClockSkew),
			MaxSessions:               effective.MaxSessions,
			MaxSessionsPerScope:       effective.MaxSessionsPerScope,
			SessionIdleTTLNanos:       int64(effective.SessionIdleTTL),
			AdapterCancelTimeoutNanos: int64(effective.AdapterCancelTimeout),
			KVCheckpointMaxBytes:      effective.KVCheckpointMaxBytes,
			MaxContextBytes:           effective.MaxContextBytes,
			MaxArtifactBytes:          effective.MaxArtifactBytes,
			MaxConcurrentRequests:     effective.MaxConcurrentRequests,
			MaxQueuedRequests:         effective.MaxQueuedRequests,
			PerSessionMaxConcurrent:   effective.PerSessionMaxConcurrent,
			PerSessionMaxQueued:       effective.PerSessionMaxQueued,
			RecoveryBlastRadius:       string(effective.Recovery.BlastRadius),
			AutoRecoverOnFailure:      effective.Recovery.AutoRecoverOnFailure,
			RecoveryRecentWindowNanos: int64(effective.Recovery.RecentWindow),
			AutoRecoverCooldownNanos:  int64(effective.Recovery.AutoRecoverCooldown),
			FixedModels:               effective.FixedModels,
			HiddenLearning:            effective.HiddenLearning,
			EgressAllowed:             effective.EgressAllowed,
		},
		Model:  descriptor,
		Engine: entry.info,
		Hardware: repro.HardwareAssumptions{
			Devices:          slices.Clone(resourceReport.Devices),
			Precision:        descriptor.Determinism.Precision,
			Assumptions:      slices.Clone(descriptor.Determinism.Assumptions),
			ResourceEnvelope: slices.Clone(descriptor.ResourceEnvelope),
		},
		Sampling: samplingConfig,
		Context: repro.ContextConfig{
			ContextWindowPerSlot:   effective.ContextWindowPerSlot,
			EffectiveContextTokens: effective.EffectiveContextTokens,
			TruncationPolicy:       effective.TruncationPolicy,
			PromptCacheMode:        effective.PromptCacheMode,
		},
		KV: repro.KVConfig{
			Persistence: effective.KVCheckpointPersistence,
			Retention:   effective.KVCheckpointRetention,
			Cache:       descriptor.Caches,
		},
		Cache: repro.CacheConfig{
			Declaration:        descriptor.Caches,
			RuntimePromptCache: effective.PromptCacheMode,
			RequestPromptCache: promptCache,
		},
		Speculative: speculative,
		Fallbacks:   fallbacks,
		Limitations: limitations,
		Notes:       notes,
	}
	bundle = h.redactReproBundle(bundle)
	if err := bundle.Validate(); err != nil {
		return repro.Bundle{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "repro_bundle", err.Error(), engine.WithCause(err))
	}
	return bundle, nil
}

func (h *Host) redactReproBundle(bundle repro.Bundle) repro.Bundle {
	bundle.Engine.Name = h.redactString(bundle.Engine.Name)
	bundle.Engine.Version = h.redactString(bundle.Engine.Version)
	bundle.Engine.Build = h.redactString(bundle.Engine.Build)
	model := bundle.Model
	model.ID = engine.ModelID(h.redactString(string(model.ID)))
	model.Version = h.redactString(model.Version)
	model.Hash = h.redactString(model.Hash)
	model.Format = h.redactString(model.Format)
	model.Quantization = h.redactString(model.Quantization)
	model.Tokenizer.Name = h.redactString(model.Tokenizer.Name)
	model.Tokenizer.Version = h.redactString(model.Tokenizer.Version)
	model.ChatTemplate.Name = h.redactString(model.ChatTemplate.Name)
	model.ChatTemplate.Version = h.redactString(model.ChatTemplate.Version)
	model.ChatTemplate.Format = h.redactString(model.ChatTemplate.Format)
	model.EngineBuild = h.redactString(model.EngineBuild)
	model.License.SPDX = h.redactString(model.License.SPDX)
	model.License.Name = h.redactString(model.License.Name)
	model.License.URL = h.redactString(model.License.URL)
	model.Provenance = h.redactProvenance(model.Provenance)
	model.Deprecation.Message = h.redactString(model.Deprecation.Message)
	model.Deprecation.Replacement = h.redactString(model.Deprecation.Replacement)
	model.Determinism.Precision = h.redactString(model.Determinism.Precision)
	model.Determinism.NonDeterminismNotice = h.redactString(model.Determinism.NonDeterminismNotice)
	model.Determinism.Assumptions = cloneRedactedStrings(h, model.Determinism.Assumptions)
	model.Caches.Notes = h.redactString(model.Caches.Notes)
	for i := range model.Capabilities {
		model.Capabilities[i].Name = h.redactString(model.Capabilities[i].Name)
		model.Capabilities[i].Reason = h.redactString(model.Capabilities[i].Reason)
	}
	model.Artifacts = slices.Clone(model.Artifacts)
	for i := range model.Artifacts {
		artifact := &model.Artifacts[i]
		artifact.ID = h.redactString(artifact.ID)
		artifact.Kind = h.redactString(artifact.Kind)
		artifact.Platform = h.redactString(artifact.Platform)
		artifact.Format = h.redactString(artifact.Format)
		artifact.Quantization = h.redactString(artifact.Quantization)
		artifact.Digest = h.redactString(artifact.Digest)
		artifact.Location = h.redactString(artifact.Location)
	}
	for i := range model.ResourceEnvelope {
		model.ResourceEnvelope[i].Unit = h.redactString(model.ResourceEnvelope[i].Unit)
	}
	bundle.Model = model
	bundle.Hardware.Devices = slices.Clone(bundle.Hardware.Devices)
	for i := range bundle.Hardware.Devices {
		device := &bundle.Hardware.Devices[i]
		device.ID = h.redactString(device.ID)
		device.Name = h.redactString(device.Name)
		device.Kind = h.redactString(device.Kind)
		if device.Attributes != nil {
			attributes := make(map[string]string, len(device.Attributes))
			for key, value := range device.Attributes {
				attributes[h.redactString(key)] = h.redactString(value)
			}
			device.Attributes = attributes
		}
	}
	bundle.Hardware.Precision = h.redactString(bundle.Hardware.Precision)
	bundle.Hardware.Assumptions = cloneRedactedStrings(h, bundle.Hardware.Assumptions)
	for i := range bundle.Hardware.ResourceEnvelope {
		bundle.Hardware.ResourceEnvelope[i].Unit = h.redactString(bundle.Hardware.ResourceEnvelope[i].Unit)
	}
	bundle.Sampling.Stop = cloneRedactedStrings(h, bundle.Sampling.Stop)
	bundle.Runtime.Environment = h.redactString(bundle.Runtime.Environment)
	bundle.Runtime.RuntimeVersion = h.redactString(bundle.Runtime.RuntimeVersion)
	bundle.Runtime.TruncationPolicy = h.redactString(bundle.Runtime.TruncationPolicy)
	bundle.Runtime.TimebaseID = h.redactString(bundle.Runtime.TimebaseID)
	bundle.Runtime.KVCheckpointPersistence = h.redactString(bundle.Runtime.KVCheckpointPersistence)
	bundle.Runtime.RecoveryBlastRadius = h.redactString(bundle.Runtime.RecoveryBlastRadius)
	bundle.Context.TruncationPolicy = h.redactString(bundle.Context.TruncationPolicy)
	bundle.KV.Persistence = h.redactString(bundle.KV.Persistence)
	bundle.KV.Cache.Notes = h.redactString(bundle.KV.Cache.Notes)
	bundle.Cache.Declaration.Notes = h.redactString(bundle.Cache.Declaration.Notes)
	bundle.Speculative.DraftModelID = engine.ModelID(h.redactString(string(bundle.Speculative.DraftModelID)))
	bundle.Speculative.Notes = h.redactString(bundle.Speculative.Notes)
	bundle.Speculative.DraftArtifacts = slices.Clone(bundle.Speculative.DraftArtifacts)
	for i := range bundle.Speculative.DraftArtifacts {
		artifact := &bundle.Speculative.DraftArtifacts[i]
		artifact.ID = h.redactString(artifact.ID)
		artifact.Digest = h.redactString(artifact.Digest)
		artifact.Location = h.redactString(artifact.Location)
	}
	bundle.Fallbacks = slices.Clone(bundle.Fallbacks)
	for i := range bundle.Fallbacks {
		bundle.Fallbacks[i].From = engine.ModelID(h.redactString(string(bundle.Fallbacks[i].From)))
		bundle.Fallbacks[i].To = engine.ModelID(h.redactString(string(bundle.Fallbacks[i].To)))
	}
	bundle.Limitations = cloneRedactedStrings(h, bundle.Limitations)
	bundle.Notes = cloneRedactedStrings(h, bundle.Notes)
	return bundle
}

func cloneRedactedStrings(h *Host, values []string) []string {
	if values == nil {
		return nil
	}
	cloned := slices.Clone(values)
	for i := range cloned {
		cloned[i] = h.redactString(cloned[i])
	}
	return cloned
}

// VerifyReproBundle audits a previously exported bundle against the current
// runtime/model/engine/hardware assumptions without mutating state.
func (h *Host) VerifyReproBundle(ctx context.Context, handle engine.ModelHandle, expected repro.Bundle) (repro.AuditResult, error) {
	if err := engine.ContextError(ctx, "verify_repro_bundle"); err != nil {
		return repro.AuditResult{}, err
	}
	if err := expected.Validate(); err != nil {
		return repro.AuditResult{}, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "verify_repro_bundle", err.Error(), engine.WithCause(err))
	}
	current, err := h.ReproBundle(ctx, handle)
	if err != nil {
		return repro.AuditResult{}, err
	}
	return repro.Compare(expected, current), nil
}

func effectivePromptCacheMode(runtimeMode, requested engine.PromptCacheMode) engine.PromptCacheMode {
	mode := requested.Normalized()
	if mode != engine.PromptCacheDefault {
		return mode
	}
	if runtimeMode == "" {
		return engine.PromptCacheDefault
	}
	return runtimeMode
}

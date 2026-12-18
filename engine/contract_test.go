package engine_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
)

func TestModelDescriptorValidation(t *testing.T) {
	valid := validDescriptor()
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid descriptor rejected: %v", err)
	}

	closed := validDescriptor()
	closed.Profile = engine.ProfileClosedShallow
	closed.Capabilities = []engine.Capability{
		{Name: "generation", Kind: engine.CapabilityGeneration, Declared: engine.AvailabilityAvailable},
		{Name: "logits", Kind: engine.CapabilityLogits, HookKind: engine.DeepHookLogits, Declared: engine.AvailabilityUnavailable, Reason: "closed profile"},
	}
	if err := closed.Validate(); err != nil {
		t.Fatalf("closed descriptor with unavailable deep capability rejected: %v", err)
	}

	closed.Profile = engine.ProfileClosedShallow
	closed.Capabilities = []engine.Capability{
		{Name: "generation", Kind: engine.CapabilityGeneration, Declared: engine.AvailabilityAvailable},
		{Name: "logits", Kind: engine.CapabilityLogits, HookKind: engine.DeepHookLogits, Declared: engine.AvailabilityAvailable},
	}
	if err := closed.Validate(); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("closed descriptor with available deep capability error = %v, want invalid request", err)
	}

	tests := []struct {
		name   string
		mutate func(*engine.ModelDescriptor)
	}{
		{name: "missing id", mutate: func(d *engine.ModelDescriptor) { d.ID = "" }},
		{name: "missing hash", mutate: func(d *engine.ModelDescriptor) { d.Hash = "" }},
		{name: "invalid profile", mutate: func(d *engine.ModelDescriptor) { d.Profile = "unknown" }},
		{name: "negative context window", mutate: func(d *engine.ModelDescriptor) { d.ContextWindow = -1 }},
		{name: "empty modalities", mutate: func(d *engine.ModelDescriptor) { d.Modalities = nil }},
		{name: "duplicate modalities", mutate: func(d *engine.ModelDescriptor) {
			d.Modalities = []engine.Modality{engine.ModalityText, engine.ModalityText}
		}},
		{name: "empty capabilities", mutate: func(d *engine.ModelDescriptor) { d.Capabilities = nil }},
		{name: "duplicate capability", mutate: func(d *engine.ModelDescriptor) {
			d.Capabilities = append(d.Capabilities, d.Capabilities[0])
		}},
		{name: "invalid cache scope", mutate: func(d *engine.ModelDescriptor) { d.Caches.PromptPrefix = "unscoped" }},
		{name: "enabled cache not disposable", mutate: func(d *engine.ModelDescriptor) { d.Caches.Disposable = false }},
		{name: "negative resource limit", mutate: func(d *engine.ModelDescriptor) {
			d.ResourceEnvelope = []engine.ResourceBudget{{Kind: engine.ResourceMemory, Unit: "bytes", Limit: -1}}
		}},
		{name: "invalid artifact", mutate: func(d *engine.ModelDescriptor) {
			d.Artifacts = []engine.ArtifactVariant{{ID: "variant", Kind: "model", Platform: "linux", Format: "gguf"}}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			descriptor := validDescriptor()
			tc.mutate(&descriptor)
			if err := descriptor.Validate(); err == nil {
				t.Fatal("Validate() returned nil, want error")
			}
		})
	}
}

func TestRequestAndResultValidation(t *testing.T) {
	request := validGenerateRequest()
	if err := request.Validate(); err != nil {
		t.Fatalf("valid generate request rejected: %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*engine.GenerateRequest)
	}{
		{name: "missing request id", mutate: func(r *engine.GenerateRequest) { r.RequestID = "" }},
		{name: "missing model handle", mutate: func(r *engine.GenerateRequest) { r.ModelHandle = "" }},
		{name: "missing session id", mutate: func(r *engine.GenerateRequest) { r.Session.SessionID = "" }},
		{name: "empty input", mutate: func(r *engine.GenerateRequest) { r.Input = engine.Input{} }},
		{name: "text part missing text", mutate: func(r *engine.GenerateRequest) {
			r.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText}}}
		}},
		{name: "invalid top p", mutate: func(r *engine.GenerateRequest) { r.Config.TopP = 1.1 }},
		{name: "negative max tokens", mutate: func(r *engine.GenerateRequest) { r.Config.MaxTokens = -1 }},
		{name: "invalid cache mode", mutate: func(r *engine.GenerateRequest) { r.Cache.PromptCache = "global" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := request
			tc.mutate(&req)
			if err := req.Validate(); err == nil {
				t.Fatal("Validate() returned nil, want error")
			}
		})
	}

	if err := (engine.Usage{InputTokens: 2, OutputTokens: 3, TotalTokens: 6}).Validate(); err == nil {
		t.Fatal("invalid usage total accepted")
	}
	if err := (engine.ResourceUsage{Kind: engine.ResourceVRAM, Unit: "mib", Used: -1}).Validate(); err == nil {
		t.Fatal("negative resource usage accepted")
	}
	if err := (engine.ResourceReport{ObservedAt: time.Unix(1, 0).UTC(), Usage: []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 1}}}).Validate(); err != nil {
		t.Fatalf("valid resource report rejected: %v", err)
	}
}

func TestProbeValidation(t *testing.T) {
	now := time.Unix(1, 0).UTC()
	valid := engine.ProbeResult{
		Name:        "streaming",
		Kind:        engine.CapabilityStreaming,
		Declared:    engine.AvailabilityAvailable,
		Effective:   engine.AvailabilityAvailable,
		Evidence:    "mock live probe",
		CheckedAt:   now,
		Environment: "test",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid probe rejected: %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*engine.ProbeResult)
	}{
		{name: "unavailable without reason", mutate: func(r *engine.ProbeResult) { r.Effective = engine.AvailabilityUnavailable }},
		{name: "inferred without evidence", mutate: func(r *engine.ProbeResult) { r.Inferred = true; r.Evidence = "" }},
		{name: "empty environment", mutate: func(r *engine.ProbeResult) { r.Environment = "" }},
		{name: "zero checked at", mutate: func(r *engine.ProbeResult) { r.CheckedAt = time.Time{} }},
		{name: "deep hook mismatch", mutate: func(r *engine.ProbeResult) {
			r.Kind = engine.CapabilityLogits
			r.HookKind = engine.DeepHookActivations
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			probe := valid
			tc.mutate(&probe)
			if err := probe.Validate(); err == nil {
				t.Fatal("Validate() returned nil, want error")
			}
		})
	}
}

func TestDeepHookScaffoldValidation(t *testing.T) {
	metadata := engine.DeepHookMetadata{
		Shape:     []int{1},
		Positions: []int{0},
		VocabSize: 32,
		DType:     "float32",
		Units:     "log_probability",
		Scale:     "normalized",
		SessionID: "session-1",
	}
	result := engine.DeepHookResult{
		Kind:     engine.DeepHookLogits,
		Metadata: metadata,
		Values:   []float64{-0.5},
	}
	if err := result.Validate(); err != nil {
		t.Fatalf("valid deep hook result rejected: %v", err)
	}
	badUnits := metadata
	badUnits.Units = ""
	if err := (engine.DeepHookResult{Kind: engine.DeepHookLogits, Metadata: badUnits, Values: []float64{-0.5}}).Validate(); err == nil {
		t.Fatal("deep hook result without units accepted")
	}
	if err := (engine.DeepHookResult{Kind: engine.DeepHookLogits, Metadata: metadata, Values: []float64{-0.5, -0.2}}).Validate(); err == nil {
		t.Fatal("deep hook result with mismatched shape accepted")
	}
	request := engine.DeepHookRequest{
		ModelHandle: "handle",
		Session:     engine.SessionContext{SessionID: "session-1", TurnID: "turn-1"},
		Kind:        engine.DeepHookLogits,
	}
	if err := request.Validate(); err != nil {
		t.Fatalf("valid deep hook request rejected: %v", err)
	}
	restore := request
	restore.Kind = engine.DeepHookKVState
	restore.Operation = engine.DeepHookRestore
	if err := restore.Validate(); err == nil {
		t.Fatal("restore without input values accepted")
	}
	restore.InputValues = []float64{0.1, 0.2}
	if err := restore.Validate(); err != nil {
		t.Fatalf("valid restore request rejected: %v", err)
	}
	inspectValues := request
	inspectValues.InputValues = []float64{0.1}
	if err := inspectValues.Validate(); err == nil {
		t.Fatal("inspect with input values accepted")
	}
	contradictory := metadata
	contradictory.Units = "probability"
	contradictory.Scale = "log_probability"
	if err := (engine.DeepHookResult{Kind: engine.DeepHookLogits, Metadata: contradictory, Values: []float64{0.5}}).Validate(); err == nil {
		t.Fatal("contradictory units/scale accepted")
	}
	badProbability := metadata
	badProbability.Units = "probability"
	badProbability.Scale = "normalized"
	if err := (engine.DeepHookResult{Kind: engine.DeepHookLogits, Metadata: badProbability, Values: []float64{1.5}}).Validate(); err == nil {
		t.Fatal("probability outside [0,1] accepted")
	}
	badLogprob := metadata
	badLogprob.Units = "log_probability"
	badLogprob.Scale = "normalized"
	if err := (engine.DeepHookResult{Kind: engine.DeepHookLogits, Metadata: badLogprob, Values: []float64{0.5}}).Validate(); err == nil {
		t.Fatal("positive log-probability accepted")
	}
	badDType := metadata
	badDType.DType = "unknown-dtype"
	if err := (engine.DeepHookResult{Kind: engine.DeepHookLogits, Metadata: badDType, Values: []float64{-0.5}}).Validate(); err == nil {
		t.Fatal("unknown dtype accepted")
	}
	applyRequest := request
	applyRequest.Kind = engine.DeepHookSteering
	applyRequest.Operation = engine.DeepHookApply
	if err := applyRequest.Validate(); err == nil {
		t.Fatal("steering apply without strength accepted")
	}
	applyRequest.Strength = new(0.5)
	if err := applyRequest.Validate(); err != nil {
		t.Fatalf("valid steering apply request rejected: %v", err)
	}
	strengthOnInspect := request
	strengthOnInspect.Strength = new(0.5)
	if err := strengthOnInspect.Validate(); err == nil {
		t.Fatal("strength on inspect accepted")
	}
	embeddingRequest := request
	embeddingRequest.Kind = engine.DeepHookEmbeddings
	if err := embeddingRequest.Validate(); err != nil {
		t.Fatalf("embeddings deep hook request rejected: %v", err)
	}
	if engine.DeepHookEmbeddings.CapabilityKind() != engine.CapabilityEmbeddings ||
		engine.DeepHookMultimodal.CapabilityKind() != engine.CapabilityMultimodal {
		t.Fatal("new deep hook capability mapping is wrong")
	}
}

func TestErrorMappingAndValidation(t *testing.T) {
	base := engine.NewError(engine.ErrCapacity, engine.CodeCapacity, "generate", "capacity exceeded",
		engine.WithRetryable(true), engine.WithEstimated(false), engine.WithDetail("model", "m1"))
	if err := base.Validate(); err != nil {
		t.Fatalf("valid error rejected: %v", err)
	}
	if !base.Retryable || base.Details["model"] != "m1" {
		t.Fatalf("error options not applied: %+v", base)
	}
	wrapped := errors.Join(errors.New("outer"), base)
	extracted, ok := engine.AsError(wrapped)
	if !ok || extracted != base {
		t.Fatalf("AsError() = %+v, %v, want base error", extracted, ok)
	}
	if got := engine.MapError("load", context.Canceled); got.Kind != engine.ErrCanceled || !errors.Is(got, context.Canceled) {
		t.Fatalf("MapError(canceled) = %+v, want canceled cause", got)
	}
	if got := engine.MapError("load", context.DeadlineExceeded); got.Kind != engine.ErrTimeout {
		t.Fatalf("MapError(deadline) = %+v, want timeout", got)
	}
	if got := engine.MapError("load", errors.New("vendor failure")); got.Kind != engine.ErrInternal {
		t.Fatalf("MapError(unknown) = %+v, want internal", got)
	}
	deep := engine.NewDeepHookUnavailableError("deep_hook", "closed profile")
	if !engine.IsDeepHookUnavailable(deep) {
		t.Fatalf("IsDeepHookUnavailable(%v) = false", deep)
	}
	if err := (&engine.Error{Kind: engine.ErrInternal, Op: "op", Message: "message"}).Validate(); err != nil {
		t.Fatalf("valid minimal error rejected: %v", err)
	}
	if err := (&engine.Error{Kind: "unknown", Op: "op", Message: "message"}).Validate(); err == nil {
		t.Fatal("unknown error kind accepted")
	}
	if engine.ContextError(context.Background(), "op") != nil {
		t.Fatal("ContextError on live context returned error")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := engine.ContextError(ctx, "op"); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("ContextError(canceled) = %v, want canceled", err)
	}
}

func TestContractVersionCompatibility(t *testing.T) {
	if !engine.ContractVersionCompatible(engine.ContractVersion) {
		t.Fatal("current contract version reported incompatible")
	}
	if engine.ContractVersionCompatible("v-next") {
		t.Fatal("unknown contract version accepted")
	}
}

func validDescriptor() engine.ModelDescriptor {
	return engine.ModelDescriptor{
		ID:             "mock-model",
		Version:        "1.0.0",
		Hash:           "sha256:abc",
		Format:         "mock",
		Profile:        engine.ProfileOpenDeep,
		Tokenizer:      engine.TokenizerInfo{Name: "mock-tokenizer", Version: "1", VocabSize: 32},
		ChatTemplate:   engine.ChatTemplateInfo{Name: "mock-template", Version: "1", Format: "mock"},
		ContextWindow:  4096,
		MaxInputTokens: 4096,
		Modalities:     []engine.Modality{engine.ModalityText},
		Capabilities: []engine.Capability{
			{Name: "generation", Kind: engine.CapabilityGeneration, Declared: engine.AvailabilityAvailable},
			{Name: "streaming", Kind: engine.CapabilityStreaming, Declared: engine.AvailabilityAvailable},
			{Name: "logits", Kind: engine.CapabilityLogits, HookKind: engine.DeepHookLogits, Declared: engine.AvailabilityAvailable},
		},
		Caches: engine.CacheDeclaration{
			PromptPrefix:        engine.CacheScopeSession,
			KVCache:             engine.CacheScopeSession,
			OnDiskKVCheckpoints: engine.CacheScopeSession,
			GrammarSchema:       engine.CacheScopeSessionIndependent,
			Disposable:          true,
			Quarantinable:       true,
		},
		ResourceEnvelope: []engine.ResourceBudget{{Kind: engine.ResourceMemory, Unit: "bytes", Limit: 1024, Priority: 1}},
		License:          engine.LicenseInfo{SPDX: "MIT", Name: "MIT"},
		Provenance:       engine.Provenance{Source: "test"},
		Artifacts:        []engine.ArtifactVariant{{ID: "mock-linux", Kind: "model", Platform: "linux", Format: "mock", Digest: "sha256:abc"}},
		Determinism:      engine.DeterminismInfo{Reproducible: true, SeedSupported: true, Precision: "float32"},
	}
}

func validGenerateRequest() engine.GenerateRequest {
	return engine.GenerateRequest{
		RequestID:   "req-1",
		ModelHandle: "mock:handle",
		Session: engine.SessionContext{
			SessionID:   "session-1",
			TurnID:      "turn-1",
			ContextRefs: []engine.ContextRef{"ctx-1"},
		},
		Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello world"}}},
		Config: engine.GenerationConfig{
			Temperature: 0.2,
			TopP:        0.9,
			TopK:        8,
			MaxTokens:   16,
			Stop:        []string{"STOP"},
			Seed:        new(int64(7)),
		},
		Cache: engine.CacheRequest{PromptCache: engine.PromptCacheSession},
	}
}

func TestErrorTypedNilAndContextCause(t *testing.T) {
	var typedNil error = (*engine.Error)(nil)
	if _, ok := engine.AsError(typedNil); ok {
		t.Fatal("AsError accepted typed nil error")
	}
	if engine.HasCode(typedNil, engine.CodeInternal) {
		t.Fatal("HasCode accepted typed nil error")
	}
	ctx, cancel := context.WithCancelCause(t.Context())
	cause := errors.New("policy stop")
	cancel(cause)
	mapped := engine.ContextError(ctx, "op")
	if mapped.Kind != engine.ErrCanceled {
		t.Fatalf("ContextError() kind = %q, want canceled", mapped.Kind)
	}
	if !errors.Is(mapped, context.Canceled) || !errors.Is(mapped, cause) {
		t.Fatalf("ContextError() = %v, want both context.Canceled and custom cause", mapped)
	}
	if err := (engine.CacheReport{PromptCacheScope: engine.CacheScopeDisabled, PromptCacheHit: true}).Validate(); err == nil {
		t.Fatal("disabled cache report with hit accepted")
	}
}

func TestCacheReportReceiptAndUnknownResourceValidation(t *testing.T) {
	if err := (engine.CacheReport{
		PromptCacheScope: engine.CacheScopeSession, PromptCacheEnforced: true,
	}).Validate(); err == nil {
		t.Fatal("enforced cache without partition accepted")
	}
	if err := (engine.CacheReport{
		PromptCacheScope: engine.CacheScopeSession, PromptCacheHit: true,
	}).Validate(); err == nil {
		t.Fatal("unproven cache with hit accepted")
	}
	if err := (engine.CacheReport{
		PromptCacheScope: engine.CacheScopeSession, PromptCacheReason: "receipt missing",
	}).Validate(); err != nil {
		t.Fatalf("honest unenforced cache rejected: %v", err)
	}
	if err := (engine.CacheReport{
		PromptCacheScope: engine.CacheScopeSession, PromptCacheEnforced: true, PromptCachePartition: "partition-a",
	}).Validate(); err != nil {
		t.Fatalf("enforced cache receipt rejected: %v", err)
	}
	if err := (engine.CacheReport{
		PromptCacheScope: engine.CacheScopeDisabled, PromptCacheEnforced: true,
	}).Validate(); err == nil {
		t.Fatal("disabled enforced cache accepted")
	}
	if err := (engine.ResourceUsage{
		Kind: engine.ResourceMemory, Unit: "bytes", Used: 1, Unknown: true,
	}).Validate(); err == nil {
		t.Fatal("unknown resource usage with fabricated value accepted")
	}
	if err := (engine.ResourceUsage{
		Kind: engine.ResourceMemory, Unit: "bytes", Used: 0, Unknown: true,
	}).Validate(); err != nil {
		t.Fatalf("unknown resource usage rejected: %v", err)
	}
}

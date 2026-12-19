package linkport_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/linkport/contract"
	linkporttestkit "github.com/LatentLink/linkport/testkit"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	binding "github.com/LatentLink/quay/adapters/driving/linkport"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
)

var fixedTime = time.Unix(1700000000, 0).UTC()

func fixedNow() time.Time { return fixedTime }

func newHost(t *testing.T, adapter engine.Engine, descriptor engine.ModelDescriptor) (*runtime.Host, engine.ModelHandle) {
	t.Helper()
	host, err := runtime.NewHost(runtime.WithConfig(runtime.Config{
		Environment:          "test-env",
		RuntimeVersion:       "test-1",
		ParallelSlots:        1,
		ContextWindowPerSlot: 4096,
		TruncationPolicy:     "prefix_keep",
		PromptCacheMode:      engine.PromptCacheSession,
		TrustSignalVerifier:  func(runtime.TrustSignal) error { return nil },
	}))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	return host, loaded.Handle
}

func newMockBinding(t *testing.T, profile engine.AccessProfile, configure func(*binding.Config)) (*binding.Adapter, *mock.Engine, engine.ModelDescriptor) {
	t.Helper()
	adapter := mock.New(mock.WithProfile(profile), mock.WithClock(fixedNow), mock.WithEnvironment("test-env"))
	descriptor := adapter.Descriptor()
	host, handle := newHost(t, adapter, descriptor)
	config := binding.Config{
		Host:         host,
		Model:        descriptor.ID,
		Handle:       handle,
		Now:          fixedNow,
		Source:       "quay-test",
		Version:      "test-1",
		SessionScope: "quay-test-scope",
	}
	if configure != nil {
		configure(&config)
	}
	bound, err := binding.New(config)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	return bound, adapter, descriptor
}

func requireStructured(t *testing.T, err error, category, code string) *contract.StructuredError {
	t.Helper()
	if err == nil {
		t.Fatal("expected structured error, got nil")
	}
	structured, ok := errors.AsType[*contract.StructuredError](err)
	if !ok || structured == nil {
		t.Fatalf("error %T is not *contract.StructuredError: %v", err, err)
	}
	if err := contract.ValidateErrorEnvelope(structured.Envelope); err != nil {
		t.Fatalf("invalid structured error envelope: %v (%+v)", err, structured.Envelope)
	}
	if structured.Envelope.Category != category {
		t.Fatalf("category = %q, want %q (envelope=%+v)", structured.Envelope.Category, category, structured.Envelope)
	}
	if code != "" && structured.Envelope.Code != code {
		t.Fatalf("code = %q, want %q", structured.Envelope.Code, code)
	}
	return structured
}

func TestNewValidation(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := adapter.Descriptor()
	host, handle := newHost(t, adapter, descriptor)
	valid := binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"}
	if _, err := binding.New(valid); err != nil {
		t.Fatalf("New(valid) = %v", err)
	}
	closed := mock.New(mock.WithProfile(engine.ProfileClosedShallow), mock.WithClock(fixedNow))
	closedDescriptor := closed.Descriptor()
	if err := host.RegisterModel(t.Context(), closed, closedDescriptor); err != nil {
		t.Fatalf("RegisterModel(closed) = %v", err)
	}
	closedLoaded, err := host.LoadModel(t.Context(), closedDescriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel(closed) = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), closedLoaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(closed) = %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*binding.Config)
	}{
		{name: "nil host", mutate: func(c *binding.Config) { c.Host = nil }},
		{name: "missing scope", mutate: func(c *binding.Config) { c.SessionScope = "" }},
		{name: "missing model", mutate: func(c *binding.Config) { c.Model = "" }},
		{name: "missing handle", mutate: func(c *binding.Config) { c.Handle = "" }},
		{name: "unregistered model", mutate: func(c *binding.Config) { c.Model = "missing" }},
		{name: "unknown handle", mutate: func(c *binding.Config) { c.Handle = "missing-handle" }},
		{name: "mismatched handle", mutate: func(c *binding.Config) { c.Handle = closedLoaded.Handle }},
		{name: "invalid generation", mutate: func(c *binding.Config) { c.Generation.Temperature = -1 }},
		{name: "invalid cache", mutate: func(c *binding.Config) { c.Cache.PromptCache = "bad" }},
		{name: "invalid trust", mutate: func(c *binding.Config) {
			c.Trust = binding.TrustConfig{CredentialStatus: contract.CredentialStatusRevoked}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			config := valid
			tc.mutate(&config)
			if _, err := binding.New(config); err == nil {
				t.Fatal("New() returned nil error, want error")
			}
		})
	}
}

func TestInteractAndStructuredErrors(t *testing.T) {
	bound, _, _ := newMockBinding(t, engine.ProfileOpenDeep, nil)
	request := linkporttestkit.NewInteractionRequest("hello")
	request.SessionID = "session-1"
	request.ContextRefs = []string{"ctx-1"}
	result, err := bound.Interact(t.Context(), request)
	if err != nil {
		t.Fatalf("Interact() = %v", err)
	}
	if !strings.Contains(result.Output, "hello") {
		t.Fatalf("Output = %q", result.Output)
	}
	if result.Provenance.Source != "quay-test" || result.Provenance.Version != "test-1" {
		t.Fatalf("Provenance = %+v", result.Provenance)
	}

	_, err = bound.Interact(t.Context(), contract.InteractionRequest{SessionID: "session-1", Input: "  "})
	requireStructured(t, err, contract.ErrorCategoryMalformedInput, "MALFORMED_INPUT")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = bound.Interact(ctx, contract.InteractionRequest{SessionID: "session-1", Input: "canceled"})
	structured := requireStructured(t, err, contract.ErrorCategoryTimeout, "")
	if structured.Envelope.Retryable {
		t.Fatal("canceled interaction marked retryable")
	}

	mockEngine := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := mockEngine.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedNow,
		GenerateFn: func(context.Context, engine.GenerateRequest) (engine.GenerationResult, error) {
			return engine.GenerationResult{}, engine.NewError(engine.ErrOOM, engine.CodeOOM, "generate", "out of memory", engine.WithRetryable(true))
		},
	}
	host, handle := newHost(t, scripted, descriptor)
	bound, err = binding.New(binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"})
	if err != nil {
		t.Fatalf("New(scripted) = %v", err)
	}
	_, err = bound.Interact(t.Context(), contract.InteractionRequest{SessionID: "session-1", Input: "oom"})
	structured = requireStructured(t, err, contract.ErrorCategoryDegraded, engine.CodeOOM)
	if !structured.Envelope.Retryable {
		t.Fatal("retryable OOM not marked retryable")
	}
}

func TestMemoryStoreMappingAndSessionIsolation(t *testing.T) {
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := adapter.Descriptor()
	host, handle := newHost(t, adapter, descriptor)
	boundA, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test",
		SessionScope: "agent-a", MemorySessionID: "session-memory",
	})
	if err != nil {
		t.Fatalf("New(a) = %v", err)
	}
	boundB, err := binding.New(binding.Config{
		Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, Source: "quay-test",
		SessionScope: "agent-b", MemorySessionID: "session-memory",
	})
	if err != nil {
		t.Fatalf("New(b) = %v", err)
	}
	confidence := 0.7
	stored, err := boundA.Write(t.Context(), contract.MemoryEntry{
		Key: "goal", Value: "survey",
		Provenance: contract.Provenance{Source: "caller", Version: "1", ContextRef: "ctx-1", Confidence: &confidence},
	})
	if err != nil {
		t.Fatalf("Write() = %v", err)
	}
	if stored.Version != "1" || stored.Provenance.ContextRef != "ctx-1" || stored.Provenance.Confidence == nil || *stored.Provenance.Confidence != confidence {
		t.Fatalf("Write() stored = %+v", stored)
	}
	read, err := boundA.Read(t.Context(), "goal")
	if err != nil || read.Value != "survey" || read.Version != "1" {
		t.Fatalf("Read() = %+v, %v", read, err)
	}
	_, err = boundB.Read(t.Context(), "goal")
	structured := requireStructured(t, err, contract.ErrorCategoryBackendError, engine.CodeNotFound)
	if structured.Envelope.Code != engine.CodeNotFound {
		t.Fatalf("isolated read code = %q", structured.Envelope.Code)
	}
	if err := boundA.Invalidate(t.Context(), "goal"); err != nil {
		t.Fatalf("Invalidate() = %v", err)
	}
	if _, err := boundA.Read(t.Context(), "goal"); !errors.As(err, new(*contract.StructuredError)) {
		t.Fatalf("Read(invalidated) = %v, want structured not found", err)
	}
}

func TestEngineErrorMappingTable(t *testing.T) {
	baseAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := baseAdapter.Descriptor()
	tests := []struct {
		name      string
		err       error
		category  string
		retryable bool
	}{
		{name: "invalid request", err: engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "generate", "bad request"), category: contract.ErrorCategoryMalformedInput},
		{name: "unsupported", err: engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "generate", "unsupported"), category: contract.ErrorCategoryNotSupported},
		{name: "already exists", err: engine.NewError(engine.ErrAlreadyExists, engine.CodeAlreadyExists, "generate", "exists"), category: contract.ErrorCategoryNotSupported},
		{name: "unavailable retryable", err: engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "generate", "warming", engine.WithRetryable(true)), category: contract.ErrorCategoryBackendError, retryable: true},
		{name: "not found", err: engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "generate", "missing"), category: contract.ErrorCategoryBackendError},
		{name: "timeout deadline", err: engine.NewError(engine.ErrTimeout, engine.CodeTimeout, "generate", "deadline", engine.WithCause(context.DeadlineExceeded)), category: contract.ErrorCategoryTimeout, retryable: true},
		{name: "canceled", err: engine.NewError(engine.ErrCanceled, engine.CodeCanceled, "generate", "canceled"), category: contract.ErrorCategoryTimeout},
		{name: "capacity", err: engine.NewError(engine.ErrCapacity, engine.CodeCapacity, "generate", "full", engine.WithRetryable(true)), category: contract.ErrorCategoryDegraded, retryable: true},
		{name: "oom", err: engine.NewError(engine.ErrOOM, engine.CodeOOM, "generate", "oom", engine.WithRetryable(true)), category: contract.ErrorCategoryDegraded, retryable: true},
		{name: "device lost", err: engine.NewError(engine.ErrDeviceLost, engine.CodeDeviceLost, "generate", "lost"), category: contract.ErrorCategoryDegraded},
		{name: "malformed output", err: engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate", "bad output"), category: contract.ErrorCategoryBackendError},
		{name: "internal", err: engine.NewError(engine.ErrInternal, engine.CodeInternal, "generate", "boom", engine.WithEstimated(true)), category: contract.ErrorCategoryBackendError},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			scripted := &testkit.Engine{
				Clock: fixedNow,
				GenerateFn: func(context.Context, engine.GenerateRequest) (engine.GenerationResult, error) {
					return engine.GenerationResult{}, tc.err
				},
			}
			host, handle := newHost(t, scripted, descriptor)
			bound, err := binding.New(binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"})
			if err != nil {
				t.Fatalf("New() = %v", err)
			}
			_, err = bound.Interact(t.Context(), contract.InteractionRequest{SessionID: "session-1", Input: "fail"})
			structured := requireStructured(t, err, tc.category, "")
			if structured.Envelope.Details["engine_op"] != "generate" {
				t.Fatalf("engine_op detail = %v", structured.Envelope.Details["engine_op"])
			}
			if structured.Envelope.Retryable != tc.retryable {
				t.Fatalf("retryable = %t, want %t", structured.Envelope.Retryable, tc.retryable)
			}
		})
	}
}

func TestInteractPropagatesSessionContextProvenance(t *testing.T) {
	baseAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := baseAdapter.Descriptor()
	var captured engine.GenerateRequest
	scripted := &testkit.Engine{
		Clock: fixedNow,
		GenerateFn: func(_ context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
			captured = request
			return engine.GenerationResult{
				RequestID:    request.RequestID,
				ModelHandle:  request.ModelHandle,
				SessionID:    request.Session.SessionID,
				TurnID:       request.Session.TurnID,
				Output:       "captured",
				FinishReason: engine.FinishReasonStop,
				Stats: engine.GenerationStats{
					Usage: engine.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2},
					Cache: engine.CacheReport{PromptCacheScope: engine.CacheScopeSession, PromptCacheEnforced: true, PromptCachePartition: "test-partition"},
					Applied: engine.AppliedGeneration{
						ModelID:          descriptor.ID,
						ModelVersion:     descriptor.Version,
						EngineVersion:    "testkit",
						PromptCacheScope: engine.CacheScopeSession,
						ContextWindow:    descriptor.ContextWindow,
					},
				},
			}, nil
		},
	}
	host, handle := newHost(t, scripted, descriptor)
	bound, err := binding.New(binding.Config{
		Host:         host,
		Model:        descriptor.ID,
		Handle:       handle,
		Now:          fixedNow,
		Source:       "quay-test",
		Version:      "test-1",
		SessionScope: "quay-test-scope",
		Generation:   engine.GenerationConfig{Temperature: 0.3, MaxTokens: 8, Seed: new(int64(9))},
		Cache:        engine.CacheRequest{PromptCache: engine.PromptCacheSession},
	})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	request := contract.InteractionRequest{
		SessionID:   "session-42",
		Input:       "propagate",
		ContextRefs: []string{"ctx-1", "ctx-2"},
		Provenance:  contract.Provenance{Source: "linkport-caller", Version: "0.1.0"},
	}
	result, err := bound.Interact(t.Context(), request)
	if err != nil {
		t.Fatalf("Interact() = %v", err)
	}
	if result.Output != "captured" || result.Provenance.Source != "quay-test" || result.Provenance.Version != "test-1" {
		t.Fatalf("result = %+v", result)
	}
	if captured.Session.SessionID != "session-42" || len(captured.Session.ContextRefs) != 2 ||
		captured.Session.ContextRefs[0] != "ctx-1" || captured.Session.ContextRefs[1] != "ctx-2" {
		t.Fatalf("captured session = %+v", captured.Session)
	}
	if captured.ModelHandle != handle || captured.RequestID == "" {
		t.Fatalf("captured identity = handle %q request %q", captured.ModelHandle, captured.RequestID)
	}
	if captured.Provenance.Source != "linkport-caller" || captured.Provenance.Version != "0.1.0" {
		t.Fatalf("captured provenance = %+v", captured.Provenance)
	}
	if captured.Config.Temperature != 0.3 || captured.Config.MaxTokens != 8 || captured.Config.Seed == nil || *captured.Config.Seed != 9 {
		t.Fatalf("captured config = %+v", captured.Config)
	}
	if captured.Cache.PromptCache != engine.PromptCacheSession {
		t.Fatalf("captured cache = %+v", captured.Cache)
	}
}

func TestProbeCapabilityMappingAndHonesty(t *testing.T) {
	bound, _, _ := newMockBinding(t, engine.ProfileOpenDeep, nil)
	probe, err := bound.ProbeCapability(t.Context(), "logits")
	if err != nil {
		t.Fatalf("ProbeCapability() = %v", err)
	}
	if err := contract.ValidateCapabilityProbeResult(probe); err != nil {
		t.Fatalf("probe invalid: %v", err)
	}
	if !probe.Available || probe.Environment != "test-env" || probe.CheckedAt != fixedTime.Format(time.RFC3339) {
		t.Fatalf("probe = %+v", probe)
	}
	if probe.Evidence == nil || !strings.Contains(*probe.Evidence, "declared=available") || !strings.Contains(*probe.Evidence, "effective=available") {
		t.Fatalf("probe evidence = %v, want declared/effective details", probe.Evidence)
	}

	closed, _, _ := newMockBinding(t, engine.ProfileClosedShallow, nil)
	closedProbe, err := closed.ProbeCapability(t.Context(), "logits")
	if err != nil {
		t.Fatalf("closed ProbeCapability() = %v", err)
	}
	if err := contract.ValidateCapabilityProbeResult(closedProbe); err != nil {
		t.Fatalf("closed probe invalid: %v", err)
	}
	if closedProbe.Available || closedProbe.Reason == nil || strings.TrimSpace(*closedProbe.Reason) == "" {
		t.Fatalf("closed probe = %+v, want unavailable with reason", closedProbe)
	}

	_, err = bound.ProbeCapability(t.Context(), "not_declared")
	requireStructured(t, err, contract.ErrorCategoryCapabilityUnavailable, engine.CodeUndeclaredCapability)
	_, err = bound.ProbeCapability(t.Context(), "  ")
	requireStructured(t, err, contract.ErrorCategoryMalformedInput, "MALFORMED_INPUT")

	baseAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := baseAdapter.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedNow,
		ProbeFn: func(_ context.Context, request engine.ProbeRequest) (engine.ProbeResult, error) {
			return engine.ProbeResult{
				Name:        request.Name,
				Kind:        request.Kind,
				HookKind:    request.HookKind,
				Declared:    engine.AvailabilityAvailable,
				Effective:   engine.AvailabilityDegraded,
				Inferred:    true,
				Evidence:    "heuristic probe",
				Reason:      "live probe degraded",
				CheckedAt:   fixedTime,
				Environment: "test-env",
			}, nil
		},
	}
	host, handle := newHost(t, scripted, descriptor)
	degradedBinding, err := binding.New(binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	degradedProbe, err := degradedBinding.ProbeCapability(t.Context(), "streaming")
	if err != nil {
		t.Fatalf("degraded ProbeCapability() = %v", err)
	}
	if degradedProbe.Available || degradedProbe.Reason == nil {
		t.Fatalf("degraded probe = %+v", degradedProbe)
	}
	if degradedProbe.Evidence == nil || !strings.Contains(*degradedProbe.Evidence, "effective=degraded") || !strings.Contains(*degradedProbe.Evidence, "inferred=true") {
		t.Fatalf("degraded evidence = %v", degradedProbe.Evidence)
	}
}

func TestResourceBudgetsAndLinkTime(t *testing.T) {
	bound, _, descriptor := newMockBinding(t, engine.ProfileOpenDeep, nil)
	budgets, err := bound.ResourceBudgets(t.Context())
	if err != nil {
		t.Fatalf("ResourceBudgets() = %v", err)
	}
	if len(budgets) != 1 {
		t.Fatalf("budgets = %+v, want 1", budgets)
	}
	budget := budgets[0]
	if err := contract.ValidateResourceBudget(budget); err != nil {
		t.Fatalf("budget invalid: %v", err)
	}
	if budget.ResourceID == "" || budget.Kind != contract.ResourceKindCompute || budget.Unit == nil || *budget.Unit != "bytes" {
		t.Fatalf("budget = %+v", budget)
	}
	if budget.Budget != descriptor.ResourceEnvelope[0].Limit || budget.Usage <= 0 || budget.Usage > budget.Budget {
		t.Fatalf("budget values = %+v", budget)
	}
	if budget.Priority == nil || *budget.Priority == "" || budget.UpdatedAt != fixedTime.Format(time.RFC3339) {
		t.Fatalf("budget metadata = %+v", budget)
	}

	linkState, err := bound.LinkState(t.Context())
	if err != nil {
		t.Fatalf("LinkState() = %v", err)
	}
	if err := contract.ValidateLinkState(linkState); err != nil {
		t.Fatalf("link state invalid: %v", err)
	}
	if linkState.LinkState != contract.LinkStateConnected || linkState.UpdatedAt == nil || *linkState.UpdatedAt != fixedTime.Format(time.RFC3339) {
		t.Fatalf("link state = %+v", linkState)
	}
	timebase, err := bound.Timebase(t.Context())
	if err != nil {
		t.Fatalf("Timebase() = %v", err)
	}
	if err := contract.ValidateTimebase(timebase); err != nil {
		t.Fatalf("timebase invalid: %v", err)
	}
	if timebase.TimebaseID != contract.DefaultTimebaseID || timebase.Timestamp != fixedTime.Format(time.RFC3339) {
		t.Fatalf("timebase = %+v", timebase)
	}

	custom, _, _ := newMockBinding(t, engine.ProfileOpenDeep, func(config *binding.Config) {
		config.LinkState = func(context.Context) (contract.LinkState, error) {
			return contract.LinkState{LinkState: contract.LinkStatePartitioned, StoreForward: true, ContactWindowRef: new("contact-1")}, nil
		}
		config.Timebase = func(context.Context) (contract.Timebase, error) {
			return contract.Timebase{TimebaseID: "mission-clock", Monotonic: true, Freshness: new("5s"), ValidityWindow: new("30s")}, nil
		}
	})
	state, err := custom.LinkState(t.Context())
	if err != nil || state.LinkState != contract.LinkStatePartitioned || !state.StoreForward {
		t.Fatalf("custom LinkState() = %+v, %v", state, err)
	}
	if err := contract.ValidateLinkState(state); err != nil {
		t.Fatalf("custom link state invalid: %v", err)
	}
	tb, err := custom.Timebase(t.Context())
	if err != nil || tb.TimebaseID != "mission-clock" || !tb.Monotonic {
		t.Fatalf("custom Timebase() = %+v, %v", tb, err)
	}
	if err := contract.ValidateTimebase(tb); err != nil {
		t.Fatalf("custom timebase invalid: %v", err)
	}

	failing, _, _ := newMockBinding(t, engine.ProfileOpenDeep, func(config *binding.Config) {
		config.LinkState = func(context.Context) (contract.LinkState, error) {
			return contract.LinkState{}, errors.New("link provider unavailable")
		}
		config.Timebase = func(context.Context) (contract.Timebase, error) {
			return contract.Timebase{}, context.DeadlineExceeded
		}
	})
	_, err = failing.LinkState(t.Context())
	requireStructured(t, err, contract.ErrorCategoryBackendError, "LINK_STATE_ERROR")
	_, err = failing.Timebase(t.Context())
	structured := requireStructured(t, err, contract.ErrorCategoryTimeout, "TIMEBASE_ERROR")
	if !structured.Envelope.Retryable {
		t.Fatal("deadline timebase error not retryable")
	}

	invalid, _, _ := newMockBinding(t, engine.ProfileOpenDeep, func(config *binding.Config) {
		config.LinkState = func(context.Context) (contract.LinkState, error) {
			return contract.LinkState{LinkState: "not-a-state"}, nil
		}
		config.Timebase = func(context.Context) (contract.Timebase, error) {
			return contract.Timebase{Monotonic: false}, nil
		}
	})
	_, err = invalid.LinkState(t.Context())
	requireStructured(t, err, contract.ErrorCategoryBackendError, "INVALID_LINK_STATE")
	_, err = invalid.Timebase(t.Context())
	requireStructured(t, err, contract.ErrorCategoryBackendError, "INVALID_TIMEBASE")
}

func TestResourceKindMappingAndUnmatchedUsage(t *testing.T) {
	baseAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := baseAdapter.Descriptor()
	descriptor.ResourceEnvelope = []engine.ResourceBudget{
		{Kind: engine.ResourceMemory, Unit: "bytes", Limit: 100, Priority: 1},
		{Kind: engine.ResourceThermal, Unit: "celsius", Limit: 80, Priority: 2},
		{Kind: engine.ResourceEnergy, Unit: "joules", Limit: 1000, Priority: 3},
		{Kind: engine.ResourceBandwidth, Unit: "bytes_per_s", Limit: 1000, Priority: 4},
		{Kind: engine.ResourceStorage, Unit: "bytes", Limit: 1000, Priority: 5},
	}
	scripted := &testkit.Engine{
		Clock: fixedNow,
		ResourcesFn: func(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
			return engine.ResourceReport{
				Usage: []engine.ResourceUsage{
					{Kind: engine.ResourceMemory, Unit: "bytes", Used: 50},
					{Kind: engine.ResourceThermal, Unit: "celsius", Used: 40},
					{Kind: engine.ResourceEnergy, Unit: "joules", Used: 300},
					{Kind: engine.ResourceBandwidth, Unit: "bytes_per_s", Used: 500},
					{Kind: engine.ResourceStorage, Unit: "bytes", Used: 250},
					{Kind: engine.ResourceGPU, Unit: "percent", Used: 25, Device: "gpu-0"},
				},
				ObservedAt: fixedTime,
			}, nil
		},
	}
	host, handle := newHost(t, scripted, descriptor)
	bound, err := binding.New(binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	budgets, err := bound.ResourceBudgets(t.Context())
	if err != nil {
		t.Fatalf("ResourceBudgets() = %v", err)
	}
	if len(budgets) != 5 {
		t.Fatalf("budgets = %d, want 5 (unbudgeted usage omitted)", len(budgets))
	}
	kinds := make(map[string]contract.ResourceBudget, len(budgets))
	for _, budget := range budgets {
		if err := contract.ValidateResourceBudget(budget); err != nil {
			t.Fatalf("budget invalid: %v", err)
		}
		kinds[budget.Kind+"|"+*budget.Unit] = budget
	}
	if kinds[contract.ResourceKindCompute+"|bytes"].Usage != 50 {
		t.Fatalf("memory usage mapping = %+v", kinds[contract.ResourceKindCompute+"|bytes"])
	}
	if kinds[contract.ResourceKindThermal+"|celsius"].Usage != 40 ||
		kinds[contract.ResourceKindEnergy+"|joules"].Usage != 300 ||
		kinds[contract.ResourceKindBandwidth+"|bytes_per_s"].Usage != 500 ||
		kinds[contract.ResourceKindStorage+"|bytes"].Usage != 250 {
		t.Fatalf("resource kind mapping = %+v", kinds)
	}
	if _, ok := kinds[contract.ResourceKindCompute+"|percent"]; ok {
		t.Fatalf("unbudgeted usage fabricated a budget: %+v", kinds[contract.ResourceKindCompute+"|percent"])
	}
}

func TestResourceBudgetsRejectNegativeUsageAndReportErrors(t *testing.T) {
	baseAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := baseAdapter.Descriptor()
	scripted := &testkit.Engine{
		Clock: fixedNow,
		ResourcesFn: func(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
			return engine.ResourceReport{
				Usage: []engine.ResourceUsage{
					{Kind: engine.ResourceMemory, Unit: "bytes", Used: -1},
				},
				ObservedAt: fixedTime,
			}, nil
		},
	}
	host, handle := newHost(t, scripted, descriptor)
	bound, err := binding.New(binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	_, err = bound.ResourceBudgets(t.Context())
	requireStructured(t, err, contract.ErrorCategoryBackendError, engine.CodeMalformedOutput)

	failing := &testkit.Engine{
		Clock: fixedNow,
		ResourcesFn: func(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
			return engine.ResourceReport{}, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "resources", "device lost")
		},
	}
	host, handle = newHost(t, failing, descriptor)
	bound, err = binding.New(binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"})
	if err != nil {
		t.Fatalf("New(failing) = %v", err)
	}
	_, err = bound.ResourceBudgets(t.Context())
	structured := requireStructured(t, err, contract.ErrorCategoryBackendError, engine.CodeUnavailable)
	if structured.Envelope.Details["engine_op"] != "resources" {
		t.Fatalf("error details = %+v, want engine_op=resources", structured.Envelope.Details)
	}
}

func TestResourceBudgetsUseObservedAt(t *testing.T) {
	baseAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := baseAdapter.Descriptor()
	observed := fixedTime.Add(-2 * time.Hour)
	scripted := &testkit.Engine{
		Clock: fixedNow,
		ResourcesFn: func(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
			return engine.ResourceReport{
				Usage:      []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 10}},
				ObservedAt: observed,
			}, nil
		},
	}
	host, handle := newHost(t, scripted, descriptor)
	bound, err := binding.New(binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"})
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	budgets, err := bound.ResourceBudgets(t.Context())
	if err != nil || len(budgets) != 1 {
		t.Fatalf("ResourceBudgets() = %+v, %v", budgets, err)
	}
	if budgets[0].UpdatedAt != observed.Format(time.RFC3339) {
		t.Fatalf("UpdatedAt = %q, want observed_at %q", budgets[0].UpdatedAt, observed.Format(time.RFC3339))
	}
}

func TestTrustEvidence(t *testing.T) {
	bound, _, descriptor := newMockBinding(t, engine.ProfileOpenDeep, nil)
	evidence, err := bound.TrustEvidence(t.Context())
	if err != nil {
		t.Fatalf("TrustEvidence() = %v", err)
	}
	if err := contract.ValidateTrustEvidence(evidence); err != nil {
		t.Fatalf("trust evidence invalid: %v", err)
	}
	if evidence.CredentialStatus != contract.CredentialStatusUnknown || evidence.Quarantined {
		t.Fatalf("default trust evidence = %+v", evidence)
	}
	if !strings.Contains(evidence.IdentityRef, string(descriptor.ID)) || evidence.Provenance.Source != "quay-test" {
		t.Fatalf("trust evidence identity/provenance = %+v", evidence)
	}

	custom, _, _ := newMockBinding(t, engine.ProfileOpenDeep, func(config *binding.Config) {
		config.Trust = binding.TrustConfig{
			EvidenceID:       "trust://custom/1",
			IdentityRef:      "identity://custom",
			CredentialStatus: contract.CredentialStatusValid,
			Quarantined:      true,
			AttestationRef:   new("attestation://custom"),
		}
	})
	evidence, err = custom.TrustEvidence(t.Context())
	if err != nil {
		t.Fatalf("custom TrustEvidence() = %v", err)
	}
	if evidence.EvidenceID != "trust://custom/1" || evidence.IdentityRef != "identity://custom" ||
		evidence.CredentialStatus != contract.CredentialStatusValid || !evidence.Quarantined ||
		evidence.AttestationRef == nil || *evidence.AttestationRef != "attestation://custom" {
		t.Fatalf("custom trust evidence = %+v", evidence)
	}
	if err := contract.ValidateTrustEvidence(evidence); err != nil {
		t.Fatalf("custom trust evidence invalid: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = bound.TrustEvidence(ctx)
	structured := requireStructured(t, err, contract.ErrorCategoryTimeout, "TRUST_EVIDENCE_ERROR")
	if structured.Envelope.Retryable {
		t.Fatal("canceled trust evidence marked retryable")
	}
}

func TestResourceBudgetsFailClosedOnUnknownOrMissingUsage(t *testing.T) {
	baseAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedNow))
	descriptor := baseAdapter.Descriptor()

	for name, usage := range map[string][]engine.ResourceUsage{
		"missing": nil,
		"unknown": {{Kind: engine.ResourceMemory, Unit: "bytes", Unknown: true}},
	} {
		t.Run(name, func(t *testing.T) {
			scripted := &testkit.Engine{
				Clock: fixedNow,
				ResourcesFn: func(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
					return engine.ResourceReport{Usage: usage, ObservedAt: fixedTime}, nil
				},
			}
			host, handle := newHost(t, scripted, descriptor)
			bound, err := binding.New(binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"})
			if err != nil {
				t.Fatalf("New() = %v", err)
			}
			_, err = bound.ResourceBudgets(t.Context())
			structured := requireStructured(t, err, contract.ErrorCategoryDegraded, "RESOURCE_USAGE_UNKNOWN")
			if structured.Envelope.Retryable {
				t.Fatal("unknown resource usage error marked retryable")
			}
		})
	}

	knownZero := &testkit.Engine{
		Clock: fixedNow,
		ResourcesFn: func(context.Context, engine.ModelHandle) (engine.ResourceReport, error) {
			return engine.ResourceReport{
				Usage:      []engine.ResourceUsage{{Kind: engine.ResourceMemory, Unit: "bytes", Used: 0}},
				ObservedAt: fixedTime,
			}, nil
		},
	}
	host, handle := newHost(t, knownZero, descriptor)
	bound, err := binding.New(binding.Config{Host: host, Model: descriptor.ID, Handle: handle, Now: fixedNow, SessionScope: "quay-test-scope"})
	if err != nil {
		t.Fatalf("New(known zero) = %v", err)
	}
	budgets, err := bound.ResourceBudgets(t.Context())
	if err != nil || len(budgets) != 1 || budgets[0].Usage != 0 {
		t.Fatalf("ResourceBudgets(known zero) = %+v, %v", budgets, err)
	}
}

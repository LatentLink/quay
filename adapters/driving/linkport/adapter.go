package linkport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LatentLink/linkport/contract"
	"github.com/LatentLink/linkport/ports"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

var (
	_ ports.AgentBackend             = (*Adapter)(nil)
	_ ports.CapabilityProber         = (*Adapter)(nil)
	_ ports.ResourceLinkTimeProvider = (*Adapter)(nil)
	_ ports.TrustProvider            = (*Adapter)(nil)
	_ ports.MemoryStore              = (*Adapter)(nil)
	_ ports.EventSink                = (*Adapter)(nil)
)

// DefaultInteractionDeadline bounds Linkport InteractionRequest calls when no
// explicit binding default is configured. It is configurable local policy, not
// a DICE notional threshold.
const DefaultInteractionDeadline = 2 * time.Minute

// TrustConfig supplies the runtime/model identity, credential, quarantine, and
// revocation evidence exposed through Linkport TrustProvider. Trust decisions
// remain external; this binding exposes configured evidence only.
type TrustConfig struct {
	EvidenceID       string
	IdentityRef      string
	CredentialStatus string
	Quarantined      bool
	AttestationRef   *string
	RevocationRef    *string
}

// Config configures the Linkport driving adapter.
type Config struct {
	Host        *runtime.Host
	Model       engine.ModelID
	Handle      engine.ModelHandle
	Now         func() time.Time
	Source      string
	Version     string
	Environment string
	// SessionScope namespaces runtime session state for this endpoint so two
	// adapters/agents sharing a host cannot collide on caller-supplied session
	// IDs. MemorySessionID selects the endpoint-level session used by Linkport
	// MemoryStore operations (Linkport has no per-call session ID there).
	SessionScope    string
	MemorySessionID engine.SessionID

	Generation engine.GenerationConfig
	Cache      engine.CacheRequest
	// DefaultDeadline/DefaultPriority bound Linkport InteractionRequest calls
	// (the contract has no per-interaction deadline/priority field today). Zero
	// duration uses DefaultInteractionDeadline; negative values are invalid.
	DefaultDeadline time.Duration
	DefaultPriority int

	// LinkState and Timebase optionally delegate to an external edge/PASO
	// provider. Nil callbacks use explicit local defaults (connected/endpoint-utc);
	// callback errors propagate as structured Linkport errors.
	LinkState func(context.Context) (contract.LinkState, error)
	Timebase  func(context.Context) (contract.Timebase, error)

	Trust TrustConfig
	// EventExporter optionally receives endpoint events in addition to the
	// host's single fan-in telemetry hub.
	EventExporter ports.EventSink
}

// Adapter implements Linkport's southbound agent, capability, resource/link/
// time, and trust provider ports over a Quay runtime host.
type Adapter struct {
	host            *runtime.Host
	model           engine.ModelID
	handleMu        sync.RWMutex
	handle          engine.ModelHandle
	descriptor      engine.ModelDescriptor
	now             func() time.Time
	source          string
	version         string
	environment     string
	generation      engine.GenerationConfig
	cache           engine.CacheRequest
	defaultDeadline time.Duration
	defaultPriority int
	linkState       func(context.Context) (contract.LinkState, error)
	timebase        func(context.Context) (contract.Timebase, error)
	trust           TrustConfig
	eventExporter   ports.EventSink
	sessionScope    string
	memoryRef       runtime.SessionRef
	requestSeq      atomic.Uint64
	errorSeq        atomic.Uint64
}

// New constructs a Linkport driving adapter. It requires a runtime host, a
// registered model, and its loaded handle; it does not register the model,
// load/warm it, or register a Linkport or CapabilityManifest.
func New(config Config) (*Adapter, error) {
	if config.Host == nil {
		return nil, errors.New("linkport: runtime host is required")
	}
	if config.Model == "" {
		return nil, errors.New("linkport: model id is required")
	}
	if config.Handle == "" {
		return nil, errors.New("linkport: model handle is required")
	}
	descriptor, ok := descriptorFor(config.Host.Models(), config.Model)
	if !ok {
		return nil, fmt.Errorf("linkport: model %q is not registered in the runtime host", config.Model)
	}
	owner, ok := config.Host.ModelIDForHandle(config.Handle)
	if !ok {
		return nil, fmt.Errorf("linkport: model handle %q is not loaded in the runtime host", config.Handle)
	}
	if owner != config.Model {
		return nil, fmt.Errorf("linkport: model handle %q belongs to model %q, not %q", config.Handle, owner, config.Model)
	}
	if err := config.Generation.Validate(); err != nil {
		return nil, fmt.Errorf("linkport: invalid generation config: %w", err)
	}
	if err := config.Cache.Validate(); err != nil {
		return nil, fmt.Errorf("linkport: invalid cache config: %w", err)
	}
	if config.DefaultDeadline < 0 {
		return nil, errors.New("linkport: default deadline must not be negative")
	}
	defaultDeadline := config.DefaultDeadline
	if defaultDeadline == 0 {
		defaultDeadline = DefaultInteractionDeadline
	}
	now := config.Now
	if now == nil {
		now = time.Now
	}
	source := config.Source
	if source == "" {
		source = "quay-runtime"
	}
	version := config.Version
	if version == "" {
		version = config.Host.EffectiveConfig().RuntimeVersion
	}
	environment := config.Environment
	if environment == "" {
		environment = config.Host.EffectiveConfig().Environment
	}
	sessionScope := strings.TrimSpace(config.SessionScope)
	if sessionScope == "" {
		return nil, errors.New("linkport: session scope is required")
	}
	memorySessionID := config.MemorySessionID
	if memorySessionID == "" {
		memorySessionID = engine.SessionID("linkport-" + string(config.Model))
	}
	adapter := &Adapter{
		host:            config.Host,
		model:           config.Model,
		handle:          config.Handle,
		descriptor:      descriptor,
		now:             func() time.Time { return now().UTC() },
		source:          source,
		version:         version,
		environment:     environment,
		generation:      config.Generation,
		cache:           config.Cache,
		defaultDeadline: defaultDeadline,
		defaultPriority: config.DefaultPriority,
		linkState:       config.LinkState,
		timebase:        config.Timebase,
		trust:           cloneTrustConfig(config.Trust),
		eventExporter:   config.EventExporter,
		sessionScope:    sessionScope,
		memoryRef: runtime.SessionRef{
			SessionID: memorySessionID,
			Scope:     sessionScope,
		},
	}
	if _, err := adapter.buildTrustEvidence(); err != nil {
		return nil, fmt.Errorf("linkport: invalid trust config: %w", err)
	}
	return adapter, nil
}

func (a *Adapter) currentHandle() engine.ModelHandle {
	a.handleMu.RLock()
	defer a.handleMu.RUnlock()
	return a.handle
}

// Handle returns the currently bound runtime model handle.
func (a *Adapter) Handle() engine.ModelHandle { return a.currentHandle() }

// RefreshHandle rebinds this adapter to the host's current loaded handle for
// its model (for example after Host.RestartModel). It fails explicitly when no
// handle is loaded or the handle belongs to another model.
func (a *Adapter) RefreshHandle(ctx context.Context) (engine.ModelHandle, error) {
	if err := engine.ContextError(ctx, "refresh_handle"); err != nil {
		return "", a.mapEngineError("agent_interaction", "REFRESH_HANDLE_ERROR", err)
	}
	handle, ok := a.host.LoadedHandle(a.model)
	if !ok {
		return "", a.newError(contract.ErrorCategoryBackendError, "REFRESH_HANDLE_ERROR",
			fmt.Sprintf("model %q has no loaded handle", a.model), "agent_interaction", false, nil)
	}
	owner, ok := a.host.ModelIDForHandle(handle)
	if !ok || owner != a.model {
		return "", a.newError(contract.ErrorCategoryBackendError, "REFRESH_HANDLE_ERROR",
			fmt.Sprintf("loaded handle %q does not belong to model %q", handle, a.model), "agent_interaction", false, nil)
	}
	a.handleMu.Lock()
	a.handle = handle
	a.handleMu.Unlock()
	return handle, nil
}

// Interact maps a Linkport interaction request onto runtime generation and
// returns the output with Quay provenance.
func (a *Adapter) Interact(ctx context.Context, request contract.InteractionRequest) (contract.InteractionResult, error) {
	if strings.TrimSpace(request.Input) == "" {
		return contract.InteractionResult{}, a.newError(
			contract.ErrorCategoryMalformedInput,
			"MALFORMED_INPUT",
			"interaction input must not be empty",
			"agent_interaction",
			false,
			nil,
		)
	}
	contextRefs := make([]engine.ContextRef, len(request.ContextRefs))
	for i, ref := range request.ContextRefs {
		contextRefs[i] = engine.ContextRef(ref)
	}
	sessionRef, err := a.validateSessionRef(runtime.SessionRef{SessionID: engine.SessionID(request.SessionID)})
	if err != nil {
		return contract.InteractionResult{}, a.mapEngineError("agent_interaction", "AGENT_INTERACTION_ERROR", err)
	}
	generateRequest := engine.GenerateRequest{
		RequestID:   engine.RequestID(fmt.Sprintf("quay-req-%d", a.requestSeq.Add(1))),
		ModelHandle: a.currentHandle(),
		Session: engine.SessionContext{
			SessionID:   sessionRef.SessionID,
			ContextRefs: contextRefs,
			MemoryScope: sessionRef.Scope,
		},
		Input:    engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: request.Input}}},
		Config:   a.generation,
		Cache:    a.cache,
		Priority: a.defaultPriority,
		Deadline: time.Now().UTC().Add(a.defaultDeadline),
		Provenance: engine.Provenance{
			Source:  request.Provenance.Source,
			Version: request.Provenance.Version,
		},
	}
	result, err := a.host.GenerateWithContext(ctx, generateRequest, runtime.ContextBudget{})
	if err != nil {
		return contract.InteractionResult{}, a.mapEngineError("agent_interaction", "AGENT_INTERACTION_ERROR", err)
	}
	return contract.InteractionResult{
		Output: result.Output,
		Provenance: contract.Provenance{
			Source:  a.source,
			Version: a.version,
		},
	}, nil
}

// ProbeCapability returns runtime probe evidence in Linkport's probe-result
// shape, preserving declared/effective/inferred distinctions in evidence and
// requiring a reason whenever the effective capability is unavailable.
func (a *Adapter) ProbeCapability(ctx context.Context, capability string) (contract.CapabilityProbeResult, error) {
	if strings.TrimSpace(capability) == "" {
		return contract.CapabilityProbeResult{}, a.newError(
			contract.ErrorCategoryMalformedInput,
			"MALFORMED_INPUT",
			"capability must not be empty",
			"capability_probe",
			false,
			nil,
		)
	}
	result, err := a.host.Probe(ctx, engine.ProbeRequest{ModelHandle: a.currentHandle(), Name: capability})
	if err != nil {
		return contract.CapabilityProbeResult{}, a.mapEngineError(capability, "CAPABILITY_PROBE_ERROR", err)
	}
	available := result.Effective == engine.AvailabilityAvailable
	var reason *string
	if result.Reason != "" {
		reason = new(result.Reason)
	}
	if !available && reason == nil {
		reason = new("capability is not effectively available")
	}
	evidence := result.Evidence
	if evidence == "" {
		evidence = "quay runtime probe"
	}
	evidence = fmt.Sprintf("%s; declared=%s effective=%s inferred=%t",
		evidence, result.Declared, result.Effective, result.Inferred)
	checkedAt := result.CheckedAt
	if checkedAt.IsZero() {
		checkedAt = a.now()
	}
	environment := result.Environment
	if environment == "" {
		environment = a.environment
	}
	probe := contract.CapabilityProbeResult{
		Available:       available,
		Capability:      capability,
		CheckedAt:       checkedAt.UTC().Format(time.RFC3339),
		ContractVersion: contract.DefaultContractVersion,
		Environment:     environment,
		Evidence:        new(evidence),
		Reason:          reason,
		SchemaVersion:   contract.DefaultSchemaVersion,
	}
	if err := contract.ValidateCapabilityProbeResult(probe); err != nil {
		return contract.CapabilityProbeResult{}, a.newError(
			contract.ErrorCategoryBackendError,
			"INVALID_PROBE_RESULT",
			err.Error(),
			capability,
			false,
			err,
		)
	}
	return probe, nil
}

func (a *Adapter) mapEngineError(capability, fallbackCode string, err error) *contract.StructuredError {
	if structured, ok := errors.AsType[*contract.StructuredError](err); ok && structured != nil {
		if validateErr := contract.ValidateErrorEnvelope(structured.Envelope); validateErr == nil {
			return structured
		}
	}
	engineErr, ok := engine.AsError(err)
	if !ok {
		engineErr = engine.MapError("linkport", err)
	}
	category := contract.ErrorCategoryBackendError
	retryable := engineErr.Retryable
	code := engineErr.Code
	if code == "" {
		code = fallbackCode
	}
	switch engineErr.Kind {
	case engine.ErrInvalidRequest:
		category = contract.ErrorCategoryMalformedInput
		retryable = false
	case engine.ErrUnsupported, engine.ErrAlreadyExists:
		category = contract.ErrorCategoryNotSupported
		retryable = false
	case engine.ErrUnavailable, engine.ErrNotFound:
		category = contract.ErrorCategoryBackendError
	case engine.ErrTimeout:
		category = contract.ErrorCategoryTimeout
		if errors.Is(err, context.DeadlineExceeded) {
			retryable = true
		}
	case engine.ErrCanceled:
		category = contract.ErrorCategoryTimeout
		retryable = false
	case engine.ErrCapacity, engine.ErrOOM, engine.ErrDeviceLost:
		category = contract.ErrorCategoryDegraded
	case engine.ErrMalformedOutput, engine.ErrInternal:
		category = contract.ErrorCategoryBackendError
	}
	if engineErr.Code == engine.CodeUndeclaredCapability {
		category = contract.ErrorCategoryCapabilityUnavailable
		retryable = false
	}
	message := engineErr.Message
	if message == "" {
		message = "Quay runtime operation failed"
	}
	message = a.host.RedactString(message)
	details := make(map[string]any, len(engineErr.Details)+2)
	for key, value := range engineErr.Details {
		details[key] = a.host.RedactString(value)
	}
	details["engine_kind"] = string(engineErr.Kind)
	if engineErr.Op != "" {
		details["engine_op"] = engineErr.Op
	}
	if engineErr.Estimated {
		details["estimated"] = true
	}
	envelope := contract.ErrorEnvelope{
		ErrorID:         fmt.Sprintf("quay-err-%d", a.errorSeq.Add(1)),
		Code:            code,
		Category:        category,
		Message:         message,
		Retryable:       retryable,
		Details:         details,
		Timestamp:       a.now().Format(time.RFC3339),
		SchemaVersion:   contract.DefaultSchemaVersion,
		ContractVersion: contract.DefaultContractVersion,
	}
	if capability != "" {
		envelope.Capability = new(capability)
	}
	return contract.NewStructuredError(envelope, a.host.RedactError(engineErr))
}

func (a *Adapter) newError(category, code, message, capability string, retryable bool, cause error) *contract.StructuredError {
	message = a.host.RedactString(message)
	details := map[string]any{}
	if cause != nil {
		details["cause"] = a.host.RedactString(cause.Error())
	}
	envelope := contract.ErrorEnvelope{
		ErrorID:         fmt.Sprintf("quay-err-%d", a.errorSeq.Add(1)),
		Code:            code,
		Category:        category,
		Message:         message,
		Retryable:       retryable,
		Details:         details,
		Timestamp:       a.now().Format(time.RFC3339),
		SchemaVersion:   contract.DefaultSchemaVersion,
		ContractVersion: contract.DefaultContractVersion,
	}
	if capability != "" {
		envelope.Capability = new(capability)
	}
	return contract.NewStructuredError(envelope, a.host.RedactError(cause))
}

func (a *Adapter) mapCallbackError(capability, code string, err error) *contract.StructuredError {
	if structured, ok := errors.AsType[*contract.StructuredError](err); ok && structured != nil {
		return structured
	}
	category := contract.ErrorCategoryBackendError
	retryable := false
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		category = contract.ErrorCategoryTimeout
		retryable = true
	case errors.Is(err, context.Canceled):
		category = contract.ErrorCategoryTimeout
	}
	return a.newError(category, code, err.Error(), capability, retryable, err)
}

func descriptorFor(descriptors []engine.ModelDescriptor, id engine.ModelID) (engine.ModelDescriptor, bool) {
	for _, descriptor := range descriptors {
		if descriptor.ID == id {
			return descriptor, true
		}
	}
	return engine.ModelDescriptor{}, false
}

func cloneTrustConfig(config TrustConfig) TrustConfig {
	if config.AttestationRef != nil {
		config.AttestationRef = new(*config.AttestationRef)
	}
	if config.RevocationRef != nil {
		config.RevocationRef = new(*config.RevocationRef)
	}
	return config
}

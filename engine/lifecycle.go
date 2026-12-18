package engine

import (
	"context"
	"fmt"
	"time"
)

// Engine is Quay's engine-neutral driven port. Implementations live under
// adapters/driven/engine/* and must not leak vendor types across this boundary.
type Engine interface {
	Info(ctx context.Context) (Info, error)
	Validate(ctx context.Context, descriptor ModelDescriptor) error
	Load(ctx context.Context, request LoadRequest) (LoadResult, error)
	WarmUp(ctx context.Context, handle ModelHandle) error
	Unload(ctx context.Context, handle ModelHandle) error
	Shutdown(ctx context.Context) error
	Health(ctx context.Context, handle ModelHandle) (HealthReport, error)
	Resources(ctx context.Context, handle ModelHandle) (ResourceReport, error)
	Probe(ctx context.Context, request ProbeRequest) (ProbeResult, error)
	Tokenize(ctx context.Context, request TokenizeRequest) (TokenizeResult, error)
	ApplyChatTemplate(ctx context.Context, request TemplateRequest) (TemplateResult, error)
	Generate(ctx context.Context, request GenerateRequest) (GenerationResult, error)
	Stream(ctx context.Context, request GenerateRequest) (Stream, error)
	Cancel(ctx context.Context, request CancelRequest) error
}

// LoadRequest asks an adapter to load a model under runtime resource limits.
type LoadRequest struct {
	Model            ModelDescriptor
	ResourceLimits   []ResourceBudget
	DeviceAssignment []string
}

// Validate checks a load request.
func (r LoadRequest) Validate() error {
	if err := r.Model.Validate(); err != nil {
		return err
	}
	if err := validateResourceBudgets("load_request.validate", r.ResourceLimits); err != nil {
		return err
	}
	for i, device := range r.DeviceAssignment {
		if device == "" {
			return invalid("load_request.validate", fmt.Sprintf("device_assignment[%d]", i), "must not be empty")
		}
	}
	return nil
}

// LoadResult is returned when an adapter loads a model.
type LoadResult struct {
	Handle      ModelHandle
	Engine      Info
	Resources   ResourceReport
	Determinism DeterminismInfo
}

// Validate checks a load result.
func (r LoadResult) Validate() error {
	if r.Handle == "" {
		return invalid("load_result.validate", "handle", "must not be empty")
	}
	if err := r.Engine.Validate(); err != nil {
		return err
	}
	if err := r.Resources.Validate(); err != nil {
		return err
	}
	return nil
}

// ProbeRequest asks an adapter for live evidence about a declared capability.
type ProbeRequest struct {
	ModelHandle ModelHandle
	Name        string
	Kind        CapabilityKind
	HookKind    DeepHookKind
}

// Validate checks a probe request.
func (r ProbeRequest) Validate() error {
	if r.ModelHandle == "" {
		return invalid("probe_request.validate", "model_handle", "must not be empty")
	}
	if r.Name == "" {
		return invalid("probe_request.validate", "name", "must not be empty")
	}
	if !r.Kind.Valid() {
		return invalid("probe_request.validate", "kind", fmt.Sprintf("unknown capability kind %q", r.Kind))
	}
	if r.Kind.IsDeep() {
		if !r.HookKind.Valid() || r.HookKind.CapabilityKind() != r.Kind {
			return invalid("probe_request.validate", "hook_kind", "deep capability requires matching valid hook kind")
		}
	} else if r.HookKind != "" && (!r.HookKind.Valid() || r.HookKind.CapabilityKind() != r.Kind) {
		return invalid("probe_request.validate", "hook_kind", "capability hook kind must match capability kind")
	}
	return nil
}

// ProbeResult carries declared/effective capability state and probe evidence.
type ProbeResult struct {
	Name        string
	Kind        CapabilityKind
	HookKind    DeepHookKind
	Declared    Availability
	Effective   Availability
	Inferred    bool
	Evidence    string
	Reason      string
	CheckedAt   time.Time
	Environment string
}

// Validate checks probe result invariants required by Quay/Linkport honesty
// rules.
func (r ProbeResult) Validate() error {
	if r.Name == "" {
		return invalid("probe_result.validate", "name", "must not be empty")
	}
	if !r.Kind.Valid() {
		return invalid("probe_result.validate", "kind", fmt.Sprintf("unknown capability kind %q", r.Kind))
	}
	if !r.Declared.Valid() || r.Declared == AvailabilityUnknown {
		return invalid("probe_result.validate", "declared", fmt.Sprintf("invalid declared availability %q", r.Declared))
	}
	if !r.Effective.Valid() {
		return invalid("probe_result.validate", "effective", fmt.Sprintf("invalid effective availability %q", r.Effective))
	}
	if r.Kind.IsDeep() {
		if !r.HookKind.Valid() || r.HookKind.CapabilityKind() != r.Kind {
			return invalid("probe_result.validate", "hook_kind", "deep capability requires matching valid hook kind")
		}
	} else if r.HookKind != "" && (!r.HookKind.Valid() || r.HookKind.CapabilityKind() != r.Kind) {
		return invalid("probe_result.validate", "hook_kind", "capability hook kind must match capability kind")
	}
	if r.Evidence == "" {
		return invalid("probe_result.validate", "evidence", "must not be empty")
	}
	if r.Effective != AvailabilityAvailable && r.Reason == "" {
		return invalid("probe_result.validate", "reason", "must be set when effective availability is not available")
	}
	if r.Environment == "" {
		return invalid("probe_result.validate", "environment", "must not be empty")
	}
	if r.CheckedAt.IsZero() {
		return invalid("probe_result.validate", "checked_at", "must be set")
	}
	return nil
}

// CancelRequest asks an adapter to cancel an in-flight request.
type CancelRequest struct {
	RequestID   RequestID
	ModelHandle ModelHandle
	SessionID   SessionID
	TurnID      TurnID
	Reason      string
}

// Validate checks a cancel request.
func (r CancelRequest) Validate() error {
	if r.RequestID == "" {
		return invalid("cancel_request.validate", "request_id", "must not be empty")
	}
	if r.ModelHandle == "" {
		return invalid("cancel_request.validate", "model_handle", "must not be empty")
	}
	return nil
}

// Token is a token produced by tokenization or generation.
type Token struct {
	ID   int
	Text string
}

// Validate checks a token.
func (t Token) Validate() error {
	if t.ID < 0 {
		return invalid("token.validate", "id", "must be non-negative")
	}
	return nil
}

// TokenizeRequest asks an adapter to tokenize model input.
type TokenizeRequest struct {
	ModelHandle      ModelHandle
	Input            Input
	AddSpecialTokens bool
}

// Validate checks a tokenization request.
func (r TokenizeRequest) Validate() error {
	if r.ModelHandle == "" {
		return invalid("tokenize_request.validate", "model_handle", "must not be empty")
	}
	return r.Input.Validate()
}

// TokenizeResult contains model-specific tokenization output.
type TokenizeResult struct {
	Tokens []Token
}

// Validate checks a tokenization result.
func (r TokenizeResult) Validate() error {
	for _, token := range r.Tokens {
		if err := token.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// TemplateRequest asks an adapter to apply the model chat template.
type TemplateRequest struct {
	ModelHandle         ModelHandle
	Messages            []Message
	AddGenerationPrompt bool
}

// Validate checks a template request.
func (r TemplateRequest) Validate() error {
	if r.ModelHandle == "" {
		return invalid("template_request.validate", "model_handle", "must not be empty")
	}
	if len(r.Messages) == 0 {
		return invalid("template_request.validate", "messages", "must not be empty")
	}
	for _, message := range r.Messages {
		if err := message.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// TemplateResult contains rendered model chat template text.
type TemplateResult struct {
	Text     string
	Template ChatTemplateInfo
}

// Validate checks a template result.
func (r TemplateResult) Validate() error {
	if r.Text == "" {
		return invalid("template_result.validate", "text", "must not be empty")
	}
	return nil
}

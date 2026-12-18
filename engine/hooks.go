package engine

import (
	"context"
	"fmt"
	"math"
)

// DeepHookRequest asks an open/deep adapter for internal inspection or
// modulation. Full typed hook payloads are completed in M3; this M1 scaffold
// establishes session/turn handles and metadata/units requirements.
type DeepHookRequest struct {
	ModelHandle    ModelHandle
	Session        SessionContext
	Kind           DeepHookKind
	TokenPositions []int
	Layer          string
	Subspace       string
	Strength       *float64
}

// Validate checks a deep-hook request.
func (r DeepHookRequest) Validate() error {
	if r.ModelHandle == "" {
		return invalid("deep_hook_request.validate", "model_handle", "must not be empty")
	}
	if err := r.Session.Validate(); err != nil {
		return err
	}
	if !r.Kind.Valid() {
		return invalid("deep_hook_request.validate", "kind", fmt.Sprintf("unknown deep hook kind %q", r.Kind))
	}
	for i, position := range r.TokenPositions {
		if position < 0 {
			return invalid("deep_hook_request.validate", fmt.Sprintf("token_positions[%d]", i), "must be non-negative")
		}
	}
	if r.Strength != nil && (math.IsNaN(*r.Strength) || math.IsInf(*r.Strength, 0)) {
		return invalid("deep_hook_request.validate", "strength", "must be finite")
	}
	return nil
}

// DeepHookMetadata describes shape, indexing, dtype, units/scale, provenance,
// and session/turn attribution for a deep-hook payload.
type DeepHookMetadata struct {
	Shape      []int
	Positions  []int
	VocabSize  int
	TokenIDs   []int
	DType      string
	Units      string
	Scale      string
	Layer      string
	Subspace   string
	SessionID  SessionID
	TurnID     TurnID
	Provenance Provenance
	Confidence float64
	Validation string
}

// Validate checks deep-hook metadata.
func (m DeepHookMetadata) Validate() error {
	if len(m.Shape) == 0 {
		return invalid("deep_hook_metadata.validate", "shape", "must not be empty")
	}
	for i, dim := range m.Shape {
		if dim <= 0 {
			return invalid("deep_hook_metadata.validate", fmt.Sprintf("shape[%d]", i), "must be positive")
		}
	}
	for i, position := range m.Positions {
		if position < 0 {
			return invalid("deep_hook_metadata.validate", fmt.Sprintf("positions[%d]", i), "must be non-negative")
		}
	}
	if m.VocabSize < 0 {
		return invalid("deep_hook_metadata.validate", "vocab_size", "must be non-negative")
	}
	for i, tokenID := range m.TokenIDs {
		if tokenID < 0 {
			return invalid("deep_hook_metadata.validate", fmt.Sprintf("token_ids[%d]", i), "must be non-negative")
		}
	}
	if m.DType == "" {
		return invalid("deep_hook_metadata.validate", "dtype", "must not be empty")
	}
	if m.Units == "" {
		return invalid("deep_hook_metadata.validate", "units", "must not be empty")
	}
	if m.Scale == "" {
		return invalid("deep_hook_metadata.validate", "scale", "must not be empty")
	}
	if m.SessionID == "" {
		return invalid("deep_hook_metadata.validate", "session_id", "must not be empty")
	}
	if math.IsNaN(m.Confidence) || math.IsInf(m.Confidence, 0) || m.Confidence < 0 || m.Confidence > 1 {
		return invalid("deep_hook_metadata.validate", "confidence", "must be finite and within [0,1]")
	}
	return nil
}

// DeepHookResult is a scaffolded deep-hook payload with explicit metadata.
type DeepHookResult struct {
	Kind     DeepHookKind
	Metadata DeepHookMetadata
	Values   []float64
}

// Validate checks a deep-hook result. NaN values are rejected; infinite values
// are allowed so zero-probability log-probabilities remain representable.
func (r DeepHookResult) Validate() error {
	if !r.Kind.Valid() {
		return invalid("deep_hook_result.validate", "kind", fmt.Sprintf("unknown deep hook kind %q", r.Kind))
	}
	if err := r.Metadata.Validate(); err != nil {
		return err
	}
	expected := 1
	for _, dim := range r.Metadata.Shape {
		if expected > int(^uint(0)>>1)/dim {
			return invalid("deep_hook_result.validate", "shape", "element count overflows int")
		}
		expected *= dim
	}
	if len(r.Values) != expected {
		return invalid("deep_hook_result.validate", "values", fmt.Sprintf("length %d does not match shape element count %d", len(r.Values), expected))
	}
	for i, value := range r.Values {
		if math.IsNaN(value) {
			return invalid("deep_hook_result.validate", fmt.Sprintf("values[%d]", i), "must not be NaN")
		}
	}
	return nil
}

// DeepHookProvider is an optional interface for open/deep adapters. Closed and
// shallow adapters must not expose deep hooks; runtime callers treat absence or
// refusal as a structured DEEP_HOOK_UNAVAILABLE error.
type DeepHookProvider interface {
	DeepHook(ctx context.Context, request DeepHookRequest) (DeepHookResult, error)
}

package engine

import (
	"context"
	"fmt"
	"math"
	"strings"
)

// DeepHookOperation selects inspect, restore, or apply semantics for a typed
// optional hook. An empty operation defaults to inspect.
type DeepHookOperation string

const (
	DeepHookInspect DeepHookOperation = "inspect"
	DeepHookRestore DeepHookOperation = "restore"
	DeepHookApply   DeepHookOperation = "apply"
)

// Valid reports whether o is a known operation.
func (o DeepHookOperation) Valid() bool {
	switch o {
	case DeepHookInspect, DeepHookRestore, DeepHookApply:
		return true
	default:
		return false
	}
}

// Normalized returns inspect when o is empty.
func (o DeepHookOperation) Normalized() DeepHookOperation {
	if o == "" {
		return DeepHookInspect
	}
	return o
}

// DeepHookRequest asks an open/deep adapter for typed internal inspection,
// restore, or modulation.
type DeepHookRequest struct {
	ModelHandle    ModelHandle
	Session        SessionContext
	Kind           DeepHookKind
	Operation      DeepHookOperation
	TokenPositions []int
	Layer          string
	Subspace       string
	Strength       *float64
	InputValues    []float64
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
	operation := r.Operation.Normalized()
	if !operation.Valid() {
		return invalid("deep_hook_request.validate", "operation", fmt.Sprintf("unknown deep hook operation %q", r.Operation))
	}
	if operation == DeepHookRestore && len(r.InputValues) == 0 {
		return invalid("deep_hook_request.validate", "input_values", "restore requires input values")
	}
	if operation == DeepHookInspect && len(r.InputValues) > 0 {
		return invalid("deep_hook_request.validate", "input_values", "inspect operation must not include input values")
	}
	if operation == DeepHookApply && r.Kind == DeepHookSteering && r.Strength == nil {
		return invalid("deep_hook_request.validate", "strength", "steering apply requires strength")
	}
	if operation != DeepHookApply && r.Strength != nil {
		return invalid("deep_hook_request.validate", "strength", "strength is only valid for apply operation")
	}
	for i, value := range r.InputValues {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return invalid("deep_hook_request.validate", fmt.Sprintf("input_values[%d]", i), "must be finite")
		}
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
		if m.VocabSize > 0 && tokenID >= m.VocabSize {
			return invalid("deep_hook_metadata.validate", fmt.Sprintf("token_ids[%d]", i), "must be smaller than vocab_size")
		}
	}
	if m.DType == "" {
		return invalid("deep_hook_metadata.validate", "dtype", "must not be empty")
	}
	if !validDType(m.DType) {
		return invalid("deep_hook_metadata.validate", "dtype", fmt.Sprintf("unsupported dtype %q", m.DType))
	}
	if m.Units == "" {
		return invalid("deep_hook_metadata.validate", "units", "must not be empty")
	}
	if m.Scale == "" {
		return invalid("deep_hook_metadata.validate", "scale", "must not be empty")
	}
	if err := validateUnitsScale(m.Units, m.Scale); err != nil {
		return invalid("deep_hook_metadata.validate", "units/scale", err.Error())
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
	if r.Kind == DeepHookLogits {
		if err := validateLogits(r.Metadata, r.Values); err != nil {
			return err
		}
	}
	return nil
}

func validDType(dtype string) bool {
	switch strings.ToLower(strings.TrimSpace(dtype)) {
	case "float16", "float32", "float64", "bfloat16", "int8", "uint8", "int16", "uint16",
		"int32", "uint32", "int64", "uint64", "bool":
		return true
	default:
		return false
	}
}

func validateUnitsScale(units, scale string) error {
	normalizedUnits := strings.ToLower(strings.TrimSpace(units))
	normalizedScale := strings.ToLower(strings.TrimSpace(scale))
	if normalizedUnits == "" || normalizedScale == "" {
		return fmt.Errorf("units and scale must not be empty")
	}
	if normalizedUnits == "log_probability" && strings.Contains(normalizedScale, "probability") {
		return fmt.Errorf("units %q contradicts scale %q", units, scale)
	}
	if normalizedUnits == "probability" && strings.Contains(normalizedScale, "log") {
		return fmt.Errorf("units %q contradicts scale %q", units, scale)
	}
	return nil
}

func validateLogits(metadata DeepHookMetadata, values []float64) error {
	units := strings.ToLower(strings.TrimSpace(metadata.Units))
	switch units {
	case "probability":
		for i, value := range values {
			if value < 0 || value > 1 {
				return invalid("deep_hook_result.validate", fmt.Sprintf("values[%d]", i), "probability must be within [0,1]")
			}
		}
	case "log_probability":
		for i, value := range values {
			if value > 0 {
				return invalid("deep_hook_result.validate", fmt.Sprintf("values[%d]", i), "log-probability must be non-positive")
			}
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

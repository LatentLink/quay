package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
)

// ErrorKind classifies structured engine and runtime boundary failures.
type ErrorKind string

const (
	ErrInvalidRequest  ErrorKind = "invalid_request"
	ErrNotFound        ErrorKind = "not_found"
	ErrAlreadyExists   ErrorKind = "already_exists"
	ErrUnavailable     ErrorKind = "unavailable"
	ErrUnsupported     ErrorKind = "unsupported"
	ErrCapacity        ErrorKind = "capacity"
	ErrOOM             ErrorKind = "out_of_memory"
	ErrDeviceLost      ErrorKind = "device_lost"
	ErrTimeout         ErrorKind = "timeout"
	ErrCanceled        ErrorKind = "canceled"
	ErrMalformedOutput ErrorKind = "malformed_output"
	ErrInternal        ErrorKind = "internal"
)

// Stable error codes used across the Quay boundary.
const (
	CodeInvalidRequest       = "INVALID_REQUEST"
	CodeNotFound             = "NOT_FOUND"
	CodeAlreadyExists        = "ALREADY_EXISTS"
	CodeUnavailable          = "UNAVAILABLE"
	CodeUnsupported          = "UNSUPPORTED"
	CodeCapacity             = "CAPACITY"
	CodeOOM                  = "OUT_OF_MEMORY"
	CodeDeviceLost           = "DEVICE_LOST"
	CodeTimeout              = "TIMEOUT"
	CodeCanceled             = "CANCELED"
	CodeMalformedOutput      = "MALFORMED_OUTPUT"
	CodeInternal             = "INTERNAL"
	CodeDeepHookUnavailable  = "DEEP_HOOK_UNAVAILABLE"
	CodeUndeclaredCapability = "UNDECLARED_CAPABILITY"
	CodeInvalidProbeResult   = "INVALID_PROBE_RESULT"
	CodeContained            = "CONTAINED"
)

// Valid reports whether k is a known structured error kind.
func (k ErrorKind) Valid() bool {
	switch k {
	case ErrInvalidRequest, ErrNotFound, ErrAlreadyExists, ErrUnavailable, ErrUnsupported,
		ErrCapacity, ErrOOM, ErrDeviceLost, ErrTimeout, ErrCanceled, ErrMalformedOutput, ErrInternal:
		return true
	default:
		return false
	}
}

// Error is Quay's structured engine boundary error. It carries enough context
// for the runtime and Linkport binding to map failures without leaking vendor
// error values into upper layers.
type Error struct {
	Kind      ErrorKind
	Code      string
	Op        string
	Message   string
	Cause     error
	Retryable bool
	// Estimated marks defensive classifications derived from unreliable
	// evidence (for example subprocess log inference) rather than live state.
	Estimated bool
	Details   map[string]string
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	kind := string(e.Kind)
	if e.Code != "" {
		kind += "/" + e.Code
	}
	if e.Op != "" {
		kind += " " + e.Op
	}
	message := e.Message
	if message == "" && e.Cause != nil {
		message = e.Cause.Error()
	}
	if message == "" {
		return kind
	}
	if e.Cause != nil && e.Cause.Error() != message {
		return fmt.Sprintf("%s: %s: %v", kind, message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", kind, message)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// Validate checks that the error carries a known kind and useful context.
func (e *Error) Validate() error {
	if e == nil {
		return invalid("error.validate", "error", "must not be nil")
	}
	if !e.Kind.Valid() {
		return invalid("error.validate", "kind", fmt.Sprintf("unknown error kind %q", e.Kind))
	}
	if e.Op == "" {
		return invalid("error.validate", "op", "must not be empty")
	}
	if e.Message == "" {
		return invalid("error.validate", "message", "must not be empty")
	}
	return nil
}

// ErrorOption customizes a structured Error.
type ErrorOption func(*Error)

// WithCause attaches an underlying cause while preserving errors.Is/As chains.
func WithCause(err error) ErrorOption {
	return func(e *Error) { e.Cause = err }
}

// WithRetryable marks whether a caller may safely retry the operation.
func WithRetryable(retryable bool) ErrorOption {
	return func(e *Error) { e.Retryable = retryable }
}

// WithEstimated marks the classification as estimated/unverified fallback.
func WithEstimated(estimated bool) ErrorOption {
	return func(e *Error) { e.Estimated = estimated }
}

// WithDetail adds structured boundary context without leaking vendor DTOs.
func WithDetail(key, value string) ErrorOption {
	return func(e *Error) {
		if e.Details == nil {
			e.Details = make(map[string]string)
		}
		e.Details[key] = value
	}
}

// NewError constructs a structured error with a known kind and code.
func NewError(kind ErrorKind, code, op, message string, opts ...ErrorOption) *Error {
	e := &Error{Kind: kind, Code: code, Op: op, Message: message}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	return e
}

// NewDeepHookUnavailableError constructs the standard deep-hook refusal error.
func NewDeepHookUnavailableError(op, reason string) *Error {
	if reason == "" {
		reason = "deep hook unavailable"
	}
	return NewError(ErrUnavailable, CodeDeepHookUnavailable, op, reason, WithDetail("reason", reason))
}

// AsError extracts a structured Error from an error chain.
func AsError(err error) (*Error, bool) {
	if err == nil {
		return nil, false
	}
	structured, ok := errors.AsType[*Error](err)
	if !ok || structured == nil {
		return nil, false
	}
	return structured, true
}

// HasCode reports whether err contains a structured Error with the given code.
func HasCode(err error, code string) bool {
	structured, ok := AsError(err)
	return ok && structured.Code == code
}

// IsDeepHookUnavailable reports whether err is a deep-hook refusal.
func IsDeepHookUnavailable(err error) bool {
	return HasCode(err, CodeDeepHookUnavailable)
}

// MapError converts arbitrary adapter or context errors into a structured
// engine error while preserving cancellation and deadline semantics.
func MapError(op string, err error) *Error {
	if err == nil {
		return nil
	}
	if structured, ok := AsError(err); ok {
		cloned := *structured
		if cloned.Op == "" {
			cloned.Op = op
		}
		cloned.Details = maps.Clone(structured.Details)
		return &cloned
	}
	switch {
	case errors.Is(err, context.Canceled):
		return NewError(ErrCanceled, CodeCanceled, op, "operation canceled", WithCause(err))
	case errors.Is(err, context.DeadlineExceeded):
		return NewError(ErrTimeout, CodeTimeout, op, "operation deadline exceeded", WithCause(err))
	default:
		return NewError(ErrInternal, CodeInternal, op, "engine operation failed", WithCause(err))
	}
}

// ContextError returns a structured cancellation/deadline error when ctx is
// already done, or nil otherwise.
func ContextError(ctx context.Context, op string) *Error {
	if ctx == nil {
		return invalid(op, "context", "must not be nil")
	}
	ctxErr := ctx.Err()
	if ctxErr == nil {
		return nil
	}
	structured := MapError(op, ctxErr)
	if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, ctxErr) {
		structured.Cause = errors.Join(ctxErr, cause)
	}
	return structured
}

func invalid(op, field, message string) *Error {
	return NewError(ErrInvalidRequest, CodeInvalidRequest, op, fmt.Sprintf("%s: %s", field, message))
}

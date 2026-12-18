package engine

import (
	"context"
	"fmt"
	"math"
	"time"
)

// InputPart is one modality-specific piece of model input.
type InputPart struct {
	Modality Modality
	Text     string
	Data     []byte
	MIMEType string
	Name     string
}

// Validate checks an input part.
func (p InputPart) Validate() error {
	if !p.Modality.Valid() {
		return invalid("input_part.validate", "modality", fmt.Sprintf("unknown modality %q", p.Modality))
	}
	if p.Modality == ModalityText {
		if p.Text == "" {
			return invalid("input_part.validate", "text", "must not be empty for text modality")
		}
		return nil
	}
	if len(p.Data) == 0 && p.Name == "" {
		return invalid("input_part.validate", "data", "must set data or name for non-text modality")
	}
	return nil
}

// Input is the complete input for tokenization, templating, or generation.
type Input struct {
	Parts []InputPart
}

// Validate checks an input value.
func (i Input) Validate() error {
	if len(i.Parts) == 0 {
		return invalid("input.validate", "parts", "must not be empty")
	}
	for _, part := range i.Parts {
		if err := part.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Message is one role-tagged context or chat message.
type Message struct {
	Role       string
	Parts      []InputPart
	Provenance Provenance
}

// Validate checks a message.
func (m Message) Validate() error {
	if m.Role == "" {
		return invalid("message.validate", "role", "must not be empty")
	}
	if len(m.Parts) == 0 {
		return invalid("message.validate", "parts", "must not be empty")
	}
	for _, part := range m.Parts {
		if err := part.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// SessionContext carries session/turn/context/KV handles across the boundary.
// MemoryScope namespaces runtime-owned session state; adapters that keep
// prompt/prefix, KV, grammar, or on-disk caches must include both SessionID and
// MemoryScope in their cache keys (or disable caches) to avoid cross-agent
// bleed.
type SessionContext struct {
	SessionID    SessionID
	TurnID       TurnID
	ContextRefs  []ContextRef
	KVHandle     KVHandle
	RoleStateRef string
	MemoryScope  string
}

// Validate checks session/context handles.
func (c SessionContext) Validate() error {
	if c.SessionID == "" {
		return invalid("session_context.validate", "session_id", "must not be empty")
	}
	for i, ref := range c.ContextRefs {
		if ref == "" {
			return invalid("session_context.validate", fmt.Sprintf("context_refs[%d]", i), "must not be empty")
		}
	}
	return nil
}

// PromptCacheMode controls prompt/prefix cache use for a request.
type PromptCacheMode string

const (
	PromptCacheDefault  PromptCacheMode = "default"
	PromptCacheDisabled PromptCacheMode = "disabled"
	PromptCacheSession  PromptCacheMode = "session"
)

// Valid reports whether m is a known prompt-cache mode.
func (m PromptCacheMode) Valid() bool {
	switch m {
	case PromptCacheDefault, PromptCacheDisabled, PromptCacheSession:
		return true
	default:
		return false
	}
}

// Normalized returns the default mode when m is unset.
func (m PromptCacheMode) Normalized() PromptCacheMode {
	if m == "" {
		return PromptCacheDefault
	}
	return m
}

// CacheRequest controls cache use for one generation request.
type CacheRequest struct {
	PromptCache PromptCacheMode
}

// Validate checks a cache request.
func (c CacheRequest) Validate() error {
	if c.PromptCache != "" && !c.PromptCache.Valid() {
		return invalid("cache_request.validate", "prompt_cache", fmt.Sprintf("unknown prompt cache mode %q", c.PromptCache))
	}
	return nil
}

// CacheReport reports effective cache scope, enforcement receipt, and reuse for
// one request. PromptCacheEnforced and PromptCachePartition are implementing-
// layer receipt fields: an adapter/transport must prove the enforced partition
// identity instead of fabricating scope from the request.
type CacheReport struct {
	PromptCacheScope        CacheScope
	PromptCacheHit          bool
	PromptCacheReusedTokens int
	PromptCacheEnforced     bool
	PromptCachePartition    string
	PromptCacheReason       string
}

// Validate checks a cache report.
func (r CacheReport) Validate() error {
	if !r.PromptCacheScope.Valid() {
		return invalid("cache_report.validate", "prompt_cache_scope", fmt.Sprintf("invalid cache scope %q", r.PromptCacheScope))
	}
	if r.PromptCacheReusedTokens < 0 {
		return invalid("cache_report.validate", "prompt_cache_reused_tokens", "must be non-negative")
	}
	if r.PromptCacheScope == CacheScopeDisabled && (r.PromptCacheHit || r.PromptCacheReusedTokens != 0) {
		return invalid("cache_report.validate", "prompt_cache", "disabled cache must not report hits or reused tokens")
	}
	if r.PromptCacheScope == CacheScopeDisabled && r.PromptCacheEnforced {
		return invalid("cache_report.validate", "prompt_cache_enforced", "disabled cache must not claim enforcement")
	}
	if r.PromptCacheEnforced {
		if r.PromptCacheScope == CacheScopeDisabled {
			return invalid("cache_report.validate", "prompt_cache_scope", "enforced cache must not be disabled")
		}
		if r.PromptCachePartition == "" {
			return invalid("cache_report.validate", "prompt_cache_partition", "enforced cache must report partition identity")
		}
	} else {
		if r.PromptCacheHit || r.PromptCacheReusedTokens != 0 {
			return invalid("cache_report.validate", "prompt_cache", "unproven cache must not report hits or reused tokens")
		}
		if r.PromptCacheScope != CacheScopeDisabled && r.PromptCacheReason == "" {
			return invalid("cache_report.validate", "prompt_cache_reason", "claimed-but-unenforced cache must report a reason")
		}
		if r.PromptCachePartition != "" {
			return invalid("cache_report.validate", "prompt_cache_partition", "unproven cache must not report a partition identity")
		}
	}
	return nil
}

// DegradationRecord records an observable context/output truncation or clamp.
type DegradationRecord struct {
	Policy          string
	KeptTokens      int
	DiscardedTokens int
	Clamps          []string
	Reason          string
}

// Validate checks a degradation record.
func (r DegradationRecord) Validate() error {
	if r.Policy == "" {
		return invalid("degradation_record.validate", "policy", "must not be empty")
	}
	if r.KeptTokens < 0 {
		return invalid("degradation_record.validate", "kept_tokens", "must be non-negative")
	}
	if r.DiscardedTokens < 0 {
		return invalid("degradation_record.validate", "discarded_tokens", "must be non-negative")
	}
	if r.Reason == "" {
		return invalid("degradation_record.validate", "reason", "must not be empty")
	}
	for i, clamp := range r.Clamps {
		if clamp == "" {
			return invalid("degradation_record.validate", fmt.Sprintf("clamps[%d]", i), "must not be empty")
		}
	}
	return nil
}

// GenerationConfig contains sampling and generation parameters.
type GenerationConfig struct {
	Temperature float64
	TopP        float64
	TopK        int
	MaxTokens   int
	Stop        []string
	Seed        *int64
}

// Validate checks generation parameters.
func (c GenerationConfig) Validate() error {
	if !finiteNonNegative(c.Temperature) {
		return invalid("generation_config.validate", "temperature", "must be finite and non-negative")
	}
	if math.IsNaN(c.TopP) || math.IsInf(c.TopP, 0) || c.TopP < 0 || c.TopP > 1 {
		return invalid("generation_config.validate", "top_p", "must be finite and within [0,1]")
	}
	if c.TopK < 0 {
		return invalid("generation_config.validate", "top_k", "must be non-negative")
	}
	if c.MaxTokens < 0 {
		return invalid("generation_config.validate", "max_tokens", "must be non-negative")
	}
	for i, stop := range c.Stop {
		if stop == "" {
			return invalid("generation_config.validate", fmt.Sprintf("stop[%d]", i), "must not be empty")
		}
	}
	return nil
}

// Usage reports token accounting for a request.
type Usage struct {
	InputTokens  int
	OutputTokens int
	TotalTokens  int
	Estimated    bool
}

// Validate checks token accounting.
func (u Usage) Validate() error {
	if u.InputTokens < 0 || u.OutputTokens < 0 || u.TotalTokens < 0 {
		return invalid("usage.validate", "tokens", "must be non-negative")
	}
	if u.TotalTokens != u.InputTokens+u.OutputTokens {
		return invalid("usage.validate", "total_tokens", "must equal input_tokens + output_tokens")
	}
	return nil
}

// FinishReason describes why generation ended.
type FinishReason string

const (
	FinishReasonStop     FinishReason = "stop"
	FinishReasonLength   FinishReason = "length"
	FinishReasonCanceled FinishReason = "canceled"
	FinishReasonError    FinishReason = "error"
)

// Valid reports whether r is a known finish reason.
func (r FinishReason) Valid() bool {
	switch r {
	case FinishReasonStop, FinishReasonLength, FinishReasonCanceled, FinishReasonError:
		return true
	default:
		return false
	}
}

// AppliedGeneration records the effective generation configuration reported by
// an engine adapter.
type AppliedGeneration struct {
	ModelID          ModelID
	ModelVersion     string
	EngineVersion    string
	EngineBuild      string
	Seed             *int64
	Temperature      float64
	TopP             float64
	MaxTokens        int
	Template         ChatTemplateInfo
	PromptCacheScope CacheScope
	ContextWindow    int
}

// Validate checks applied generation metadata.
func (a AppliedGeneration) Validate() error {
	if a.ModelID == "" {
		return invalid("applied_generation.validate", "model_id", "must not be empty")
	}
	if a.ModelVersion == "" {
		return invalid("applied_generation.validate", "model_version", "must not be empty")
	}
	if a.EngineVersion == "" {
		return invalid("applied_generation.validate", "engine_version", "must not be empty")
	}
	if !a.PromptCacheScope.Valid() {
		return invalid("applied_generation.validate", "prompt_cache_scope", fmt.Sprintf("invalid cache scope %q", a.PromptCacheScope))
	}
	if a.ContextWindow < 0 {
		return invalid("applied_generation.validate", "context_window", "must be non-negative")
	}
	return nil
}

// GenerationStats bundles usage, cache, degradation, applied configuration, and
// determinism metadata for one generation.
type GenerationStats struct {
	Usage       Usage
	Cache       CacheReport
	Degradation []DegradationRecord
	Applied     AppliedGeneration
	Determinism DeterminismInfo
}

// Validate checks generation stats.
func (s GenerationStats) Validate() error {
	if err := s.Usage.Validate(); err != nil {
		return err
	}
	if err := s.Cache.Validate(); err != nil {
		return err
	}
	if err := s.Applied.Validate(); err != nil {
		return err
	}
	if s.Applied.PromptCacheScope != s.Cache.PromptCacheScope {
		return invalid("generation_stats.validate", "applied.prompt_cache_scope",
			fmt.Sprintf("applied cache scope %q does not match cache report scope %q", s.Applied.PromptCacheScope, s.Cache.PromptCacheScope))
	}
	for _, record := range s.Degradation {
		if err := record.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// GenerateRequest asks an engine adapter to generate output.
type GenerateRequest struct {
	RequestID   RequestID
	ModelHandle ModelHandle
	Session     SessionContext
	Context     []Message
	Input       Input
	Config      GenerationConfig
	Cache       CacheRequest
	Provenance  Provenance
	// Priority and Deadline are runtime-local admission hints; higher Priority
	// values are served first. They do not imply mission/authority policy.
	Priority int
	Deadline time.Time
}

// Validate checks a generation request.
func (r GenerateRequest) Validate() error {
	if r.RequestID == "" {
		return invalid("generate_request.validate", "request_id", "must not be empty")
	}
	if r.ModelHandle == "" {
		return invalid("generate_request.validate", "model_handle", "must not be empty")
	}
	if err := r.Session.Validate(); err != nil {
		return err
	}
	for _, message := range r.Context {
		if err := message.Validate(); err != nil {
			return err
		}
	}
	if err := r.Input.Validate(); err != nil {
		return err
	}
	if err := r.Config.Validate(); err != nil {
		return err
	}
	return r.Cache.Validate()
}

// GenerationResult is a non-streaming generation result.
type GenerationResult struct {
	RequestID    RequestID
	ModelHandle  ModelHandle
	SessionID    SessionID
	TurnID       TurnID
	Output       string
	Tokens       []Token
	FinishReason FinishReason
	Stats        GenerationStats
	Provenance   Provenance
}

// Validate checks a generation result.
func (r GenerationResult) Validate() error {
	if r.RequestID == "" {
		return invalid("generation_result.validate", "request_id", "must not be empty")
	}
	if r.ModelHandle == "" {
		return invalid("generation_result.validate", "model_handle", "must not be empty")
	}
	if r.SessionID == "" {
		return invalid("generation_result.validate", "session_id", "must not be empty")
	}
	if !r.FinishReason.Valid() {
		return invalid("generation_result.validate", "finish_reason", fmt.Sprintf("unknown finish reason %q", r.FinishReason))
	}
	for _, token := range r.Tokens {
		if err := token.Validate(); err != nil {
			return err
		}
	}
	return r.Stats.Validate()
}

// StreamFrameKind identifies a streaming frame.
type StreamFrameKind string

const (
	StreamFrameDelta    StreamFrameKind = "delta"
	StreamFrameTerminal StreamFrameKind = "terminal"
)

// Valid reports whether k is a known stream frame kind.
func (k StreamFrameKind) Valid() bool {
	return k == StreamFrameDelta || k == StreamFrameTerminal
}

// StreamFrame is one incremental or terminal streaming frame.
type StreamFrame struct {
	RequestID    RequestID
	Sequence     int
	Kind         StreamFrameKind
	TextDelta    string
	Token        *Token
	FinishReason FinishReason
	Stats        *GenerationStats
}

// Validate checks a stream frame.
func (f StreamFrame) Validate() error {
	if f.RequestID == "" {
		return invalid("stream_frame.validate", "request_id", "must not be empty")
	}
	if f.Sequence < 0 {
		return invalid("stream_frame.validate", "sequence", "must be non-negative")
	}
	if !f.Kind.Valid() {
		return invalid("stream_frame.validate", "kind", fmt.Sprintf("unknown stream frame kind %q", f.Kind))
	}
	if f.Token != nil {
		if err := f.Token.Validate(); err != nil {
			return err
		}
	}
	switch f.Kind {
	case StreamFrameDelta:
		if f.TextDelta == "" && f.Token == nil {
			return invalid("stream_frame.validate", "delta", "must include text_delta or token")
		}
	case StreamFrameTerminal:
		if !f.FinishReason.Valid() {
			return invalid("stream_frame.validate", "finish_reason", fmt.Sprintf("unknown finish reason %q", f.FinishReason))
		}
		if f.Stats == nil {
			return invalid("stream_frame.validate", "stats", "terminal frame requires stats")
		}
		if err := f.Stats.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Stream is an incremental generation stream. Next returns frames until a
// terminal frame is delivered, then io.EOF; after Close it returns io.EOF.
// Next is single-consumer: callers should not invoke it concurrently on the
// same stream, while Close may be called concurrently to unblock a pending Next.
// Cancellation/deadline failures are returned as structured errors. Close
// releases adapter resources and is idempotent. Adapters with blocking Next
// implementations should make Close/context cancellation unblock reads where
// supported; callers should cancel via context when a Next call may block.
type Stream interface {
	Next() (StreamFrame, error)
	Close() error
}

// GenerateStream calls an adapter stream and validates the returned stream.
func GenerateStream(ctx context.Context, adapter Engine, request GenerateRequest) (Stream, error) {
	if ctx == nil {
		return nil, invalid("stream", "context", "must not be nil")
	}
	if err := request.Validate(); err != nil {
		return nil, err
	}
	stream, err := adapter.Stream(ctx, request)
	if err != nil {
		return nil, MapError("stream", err)
	}
	if stream == nil {
		return nil, NewError(ErrMalformedOutput, CodeMalformedOutput, "stream", "engine returned nil stream")
	}
	return stream, nil
}

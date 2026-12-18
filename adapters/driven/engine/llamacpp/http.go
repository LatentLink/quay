package llamacpp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	json "encoding/json/v2"

	"github.com/LatentLink/quay/engine"
)

const maxHTTPResponseBytes = 32 << 20

// HTTPConfig configures the loopback-only HTTP bridge to llama.cpp server.
type HTTPConfig struct {
	BaseURL string
	Model   string
	Version string
	Build   string
	Clock   func() time.Time
	// Timeout bounds connection establishment and response-header wait for each
	// HTTP request (zero uses DefaultHTTPTimeout; negative is invalid). It does
	// not cap total stream/body duration; callers bound total generation with
	// context deadlines/runtime/binding deadlines. Configurable local policy.
	Timeout time.Duration
}

// DefaultHTTPTimeout bounds connect/response-header wait when unset.
const DefaultHTTPTimeout = 30 * time.Second

// HTTPProtocol is a thin loopback-only HTTP bridge to an upstream llama.cpp
// server (no proxy, no inherited credentials, no implicit external egress).
type HTTPProtocol struct {
	baseURL string
	model   string
	client  *http.Client
	version string
	build   string
	now     func() time.Time
}

// NewHTTPProtocol constructs an HTTP bridge restricted to loopback addresses.
func NewHTTPProtocol(cfg HTTPConfig) (*HTTPProtocol, error) {
	baseURL, err := validateLoopbackBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("llamacpp: model identity is required for pinned server verification")
	}
	if cfg.Timeout < 0 {
		return nil, fmt.Errorf("llamacpp: timeout must not be negative")
	}
	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = DefaultHTTPTimeout
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	version := cfg.Version
	if version == "" {
		version = "unknown"
	}
	build := cfg.Build
	if build == "" {
		build = "quay-llamacpp"
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
		DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
		ResponseHeaderTimeout: timeout,
	}
	return &HTTPProtocol{
		baseURL: baseURL,
		model:   cfg.Model,
		client: &http.Client{
			Transport: transport,
			// No client-wide Timeout: it would cap total SSE stream duration.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		version: version,
		build:   build,
		now:     func() time.Time { return clock().UTC() },
	}, nil
}

func validateLoopbackBaseURL(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("llamacpp: base URL is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("llamacpp: invalid base URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("llamacpp: base URL scheme must be http or https")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("llamacpp: base URL must not contain userinfo/query/fragment")
	}
	host := parsed.Hostname()
	if host == "" {
		return "", fmt.Errorf("llamacpp: base URL host is required")
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("llamacpp: base URL host %q must be a literal loopback IP", host)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	if parsed.Path != "" {
		return "", fmt.Errorf("llamacpp: base URL must not include a path")
	}
	return parsed.String(), nil
}

// Load verifies the upstream server is reachable and ready.
func (p *HTTPProtocol) Load(ctx context.Context, request engine.LoadRequest) (engine.Info, []engine.ResourceUsage, []engine.DeviceInfo, error) {
	if request.Model.ID != "" && request.Model.ID != engine.ModelID(p.model) {
		return engine.Info{}, nil, nil, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "load",
			fmt.Sprintf("llama.cpp server is configured for model %q, not %q", p.model, request.Model.ID))
	}
	status, reason, err := p.Health(ctx, "")
	if err != nil {
		return engine.Info{}, nil, nil, err
	}
	if status != engine.HealthReady {
		return engine.Info{}, nil, nil, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "load",
			"llama.cpp server is not ready: "+reason)
	}
	return engine.Info{Name: "llamacpp", Version: p.version, Build: p.build, ContractVersion: engine.ContractVersion}, nil, nil, nil
}

// WarmUp verifies upstream readiness.
func (p *HTTPProtocol) WarmUp(ctx context.Context, handle engine.ModelHandle) error {
	status, reason, err := p.Health(ctx, handle)
	if err != nil {
		return err
	}
	if status != engine.HealthReady {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "warmup", "llama.cpp server is not ready: "+reason)
	}
	return nil
}

// Unload is a no-op for an externally managed server; subprocess lifecycle is
// owned by the launcher/process boundary.
func (p *HTTPProtocol) Unload(context.Context, engine.ModelHandle) error { return nil }

// Shutdown is a no-op for an externally managed server.
func (p *HTTPProtocol) Shutdown(context.Context) error { return nil }

// Health checks /health without copying upstream log text into errors.
func (p *HTTPProtocol) Health(ctx context.Context, _ engine.ModelHandle) (engine.HealthStatus, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/health", nil)
	if err != nil {
		return "", "", engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "health", "invalid health request")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return "", "", mapTransportError("health", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch resp.StatusCode {
	case http.StatusOK:
		return engine.HealthReady, "", nil
	case http.StatusServiceUnavailable, http.StatusAccepted, http.StatusNoContent:
		return engine.HealthNotReady, "llama.cpp server is loading or has no slot", nil
	default:
		return "", "", httpStatusError("health", resp.StatusCode)
	}
}

// Resources returns an empty valid report; detailed device/resource mapping is
// provided by injected Protocol implementations or a future llama.cpp endpoint.
func (p *HTTPProtocol) Resources(context.Context, engine.ModelHandle) ([]engine.ResourceUsage, []engine.DeviceInfo, error) {
	return nil, nil, nil
}

// Tokenize calls the server's /tokenize endpoint.
func (p *HTTPProtocol) Tokenize(ctx context.Context, _ engine.ModelHandle, request engine.TokenizeRequest) (engine.TokenizeResult, error) {
	var chunks []string
	for _, part := range request.Input.Parts {
		if part.Modality != engine.ModalityText {
			return engine.TokenizeResult{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "tokenize",
				"llama.cpp HTTP bridge tokenizes text inputs only")
		}
		chunks = append(chunks, part.Text)
	}
	var response struct {
		Tokens []int `json:"tokens"`
	}
	if err := p.postJSON(ctx, "/tokenize", map[string]any{"content": strings.Join(chunks, " ")}, &response); err != nil {
		return engine.TokenizeResult{}, err
	}
	result := engine.TokenizeResult{Tokens: make([]engine.Token, 0, len(response.Tokens))}
	for _, id := range response.Tokens {
		result.Tokens = append(result.Tokens, engine.Token{ID: id})
	}
	if err := result.Validate(); err != nil {
		return engine.TokenizeResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "tokenize", "invalid llama.cpp tokenize response", engine.WithCause(err))
	}
	return result, nil
}

// ApplyChatTemplate calls the server's /apply-template endpoint.
func (p *HTTPProtocol) ApplyChatTemplate(ctx context.Context, _ engine.ModelHandle, request engine.TemplateRequest) (engine.TemplateResult, error) {
	messages := make([]map[string]string, 0, len(request.Messages))
	for _, message := range request.Messages {
		content, err := textContent(message.Parts)
		if err != nil {
			return engine.TemplateResult{}, err
		}
		messages = append(messages, map[string]string{
			"role":    message.Role,
			"content": content,
		})
	}
	var response struct {
		Prompt string `json:"prompt"`
	}
	if err := p.postJSON(ctx, "/apply-template", map[string]any{
		"messages":              messages,
		"add_generation_prompt": request.AddGenerationPrompt,
	}, &response); err != nil {
		return engine.TemplateResult{}, err
	}
	if response.Prompt == "" {
		return engine.TemplateResult{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "apply_chat_template", "llama.cpp template response is empty")
	}
	return engine.TemplateResult{Text: response.Prompt}, nil
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIRequest struct {
	Model       string          `json:"model,omitempty"`
	Messages    []openAIMessage `json:"messages"`
	Temperature float64         `json:"temperature"`
	TopP        float64         `json:"top_p,omitempty"`
	TopK        int             `json:"top_k,omitempty"`
	MaxTokens   int             `json:"max_tokens,omitempty"`
	Stop        []string        `json:"stop,omitempty"`
	Seed        *int64          `json:"seed,omitempty"`
	Stream      bool            `json:"stream"`
	CachePrompt bool            `json:"cache_prompt"`
	User        string          `json:"user,omitempty"`
}

type openAIResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func (p *HTTPProtocol) openAIRequest(request CompletionRequest, stream bool) openAIRequest {
	messages := make([]openAIMessage, 0, len(request.Messages))
	for _, message := range request.Messages {
		messages = append(messages, openAIMessage(message))
	}
	body := openAIRequest{
		Model:       p.model,
		Messages:    messages,
		Temperature: request.Config.Temperature,
		TopP:        request.Config.TopP,
		TopK:        request.Config.TopK,
		MaxTokens:   request.Config.MaxTokens,
		Stop:        request.Config.Stop,
		Stream:      stream,
		// The HTTP protocol does not transmit a cache partition key; cache
		// prompt reuse is always disabled and reported honestly.
		CachePrompt: false,
		User:        request.SessionKey,
	}
	if request.Config.Seed != nil {
		body.Seed = new(*request.Config.Seed)
	}
	return body
}

// Complete calls the OpenAI-compatible chat completions endpoint.
func (p *HTTPProtocol) Complete(ctx context.Context, _ engine.ModelHandle, request CompletionRequest) (CompletionResponse, error) {
	if request.CacheEnabled {
		return CompletionResponse{}, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "generate",
			"llama.cpp HTTP protocol has no validated cache partition transport")
	}
	var response openAIResponse
	if err := p.postJSON(ctx, "/v1/chat/completions", p.openAIRequest(request, false), &response); err != nil {
		return CompletionResponse{}, err
	}
	if len(response.Choices) == 0 {
		return CompletionResponse{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate", "llama.cpp response had no choices")
	}
	choice := response.Choices[0]
	finish, ok := mapFinishReason(choice.FinishReason)
	if !ok {
		return CompletionResponse{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate",
			"llama.cpp response had unknown finish_reason")
	}
	usage := engine.Usage{
		InputTokens: response.Usage.PromptTokens, OutputTokens: response.Usage.CompletionTokens,
		TotalTokens: response.Usage.TotalTokens,
	}
	if response.Model == "" {
		return CompletionResponse{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate", "llama.cpp response omitted served model identity")
	}
	if response.Model != p.model {
		return CompletionResponse{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "generate",
			fmt.Sprintf("llama.cpp served model mismatch: got %q, pinned %q", response.Model, p.model))
	}
	return CompletionResponse{
		Output: choice.Message.Content, FinishReason: finish, Usage: usage, Model: response.Model,
		Cache: engine.CacheReport{PromptCacheScope: engine.CacheScopeDisabled, PromptCacheReason: "HTTP protocol does not transmit cache partition keys"},
	}, nil
}

// Stream calls the streaming chat completions endpoint and exposes SSE chunks.
func (p *HTTPProtocol) Stream(ctx context.Context, _ engine.ModelHandle, request CompletionRequest) (CompletionStream, error) {
	if request.CacheEnabled {
		return nil, engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, "stream",
			"llama.cpp HTTP protocol has no validated cache partition transport")
	}
	payload, err := json.Marshal(p.openAIRequest(request, true))
	if err != nil {
		return nil, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "stream", "failed to encode llama.cpp request")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "stream", "invalid llama.cpp stream request")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, mapTransportError("stream", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return nil, httpStatusErrorWithBody("stream", resp.StatusCode, body)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 1024<<10)
	return &httpCompletionStream{
		body: resp.Body, scanner: scanner, model: p.model,
		cache: engine.CacheReport{PromptCacheScope: engine.CacheScopeDisabled, PromptCacheReason: "HTTP protocol does not transmit cache partition keys"},
	}, nil
}

func (p *HTTPProtocol) postJSON(ctx context.Context, path string, payload, target any) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "llamacpp", "failed to encode llama.cpp request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+path, bytes.NewReader(encoded))
	if err != nil {
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "llamacpp", "invalid llama.cpp request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return mapTransportError("llamacpp", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return httpStatusErrorWithBody("llamacpp", resp.StatusCode, body)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBytes))
	if err != nil {
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "llamacpp", "failed to read llama.cpp response")
	}
	if err := json.Unmarshal(body, target); err != nil {
		return engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "llamacpp", "llama.cpp response was not valid JSON")
	}
	return nil
}

func mapTransportError(op string, err error) *engine.Error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return engine.MapError(op, err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return engine.NewError(engine.ErrTimeout, engine.CodeTimeout, op, "llama.cpp server request timed out")
	}
	// Never copy upstream process/log text into the structured error.
	return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op, "llama.cpp server request failed")
}

func httpStatusError(op string, status int) *engine.Error {
	return httpStatusErrorWithBody(op, status, nil)
}

func httpStatusErrorWithBody(op string, status int, body []byte) *engine.Error {
	httpStatus := strconv.Itoa(status)
	if kind, code, message, ok := classifyStructuredErrorBody(body); ok {
		return engine.NewError(kind, code, op, message, engine.WithDetail("http_status", httpStatus))
	}
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, op, "llama.cpp server rejected request", engine.WithDetail("http_status", httpStatus))
	case status == http.StatusNotFound:
		return engine.NewError(engine.ErrUnsupported, engine.CodeUnsupported, op, "llama.cpp server endpoint/capability unavailable", engine.WithDetail("http_status", httpStatus))
	case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable:
		return engine.NewError(engine.ErrCapacity, engine.CodeCapacity, op, "llama.cpp server capacity/slot unavailable", engine.WithDetail("http_status", httpStatus))
	case status >= 500:
		return engine.NewError(engine.ErrInternal, engine.CodeInternal, op, "llama.cpp server failed", engine.WithDetail("http_status", httpStatus))
	default:
		return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, op, "llama.cpp server request failed", engine.WithDetail("http_status", httpStatus))
	}
}

// classifyStructuredErrorBody maps only a strict allowlist of structured error
// type/code enums. Free-text upstream messages/logs are never copied.
func classifyStructuredErrorBody(body []byte) (engine.ErrorKind, string, string, bool) {
	if len(body) == 0 {
		return "", "", "", false
	}
	var decoded struct {
		Error struct {
			Type string `json:"type"`
			Code string `json:"code"`
		} `json:"error"`
		Type string `json:"type"`
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return "", "", "", false
	}
	signal := strings.ToLower(strings.TrimSpace(decoded.Error.Type))
	if signal == "" {
		signal = strings.ToLower(strings.TrimSpace(decoded.Error.Code))
	}
	if signal == "" {
		signal = strings.ToLower(strings.TrimSpace(decoded.Type))
	}
	if signal == "" {
		signal = strings.ToLower(strings.TrimSpace(decoded.Code))
	}
	switch signal {
	case "out_of_memory", "oom", "memory_exhausted":
		return engine.ErrOOM, engine.CodeOOM, "llama.cpp server reported out of memory", true
	case "device_lost", "device_error", "gpu_lost", "no_device":
		return engine.ErrDeviceLost, engine.CodeDeviceLost, "llama.cpp server reported device failure", true
	case "no_slot", "capacity", "rate_limit", "server_busy":
		return engine.ErrCapacity, engine.CodeCapacity, "llama.cpp server capacity/slot unavailable", true
	default:
		return "", "", "", false
	}
}

func mapFinishReason(reason string) (engine.FinishReason, bool) {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "", "stop", "tool_calls", "function_call":
		return engine.FinishReasonStop, true
	case "length", "max_tokens":
		return engine.FinishReasonLength, true
	case "canceled", "cancelled":
		return engine.FinishReasonCanceled, true
	case "error", "content_filter":
		return engine.FinishReasonError, true
	default:
		return "", false
	}
}

type httpCompletionStream struct {
	body        io.ReadCloser
	scanner     *bufio.Scanner
	model       string
	cache       engine.CacheReport
	mu          sync.Mutex
	closed      bool
	terminal    bool
	sawTerminal bool
	seenModel   string
	finish      engine.FinishReason
	usage       engine.Usage
}

func (s *httpCompletionStream) Recv() (CompletionChunk, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return CompletionChunk{}, io.EOF
	}
	s.mu.Unlock()
	for s.scanner.Scan() {
		line := strings.TrimSpace(s.scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			return s.terminalChunk(true)
		}
		var response openAIResponse
		if err := json.Unmarshal([]byte(data), &response); err != nil {
			return CompletionChunk{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream", "llama.cpp stream chunk was not valid JSON")
		}
		if response.Model != "" {
			if response.Model != s.model {
				return CompletionChunk{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream",
					fmt.Sprintf("llama.cpp served model mismatch: got %q, pinned %q", response.Model, s.model))
			}
			s.seenModel = response.Model
		}
		if len(response.Choices) > 0 {
			choice := response.Choices[0]
			if choice.FinishReason != "" {
				finish, ok := mapFinishReason(choice.FinishReason)
				if !ok {
					return CompletionChunk{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream", "llama.cpp stream had unknown finish_reason")
				}
				s.finish = finish
				s.sawTerminal = true
			}
			if response.Usage.PromptTokens != 0 || response.Usage.CompletionTokens != 0 || response.Usage.TotalTokens != 0 {
				s.usage = engine.Usage{
					InputTokens: response.Usage.PromptTokens, OutputTokens: response.Usage.CompletionTokens,
					TotalTokens: response.Usage.TotalTokens,
				}
			}
			if choice.Delta.Content != "" {
				return CompletionChunk{Text: choice.Delta.Content, Model: s.seenModel}, nil
			}
		}
	}
	if err := s.scanner.Err(); err != nil {
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if closed {
			return CompletionChunk{}, io.EOF
		}
		return CompletionChunk{}, mapTransportError("stream", err)
	}
	return s.terminalChunk(false)
}

func (s *httpCompletionStream) terminalChunk(doneMarker bool) (CompletionChunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.terminal {
		return CompletionChunk{}, io.EOF
	}
	if !s.sawTerminal && !doneMarker {
		s.terminal = true
		return CompletionChunk{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream",
			"llama.cpp stream ended without a terminal finish_reason or DONE marker")
	}
	if s.seenModel != s.model {
		s.terminal = true
		return CompletionChunk{}, engine.NewError(engine.ErrMalformedOutput, engine.CodeMalformedOutput, "stream",
			"llama.cpp stream omitted served model identity")
	}
	s.terminal = true
	finish := s.finish
	if finish == "" {
		finish = engine.FinishReasonStop
	}
	return CompletionChunk{Done: true, FinishReason: finish, Usage: s.usage, Cache: s.cache, Model: s.seenModel}, nil
}

func (s *httpCompletionStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	return s.body.Close()
}

package llamacpp_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/llamacpp"
	"github.com/LatentLink/quay/engine"
)

func TestHTTPProtocolMappingStreamingAndErrorSafety(t *testing.T) {
	var fail atomic.Bool
	var badJSON atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			if fail.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		case "/tokenize":
			if fail.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("SECRET upstream log line"))
				return
			}
			if badJSON.Load() {
				_, _ = w.Write([]byte("not-json"))
				return
			}
			var request struct {
				Content string `json:"content"`
			}
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &request); err != nil || request.Content != "hello world" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"tokens":[1,2,3]}`))
		case "/apply-template":
			_, _ = w.Write([]byte(`{"prompt":"rendered prompt"}`))
		case "/v1/chat/completions":
			if fail.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("SECRET upstream log line"))
				return
			}
			var body struct {
				Messages    []map[string]string `json:"messages"`
				Stream      bool                `json:"stream"`
				CachePrompt bool                `json:"cache_prompt"`
				User        string              `json:"user"`
				Temperature float64             `json:"temperature"`
				MaxTokens   int                 `json:"max_tokens"`
			}
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &body); err != nil || len(body.Messages) == 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if body.User != "5:scope:s1" || body.Temperature != 0.2 || body.MaxTokens != 16 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			if !body.Stream {
				_, _ = w.Write([]byte(`{"model":"llama-test","choices":[{"message":{"content":"hi there"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5}}`))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			_, _ = fmt.Fprint(w, "data: {\"model\":\"llama-test\",\"choices\":[{\"delta\":{\"content\":\"hel\"}}]}\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":2,\"total_tokens\":3}}\n\n")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	protocol, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{BaseURL: server.URL, Model: "llama-test", Version: "test-1"})
	if err != nil {
		t.Fatalf("NewHTTPProtocol() = %v", err)
	}
	if info, _, _, err := protocol.Load(t.Context(), engine.LoadRequest{}); err != nil || info.Name != "llamacpp" || info.Version != "test-1" {
		t.Fatalf("Load() = %+v, %v", info, err)
	}
	status, _, err := protocol.Health(t.Context(), "")
	if err != nil || status != engine.HealthReady {
		t.Fatalf("Health() = %s, %v", status, err)
	}
	usage, devices, err := protocol.Resources(t.Context(), "")
	if err != nil || len(usage) != 0 || len(devices) != 0 {
		t.Fatalf("Resources(empty baseline) = %+v, %+v, %v", usage, devices, err)
	}
	tokens, err := protocol.Tokenize(t.Context(), "", engine.TokenizeRequest{Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello world"}}}})
	if err != nil || len(tokens.Tokens) != 3 || tokens.Tokens[0].ID != 1 {
		t.Fatalf("Tokenize() = %+v, %v", tokens, err)
	}
	template, err := protocol.ApplyChatTemplate(t.Context(), "", engine.TemplateRequest{Messages: []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hi"}}}}})
	if err != nil || template.Text != "rendered prompt" {
		t.Fatalf("ApplyChatTemplate() = %+v, %v", template, err)
	}
	request := llamacpp.CompletionRequest{
		RequestID: "req-1", SessionKey: "5:scope:s1",
		Messages:     []llamacpp.Message{{Role: "user", Content: "hello"}},
		Config:       engine.GenerationConfig{Temperature: 0.2, TopP: 0.9, TopK: 4, MaxTokens: 16},
		CacheEnabled: false,
	}
	response, err := protocol.Complete(t.Context(), "", request)
	if err != nil || response.Output != "hi there" || response.FinishReason != engine.FinishReasonStop || response.Usage.TotalTokens != 5 ||
		response.Cache.PromptCacheScope != engine.CacheScopeDisabled || response.Cache.PromptCacheEnforced {
		t.Fatalf("Complete() = %+v, %v", response, err)
	}
	cacheRequest := request
	cacheRequest.CacheEnabled = true
	cacheRequest.CacheScope = engine.CacheScopeSession
	if _, err := protocol.Complete(t.Context(), "", cacheRequest); !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("Complete(cache enabled) = %v, want unsupported", err)
	}
	if _, err := protocol.Stream(t.Context(), "", cacheRequest); !engine.HasCode(err, engine.CodeUnsupported) {
		t.Fatalf("Stream(cache enabled) = %v, want unsupported", err)
	}
	stream, err := protocol.Stream(t.Context(), "", request)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	chunk, err := stream.Recv()
	if err != nil || chunk.Text != "hel" || chunk.Done {
		t.Fatalf("Recv(1) = %+v, %v", chunk, err)
	}
	chunk, err = stream.Recv()
	if err != nil || chunk.Text != "lo" || chunk.Done {
		t.Fatalf("Recv(2) = %+v, %v", chunk, err)
	}
	chunk, err = stream.Recv()
	if err != nil || !chunk.Done || chunk.FinishReason != engine.FinishReasonLength || chunk.Usage.TotalTokens != 3 {
		t.Fatalf("Recv(terminal) = %+v, %v", chunk, err)
	}
	if _, err := stream.Recv(); err == nil {
		t.Fatal("Recv after terminal returned nil error")
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	// Upstream error body text is never copied into structured errors.
	fail.Store(true)
	if status, _, err := protocol.Health(t.Context(), ""); err != nil || status != engine.HealthNotReady {
		t.Fatalf("Health(503) = %s, %v", status, err)
	}
	_, err = protocol.Complete(t.Context(), "", request)
	if err == nil || !engine.HasCode(err, engine.CodeInternal) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("Complete(500) = %v", err)
	}
	_, err = protocol.Tokenize(t.Context(), "", engine.TokenizeRequest{Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello world"}}}})
	if err == nil || !engine.HasCode(err, engine.CodeInternal) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("Tokenize(500) = %v", err)
	}
	fail.Store(false)
	badJSON.Store(true)
	_, err = protocol.Tokenize(t.Context(), "", engine.TokenizeRequest{Input: engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello world"}}}})
	if err == nil || !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("Tokenize(bad json) = %v", err)
	}
}

func TestOptInLiveLlamaServer(t *testing.T) {
	baseURL := os.Getenv("QUAY_LLAMACPP_TEST_BASE_URL")
	if baseURL == "" {
		t.Skip("set QUAY_LLAMACPP_TEST_BASE_URL to run opt-in live llama.cpp server test")
	}
	protocol, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{BaseURL: baseURL, Model: "live-model"})
	if err != nil {
		t.Fatalf("NewHTTPProtocol() = %v", err)
	}
	if _, _, _, err := protocol.Load(t.Context(), engine.LoadRequest{}); err != nil {
		t.Fatalf("live llama.cpp server not ready: %v", err)
	}
}

func TestHTTPProtocolRedirectTruncatedStreamOOMAndLocalhost(t *testing.T) {
	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	redirectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redirectServer.Close()
	protocol, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{BaseURL: redirectServer.URL, Model: "llama-test"})
	if err != nil {
		t.Fatalf("NewHTTPProtocol() = %v", err)
	}
	if _, err := protocol.Complete(t.Context(), "", llamacpp.CompletionRequest{
		RequestID: "req-redirect", SessionKey: "5:scope:s1",
		Messages: []llamacpp.Message{{Role: "user", Content: "hello"}},
	}); err == nil {
		t.Fatal("redirect followed without error")
	}
	if targetCalls.Load() != 0 {
		t.Fatalf("redirect target was contacted: %d", targetCalls.Load())
	}
	if _, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{BaseURL: "http://localhost:8080", Model: "llama-test"}); err == nil {
		t.Fatal("localhost hostname accepted")
	}

	var oom atomic.Bool
	var truncated atomic.Bool
	var mismatch atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if mismatch.Load() {
			_, _ = w.Write([]byte(`{"model":"wrong-model","choices":[{"message":{"content":"x"},"finish_reason":"stop"}]}`))
			return
		}
		if oom.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"type":"out_of_memory","message":"SECRET raw log"}}`))
			return
		}
		if truncated.Load() {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"model\":\"llama-test\",\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
			return
		}
		_, _ = w.Write([]byte(`{"model":"llama-test","choices":[{"message":{"content":"x"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()
	protocol, err = llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{BaseURL: server.URL, Model: "llama-test"})
	if err != nil {
		t.Fatalf("NewHTTPProtocol() = %v", err)
	}
	request := llamacpp.CompletionRequest{
		RequestID: "req", SessionKey: "5:scope:s1",
		Messages: []llamacpp.Message{{Role: "user", Content: "hello"}},
	}
	oom.Store(true)
	if _, err := protocol.Complete(t.Context(), "", request); !engine.HasCode(err, engine.CodeOOM) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("Complete(OOM) = %v, want sanitized OOM", err)
	}
	oom.Store(false)
	mismatch.Store(true)
	if _, err := protocol.Complete(t.Context(), "", request); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("Complete(model mismatch) = %v, want malformed", err)
	}
	mismatch.Store(false)
	truncated.Store(true)
	stream, err := protocol.Stream(t.Context(), "", request)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	if _, err := stream.Recv(); err != nil {
		t.Fatalf("Recv(delta) = %v", err)
	}
	if _, err := stream.Recv(); !engine.HasCode(err, engine.CodeMalformedOutput) {
		t.Fatalf("Recv(truncated) = %v, want malformed", err)
	}
	_ = stream.Close()
}

func TestHTTPProtocolTimeoutBoundsHungServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(250 * time.Millisecond):
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	protocol, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{
		BaseURL: server.URL, Model: "llama-test", Timeout: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewHTTPProtocol() = %v", err)
	}
	start := time.Now()
	_, err = protocol.Complete(t.Context(), "", llamacpp.CompletionRequest{
		RequestID: "req-timeout", SessionKey: "5:scope:s1",
		Messages: []llamacpp.Message{{Role: "user", Content: "hello"}},
	})
	if !engine.HasCode(err, engine.CodeTimeout) {
		t.Fatalf("Complete(hung server) = %v, want TIMEOUT", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("Complete timeout took %s", time.Since(start))
	}
	if _, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{BaseURL: server.URL, Model: "llama-test", Timeout: -time.Second}); err == nil {
		t.Fatal("negative HTTP timeout accepted")
	}
}

func TestHTTPProtocolStreamLongerThanHeaderTimeoutNotAborted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprint(w, "data: {\"model\":\"llama-test\",\"choices\":[{\"delta\":{\"content\":\"first\"}}]}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		time.Sleep(60 * time.Millisecond)
		_, _ = fmt.Fprint(w, "data: {\"model\":\"llama-test\",\"choices\":[{\"delta\":{\"content\":\"second\"}}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":2,\"total_tokens\":3}}\n\n")
		_, _ = fmt.Fprint(w, "data: {\"model\":\"llama-test\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	protocol, err := llamacpp.NewHTTPProtocol(llamacpp.HTTPConfig{
		BaseURL: server.URL, Model: "llama-test", Timeout: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewHTTPProtocol() = %v", err)
	}
	stream, err := protocol.Stream(t.Context(), "", llamacpp.CompletionRequest{
		RequestID: "req-long-stream", SessionKey: "5:scope:s1",
		Messages: []llamacpp.Message{{Role: "user", Content: "hello"}},
	})
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	var sawFirst, sawSecond bool
	for {
		chunk, recvErr := stream.Recv()
		if recvErr != nil {
			break
		}
		if chunk.Text == "first" {
			sawFirst = true
		}
		if chunk.Text == "second" {
			sawSecond = true
		}
		if chunk.Done {
			break
		}
	}
	_ = stream.Close()
	if !sawFirst || !sawSecond {
		t.Fatalf("long stream aborted by header timeout: first=%t second=%t", sawFirst, sawSecond)
	}
}

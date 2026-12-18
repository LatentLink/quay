package runtime_test

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
)

func TestH1PromptCacheConfigAppliedAndRecordedEffective(t *testing.T) {
	config := testConfig()
	config.PromptCacheMode = engine.PromptCacheDisabled
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	host, err := runtime.NewHost(runtime.WithConfig(config), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), adapter, adapter.Descriptor()); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), adapter.Descriptor().ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}

	request := makeRequest(loaded.Handle, "req-cache-config")
	request.Cache = engine.CacheRequest{}
	result, err := host.Generate(t.Context(), request)
	if err != nil {
		t.Fatalf("Generate(default cache) = %v", err)
	}
	if result.Stats.Cache.PromptCacheScope != engine.CacheScopeDisabled || result.Stats.Cache.PromptCacheEnforced {
		t.Fatalf("runtime disabled mode not applied: %+v", result.Stats.Cache)
	}
	bundle, err := host.ReproBundleForRequest(t.Context(), request)
	if err != nil {
		t.Fatalf("ReproBundleForRequest() = %v", err)
	}
	if bundle.Cache.RequestPromptCache != engine.PromptCacheDisabled {
		t.Fatalf("request repro cache = %q, want disabled", bundle.Cache.RequestPromptCache)
	}
	replayed, err := bundle.ApplyToGenerateRequest(engine.GenerateRequest{RequestID: "replay", ModelHandle: loaded.Handle})
	if err != nil || replayed.Cache.PromptCache != engine.PromptCacheDisabled {
		t.Fatalf("replay cache = %+v, %v", replayed.Cache, err)
	}

	request.Cache = engine.CacheRequest{PromptCache: engine.PromptCacheSession}
	overridden, err := host.Generate(t.Context(), request)
	if err != nil {
		t.Fatalf("Generate(session override) = %v", err)
	}
	if overridden.Stats.Cache.PromptCacheScope != engine.CacheScopeSession || !overridden.Stats.Cache.PromptCacheEnforced {
		t.Fatalf("explicit request override not honored: %+v", overridden.Stats.Cache)
	}
}

func TestH1RedactionMutationEmitsDegradationWithoutLeakingSecrets(t *testing.T) {
	host, _, handle := setupMockHost(t, engine.ProfileOpenDeep)
	const secret = "sk-h1-redaction-secret"
	if err := host.RegisterSecret("h1", secret); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	request := makeRequest(handle, "req-redaction")
	request.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "use " + secret + " now"}}}
	result, err := host.Generate(t.Context(), request)
	if err != nil {
		t.Fatalf("Generate() = %v", err)
	}
	found := false
	for _, record := range result.Stats.Degradation {
		if record.Policy == "secret_redaction" {
			found = true
		}
	}
	if !found {
		t.Fatalf("generate degradation = %+v, want secret_redaction mutation evidence", result.Stats.Degradation)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "redaction_degradation"}); len(events) == 0 {
		t.Fatal("missing redaction_degradation telemetry for generate")
	} else {
		for _, event := range events {
			for key, value := range event.Payload {
				if text, ok := value.(string); ok && text == secret {
					t.Fatalf("redaction telemetry leaked secret in %s", key)
				}
			}
		}
	}

	streamRequest := makeRequest(handle, "req-redaction-stream")
	streamRequest.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "stream " + secret}}}
	stream, err := host.Stream(t.Context(), streamRequest)
	if err != nil {
		t.Fatalf("Stream() = %v", err)
	}
	var terminal *engine.StreamFrame
	for {
		frame, err := stream.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Stream.Next() = %v", err)
		}
		if frame.Kind == engine.StreamFrameTerminal {
			copied := frame
			terminal = &copied
			break
		}
	}
	_ = stream.Close()
	if terminal == nil || terminal.Stats == nil {
		t.Fatal("stream ended without terminal stats")
	}
	found = false
	for _, record := range terminal.Stats.Degradation {
		if record.Policy == "secret_redaction" {
			found = true
		}
	}
	if !found {
		t.Fatalf("stream degradation = %+v, want secret_redaction mutation evidence", terminal.Stats.Degradation)
	}
	if events := host.Telemetry().Events(runtime.TelemetryFilter{EventType: "redaction_degradation"}); len(events) < 2 {
		t.Fatalf("redaction telemetry events = %d, want generate + stream", len(events))
	}

	tokenizeRequest := engine.TokenizeRequest{
		ModelHandle: handle,
		Input:       engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "token " + secret}}},
	}
	if _, err := host.Tokenize(context.Background(), tokenizeRequest); err != nil {
		t.Fatalf("Tokenize() = %v", err)
	}
	templateRequest := engine.TemplateRequest{
		ModelHandle: handle,
		Messages:    []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "template " + secret}}}},
	}
	if _, err := host.ApplyChatTemplate(context.Background(), templateRequest); err != nil {
		t.Fatalf("ApplyChatTemplate() = %v", err)
	}
	paths := map[string]bool{}
	for _, event := range host.Telemetry().Events(runtime.TelemetryFilter{EventType: "redaction_degradation"}) {
		if path, ok := event.Payload["path"].(string); ok {
			paths[path] = true
		}
	}
	for _, want := range []string{"generate", "stream", "tokenize", "apply_chat_template"} {
		if !paths[want] {
			t.Fatalf("missing redaction path %q in %v", want, paths)
		}
	}
}

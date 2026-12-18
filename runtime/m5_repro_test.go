package runtime_test

import (
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/runtime/loadharness"
	"github.com/LatentLink/quay/runtime/repro"
)

func TestM5ReproducibilityBundleRoundTripAuditAndReplay(t *testing.T) {
	host, _, handle := setupMockHost(t, engine.ProfileOpenDeep)
	request := makeRequest(handle, "req-repro")
	request.Session.SessionID = "session-repro"
	request.Config = engine.GenerationConfig{
		Temperature: 0.3, TopP: 0.9, TopK: 8, MaxTokens: 16,
		Stop: []string{"STOP"}, Seed: new(int64(7)),
	}
	request.Cache = engine.CacheRequest{PromptCache: engine.PromptCacheSession}
	base, err := host.ReproBundle(t.Context(), handle)
	if err != nil {
		t.Fatalf("ReproBundle() = %v", err)
	}
	if base.SchemaVersion != repro.SchemaVersion || base.Model.ID != "mock-open-deep" ||
		base.Runtime.ParallelSlots != 2 || base.Runtime.EffectiveContextTokens != 256 ||
		base.Engine.Build != "quay-mock" || base.Model.Hash == "" ||
		base.Model.Tokenizer.Name == "" || base.Model.ChatTemplate.Name == "" ||
		base.Model.License.SPDX == "" || base.KV.Cache.KVCache != engine.CacheScopeSession ||
		len(base.Hardware.Devices) == 0 || base.Speculative.Enabled {
		t.Fatalf("ReproBundle() = %+v", base)
	}
	data, err := base.Marshal()
	if err != nil {
		t.Fatalf("Marshal() = %v", err)
	}
	decoded, err := repro.Unmarshal(data)
	if err != nil {
		t.Fatalf("Unmarshal() = %v", err)
	}
	if audit := repro.Compare(base, decoded); !audit.Compatible {
		t.Fatalf("round-trip compare = %+v\nbase=%+v\ndecoded=%+v", audit, base, decoded)
	}
	audit, err := host.VerifyReproBundle(t.Context(), handle, decoded)
	if err != nil || !audit.Compatible {
		t.Fatalf("VerifyReproBundle() = %+v, %v", audit, err)
	}

	withRequest, err := host.ReproBundleForRequest(t.Context(), request)
	if err != nil {
		t.Fatalf("ReproBundleForRequest() = %v", err)
	}
	if withRequest.Sampling.Temperature != 0.3 || withRequest.Sampling.Seed == nil || *withRequest.Sampling.Seed != 7 ||
		withRequest.Cache.RequestPromptCache != engine.PromptCacheSession {
		t.Fatalf("request bundle sampling/cache = %+v / %+v", withRequest.Sampling, withRequest.Cache)
	}
	replayed, err := withRequest.ApplyToGenerateRequest(engine.GenerateRequest{RequestID: "req-replayed", ModelHandle: handle})
	if err != nil {
		t.Fatalf("ApplyToGenerateRequest() = %v", err)
	}
	if replayed.Config.Temperature != 0.3 || replayed.Config.Seed == nil || *replayed.Config.Seed != 7 ||
		replayed.Cache.PromptCache != engine.PromptCacheSession {
		t.Fatalf("replayed request config/cache = %+v / %+v", replayed.Config, replayed.Cache)
	}

	mutated := decoded
	mutated.Model.Version = "2.0.0"
	mutated.Runtime.ParallelSlots = 4
	audit = repro.Compare(mutated, base)
	if audit.Compatible || len(audit.Differences) == 0 {
		t.Fatalf("mutation compare = %+v", audit)
	}
	if _, err := mutated.Marshal(); err == nil {
		t.Fatal("inconsistent mutated bundle marshaled")
	}
	var zero repro.Bundle
	if err := zero.Validate(); err == nil {
		t.Fatal("zero bundle validated")
	}

	// Load harness over the host with deterministic request assignment.
	loadReport, err := loadharness.Run(t.Context(), host, loadharness.Config{
		ModelHandle: handle, Sessions: 2, Requests: 4, Workers: 2,
		Generation: engine.GenerationConfig{Temperature: 0.3, TopP: 0.9, TopK: 8, MaxTokens: 16, Seed: new(int64(7))},
		RequestFactory: func(index int, sessionID engine.SessionID) engine.GenerateRequest {
			req := makeRequest(handle, engine.RequestID("load-req-"+time.Unix(int64(index), 0).UTC().Format("150405")))
			req.Session.SessionID = sessionID
			req.Session.MemoryScope = "load-scope"
			req.Input = engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "hello"}}}
			return req
		},
	})
	if err != nil {
		t.Fatalf("load harness = %v", err)
	}
	if loadReport.Completed != 4 || loadReport.Failed != 0 || len(loadReport.PerSession) != 2 || len(loadReport.Results) != 4 {
		t.Fatalf("loadReport = %+v", loadReport)
	}

	// Draft/speculative configuration is recorded from declared model artifacts.
	adapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	descriptor := adapter.Descriptor()
	descriptor.Artifacts = append(descriptor.Artifacts, engine.ArtifactVariant{
		ID: "draft-0.5b", Kind: "draft", Platform: "linux", Format: "gguf", Digest: "sha256:draft", SizeBytes: 1,
	})
	draftHost, err := runtime.NewHost(runtime.WithConfig(testConfig()), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost(draft) = %v", err)
	}
	if err := draftHost.RegisterModel(t.Context(), adapter, descriptor); err != nil {
		t.Fatalf("RegisterModel(draft) = %v", err)
	}
	draftLoaded, err := draftHost.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel(draft) = %v", err)
	}
	if err := draftHost.WarmUpModel(t.Context(), draftLoaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(draft) = %v", err)
	}
	draftBundle, err := draftHost.ReproBundle(t.Context(), draftLoaded.Handle)
	if err != nil || draftBundle.Speculative.Enabled || draftBundle.Speculative.DraftModelID != "draft-0.5b" ||
		len(draftBundle.Speculative.DraftArtifacts) != 1 {
		t.Fatalf("draft ReproBundle = %+v, %v", draftBundle.Speculative, err)
	}

	// ReproBundle redacts free text, preserves notes/timestamps on round-trip,
	// and facade entry points are reachable without importing runtime subpackages.
	redactAdapter := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	redactDescriptor := redactAdapter.Descriptor()
	redactDescriptor.Provenance.Notes = "secret sk-bundle-secret"
	redactDescriptor.Artifacts = append(redactDescriptor.Artifacts, engine.ArtifactVariant{
		ID: "artifact-bundle", Kind: "model", Platform: "linux", Format: "gguf", Digest: "sha256:x",
		Location: "sk-bundle-secret/path", SizeBytes: 1,
	})
	redactHost, err := runtime.NewHost(runtime.WithConfig(testConfig()), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost(redact) = %v", err)
	}
	if err := redactHost.RegisterSecret("bundle", "sk-bundle-secret"); err != nil {
		t.Fatalf("RegisterSecret() = %v", err)
	}
	if err := redactHost.RegisterModel(t.Context(), redactAdapter, redactDescriptor); err != nil {
		t.Fatalf("RegisterModel(redact) = %v", err)
	}
	redactLoaded, err := redactHost.LoadModel(t.Context(), redactDescriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel(redact) = %v", err)
	}
	if err := redactHost.WarmUpModel(t.Context(), redactLoaded.Handle); err != nil {
		t.Fatalf("WarmUpModel(redact) = %v", err)
	}
	redactBundle, err := redactHost.ReproBundle(t.Context(), redactLoaded.Handle)
	if err != nil {
		t.Fatalf("ReproBundle(redact) = %v", err)
	}
	if strings.Contains(redactBundle.Model.Provenance.Notes, "sk-bundle-secret") ||
		strings.Contains(redactBundle.Model.Artifacts[1].Location, "sk-bundle-secret") {
		t.Fatalf("ReproBundle leaked secret: %+v", redactBundle.Model)
	}
	redactBundle.Notes = append(redactBundle.Notes, "roundtrip note")
	data, err = redactBundle.Marshal()
	if err != nil {
		t.Fatalf("Marshal(redact) = %v", err)
	}
	decodedBundle, err := runtime.UnmarshalReproBundle(data)
	if err != nil {
		t.Fatalf("UnmarshalReproBundle() = %v", err)
	}
	if !decodedBundle.CreatedAt.Equal(redactBundle.CreatedAt) || len(decodedBundle.Notes) != len(redactBundle.Notes) ||
		decodedBundle.Notes[len(decodedBundle.Notes)-1] != "roundtrip note" {
		t.Fatalf("round-trip lost created_at/notes: %+v", decodedBundle)
	}
	if audit := runtime.CompareReproBundles(redactBundle, decodedBundle); !audit.Compatible {
		t.Fatalf("CompareReproBundles() = %+v", audit)
	}
	harnessReport, err := redactHost.RunLoadHarness(t.Context(), runtime.LoadHarnessConfig{
		ModelHandle: redactLoaded.Handle, Sessions: 1, Requests: 1, Workers: 1,
		Generation: engine.GenerationConfig{Temperature: 0.2, TopP: 0.9},
	})
	if err != nil || harnessReport.Completed != 1 {
		t.Fatalf("RunLoadHarness() = %+v, %v", harnessReport, err)
	}
}

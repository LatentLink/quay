package runtime_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/quay/adapters/driven/engine/mock"
	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime"
	"github.com/LatentLink/quay/testkit"
)

func TestControlRecordedAppliedAndUnsupportedOutcomes(t *testing.T) {
	host, _, _ := newLoadedHost(t, engine.ProfileOpenDeep)
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "control", Scope: "agent"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	prov := engine.Provenance{Source: "controller"}
	recordedKinds := []runtime.ControlMessage{
		{ID: "e", Kind: runtime.ControlKindExpectation, Payload: map[string]any{"id": "e1", "property": "p", "description": "d"}},
		{ID: "i", Kind: runtime.ControlKindInvariance, Payload: map[string]any{"id": "i1", "property": "p", "value": true}},
		{ID: "r", Kind: runtime.ControlKindRoleUpdate, Payload: map[string]any{"name": "scout", "definition": "observe"}},
		{ID: "t", Kind: runtime.ControlKindControlTarget, Payload: map[string]any{"name": "target", "value": "v"}},
		{ID: "m", Kind: runtime.ControlKindMissionContext, Payload: map[string]any{"intent": "survey"}},
	}
	for _, message := range recordedKinds {
		message.Provenance = prov
		result, err := session.ApplyControl(t.Context(), message)
		if err != nil || result.Outcome != runtime.ControlOutcomeRecorded {
			t.Fatalf("ApplyControl(%s) = %+v, %v; want recorded", message.Kind, result, err)
		}
	}
	intervention, err := session.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "intervene", Kind: runtime.ControlKindIntervention, Provenance: prov,
		Payload: map[string]any{"reason": "steer", "hook": "steering"},
	})
	if err != nil || intervention.Outcome != runtime.ControlOutcomeUnsupported {
		t.Fatalf("intervention = %+v, %v; want unsupported without actuation effect", intervention, err)
	}
	fallback, err := session.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "fallback", Kind: runtime.ControlKindFallback, Provenance: prov, Payload: map[string]any{"reason": "safe mode"},
	})
	if err != nil || fallback.Outcome != runtime.ControlOutcomeApplied || session.ContainmentState() != runtime.ContainmentStateFallback {
		t.Fatalf("fallback = %+v, %v state=%q; want applied real effect", fallback, err, session.ContainmentState())
	}
	if events := session.ControlEvents(); len(events) == 0 || events[len(events)-1].Kind != runtime.ControlKindFallback || events[len(events)-1].Outcome != runtime.ControlOutcomeApplied {
		t.Fatalf("fallback control audit missing: %+v", events)
	}
	if err := session.Release(t.Context(), "test release", prov); err != nil {
		t.Fatalf("Release() = %v", err)
	}
	abort, err := session.ApplyControl(t.Context(), runtime.ControlMessage{
		ID: "abort", Kind: runtime.ControlKindAbort, Provenance: prov, Payload: map[string]any{"reason": "abort"},
	})
	if err != nil || abort.Outcome != runtime.ControlOutcomeApplied || session.ContainmentState() != runtime.ContainmentStateStopped {
		t.Fatalf("abort = %+v, %v state=%q; want applied real effect", abort, err, session.ContainmentState())
	}
}

func TestReversibleContainmentAndQuarantineReleasePreserveState(t *testing.T) {
	host, _, _ := newLoadedHost(t, engine.ProfileOpenDeep)
	ref := runtime.SessionRef{SessionID: "reversible", Scope: "agent"}
	session, err := host.OpenSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "keep me"}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext() = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "keep", Kind: runtime.MemoryKindMemory, Value: []byte("value"),
		Provenance: engine.Provenance{Source: "local"}, Visibility: runtime.MemoryVisibilityAgent,
	}); err != nil {
		t.Fatalf("PutArtifact() = %v", err)
	}
	if _, err := session.NewKVHandle(t.Context()); err != nil {
		t.Fatalf("NewKVHandle() = %v", err)
	}
	checkpoint, err := session.SaveKVCheckpoint(t.Context(), []byte("kv-data"))
	if err != nil {
		t.Fatalf("SaveKVCheckpoint() = %v", err)
	}
	prov := engine.Provenance{Source: "controller"}

	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "externally-tainted", Kind: runtime.MemoryKindMemory, Value: []byte("tainted"),
		Provenance: engine.Provenance{Source: "peer"}, Tainted: true, Visibility: runtime.MemoryVisibilityAgent,
	}); err != nil {
		t.Fatalf("PutArtifact(tainted) = %v", err)
	}
	if err := session.Contain(t.Context(), "reversible containment", prov); err != nil {
		t.Fatalf("Contain() = %v", err)
	}
	if session.ContainmentState() != runtime.ContainmentStateContained || session.EgressAllowed() {
		t.Fatalf("contained state=%q egress=%t", session.ContainmentState(), session.EgressAllowed())
	}
	if err := session.Release(t.Context(), "operator release", prov); err != nil {
		t.Fatalf("Release(contained) = %v", err)
	}
	if session.ContainmentState() != runtime.ContainmentStateActive || !session.EgressAllowed() {
		t.Fatalf("released state=%q egress=%t", session.ContainmentState(), session.EgressAllowed())
	}
	if entries := session.ContextEntries(); len(entries) != 1 || entries[0].Parts[0].Text != "keep me" {
		t.Fatalf("context not preserved by release: %+v", entries)
	}
	if artifact, err := session.GetArtifact(t.Context(), "keep"); err != nil || string(artifact.Value) != "value" {
		t.Fatalf("memory not preserved by release: %+v, %v", artifact, err)
	}
	if loaded, err := session.LoadKVCheckpoint(t.Context(), checkpoint.ID); err != nil || string(loaded.Data) != "kv-data" {
		t.Fatalf("kv checkpoint not preserved by release: %+v, %v", loaded, err)
	}

	if err := session.QuarantineSession(t.Context(), "data quarantine", prov); err != nil {
		t.Fatalf("QuarantineSession() = %v", err)
	}
	if err := session.Release(t.Context(), "release without data release", prov); err == nil {
		t.Fatal("Release cleared active data quarantine")
	}
	if err := session.ReleaseQuarantine(t.Context(), "operator data release", prov); err != nil {
		t.Fatalf("ReleaseQuarantine() = %v", err)
	}
	if session.ContainmentState() != runtime.ContainmentStateActive || !session.EgressAllowed() {
		t.Fatalf("released quarantine state=%q egress=%t", session.ContainmentState(), session.EgressAllowed())
	}
	if entries := session.ContextEntries(); len(entries) != 1 || entries[0].Tainted {
		t.Fatalf("context not preserved/untainted after ReleaseQuarantine: %+v", entries)
	}
	if artifact, err := session.GetArtifact(t.Context(), "keep"); err != nil || string(artifact.Value) != "value" || artifact.Tainted {
		t.Fatalf("memory not preserved/untainted after ReleaseQuarantine: %+v, %v", artifact, err)
	}
	if tainted, err := session.GetArtifact(t.Context(), "externally-tainted"); err != nil || !tainted.Tainted {
		t.Fatalf("ReleaseQuarantine laundered pre-existing external taint: %+v, %v", tainted, err)
	}
	if loaded, err := session.LoadKVCheckpoint(t.Context(), checkpoint.ID); err != nil || string(loaded.Data) != "kv-data" || loaded.Quarantined {
		t.Fatalf("kv checkpoint not preserved/released after ReleaseQuarantine: %+v, %v", loaded, err)
	}

	if err := session.Wipe(t.Context()); err != nil {
		t.Fatalf("Wipe() = %v", err)
	}
	if entries := session.ContextEntries(); len(entries) != 0 {
		t.Fatalf("Wipe preserved context: %+v", entries)
	}
	if _, err := session.GetArtifact(t.Context(), "keep"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("GetArtifact after Wipe = %v, want not found", err)
	}
}

func TestScopeContainmentCoversAgentSessionsAndFutureSessions(t *testing.T) {
	host, _, _ := newLoadedHost(t, engine.ProfileOpenDeep)
	oldSession, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s1", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(a1) = %v", err)
	}
	if _, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s2", Scope: "agent-a"}); err != nil {
		t.Fatalf("OpenSession(a2) = %v", err)
	}
	other, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "s1", Scope: "agent-b"})
	if err != nil {
		t.Fatalf("OpenSession(b) = %v", err)
	}
	if err := oldSession.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "keep"}},
		Provenance: engine.Provenance{Source: "local"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext() = %v", err)
	}
	prov := engine.Provenance{Source: "controller"}
	if err := host.ContainScope(t.Context(), "agent-a", "agent compromised", prov); err != nil {
		t.Fatalf("ContainScope() = %v", err)
	}
	if oldSession.ContainmentState() != runtime.ContainmentStateContained || oldSession.EgressAllowed() {
		t.Fatalf("existing session state=%q egress=%t", oldSession.ContainmentState(), oldSession.EgressAllowed())
	}
	if err := oldSession.Release(t.Context(), "blocked release", prov); !engine.HasCode(err, engine.CodeContained) {
		t.Fatalf("session Release while scope contained = %v, want CONTAINED", err)
	}
	if err := oldSession.Recover(t.Context(), "blocked recover", prov); !engine.HasCode(err, engine.CodeContained) {
		t.Fatalf("session Recover while scope contained = %v, want CONTAINED", err)
	}
	if host.ScopeEgressAllowed("agent-a") || host.EgressAllowed(runtime.SessionRef{Scope: "agent-a"}) {
		t.Fatal("contained scope egress allowed")
	}
	if !host.ScopeEgressAllowed("agent-b") || !other.EgressAllowed() || other.ContainmentState() != runtime.ContainmentStateActive {
		t.Fatalf("unrelated scope affected: egress=%t state=%q", other.EgressAllowed(), other.ContainmentState())
	}
	future, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "future", Scope: "agent-a"})
	if err != nil {
		t.Fatalf("OpenSession(future) = %v", err)
	}
	if future.ContainmentState() != runtime.ContainmentStateContained || future.EgressAllowed() {
		t.Fatalf("future scoped session state=%q egress=%t", future.ContainmentState(), future.EgressAllowed())
	}
	if _, err := oldSession.AssembleContext(t.Context(), runtime.ContextBudget{}); !engine.HasCode(err, engine.CodeContained) {
		t.Fatalf("AssembleContext(contained scope) = %v, want contained", err)
	}
	report := host.IsolationReport()
	if len(report.ContainedScopes) != 1 || report.ContainedScopes[0] != "agent-a" || report.BlastRadius < 2 {
		t.Fatalf("IsolationReport() = %+v, want agent-a scope and scoped sessions", report)
	}
	// A stopped session is not downgraded to contained by scope containment.
	otherInScope, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "stopped", Scope: "agent-b"})
	if err != nil {
		t.Fatalf("OpenSession(stopped) = %v", err)
	}
	if err := otherInScope.Stop(t.Context(), "operator stop", prov); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	if err := host.ContainScope(t.Context(), "agent-b", "scope contain", prov); err != nil {
		t.Fatalf("ContainScope(b) = %v", err)
	}
	if otherInScope.ContainmentState() != runtime.ContainmentStateStopped {
		t.Fatalf("ContainScope downgraded stopped session to %q", otherInScope.ContainmentState())
	}
	// Reset agent-b for the release test.
	if err := host.WipeScope(t.Context(), "agent-b", "scope cleanup", prov); err != nil {
		t.Fatalf("WipeScope(b) = %v", err)
	}
	if err := host.ReleaseScope(t.Context(), "agent-a", "operator release", prov); err != nil {
		t.Fatalf("ReleaseScope() = %v", err)
	}
	if host.ScopeContained("agent-a") || oldSession.ContainmentState() != runtime.ContainmentStateActive || !oldSession.EgressAllowed() {
		t.Fatalf("scope/session not released: scopeContained=%t state=%q egress=%t",
			host.ScopeContained("agent-a"), oldSession.ContainmentState(), oldSession.EgressAllowed())
	}
	if entries := oldSession.ContextEntries(); len(entries) != 1 || entries[0].Parts[0].Text != "keep" {
		t.Fatalf("ReleaseScope did not preserve data: %+v", entries)
	}

	// Trust guard remains fail-closed for release.
	if err := host.ContainScope(t.Context(), "agent-a", "again", prov); err != nil {
		t.Fatalf("ContainScope(again) = %v", err)
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{
		Kind: runtime.TrustSignalQuarantine, Value: "true", Ref: "quarantine://1", Provenance: prov,
	}); err != nil {
		t.Fatalf("ApplyTrustSignal() = %v", err)
	}
	if err := host.ReleaseScope(t.Context(), "agent-a", "blocked release", prov); err == nil {
		t.Fatal("ReleaseScope succeeded while trust quarantine active")
	}
	if !host.ScopeContained("agent-a") {
		t.Fatal("failed release cleared scope latch")
	}
	if err := host.ApplyTrustSignal(runtime.TrustSignal{Kind: runtime.TrustSignalQuarantine, Value: "false", Ref: "quarantine://2", Provenance: prov}); err != nil {
		t.Fatalf("ApplyTrustSignal(clear) = %v", err)
	}
	if err := host.WipeScope(t.Context(), "agent-a", "operator wipe", prov); err != nil {
		t.Fatalf("WipeScope() = %v", err)
	}
	if host.ScopeContained("agent-a") || len(oldSession.ContextEntries()) != 0 {
		t.Fatalf("WipeScope did not wipe/clear: contained=%t entries=%d", host.ScopeContained("agent-a"), len(oldSession.ContextEntries()))
	}
}

func TestGenerateWithContextHygieneBudgetAndConflictResolution(t *testing.T) {
	base := mock.New(mock.WithProfile(engine.ProfileOpenDeep), mock.WithClock(fixedClock), mock.WithEnvironment("test-env"))
	descriptor := base.Descriptor()
	var seenContext []engine.Message
	scripted := &testkit.Engine{
		Clock: fixedClock,
		GenerateFn: func(_ context.Context, request engine.GenerateRequest) (engine.GenerationResult, error) {
			seenContext = append([]engine.Message(nil), request.Context...)
			return engine.GenerationResult{
				RequestID: request.RequestID, ModelHandle: request.ModelHandle,
				SessionID: request.Session.SessionID, TurnID: request.Session.TurnID,
				Output: "ok", FinishReason: engine.FinishReasonStop,
				Stats: engine.GenerationStats{
					Usage: engine.Usage{TotalTokens: 0},
					Cache: engine.CacheReport{PromptCacheScope: engine.CacheScopeDisabled},
					Applied: engine.AppliedGeneration{
						ModelID: descriptor.ID, ModelVersion: descriptor.Version, EngineVersion: "1",
						PromptCacheScope: engine.CacheScopeDisabled, ContextWindow: descriptor.ContextWindow,
					},
				},
			}, nil
		},
	}
	host, err := runtime.NewHost(runtime.WithConfig(testConfig()), runtime.WithClock(fixedClock))
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	if err := host.RegisterModel(t.Context(), scripted, descriptor); err != nil {
		t.Fatalf("RegisterModel() = %v", err)
	}
	loaded, err := host.LoadModel(t.Context(), descriptor.ID)
	if err != nil {
		t.Fatalf("LoadModel() = %v", err)
	}
	if err := host.WarmUpModel(t.Context(), loaded.Handle); err != nil {
		t.Fatalf("WarmUpModel() = %v", err)
	}
	handle := loaded.Handle
	ref := runtime.SessionRef{SessionID: "ctx-session", Scope: "ctx-scope"}
	session, err := host.OpenSession(t.Context(), ref)
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	now := fixedTime
	appendEntry := func(key, role, text string, evaluator, tainted bool, observed time.Time) {
		visibility := "agent"
		if evaluator {
			visibility = "evaluator"
		}
		if err := session.AppendContext(t.Context(), runtime.ContextEntry{
			Key: key, Role: role, Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: text}},
			Visibility: visibility, Tainted: tainted, ObservedAt: observed, Freshness: time.Hour,
			Provenance: engine.Provenance{Source: "test"},
		}); err != nil {
			t.Fatalf("AppendContext(%s) = %v", key, err)
		}
	}
	appendEntry("good", "user", "fresh-agent", false, false, now)
	appendEntry("stale", "user", "stale-agent", false, false, now.Add(-2*time.Hour))
	appendEntry("tainted", "user", "tainted-agent", false, true, now)
	appendEntry("evaluator", "system", "evaluator-secret", true, false, now)
	request := makeRequest(handle, "req-with-context")
	request.Session.SessionID = ref.SessionID
	request.Session.MemoryScope = ref.Scope
	request.Context = []engine.Message{{Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "caller-context"}}}}
	result, err := host.GenerateWithContext(t.Context(), request, runtime.ContextBudget{
		TokenLimit: 100, Policy: runtime.ContextPolicyPrefixKeep,
	})
	if err != nil {
		t.Fatalf("GenerateWithContext() = %v", err)
	}
	joined := ""
	for _, message := range seenContext {
		joined += message.Parts[0].Text + "|"
	}
	if !strings.Contains(joined, "fresh-agent") || !strings.Contains(joined, "caller-context") {
		t.Fatalf("assembled context missing fresh/caller content: %q", joined)
	}
	for _, forbidden := range []string{"stale-agent", "tainted-agent", "evaluator-secret"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("GenerateWithContext leaked %q in context %q", forbidden, joined)
		}
	}
	foundFiltered := false
	for _, record := range result.Stats.Degradation {
		if record.Reason == "context_filtered_stale_or_tainted" {
			foundFiltered = true
		}
	}
	if !foundFiltered {
		t.Fatalf("degradation = %+v, want stale/tainted filtering record", result.Stats.Degradation)
	}

	// KeepStale/KeepTainted are explicit opt-outs.
	seenContext = nil
	if _, err := host.GenerateWithContext(t.Context(), request, runtime.ContextBudget{
		TokenLimit: 100, Policy: runtime.ContextPolicyPrefixKeep, KeepStale: true, KeepTainted: true,
	}); err != nil {
		t.Fatalf("GenerateWithContext(keep) = %v", err)
	}
	if len(seenContext) != 4 {
		t.Fatalf("keep-stale/tainted context length = %d, want 4 (fresh/stale/tainted/caller; evaluator still excluded)", len(seenContext))
	}

	// ContextRefs resolve matching agent-visible artifacts and report unresolved
	// refs explicitly; evaluator-only artifacts are never included.
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "ref-artifact", Kind: runtime.MemoryKindContext, Value: []byte("artifact-ref-content"),
		Provenance: engine.Provenance{Source: "local"}, ContextRef: "ref-1", ObservedAt: now,
		Freshness: time.Hour, Visibility: runtime.MemoryVisibilityAgent,
	}); err != nil {
		t.Fatalf("PutArtifact(ref) = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "evaluator-ref", Kind: runtime.MemoryKindContext, Value: []byte("evaluator-ref-secret"),
		Provenance: engine.Provenance{Source: "evaluator"}, ContextRef: "ref-eval",
		Visibility: runtime.MemoryVisibilityEvaluator,
	}); err != nil {
		t.Fatalf("PutArtifact(evaluator ref) = %v", err)
	}
	seenContext = nil
	refRequest := makeRequest(handle, "req-with-refs")
	refRequest.Session.SessionID = ref.SessionID
	refRequest.Session.MemoryScope = ref.Scope
	refRequest.Session.ContextRefs = []engine.ContextRef{"ref-1", "missing-ref"}
	if _, err := host.GenerateWithContext(t.Context(), refRequest, runtime.ContextBudget{
		TokenLimit: 100, Policy: runtime.ContextPolicyPrefixKeep,
	}); err != nil {
		t.Fatalf("GenerateWithContext(refs) = %v", err)
	}
	refJoined := ""
	for _, message := range seenContext {
		refJoined += message.Parts[0].Text + "|"
	}
	if !strings.Contains(refJoined, "artifact-ref-content") {
		t.Fatalf("ContextRef artifact not resolved into context: %q", refJoined)
	}
	if len(seenContext) == 0 || seenContext[0].Role != "user" || seenContext[0].Parts[0].Text != "artifact-ref-content" {
		t.Fatalf("ContextRef artifact role/order = %+v, want leading user artifact", seenContext)
	}
	if strings.Contains(refJoined, "evaluator-ref-secret") {
		t.Fatalf("evaluator artifact resolved through ContextRef: %q", refJoined)
	}
	var assembledEvent runtime.TelemetryEvent
	for _, event := range host.Telemetry().Events(runtime.TelemetryFilter{EventType: "context_assembled"}) {
		if event.RequestID == refRequest.RequestID {
			assembledEvent = event
		}
	}
	if unresolved, ok := assembledEvent.Payload["unresolved_refs"].(int); !ok || unresolved != 1 {
		t.Fatalf("unresolved_refs = %v, want 1", assembledEvent.Payload["unresolved_refs"])
	}

	// Conflicted/partial/empty artifacts are not silently folded; caller budget
	// is accounted; unresolved refs are listed.
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "conflicted-ref", Kind: runtime.MemoryKindContext, Value: []byte("conflicted"),
		Provenance: engine.Provenance{Source: "peer"}, ContextRef: "ref-conflict", Conflict: true,
		Visibility: runtime.MemoryVisibilityAgent,
	}); err != nil {
		t.Fatalf("PutArtifact(conflict) = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "empty-ref", Kind: runtime.MemoryKindContext, Value: []byte{},
		Provenance: engine.Provenance{Source: "peer"}, ContextRef: "ref-empty", Visibility: runtime.MemoryVisibilityAgent,
	}); err != nil {
		t.Fatalf("PutArtifact(empty) = %v", err)
	}
	conflictReq := makeRequest(handle, "req-conflict-ref")
	conflictReq.Session.SessionID = ref.SessionID
	conflictReq.Session.MemoryScope = ref.Scope
	conflictReq.Session.ContextRefs = []engine.ContextRef{"ref-conflict", "ref-empty"}
	seenContext = nil
	conflictResult, err := host.GenerateWithContext(t.Context(), conflictReq, runtime.ContextBudget{TokenLimit: 100})
	if err != nil {
		t.Fatalf("GenerateWithContext(conflict refs) = %v", err)
	}
	conflictJoined := ""
	for _, message := range seenContext {
		conflictJoined += message.Parts[0].Text + "|"
	}
	if strings.Contains(conflictJoined, "conflicted") {
		t.Fatalf("conflicted artifact folded into context: %q", conflictJoined)
	}
	foundExcluded := false
	for _, record := range conflictResult.Stats.Degradation {
		if record.Policy == "context_ref_filter" {
			foundExcluded = true
		}
	}
	if !foundExcluded {
		t.Fatalf("missing context_ref_filter degradation: %+v", conflictResult.Stats.Degradation)
	}
	if _, err := host.GenerateWithContext(t.Context(), conflictReq, runtime.ContextBudget{TokenLimit: 1}); !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("GenerateWithContext caller budget = %v, want capacity", err)
	}

	// Conflict marker resolution is explicit and preserves the artifact.
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "conflict", Kind: runtime.MemoryKindMemory, Value: []byte("a"),
		Provenance: engine.Provenance{Source: "peer-a"}, SourcePeer: "peer-a", Visibility: runtime.MemoryVisibilityAgent,
	}); err != nil {
		t.Fatalf("PutArtifact(a) = %v", err)
	}
	conflicted, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "conflict", Kind: runtime.MemoryKindMemory, Value: []byte("b"),
		Provenance: engine.Provenance{Source: "peer-b"}, SourcePeer: "peer-b", Visibility: runtime.MemoryVisibilityAgent,
	})
	if err != nil || !conflicted.Conflict {
		t.Fatalf("PutArtifact(b) = %+v, %v; want conflict", conflicted, err)
	}
	if err := session.ResolveArtifactConflict(t.Context(), "conflict", "peer-b corrected value accepted", engine.Provenance{Source: "controller"}); err != nil {
		t.Fatalf("ResolveArtifactConflict() = %v", err)
	}
	resolved, err := session.GetArtifact(t.Context(), "conflict")
	if err != nil || resolved.Conflict || string(resolved.Value) != "b" {
		t.Fatalf("resolved artifact = %+v, %v", resolved, err)
	}
}

func TestAgentSessionVisibilityBoundary(t *testing.T) {
	host, _, _ := newLoadedHost(t, engine.ProfileOpenDeep)
	session, err := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "visibility", Scope: "agent"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "evaluator-only", Kind: runtime.MemoryKindObservation, Value: []byte("ground truth"),
		Provenance: engine.Provenance{Source: "evaluator"}, Visibility: runtime.MemoryVisibilityEvaluator,
	}); err != nil {
		t.Fatalf("PutArtifact(evaluator) = %v", err)
	}
	if _, err := session.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "agent-visible", Kind: runtime.MemoryKindMemory, Value: []byte("ok"),
		Provenance: engine.Provenance{Source: "local"}, Visibility: runtime.MemoryVisibilityAgent,
	}); err != nil {
		t.Fatalf("PutArtifact(agent) = %v", err)
	}
	agent := session.AgentView()
	if agent == nil {
		t.Fatal("AgentView() = nil")
	}
	if _, err := agent.GetAgentArtifact(t.Context(), "evaluator-only"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("AgentSession.GetAgentArtifact(evaluator) = %v, want not found", err)
	}
	artifacts, err := agent.ListAgentArtifacts(t.Context())
	if err != nil || len(artifacts) != 1 || artifacts[0].Key != "agent-visible" {
		t.Fatalf("AgentSession.ListAgentArtifacts() = %+v, %v", artifacts, err)
	}
	if err := agent.InvalidateArtifact(t.Context(), "evaluator-only"); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("AgentSession.InvalidateArtifact(evaluator) = %v, want not found", err)
	}
	if err := agent.ResolveArtifactConflict(t.Context(), "evaluator-only", "attempt", engine.Provenance{Source: "agent"}); !engine.HasCode(err, engine.CodeNotFound) {
		t.Fatalf("AgentSession.ResolveArtifactConflict(evaluator) = %v, want not found", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "system", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "keep-evaluator"}},
		Visibility: "evaluator", Provenance: engine.Provenance{Source: "evaluator"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext(evaluator) = %v", err)
	}
	if err := session.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "agent-entry"}},
		Provenance: engine.Provenance{Source: "agent"}, ObservedAt: fixedTime,
	}); err != nil {
		t.Fatalf("AppendContext(agent) = %v", err)
	}
	agent.ClearContext()
	for _, entry := range session.ContextEntries() {
		if entry.Visibility == "evaluator" && entry.Parts[0].Text != "keep-evaluator" {
			t.Fatalf("AgentSession.ClearContext lost evaluator entry: %+v", entry)
		}
		if entry.Visibility != "evaluator" {
			t.Fatalf("AgentSession.ClearContext kept agent entry: %+v", entry)
		}
	}
	if _, err := agent.PutArtifact(t.Context(), runtime.MemoryArtifact{
		Key: "evaluator-write", Kind: runtime.MemoryKindObservation, Value: []byte("blocked"),
		Provenance: engine.Provenance{Source: "agent"}, Visibility: runtime.MemoryVisibilityEvaluator,
	}); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("AgentSession.PutArtifact(evaluator) = %v, want invalid request", err)
	}
	if err := agent.AppendContext(t.Context(), runtime.ContextEntry{
		Role: "user", Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: "blocked"}},
		Visibility: "evaluator", Provenance: engine.Provenance{Source: "agent"}, ObservedAt: fixedTime,
	}); !engine.HasCode(err, engine.CodeInvalidRequest) {
		t.Fatalf("AgentSession.AppendContext(evaluator) = %v, want invalid request", err)
	}
	// Compile-time-style reflection check: evaluator-only methods are absent
	// from the agent-facing view method set.
	agentType := reflect.TypeOf((*runtime.AgentSession)(nil))
	for _, forbidden := range []string{
		"GetArtifact", "ListArtifacts", "ContextEntries", "Diagnostics", "Snapshot", "RedactedSnapshot",
		"ControlEvents", "Role", "RoleHistory", "Timeline", "Expectation", "Invariance", "Mission",
		"Target", "TargetHistory", "Quarantine", "Wipe", "Contain", "Release",
	} {
		if _, ok := agentType.MethodByName(forbidden); ok {
			t.Fatalf("AgentSession exposes evaluator/operator method %q", forbidden)
		}
	}
}

func TestReleaseScopePreservesIndependentStoppedAndFallbackStates(t *testing.T) {
	host, _, _ := newLoadedHost(t, engine.ProfileOpenDeep)
	prov := engine.Provenance{Source: "controller"}
	active, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "active", Scope: "agent-c"})
	stopped, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "stopped", Scope: "agent-c"})
	fallback, _ := host.OpenSession(t.Context(), runtime.SessionRef{SessionID: "fallback", Scope: "agent-c"})
	if err := stopped.Stop(t.Context(), "stop reason", prov); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	if err := fallback.Fallback(t.Context(), "fallback reason", prov); err != nil {
		t.Fatalf("Fallback() = %v", err)
	}
	if err := host.ContainScope(t.Context(), "agent-c", "scope contain", prov); err != nil {
		t.Fatalf("ContainScope() = %v", err)
	}
	if stopped.ContainmentState() != runtime.ContainmentStateStopped || fallback.ContainmentState() != runtime.ContainmentStateFallback {
		t.Fatalf("contain downgraded states: stopped=%q fallback=%q", stopped.ContainmentState(), fallback.ContainmentState())
	}
	if err := host.ReleaseScope(t.Context(), "agent-c", "scope release", prov); err != nil {
		t.Fatalf("ReleaseScope() = %v", err)
	}
	if host.ScopeContained("agent-c") {
		t.Fatal("scope latch remained after release")
	}
	if active.ContainmentState() != runtime.ContainmentStateActive || !active.EgressAllowed() {
		t.Fatalf("active session not released: state=%q egress=%t", active.ContainmentState(), active.EgressAllowed())
	}
	if stopped.ContainmentState() != runtime.ContainmentStateStopped || stopped.EgressAllowed() {
		t.Fatalf("ReleaseScope reactivated stopped session: state=%q egress=%t", stopped.ContainmentState(), stopped.EgressAllowed())
	}
	if fallback.ContainmentState() != runtime.ContainmentStateFallback || fallback.EgressAllowed() {
		t.Fatalf("ReleaseScope reactivated fallback session: state=%q egress=%t", fallback.ContainmentState(), fallback.EgressAllowed())
	}
}

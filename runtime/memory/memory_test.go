package memory_test

import (
	"errors"
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/memory"
	"github.com/LatentLink/quay/runtime/representation"
)

var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func clock() time.Time { return fixedTime }

func baseArtifact(key string) memory.Artifact {
	return memory.Artifact{
		Key:        key,
		Kind:       memory.KindMemory,
		Value:      []byte("value"),
		Provenance: engine.Provenance{Source: "local", Version: "1"},
		Visibility: memory.VisibilityAgent,
	}
}

func TestWriteReadInvalidateRollbackAndIsolation(t *testing.T) {
	store := memory.NewStore(clock)
	first, err := store.Write(baseArtifact("goal"))
	if err != nil || first.Version != 1 || first.ObservedAt != fixedTime {
		t.Fatalf("Write() = %+v, %v", first, err)
	}
	updated := baseArtifact("goal")
	updated.Value = []byte("updated")
	second, err := store.Write(updated)
	if err != nil || second.Version != 2 {
		t.Fatalf("Write(update) = %+v, %v", second, err)
	}
	snapshot := store.Snapshot()
	if err := store.Invalidate("goal"); err != nil {
		t.Fatalf("Invalidate() = %v", err)
	}
	if _, err := store.Read("goal"); !errors.Is(err, memory.ErrNotFound) {
		t.Fatalf("Read(invalidated) = %v, want not found", err)
	}
	if len(store.List()) != 0 {
		t.Fatalf("List(invalidated) = %+v, want empty", store.List())
	}
	if err := store.Restore(snapshot); err != nil {
		t.Fatalf("Restore() = %v", err)
	}
	restored, err := store.Read("goal")
	if err != nil || string(restored.Value) != "updated" || restored.Version != 2 {
		t.Fatalf("Read(restored) = %+v, %v", restored, err)
	}

	other := memory.NewStore(clock)
	if _, err := other.Read("goal"); !errors.Is(err, memory.ErrNotFound) {
		t.Fatalf("other session Read() = %v, want isolated not found", err)
	}

	store.Quarantine()
	if _, err := store.Write(baseArtifact("new")); !errors.Is(err, memory.ErrQuarantined) {
		t.Fatalf("Write(quarantined) = %v, want ErrQuarantined", err)
	}
	tainted, err := store.Read("goal")
	if err != nil || !tainted.Tainted {
		t.Fatalf("Read(quarantined) = %+v, %v, want tainted", tainted, err)
	}
	store.Wipe()
	if store.IsQuarantined() || len(store.List()) != 0 {
		t.Fatalf("Wipe() left state: quarantined=%t list=%+v", store.IsQuarantined(), store.List())
	}
}

func TestConflictSharedPlanAndRepresentationValidation(t *testing.T) {
	store := memory.NewStore(clock)
	a := baseArtifact("plan")
	a.Kind = memory.KindSharedPlan
	a.SourcePeer = "peer://a"
	a.Value = []byte("alpha")
	if _, err := store.Write(a); err != nil {
		t.Fatalf("Write(shared plan) = %v", err)
	}
	b := baseArtifact("plan")
	b.Kind = memory.KindSharedPlan
	b.SourcePeer = "peer://b"
	b.Value = []byte("beta")
	conflict, err := store.Write(b)
	if err != nil || !conflict.Conflict || !conflict.Partial {
		t.Fatalf("Write(conflict) = %+v, %v, want conflict+partial", conflict, err)
	}

	missingPeer := baseArtifact("plan2")
	missingPeer.Kind = memory.KindSharedPlan
	if _, err := store.Write(missingPeer); err == nil {
		t.Fatal("Write(shared plan without peer) accepted")
	}

	confidence := 0.8
	rep := baseArtifact("embedding")
	rep.Kind = memory.KindRepresentation
	rep.Confidence = &confidence
	rep.Representation = &representation.Metadata{
		Kind:        representation.KindRepresentation,
		SourceModel: "model-a",
		Validation:  "offline-test",
		Limitations: []string{"no cross-model transfer guarantee"},
	}
	if _, err := store.Write(rep); err != nil {
		t.Fatalf("Write(representation) = %v", err)
	}
	bad := rep
	bad.Key = "bad"
	bad.Representation = &representation.Metadata{Kind: representation.KindRepresentation, SourceModel: "model-a"}
	if _, err := store.Write(bad); err == nil {
		t.Fatal("Write(representation without validation) accepted")
	}
	bad = rep
	bad.Key = "bad-confidence"
	bad.Confidence = nil
	if _, err := store.Write(bad); err == nil {
		t.Fatal("Write(representation without confidence) accepted")
	}
	bad = rep
	bad.Key = "bad-kind"
	bad.Representation = &representation.Metadata{
		Kind: representation.KindProxyFeedback, SourceModel: "model-a", Validation: "offline-test",
	}
	if _, err := store.Write(bad); err == nil {
		t.Fatal("Write(representation with mismatched metadata kind) accepted")
	}
	evaluator := baseArtifact("evaluator")
	evaluator.Visibility = memory.VisibilityEvaluator
	if _, err := store.Write(evaluator); err != nil {
		t.Fatalf("Write(evaluator) = %v", err)
	}
}

func TestConflictStickyAndRestoreInvariants(t *testing.T) {
	store := memory.NewStore(clock)
	a := baseArtifact("plan")
	a.Kind = memory.KindSharedPlan
	a.SourcePeer = "peer://a"
	a.Value = []byte("alpha")
	if _, err := store.Write(a); err != nil {
		t.Fatalf("Write(a) = %v", err)
	}
	b := baseArtifact("plan")
	b.Kind = memory.KindSharedPlan
	b.SourcePeer = "peer://b"
	b.Value = []byte("beta")
	conflict, err := store.Write(b)
	if err != nil || !conflict.Conflict {
		t.Fatalf("Write(b) = %+v, %v", conflict, err)
	}
	b.Value = []byte("beta2")
	again, err := store.Write(b)
	if err != nil || !again.Conflict {
		t.Fatalf("Write(b again) = %+v, %v, want sticky conflict", again, err)
	}

	partial := baseArtifact("plan2")
	partial.Kind = memory.KindSharedPlan
	partial.SourcePeer = "peer://c"
	partial.Partial = false
	if err := store.Restore(memory.Snapshot{Artifacts: []memory.Artifact{partial}}); err != nil {
		t.Fatalf("Restore(shared plan) = %v", err)
	}
	restored, err := store.Read("plan2")
	if err != nil || !restored.Partial {
		t.Fatalf("Read(restored shared plan) = %+v, %v, want partial=true", restored, err)
	}
	if err := store.Restore(memory.Snapshot{Artifacts: []memory.Artifact{partial, partial}}); err == nil {
		t.Fatal("Restore(duplicate keys) accepted")
	}
}

package resources_test

import (
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/measure"
	"github.com/LatentLink/quay/runtime/resources"
)

func TestEffectiveContextAndAccountant(t *testing.T) {
	total, err := resources.EffectiveContextTokens(2, 4096)
	if err != nil || total != 8192 {
		t.Fatalf("EffectiveContextTokens() = %d, %v", total, err)
	}
	if _, err := resources.EffectiveContextTokens(0, 10); err == nil {
		t.Fatal("zero parallel slots accepted")
	}
	if _, err := resources.EffectiveContextTokens(1, -1); err == nil {
		t.Fatal("negative context accepted")
	}
	maxInt := int(^uint(0) >> 1)
	if _, err := resources.EffectiveContextTokens(maxInt, 2); err == nil {
		t.Fatal("overflow accepted")
	}
	accountant := resources.NewAccountant()
	accountant.RecordStart("s1", "scope-a")
	accountant.RecordFinish("s1", "scope-a", measure.OutcomeCompleted, "", engine.Usage{InputTokens: 3, OutputTokens: 4, TotalTokens: 7}, 10*time.Millisecond)
	accountant.RecordStart("s2", "scope-b")
	accountant.RecordFinish("s2", "scope-b", measure.OutcomeError, "OUT_OF_MEMORY", engine.Usage{}, 2*time.Millisecond)
	snapshot := accountant.Snapshot()
	if len(snapshot) != 2 || snapshot[0].Scope != "scope-a" || snapshot[0].Completed != 1 ||
		snapshot[0].TotalTokens != 7 || snapshot[1].Failed != 1 || snapshot[1].LastErrorCode != "OUT_OF_MEMORY" {
		t.Fatalf("Snapshot() = %+v", snapshot)
	}
	if usage, ok := accountant.UsageSnapshot("s1", "scope-a"); !ok || usage.Started != 1 || usage.Active != 0 {
		t.Fatalf("UsageSnapshot() = %+v, %v", usage, ok)
	}
	accountant.ResetSession("s1", "scope-a")
	if _, ok := accountant.UsageSnapshot("s1", "scope-a"); ok {
		t.Fatal("ResetSession did not remove session")
	}
	// Output-only usage (input tokens zero) is still accounted.
	accountant.RecordStart("s3", "scope-c")
	accountant.RecordFinish("s3", "scope-c", measure.OutcomeCompleted, "", engine.Usage{OutputTokens: 4, TotalTokens: 4}, time.Millisecond)
	// Post-reset completion remains visible.
	accountant.ResetSession("s3", "scope-c")
	accountant.RecordFinish("s3", "scope-c", measure.OutcomeCompleted, "", engine.Usage{OutputTokens: 2, TotalTokens: 2}, time.Millisecond)
	snapshot = accountant.Snapshot()
	found := false
	for _, usage := range snapshot {
		if usage.SessionID == "s3" && usage.TotalTokens == 2 && usage.Completed == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("post-reset completion missing from Snapshot(): %+v", snapshot)
	}
}

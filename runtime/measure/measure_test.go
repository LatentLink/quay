package measure_test

import (
	"testing"
	"time"

	"github.com/LatentLink/quay/runtime/measure"
)

var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func TestCountersTimebaseAndOutcomes(t *testing.T) {
	now := fixedTime
	tracker := measure.NewTracker(func() time.Time { return now }, measure.Timebase{ID: "mission-clock", Monotonic: true})
	turn1, step1, err := tracker.Begin("session-a", "")
	if err != nil || turn1 != "turn-1" || step1 != "step-1" {
		t.Fatalf("Begin(1) = %q, %q, %v", turn1, step1, err)
	}
	now = now.Add(time.Second)
	turn2, step2, err := tracker.Begin("session-a", "turn-1")
	if err != nil || turn2 != "turn-1" || step2 != "step-2" {
		t.Fatalf("Begin(2 same turn) = %q, %q, %v", turn2, step2, err)
	}
	if err := tracker.Finish("session-a", turn2, measure.OutcomeCompleted, ""); err != nil {
		t.Fatalf("Finish(completed) = %v", err)
	}
	if err := tracker.Finish("session-a", turn2, measure.OutcomeCanceled, ""); err != nil {
		t.Fatalf("Finish(canceled) = %v", err)
	}
	if err := tracker.Finish("session-a", turn2, measure.OutcomeError, "OUT_OF_MEMORY"); err != nil {
		t.Fatalf("Finish(error) = %v", err)
	}
	if err := tracker.RecordRestart("session-a"); err != nil {
		t.Fatalf("RecordRestart() = %v", err)
	}
	turn3, step3, err := tracker.Begin("session-a", "")
	if err != nil || turn3 != "turn-2" || step3 != "step-3" {
		t.Fatalf("Begin(3) = %q, %q, %v", turn3, step3, err)
	}
	report := tracker.Report("session-a")
	if report.TurnCount != 2 || report.StepCount != 3 || report.Timebase.ID != "mission-clock" || !report.Timebase.Monotonic {
		t.Fatalf("Report() = %+v", report)
	}
	wantOutcomes := map[measure.Outcome]uint64{
		measure.OutcomeStarted: 3, measure.OutcomeCompleted: 1, measure.OutcomeCanceled: 1,
		measure.OutcomeError: 1, measure.OutcomeRestarted: 1,
	}
	for outcome, want := range wantOutcomes {
		if report.Outcomes[outcome] != want {
			t.Fatalf("outcomes[%s] = %d, want %d (all=%+v)", outcome, report.Outcomes[outcome], want, report.Outcomes)
		}
	}
	if report.LastOutcome != measure.OutcomeStarted || report.StartedAt.IsZero() || report.UpdatedAt.IsZero() {
		t.Fatalf("lifecycle metadata = %+v", report)
	}
	other := tracker.Report("session-b")
	if other.TurnCount != 0 || other.StepCount != 0 {
		t.Fatalf("session-b report = %+v, want isolated zero", other)
	}

	snapshot := tracker.Snapshot()
	tracker.Reset("session-a")
	if tracker.Report("session-a").StepCount != 0 {
		t.Fatal("Reset did not clear session")
	}
	tracker.Restore(snapshot)
	if tracker.Report("session-a").StepCount != 3 {
		t.Fatalf("Restore() = %+v", tracker.Report("session-a"))
	}
	if _, _, err := tracker.Begin("", ""); err == nil {
		t.Fatal("Begin(empty session) accepted")
	}
	if err := tracker.Finish("session-a", "", "bogus", ""); err == nil {
		t.Fatal("Finish(invalid outcome) accepted")
	}
}

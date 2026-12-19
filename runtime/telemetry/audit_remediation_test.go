package telemetry_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/LatentLink/quay/runtime/telemetry"
)

func TestProtectedEvictionAndRingOrder(t *testing.T) {
	hub := telemetry.NewHub(func() time.Time { return fixedTime }, "runtime-utc", 3, nil)
	for i := 0; i < 3; i++ {
		if _, err := hub.Record(telemetry.Event{
			EventType: "containment_event", Visibility: telemetry.VisibilityEvaluator,
			Payload: map[string]any{"i": i},
		}); err != nil {
			t.Fatalf("Record(protected) = %v", err)
		}
	}
	for i := 0; i < 5; i++ {
		if _, err := hub.Record(telemetry.Event{
			EventType: "scheduler_admission", Visibility: telemetry.VisibilityEvaluator,
			Payload: map[string]any{"i": i},
		}); err != nil {
			t.Fatalf("Record(noisy) = %v", err)
		}
	}
	events := hub.Events(telemetry.Filter{})
	if len(events) != 3 {
		t.Fatalf("retained = %d, want 3", len(events))
	}
	for i, event := range events {
		if event.EventType != "containment_event" || event.Payload["i"] != i {
			t.Fatalf("protected event/order changed: %+v", events)
		}
	}
	stats := hub.Stats()
	if stats.Retained != 3 || stats.Retention != 3 || stats.Evicted != 5 || stats.ProtectedEvicted != 0 {
		t.Fatalf("Stats() = %+v", stats)
	}

	// When all retained events are protected and a new protected event arrives,
	// protected eviction is counted honestly and ring order stays intact.
	for i := 3; i < 5; i++ {
		if _, err := hub.Record(telemetry.Event{
			EventType: "trust_signal", Visibility: telemetry.VisibilityEvaluator,
			Payload: map[string]any{"i": i},
		}); err != nil {
			t.Fatalf("Record(protected2) = %v", err)
		}
	}
	events = hub.Events(telemetry.Filter{})
	if len(events) != 3 {
		t.Fatalf("retained after protected wrap = %d", len(events))
	}
	if events[0].EventType != "containment_event" || events[0].Payload["i"] != 2 ||
		events[1].EventType != "trust_signal" || events[1].Payload["i"] != 3 ||
		events[2].EventType != "trust_signal" || events[2].Payload["i"] != 4 {
		t.Fatalf("ring order after protected eviction = %+v", events)
	}
	if stats := hub.Stats(); stats.ProtectedEvicted != 2 || stats.Evicted != 7 {
		t.Fatalf("Stats(protected) = %+v", stats)
	}
}

func BenchmarkHubRecord(b *testing.B) {
	hub := telemetry.NewHub(func() time.Time { return fixedTime }, "runtime-utc", 1024, nil)
	event := telemetry.Event{
		EventType: "scheduler_admission", Visibility: telemetry.VisibilityEvaluator,
		SessionID: "session-1", Payload: map[string]any{"request_id": "req-1"},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		event.EventID = fmt.Sprintf("evt-%d", i)
		if _, err := hub.Record(event); err != nil {
			b.Fatal(err)
		}
	}
}

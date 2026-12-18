package telemetry_test

import (
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/quay/runtime/security"
	"github.com/LatentLink/quay/runtime/telemetry"
)

var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func TestHubRetentionCorrelationVisibilityAndRedaction(t *testing.T) {
	redactor := security.NewRedactor("super-secret")
	hub := telemetry.NewHub(func() time.Time { return fixedTime }, "mission-clock", 2, redactor)
	first, err := hub.Record(telemetry.Event{
		EventType: "generation_completed", Visibility: telemetry.VisibilityAgent,
		Payload: map[string]any{"note": "used super-secret", "api_key": "raw", "tokens": 3},
	})
	if err != nil {
		t.Fatalf("Record(1) = %v", err)
	}
	if first.EventID == "" || first.CorrelationID == "" || first.Timebase != "mission-clock" || first.Timestamp != fixedTime {
		t.Fatalf("Record(1) metadata = %+v", first)
	}
	if first.Payload["api_key"] != "[REDACTED]" || first.Payload["note"] != "used [REDACTED]" || first.Payload["tokens"] != 3 {
		t.Fatalf("Record(1) payload = %+v", first.Payload)
	}
	if _, err := hub.Record(telemetry.Event{EventType: "bad", Visibility: "public"}); err == nil {
		t.Fatal("invalid visibility accepted")
	}
	if _, err := hub.Record(telemetry.Event{Visibility: telemetry.VisibilityAgent}); err == nil {
		t.Fatal("empty event type accepted")
	}
	if _, err := hub.Record(telemetry.Event{EventType: "endpoint_event", Visibility: telemetry.VisibilityEvaluator, Source: telemetry.SourceEndpoint}); err != nil {
		t.Fatalf("Record(2) = %v", err)
	}
	if _, err := hub.Record(telemetry.Event{EventType: "third", Visibility: telemetry.VisibilityAgent}); err != nil {
		t.Fatalf("Record(3) = %v", err)
	}
	if hub.Len() != 2 {
		t.Fatalf("Len() = %d, want retention 2", hub.Len())
	}
	if events := hub.Events(telemetry.Filter{Visibility: telemetry.VisibilityEvaluator}); len(events) != 1 || events[0].Source != telemetry.SourceEndpoint {
		t.Fatalf("Events(evaluator) = %+v", events)
	}
	if events := hub.Events(telemetry.Filter{Limit: 1}); len(events) != 1 || events[0].EventType != "third" {
		t.Fatalf("Events(limit) = %+v", events)
	}
	hub.Clear()
	if hub.Len() != 0 {
		t.Fatal("Clear did not empty hub")
	}
}

func TestHubDerivesStableCorrelation(t *testing.T) {
	hub := telemetry.NewHub(func() time.Time { return fixedTime }, "runtime-utc", 10, security.NewRedactor("super-secret"))
	first, err := hub.Record(telemetry.Event{
		EventType: "generation_started", Visibility: telemetry.VisibilityAgent,
		SessionID: "s1", TurnID: "turn-1",
	})
	if err != nil {
		t.Fatalf("Record(1) = %v", err)
	}
	second, err := hub.Record(telemetry.Event{
		EventType: "generation_completed", Visibility: telemetry.VisibilityAgent,
		SessionID: "s1", TurnID: "turn-1",
	})
	if err != nil {
		t.Fatalf("Record(2) = %v", err)
	}
	if first.CorrelationID != "session:s1" || second.CorrelationID != first.CorrelationID {
		t.Fatalf("correlation ids = %q, %q", first.CorrelationID, second.CorrelationID)
	}
	byRequest, err := hub.Record(telemetry.Event{
		EventType: "generation_completed", Visibility: telemetry.VisibilityAgent,
		RequestID: "req-1",
	})
	if err != nil || byRequest.CorrelationID != "request:req-1" {
		t.Fatalf("request correlation = %+v, %v", byRequest, err)
	}
	redacted, err := hub.Record(telemetry.Event{
		EventType: "endpoint_event", Visibility: telemetry.VisibilityEvaluator,
		AdaptorID: "adaptor-super-secret", AgentID: "agent-super-secret",
		ContextRef: "ctx-super-secret", Mode: "mode-super-secret",
		OperationID: "op-super-secret", ServiceID: "svc-super-secret",
	})
	if err != nil || strings.Contains(redacted.AdaptorID, "super-secret") ||
		strings.Contains(redacted.ContextRef, "super-secret") || strings.Contains(redacted.Mode, "super-secret") ||
		strings.Contains(redacted.OperationID, "super-secret") || strings.Contains(redacted.ServiceID, "super-secret") {
		t.Fatalf("hub event fields not redacted: %+v, %v", redacted, err)
	}
}

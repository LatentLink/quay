// Package telemetry implements one bounded fan-in/correlation path for
// runtime and endpoint events with visibility labels and redaction. It is not
// an evaluator ground-truth channel and makes no operational-certification
// claim.
package telemetry

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
)

// DefaultRetention bounds retained events in a host-local hub.
const DefaultRetention = 1024

// Visibility labels agent-visible vs evaluator/control telemetry.
const (
	VisibilityAgent     = "agent"
	VisibilityEvaluator = "evaluator"
)

// Source labels the emitting side of the fan-in path.
const (
	SourceRuntime  = "runtime"
	SourceEndpoint = "endpoint"
)

// Redactor redacts strings and payload maps. The zero/nil redactor is identity.
type Redactor interface {
	RedactString(string) string
	RedactMap(map[string]any) map[string]any
}

// Event is one structured, correlated telemetry/audit event in the fan-in hub.
type Event struct {
	EventID       string
	EventType     string
	Severity      string
	Source        string
	AdaptorID     string
	AgentID       string
	SessionID     engine.SessionID
	TurnID        engine.TurnID
	RequestID     engine.RequestID
	CorrelationID string
	OperationID   string
	ServiceID     string
	Timebase      string
	Timestamp     time.Time
	Visibility    string
	Mode          string
	ContextRef    string
	Confidence    *float64
	Provenance    engine.Provenance
	Payload       map[string]any
}

// Filter selects events from the hub. Zero fields match all; Limit caps the
// returned newest events when positive.
type Filter struct {
	SessionID  engine.SessionID
	EventType  string
	Source     string
	Visibility string
	Limit      int
}

// Hub is a bounded in-memory fan-in recorder shared by runtime and endpoint
// event paths.
type Hub struct {
	mu        sync.Mutex
	now       func() time.Time
	timebase  string
	retention int
	redactor  Redactor
	events    []Event
	sequence  uint64
	corrSeq   uint64
	evicted   uint64
}

// NewHub constructs a telemetry hub with an explicit clock/retention/redactor.
func NewHub(now func() time.Time, timebase string, retention int, redactor Redactor) *Hub {
	if now == nil {
		now = time.Now
	}
	if timebase == "" {
		timebase = "runtime-utc"
	}
	if retention <= 0 {
		retention = DefaultRetention
	}
	return &Hub{
		now:       func() time.Time { return now().UTC() },
		timebase:  timebase,
		retention: retention,
		redactor:  redactor,
	}
}

func validVisibility(visibility string) bool {
	return visibility == VisibilityAgent || visibility == VisibilityEvaluator
}

// Record validates, redacts, correlates, and stores one event. Events must
// set their own valid visibility; the hub never invents evaluator-only data.
func (h *Hub) Record(event Event) (Event, error) {
	if event.EventType == "" {
		return Event{}, errors.New("telemetry: event_type must not be empty")
	}
	if !validVisibility(event.Visibility) {
		return Event{}, fmt.Errorf("telemetry: invalid visibility %q", event.Visibility)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sequence++
	if event.EventID == "" {
		event.EventID = fmt.Sprintf("evt-%d", h.sequence)
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = h.now()
	} else {
		event.Timestamp = event.Timestamp.UTC()
	}
	if event.Severity == "" {
		event.Severity = "info"
	}
	if event.Source == "" {
		event.Source = SourceRuntime
	}
	if event.Timebase == "" {
		event.Timebase = h.timebase
	}
	if event.CorrelationID == "" {
		switch {
		case event.SessionID != "":
			event.CorrelationID = "session:" + string(event.SessionID)
		case event.RequestID != "":
			event.CorrelationID = "request:" + string(event.RequestID)
		case event.TurnID != "":
			event.CorrelationID = "turn:" + string(event.TurnID)
		default:
			h.corrSeq++
			event.CorrelationID = fmt.Sprintf("corr-%d", h.corrSeq)
		}
	}
	event.EventID = h.redactString(event.EventID)
	event.EventType = h.redactString(event.EventType)
	event.Severity = h.redactString(event.Severity)
	event.Source = h.redactString(event.Source)
	event.AdaptorID = h.redactString(event.AdaptorID)
	event.AgentID = h.redactString(event.AgentID)
	event.CorrelationID = h.redactString(event.CorrelationID)
	event.OperationID = h.redactString(event.OperationID)
	event.ServiceID = h.redactString(event.ServiceID)
	event.Mode = h.redactString(event.Mode)
	event.Timebase = h.redactString(event.Timebase)
	event.ContextRef = h.redactString(event.ContextRef)
	event.Payload = h.redactMap(event.Payload)
	event.Provenance.Source = h.redactString(event.Provenance.Source)
	event.Provenance.Version = h.redactString(event.Provenance.Version)
	event.Provenance.Digest = h.redactString(event.Provenance.Digest)
	event.Provenance.Notes = h.redactString(event.Provenance.Notes)
	h.events = append(h.events, cloneEvent(event))
	for len(h.events) > h.retention {
		index := 0
		for i, existing := range h.events {
			if !protectedEvent(existing.EventType) {
				index = i
				break
			}
		}
		h.events = slices.Delete(h.events, index, index+1)
		h.evicted++
	}
	return cloneEvent(event), nil
}

// Events returns filtered copies of retained events in order.
func (h *Hub) Events(filter Filter) []Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	result := make([]Event, 0, len(h.events))
	for _, event := range h.events {
		if filter.SessionID != "" && event.SessionID != filter.SessionID {
			continue
		}
		if filter.EventType != "" && event.EventType != filter.EventType {
			continue
		}
		if filter.Source != "" && event.Source != filter.Source {
			continue
		}
		if filter.Visibility != "" && event.Visibility != filter.Visibility {
			continue
		}
		result = append(result, cloneEvent(event))
	}
	if filter.Limit > 0 && len(result) > filter.Limit {
		result = result[len(result)-filter.Limit:]
	}
	return result
}

// protectedEvent reports event classes that retain reserved capacity against
// chatty operational events (for example scheduler admission/probe/resource
// churn) so containment/trust/recovery/diagnostic evidence is not silently
// evicted first.
func protectedEvent(eventType string) bool {
	switch eventType {
	case "containment_event", "scope_containment_event", "failure_signal",
		"trust_signal", "trust_signal_refused", "trust_signal_reanchored",
		"recovery_event", "availability_event", "control_event",
		"context_diagnostics", "redaction_degradation",
		"session_closed", "session_evicted":
		return true
	default:
		return false
	}
}

// Evicted reports total events evicted due to bounded retention (separate from
// validation drops).
func (h *Hub) Evicted() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.evicted
}

// Len reports retained event count.
func (h *Hub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.events)
}

// Clear removes retained events.
func (h *Hub) Clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = nil
}

func (h *Hub) redactString(value string) string {
	if h.redactor == nil {
		return value
	}
	return h.redactor.RedactString(value)
}

func (h *Hub) redactMap(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	if h.redactor != nil {
		return h.redactor.RedactMap(values)
	}
	return cloneMap(values)
}

func cloneEvent(event Event) Event {
	event.Payload = cloneMap(event.Payload)
	if event.Confidence != nil {
		event.Confidence = new(*event.Confidence)
	}
	return event
}

func cloneMap(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = cloneAny(value)
	}
	return result
}

func cloneAny(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneMap(typed)
	case []any:
		cloned := make([]any, len(typed))
		for i, entry := range typed {
			cloned[i] = cloneAny(entry)
		}
		return cloned
	case []byte:
		return slices.Clone(typed)
	case map[string]string:
		cloned := make(map[string]string, len(typed))
		for key, entry := range typed {
			cloned[key] = entry
		}
		return cloned
	case []string:
		return slices.Clone(typed)
	default:
		return value
	}
}

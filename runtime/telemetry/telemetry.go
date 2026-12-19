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
	mu               sync.Mutex
	now              func() time.Time
	timebase         string
	retention        int
	redactor         Redactor
	events           []Event
	head             int
	unprotected      int
	sequence         uint64
	corrSeq          uint64
	evicted          uint64
	protectedEvicted uint64
}

// Stats is a read-only snapshot of hub retention counters.
type Stats struct {
	Retained         int
	Retention        int
	Evicted          uint64
	ProtectedEvicted uint64
	Sequence         uint64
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
	// Redact outside the hub lock; redaction is independent and can be costly.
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
	h.storeEventLocked(event)
	return cloneEvent(event), nil
}

func (h *Hub) storeEventLocked(event Event) {
	stored := cloneEvent(event)
	if len(h.events) < h.retention {
		h.events = append(h.events, stored)
		if !protectedEvent(event.EventType) {
			h.unprotected++
		}
		return
	}
	n := len(h.events)
	evictIndex := 0
	switch {
	case h.unprotected > 0:
		for i := 0; i < n; i++ {
			if !protectedEvent(h.events[(h.head+i)%n].EventType) {
				evictIndex = i
				break
			}
		}
	case !protectedEvent(event.EventType):
		// All retained events are protected; drop the new unprotected event
		// rather than silently evicting protected evidence.
		h.evicted++
		return
	default:
		h.protectedEvicted++
	}
	physical := (h.head + evictIndex) % n
	evictedEvent := h.events[physical]
	if !protectedEvent(evictedEvent.EventType) {
		h.unprotected--
	}
	if evictIndex == 0 {
		h.events[h.head] = stored
		h.head = (h.head + 1) % n
	} else {
		for i := evictIndex; i < n-1; i++ {
			h.events[(h.head+i)%n] = h.events[(h.head+i+1)%n]
		}
		h.events[(h.head+n-1)%n] = stored
	}
	if !protectedEvent(event.EventType) {
		h.unprotected++
	}
	h.evicted++
}

// Events returns filtered copies of retained events in order.
func (h *Hub) Events(filter Filter) []Event {
	h.mu.Lock()
	snapshot := make([]Event, len(h.events))
	for i := range snapshot {
		snapshot[i] = h.events[(h.head+i)%len(h.events)]
	}
	h.mu.Unlock()
	result := make([]Event, 0, len(snapshot))
	for _, event := range snapshot {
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
	h.evicted += uint64(len(h.events))
	if h.unprotected < len(h.events) {
		h.protectedEvicted += uint64(len(h.events) - h.unprotected) //nolint:gosec // non-negative retained count delta
	}
	h.events = nil
	h.head = 0
	h.unprotected = 0
}

// Stats returns a read-only snapshot of retention counters without exposing
// mutable hub state.
func (h *Hub) Stats() Stats {
	h.mu.Lock()
	defer h.mu.Unlock()
	return Stats{
		Retained:         len(h.events),
		Retention:        h.retention,
		Evicted:          h.evicted,
		ProtectedEvicted: h.protectedEvicted,
		Sequence:         h.sequence,
	}
}

// ProtectedEvicted reports protected events evicted when all retained events
// were protected and bounded retention required dropping one.
func (h *Hub) ProtectedEvicted() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.protectedEvicted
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

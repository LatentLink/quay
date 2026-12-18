// Package containment implements local session stop/cancel/containment/
// fallback/quarantine state, failure-signal recording, incident/recovery
// timelines, and egress-gate handoff state. It contains no trust, route, or
// policy decisions; callers/external policy decide when to apply actions.
package containment

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
)

// DefaultMaxEvents bounds retained per-session timeline events.
const DefaultMaxEvents = 256

// State is the local containment state for one session.
type State string

const (
	StateActive      State = "active"
	StateContained   State = "contained"
	StateStopped     State = "stopped"
	StateFallback    State = "fallback"
	StateQuarantined State = "quarantined"
)

// Action is one explicit containment/recovery hook invocation.
type Action string

const (
	ActionContain       Action = "contain"
	ActionStop          Action = "stop"
	ActionCancel        Action = "cancel"
	ActionFallback      Action = "fallback"
	ActionAbort         Action = "abort"
	ActionOverride      Action = "override"
	ActionQuarantine    Action = "quarantine"
	ActionRelease       Action = "release"
	ActionRecover       Action = "recover"
	ActionFailureSignal Action = "failure_signal"
)

// Event is one containment timeline/audit record.
type Event struct {
	ID          string
	SessionID   engine.SessionID
	IncidentID  string
	Action      Action
	State       State
	Reason      string
	FailureType string
	Provenance  engine.Provenance
	Details     map[string]any
	Timestamp   time.Time
}

// FailureSignal is an externally supplied failure/compromise/uncertainty/
// conflict signal recorded locally; the runtime does not infer policy from it.
type FailureSignal struct {
	SignalID   string
	SignalType string
	Message    string
	Details    map[string]any
	Provenance engine.Provenance
}

// Validate checks a failure signal.
func (s FailureSignal) Validate() error {
	if s.SignalID == "" {
		return errors.New("containment: failure signal id must not be empty")
	}
	if s.SignalType == "" {
		return errors.New("containment: failure signal type must not be empty")
	}
	if s.Message == "" {
		return errors.New("containment: failure signal message must not be empty")
	}
	return nil
}

// Snapshot captures containment state for session rollback/export.
type Snapshot struct {
	State       State
	IncidentID  string
	Events      []Event
	Sequence    uint64
	IncidentSeq uint64
}

// Controller owns containment state for one session.
type Controller struct {
	mu          sync.Mutex
	now         func() time.Time
	maxEvents   int
	state       State
	incidentID  string
	incidentSeq uint64
	sequence    uint64
	events      []Event
}

// NewController constructs an active containment controller.
func NewController(now func() time.Time, maxEvents int) *Controller {
	if now == nil {
		now = time.Now
	}
	if maxEvents <= 0 {
		maxEvents = DefaultMaxEvents
	}
	return &Controller{
		now:       func() time.Time { return now().UTC() },
		maxEvents: maxEvents,
		state:     StateActive,
	}
}

// State returns the current containment state.
func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// EgressAllowed reports whether outbound coordination/transport egress is
// allowed for this session. Only an active session permits egress; contained,
// stopped, fallback, and quarantined sessions are blocked ("quarantine = no
// egress" handoff).
func (c *Controller) EgressAllowed() bool {
	_, allowed := c.Status()
	return allowed
}

// Status returns containment state and egress permission from one atomic read.
func (c *Controller) Status() (State, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state, c.state == StateActive
}

func isValidAction(action Action) bool {
	switch action {
	case ActionContain, ActionStop, ActionCancel, ActionFallback, ActionAbort,
		ActionOverride, ActionQuarantine, ActionRelease, ActionRecover, ActionFailureSignal:
		return true
	default:
		return false
	}
}

// Apply records one explicit hook action and transitions state. Failure-signal
// and cancel actions do not invent containment policy; they record evidence so
// external control/authority can decide whether to contain.
func (c *Controller) Apply(action Action, sessionID engine.SessionID, reason string, provenance engine.Provenance, details map[string]any) (Event, error) {
	if !isValidAction(action) {
		return Event{}, fmt.Errorf("containment: unknown action %q", action)
	}
	if sessionID == "" {
		return Event{}, errors.New("containment: session id must not be empty")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	var next State
	switch action {
	case ActionContain, ActionOverride:
		switch c.state {
		case StateStopped, StateFallback, StateQuarantined:
			next = c.state
		default:
			next = StateContained
		}
	case ActionStop, ActionAbort:
		next = StateStopped
	case ActionFallback:
		next = StateFallback
	case ActionQuarantine:
		next = StateQuarantined
	case ActionRelease, ActionRecover:
		next = StateActive
	default: // cancel and failure_signal record events without changing state
		next = c.state
	}
	if (action == ActionRecover || action == ActionRelease) && reason == "" {
		return Event{}, fmt.Errorf("containment: %s reason must not be empty", action)
	}
	if next != StateActive && action != ActionCancel && action != ActionFailureSignal && reason == "" {
		return Event{}, fmt.Errorf("containment: %s reason must not be empty", action)
	}
	if action != ActionCancel && action != ActionFailureSignal && action != ActionRecover && action != ActionRelease && c.incidentID == "" {
		c.incidentSeq++
		c.incidentID = fmt.Sprintf("incident-%d", c.incidentSeq)
	}
	incidentID := c.incidentID
	if action == ActionFailureSignal && incidentID == "" {
		c.incidentSeq++
		c.incidentID = fmt.Sprintf("incident-%d", c.incidentSeq)
		incidentID = c.incidentID
	}
	c.state = next
	c.sequence++
	event := Event{
		ID:         fmt.Sprintf("containment-%d", c.sequence),
		SessionID:  sessionID,
		IncidentID: incidentID,
		Action:     action,
		State:      next,
		Reason:     reason,
		Provenance: provenance,
		Details:    cloneMap(details),
		Timestamp:  now,
	}
	if action == ActionFailureSignal {
		if signalType, ok := details["signal_type"].(string); ok {
			event.FailureType = signalType
		}
	}
	c.events = append(c.events, event)
	if len(c.events) > c.maxEvents {
		c.events = slices.Clone(c.events[len(c.events)-c.maxEvents:])
	}
	if (action == ActionRecover || action == ActionRelease) && next == StateActive {
		// Incident remains attached to the recovery/release event; new incidents
		// get a fresh id after recovery/release.
		c.incidentID = ""
	}
	return cloneEvent(event), nil
}

// Events returns a copy of the containment timeline.
func (c *Controller) Events() []Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	result := make([]Event, len(c.events))
	for i, event := range c.events {
		result[i] = cloneEvent(event)
	}
	return result
}

// Snapshot captures containment state for rollback/export.
func (c *Controller) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	events := make([]Event, len(c.events))
	for i, event := range c.events {
		events[i] = cloneEvent(event)
	}
	return Snapshot{
		State: c.state, IncidentID: c.incidentID, Events: events,
		Sequence: c.sequence, IncidentSeq: c.incidentSeq,
	}
}

// Restore replaces containment state from a snapshot. Restoring cannot clear
// an active quarantine (recovery must be explicit) and must not rewind the
// event sequence below the snapshot's latest event.
func (c *Controller) Restore(snapshot Snapshot) error {
	if snapshot.State != "" {
		switch snapshot.State {
		case StateActive, StateContained, StateStopped, StateFallback, StateQuarantined:
		default:
			return fmt.Errorf("containment: invalid snapshot state %q", snapshot.State)
		}
	}
	var maxEventSeq uint64
	for _, event := range snapshot.Events {
		if seq, ok := eventSequence(event.ID); ok && seq > maxEventSeq {
			maxEventSeq = seq
		}
	}
	if snapshot.Sequence < maxEventSeq {
		return fmt.Errorf("containment: snapshot sequence %d precedes event sequence %d", snapshot.Sequence, maxEventSeq)
	}
	state := snapshot.State
	if state == "" {
		state = StateActive
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == StateQuarantined && state == StateActive {
		return errors.New("containment: restore cannot clear an active quarantine; recover explicitly")
	}
	merged := make(map[string]Event, len(snapshot.Events)+len(c.events))
	for _, event := range snapshot.Events {
		merged[event.ID] = cloneEvent(event)
	}
	for _, event := range c.events {
		merged[event.ID] = cloneEvent(event)
	}
	events := make([]Event, 0, len(merged))
	for _, event := range merged {
		events = append(events, event)
	}
	slices.SortFunc(events, func(a, b Event) int {
		aseq, aok := eventSequence(a.ID)
		bseq, bok := eventSequence(b.ID)
		if aok && bok && aseq != bseq {
			return cmp.Compare(aseq, bseq)
		}
		return strings.Compare(a.ID, b.ID)
	})
	if len(events) > c.maxEvents {
		events = events[len(events)-c.maxEvents:]
	}
	var maxMergedSeq uint64
	for _, event := range events {
		if seq, ok := eventSequence(event.ID); ok && seq > maxMergedSeq {
			maxMergedSeq = seq
		}
	}
	c.state = state
	c.incidentID = snapshot.IncidentID
	if snapshot.Sequence > c.sequence {
		c.sequence = snapshot.Sequence
	}
	if maxMergedSeq > c.sequence {
		c.sequence = maxMergedSeq
	}
	if snapshot.IncidentSeq > c.incidentSeq {
		c.incidentSeq = snapshot.IncidentSeq
	}
	c.events = events
	return nil
}

func eventSequence(id string) (uint64, bool) {
	value, ok := strings.CutPrefix(id, "containment-")
	if !ok {
		return 0, false
	}
	seq, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, false
	}
	return seq, true
}

func cloneEvent(event Event) Event {
	event.Details = cloneMap(event.Details)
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

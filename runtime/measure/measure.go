// Package measure tracks per-session/per-turn inference-step and interaction
// turn counters, IDs, lifecycle outcomes, and explicit timebase metadata. The
// turn count is an interaction-turn proxy; it is not DICE role-coherence-length
// measurement, which remains TA2/TA3-owned.
package measure

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
)

// Timebase identifies the clock basis for measurement timestamps.
type Timebase struct {
	ID        string
	Monotonic bool
}

// Validate checks timebase metadata.
func (t Timebase) Validate() error {
	if t.ID == "" {
		return fmt.Errorf("measure: timebase id must not be empty")
	}
	return nil
}

// Outcome is a lifecycle outcome for a turn/step.
type Outcome string

const (
	OutcomeStarted   Outcome = "started"
	OutcomeCompleted Outcome = "completed"
	OutcomeCanceled  Outcome = "canceled"
	OutcomeError     Outcome = "error"
	OutcomeRestarted Outcome = "restarted"
)

// Valid reports whether o is a known outcome.
func (o Outcome) Valid() bool {
	switch o {
	case OutcomeStarted, OutcomeCompleted, OutcomeCanceled, OutcomeError, OutcomeRestarted:
		return true
	default:
		return false
	}
}

// Report is a point-in-time measurement snapshot for one session.
type Report struct {
	SessionID     engine.SessionID
	TurnID        engine.TurnID
	LastStepID    string
	TurnCount     uint64
	StepCount     uint64
	Outcomes      map[Outcome]uint64
	LastOutcome   Outcome
	LastErrorCode string
	StartedAt     time.Time
	UpdatedAt     time.Time
	Timebase      Timebase
}

type sessionState struct {
	turnID        engine.TurnID
	lastStepID    string
	turnCount     uint64
	stepCount     uint64
	outcomes      map[Outcome]uint64
	lastOutcome   Outcome
	lastErrorCode string
	startedAt     time.Time
	updatedAt     time.Time
}

// Tracker owns measurement state for one host.
type Tracker struct {
	mu       sync.Mutex
	now      func() time.Time
	timebase Timebase
	sessions map[engine.SessionID]*sessionState
}

// NewTracker constructs a tracker with an explicit clock and timebase.
func NewTracker(now func() time.Time, timebase Timebase) *Tracker {
	if now == nil {
		now = time.Now
	}
	return &Tracker{
		now:      func() time.Time { return now().UTC() },
		timebase: timebase,
		sessions: make(map[engine.SessionID]*sessionState),
	}
}

// Begin starts a step and returns the assigned turn/step IDs. An empty
// requested turn starts a new turn; reusing a turn ID counts another step in
// the same turn.
func (t *Tracker) Begin(sessionID engine.SessionID, requestedTurnID engine.TurnID) (engine.TurnID, string, error) {
	if sessionID == "" {
		return "", "", fmt.Errorf("measure: session id must not be empty")
	}
	if err := t.timebase.Validate(); err != nil {
		return "", "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	state := t.sessions[sessionID]
	if state == nil {
		state = &sessionState{outcomes: make(map[Outcome]uint64), startedAt: t.now()}
		t.sessions[sessionID] = state
	}
	state.stepCount++
	stepID := fmt.Sprintf("step-%d", state.stepCount)
	turnID := requestedTurnID
	if turnID == "" {
		state.turnCount++
		turnID = engine.TurnID(fmt.Sprintf("turn-%d", state.turnCount))
	} else if state.turnID != turnID {
		state.turnCount++
	}
	state.turnID = turnID
	state.lastStepID = stepID
	state.outcomes[OutcomeStarted]++
	state.lastOutcome = OutcomeStarted
	state.lastErrorCode = ""
	state.updatedAt = t.now()
	return turnID, stepID, nil
}

// Finish records a lifecycle outcome for a session/turn.
func (t *Tracker) Finish(sessionID engine.SessionID, turnID engine.TurnID, outcome Outcome, errorCode string) error {
	if sessionID == "" {
		return fmt.Errorf("measure: session id must not be empty")
	}
	if !outcome.Valid() {
		return fmt.Errorf("measure: invalid outcome %q", outcome)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	state := t.sessions[sessionID]
	if state == nil {
		state = &sessionState{outcomes: make(map[Outcome]uint64), startedAt: t.now()}
		t.sessions[sessionID] = state
	}
	if turnID != "" {
		state.turnID = turnID
	}
	state.outcomes[outcome]++
	state.lastOutcome = outcome
	state.lastErrorCode = errorCode
	state.updatedAt = t.now()
	return nil
}

// RecordRestart records a restart lifecycle outcome without adding a step.
func (t *Tracker) RecordRestart(sessionID engine.SessionID) error {
	return t.Finish(sessionID, "", OutcomeRestarted, "")
}

// Report returns a copy of the session measurement report.
func (t *Tracker) Report(sessionID engine.SessionID) Report {
	t.mu.Lock()
	defer t.mu.Unlock()
	report := Report{
		SessionID: sessionID,
		Timebase:  t.timebase,
		Outcomes:  make(map[Outcome]uint64),
	}
	state := t.sessions[sessionID]
	if state == nil {
		return report
	}
	report.TurnID = state.turnID
	report.LastStepID = state.lastStepID
	report.TurnCount = state.turnCount
	report.StepCount = state.stepCount
	for outcome, count := range state.outcomes {
		report.Outcomes[outcome] = count
	}
	report.LastOutcome = state.lastOutcome
	report.LastErrorCode = state.lastErrorCode
	report.StartedAt = state.startedAt
	report.UpdatedAt = state.updatedAt
	return report
}

// Snapshot returns a copy of all session states for session export/rollback.
func (t *Tracker) Snapshot() map[engine.SessionID]Report {
	t.mu.Lock()
	defer t.mu.Unlock()
	result := make(map[engine.SessionID]Report, len(t.sessions))
	for sessionID := range t.sessions {
		result[sessionID] = t.reportLocked(sessionID)
	}
	return result
}

// Restore replaces all session measurement state from a snapshot.
func (t *Tracker) Restore(snapshot map[engine.SessionID]Report) {
	t.mu.Lock()
	defer t.mu.Unlock()
	sessions := make(map[engine.SessionID]*sessionState, len(snapshot))
	for sessionID, report := range snapshot {
		outcomes := make(map[Outcome]uint64, len(report.Outcomes))
		for outcome, count := range report.Outcomes {
			outcomes[outcome] = count
		}
		sessions[sessionID] = &sessionState{
			turnID:        report.TurnID,
			lastStepID:    report.LastStepID,
			turnCount:     report.TurnCount,
			stepCount:     report.StepCount,
			outcomes:      outcomes,
			lastOutcome:   report.LastOutcome,
			lastErrorCode: report.LastErrorCode,
			startedAt:     report.StartedAt,
			updatedAt:     report.UpdatedAt,
		}
	}
	t.sessions = sessions
}

// Reset removes all measurement state for one session.
func (t *Tracker) Reset(sessionID engine.SessionID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.sessions, sessionID)
}

// SnapshotsSorted returns sessions in deterministic order for callers that
// export maps deterministically.
func SnapshotsSorted(snapshot map[engine.SessionID]Report) []engine.SessionID {
	ids := make([]engine.SessionID, 0, len(snapshot))
	for id := range snapshot {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (t *Tracker) reportLocked(sessionID engine.SessionID) Report {
	state := t.sessions[sessionID]
	report := Report{SessionID: sessionID, Timebase: t.timebase, Outcomes: make(map[Outcome]uint64)}
	if state == nil {
		return report
	}
	report.TurnID = state.turnID
	report.LastStepID = state.lastStepID
	report.TurnCount = state.turnCount
	report.StepCount = state.stepCount
	for outcome, count := range state.outcomes {
		report.Outcomes[outcome] = count
	}
	report.LastOutcome = state.lastOutcome
	report.LastErrorCode = state.lastErrorCode
	report.StartedAt = state.startedAt
	report.UpdatedAt = state.updatedAt
	return report
}

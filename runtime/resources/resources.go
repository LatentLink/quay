// Package resources provides host-local resource accounting helpers: parallel
// slot/context multiplication validation and per-session token/request/latency
// accounting. It enforces no global policy or hard-coded notional thresholds.
package resources

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/measure"
)

// EffectiveContextTokens computes parallel_slots * context_window_per_slot and
// rejects integer overflow.
func EffectiveContextTokens(parallelSlots, contextWindowPerSlot int) (int, error) {
	if parallelSlots <= 0 {
		return 0, fmt.Errorf("resources: parallel slots must be positive")
	}
	if contextWindowPerSlot < 0 {
		return 0, fmt.Errorf("resources: context window per slot must be non-negative")
	}
	if contextWindowPerSlot == 0 {
		return 0, nil
	}
	maxInt := int(^uint(0) >> 1)
	if parallelSlots > maxInt/contextWindowPerSlot {
		return 0, fmt.Errorf("resources: parallel_slots * context_window_per_slot overflows int")
	}
	return parallelSlots * contextWindowPerSlot, nil
}

// SessionUsage is per-session resource accounting for one scope.
type SessionUsage struct {
	SessionID            engine.SessionID
	Scope                string
	Active               int
	Queued               int
	Started              uint64
	Completed            uint64
	Failed               uint64
	Canceled             uint64
	InputTokens          uint64
	OutputTokens         uint64
	TotalTokens          uint64
	RequestDurationTotal time.Duration
	LastOutcome          measure.Outcome
	LastErrorCode        string
}

type sessionAccount struct {
	usage SessionUsage
}

// Accountant tracks per-session token/request/duration accounting for one host.
type Accountant struct {
	mu       sync.Mutex
	sessions map[string]*sessionAccount
}

// NewAccountant constructs an empty per-host accountant.
func NewAccountant() *Accountant {
	return &Accountant{sessions: make(map[string]*sessionAccount)}
}

func accountKey(scope string, sessionID engine.SessionID) string {
	return fmt.Sprintf("%d:%s:%s", len(scope), scope, sessionID)
}

// RecordStart records admission/start of one request for a session.
func (a *Accountant) RecordStart(sessionID engine.SessionID, scope string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	key := accountKey(scope, sessionID)
	account, ok := a.sessions[key]
	if !ok {
		account = &sessionAccount{usage: SessionUsage{SessionID: sessionID, Scope: scope}}
		a.sessions[key] = account
	}
	account.usage.Active++
	account.usage.Started++
}

// RecordFinish records completion/error/cancellation accounting for a session.
func (a *Accountant) RecordFinish(sessionID engine.SessionID, scope string, outcome measure.Outcome, errorCode string, usage engine.Usage, duration time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	key := accountKey(scope, sessionID)
	account, ok := a.sessions[key]
	if !ok {
		account = &sessionAccount{usage: SessionUsage{SessionID: sessionID, Scope: scope}}
		a.sessions[key] = account
	}
	if account.usage.Active > 0 {
		account.usage.Active--
	}
	switch outcome {
	case measure.OutcomeCompleted:
		account.usage.Completed++
	case measure.OutcomeCanceled:
		account.usage.Canceled++
	default:
		account.usage.Failed++
	}
	if usage.InputTokens >= 0 && usage.OutputTokens >= 0 && usage.TotalTokens >= 0 && usage.TotalTokens > 0 {
		account.usage.InputTokens += uint64(usage.InputTokens)
		account.usage.OutputTokens += uint64(usage.OutputTokens)
		account.usage.TotalTokens += uint64(usage.TotalTokens)
	}
	if duration > 0 {
		account.usage.RequestDurationTotal += duration
	}
	account.usage.LastOutcome = outcome
	account.usage.LastErrorCode = errorCode
}

// Snapshot returns deterministic per-session accounting for live sessions.
func (a *Accountant) Snapshot() []SessionUsage {
	a.mu.Lock()
	defer a.mu.Unlock()
	result := make([]SessionUsage, 0, len(a.sessions))
	for _, account := range a.sessions {
		usage := account.usage
		if usage.Active == 0 && usage.Started == 0 && usage.Completed == 0 && usage.Failed == 0 && usage.Canceled == 0 {
			continue
		}
		result = append(result, usage)
	}
	slices.SortFunc(result, func(x, y SessionUsage) int {
		if x.Scope != y.Scope {
			if x.Scope < y.Scope {
				return -1
			}
			return 1
		}
		if x.SessionID < y.SessionID {
			return -1
		}
		if x.SessionID > y.SessionID {
			return 1
		}
		return 0
	})
	return result
}

// ResetSession clears accounting for one session scope.
func (a *Accountant) ResetSession(sessionID engine.SessionID, scope string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, accountKey(scope, sessionID))
}

// UsageSnapshot returns the accounting for one session.
func (a *Accountant) UsageSnapshot(sessionID engine.SessionID, scope string) (SessionUsage, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	account, ok := a.sessions[accountKey(scope, sessionID)]
	if !ok {
		return SessionUsage{}, false
	}
	return account.usage, true
}

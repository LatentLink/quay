// Package scheduler implements host-local admission control with bounded
// concurrency/queueing, configurable per-session quotas, priority hints,
// deadlines/cancellation, and deterministic fair ordering. It is not a global
// mission planner or central scheduler; policy/priority meaning stays external.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LatentLink/quay/engine"
)

// Config configures one host-local scheduler. Zero per-session values mean no
// additional per-session cap beyond the host-wide limits.
type Config struct {
	MaxConcurrent           int
	MaxQueued               int
	PerSessionMaxConcurrent int
	PerSessionMaxQueued     int
}

// Validate checks scheduler configuration invariants.
func (c Config) Validate() error {
	if c.MaxConcurrent <= 0 {
		return fmt.Errorf("scheduler: max_concurrent must be positive")
	}
	if c.MaxQueued < 0 {
		return fmt.Errorf("scheduler: max_queued must be non-negative")
	}
	if c.PerSessionMaxConcurrent < 0 {
		return fmt.Errorf("scheduler: per_session_max_concurrent must be non-negative")
	}
	if c.PerSessionMaxQueued < 0 {
		return fmt.Errorf("scheduler: per_session_max_queued must be non-negative")
	}
	return nil
}

// Request carries one admission request hint.
type Request struct {
	ID        engine.RequestID
	SessionID engine.SessionID
	Scope     string
	Priority  int
	Deadline  time.Time
}

// Validate checks request identity.
func (r Request) Validate() error {
	if r.ID == "" {
		return errors.New("scheduler: request id must not be empty")
	}
	if r.SessionID == "" {
		return errors.New("scheduler: session id must not be empty")
	}
	return nil
}

// SessionStats reports active/queued counts for one session scope.
type SessionStats struct {
	SessionID engine.SessionID
	Scope     string
	Active    int
	Queued    int
}

// Stats is a snapshot of scheduler state and admission counters.
type Stats struct {
	MaxConcurrent           int
	MaxQueued               int
	PerSessionMaxConcurrent int
	PerSessionMaxQueued     int
	Active                  int
	Queued                  int
	Admitted                uint64
	Released                uint64
	RejectedQueueFull       uint64
	RejectedQuota           uint64
	Canceled                uint64
	Sessions                []SessionStats
}

type waiter struct {
	req        Request
	seq        uint64
	key        string
	granted    bool
	notified   bool
	err        error
	ready      chan struct{}
	enqueuedAt time.Time
	wait       time.Duration
}

// Lease holds one admitted scheduler slot until released.
type Lease struct {
	scheduler *Scheduler
	key       string
	wait      time.Duration
	released  atomic.Bool
}

// Wait reports queue wait before admission.
func (l *Lease) Wait() time.Duration {
	if l == nil {
		return 0
	}
	return l.wait
}

// Release returns the admitted slot. It is idempotent.
func (l *Lease) Release() {
	if l == nil || l.scheduler == nil {
		return
	}
	if !l.released.CompareAndSwap(false, true) {
		return
	}
	l.scheduler.mu.Lock()
	l.scheduler.releaseLocked(l.key)
	l.scheduler.mu.Unlock()
}

type sessionCount struct {
	id     engine.SessionID
	scope  string
	active int
	queued int
}

// Scheduler owns host-local admission state.
type Scheduler struct {
	mu          sync.Mutex
	cfg         Config
	now         func() time.Time
	closed      bool
	active      int
	waiters     []*waiter
	nextSeq     uint64
	lastSession string
	sessions    map[string]*sessionCount
	stats       Stats
}

// New constructs a scheduler with explicit configuration and clock.
func New(cfg Config, now func() time.Time) (*Scheduler, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if now == nil {
		now = time.Now
	}
	s := &Scheduler{
		cfg:      cfg,
		now:      func() time.Time { return now().UTC() },
		sessions: make(map[string]*sessionCount),
		stats: Stats{
			MaxConcurrent:           cfg.MaxConcurrent,
			MaxQueued:               cfg.MaxQueued,
			PerSessionMaxConcurrent: cfg.PerSessionMaxConcurrent,
			PerSessionMaxQueued:     cfg.PerSessionMaxQueued,
		},
	}
	return s, nil
}

func sessionKey(scope string, id engine.SessionID) string {
	return fmt.Sprintf("%d:%s:%s", len(scope), scope, id)
}

// Acquire waits for and returns one admission lease. Queue-full/quota
// pressure, deadlines, cancellation, and closed-scheduler states fail
// explicitly with structured errors.
func (s *Scheduler) Acquire(ctx context.Context, req Request) (*Lease, error) {
	if err := engine.ContextError(ctx, "schedule"); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, engine.NewError(engine.ErrInvalidRequest, engine.CodeInvalidRequest, "schedule", err.Error(), engine.WithCause(err))
	}
	waitCtx := ctx
	var cancel context.CancelFunc
	if !req.Deadline.IsZero() {
		if !time.Now().Before(req.Deadline) {
			return nil, engine.NewError(engine.ErrTimeout, engine.CodeTimeout, "schedule",
				"request deadline expired before queue admission", engine.WithDetail("phase", "queue"))
		}
		waitCtx, cancel = context.WithDeadline(ctx, req.Deadline)
		defer cancel()
	}
	key := sessionKey(req.Scope, req.SessionID)
	w := &waiter{req: req, key: key, ready: make(chan struct{}), enqueuedAt: s.now()}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "schedule", "scheduler is closed")
	}
	session := s.sessionLocked(key, req.Scope, req.SessionID)
	aheadEligible := false
	for _, queued := range s.waiters {
		if queuedSession := s.sessions[queued.key]; queuedSession != nil && s.eligibleLocked(queuedSession) {
			aheadEligible = true
			break
		}
	}
	canRunImmediately := s.active < s.cfg.MaxConcurrent && !aheadEligible && s.eligibleLocked(session)
	if !canRunImmediately {
		if len(s.waiters) >= s.cfg.MaxQueued {
			s.stats.RejectedQueueFull++
			s.mu.Unlock()
			return nil, engine.NewError(engine.ErrCapacity, engine.CodeCapacity, "schedule",
				"admission queue is full", engine.WithDetail("phase", "queue"), engine.WithDetail("reason", "queue_full"))
		}
		if s.cfg.PerSessionMaxQueued > 0 && session.queued >= s.cfg.PerSessionMaxQueued {
			s.stats.RejectedQuota++
			s.mu.Unlock()
			return nil, engine.NewError(engine.ErrCapacity, engine.CodeCapacity, "schedule",
				"per-session admission queue quota exceeded", engine.WithDetail("phase", "queue"), engine.WithDetail("reason", "session_queue_quota"))
		}
	}
	s.nextSeq++
	w.seq = s.nextSeq
	s.waiters = append(s.waiters, w)
	session.queued++
	s.dispatchLocked()
	s.mu.Unlock()

	select {
	case <-w.ready:
		if w.err != nil {
			return nil, w.err
		}
		return &Lease{scheduler: s, key: key, wait: w.wait}, nil
	case <-waitCtx.Done():
		s.mu.Lock()
		if w.granted {
			s.releaseLocked(key)
			s.stats.Canceled++
			s.mu.Unlock()
		} else {
			if !w.notified {
				w.notified = true
				s.removeWaiterLocked(w)
				if sess := s.sessions[key]; sess != nil {
					if sess.queued > 0 {
						sess.queued--
					}
					if sess.active == 0 && sess.queued == 0 {
						delete(s.sessions, key)
					}
				}
				s.stats.Canceled++
			}
			s.mu.Unlock()
		}
		err := engine.MapError("schedule", waitCtx.Err())
		if structured, ok := engine.AsError(err); ok {
			structured.Details = map[string]string{"phase": "queue"}
			if waitCtx.Err() == context.DeadlineExceeded {
				structured.Message = "request deadline exceeded while waiting for admission"
			}
			return nil, structured
		}
		return nil, err
	}
}

func (s *Scheduler) sessionLocked(key, scope string, id engine.SessionID) *sessionCount {
	session, ok := s.sessions[key]
	if !ok {
		session = &sessionCount{id: id, scope: scope}
		s.sessions[key] = session
	}
	return session
}

func (s *Scheduler) removeWaiterLocked(target *waiter) {
	for i, w := range s.waiters {
		if w == target {
			s.waiters = slices.Delete(s.waiters, i, i+1)
			return
		}
	}
}

func (s *Scheduler) eligibleLocked(session *sessionCount) bool {
	if s.cfg.PerSessionMaxConcurrent > 0 && session.active >= s.cfg.PerSessionMaxConcurrent {
		return false
	}
	return true
}

func (s *Scheduler) nextWaiterLocked() (int, *waiter) {
	bestPriority := 0
	found := false
	for _, w := range s.waiters {
		session := s.sessions[w.key]
		if session == nil || !s.eligibleLocked(session) {
			continue
		}
		if !found || w.req.Priority > bestPriority {
			bestPriority = w.req.Priority
			found = true
		}
	}
	if !found {
		return -1, nil
	}
	chosen := -1
	for i, w := range s.waiters {
		session := s.sessions[w.key]
		if session == nil || !s.eligibleLocked(session) || w.req.Priority != bestPriority {
			continue
		}
		if chosen == -1 {
			chosen = i
			continue
		}
		candidate := s.waiters[chosen]
		if candidate.key == s.lastSession && w.key != s.lastSession {
			chosen = i
			continue
		}
		if w.key != s.lastSession && w.seq < candidate.seq {
			chosen = i
		}
	}
	return chosen, s.waiters[chosen]
}

func (s *Scheduler) dispatchLocked() {
	for s.active < s.cfg.MaxConcurrent {
		index, w := s.nextWaiterLocked()
		if w == nil {
			return
		}
		s.waiters = slices.Delete(s.waiters, index, index+1)
		session := s.sessions[w.key]
		if session != nil {
			session.queued--
			session.active++
		}
		s.active++
		s.lastSession = w.key
		w.granted = true
		w.notified = true
		w.wait = s.now().Sub(w.enqueuedAt)
		s.stats.Admitted++
		close(w.ready)
	}
}

func (s *Scheduler) releaseLocked(key string) {
	if s.active > 0 {
		s.active--
	}
	if session := s.sessions[key]; session != nil {
		if session.active > 0 {
			session.active--
		}
		if session.active == 0 && session.queued == 0 {
			delete(s.sessions, key)
		}
	}
	s.stats.Released++
	s.dispatchLocked()
}

// Close rejects queued waiters and prevents new admissions. Already admitted
// leases remain releasable; hosts still shut down their adapters separately.
func (s *Scheduler) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	for _, w := range s.waiters {
		if session := s.sessions[w.key]; session != nil {
			if session.queued > 0 {
				session.queued--
			}
			if session.active == 0 && session.queued == 0 {
				delete(s.sessions, w.key)
			}
		}
		w.notified = true
		w.err = engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "schedule", "scheduler is closed")
		close(w.ready)
	}
	s.waiters = nil
	return nil
}

// Snapshot returns a deterministic copy of scheduler state and counters.
func (s *Scheduler) Snapshot() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := s.stats
	stats.Active = s.active
	stats.Queued = len(s.waiters)
	sessions := make([]SessionStats, 0, len(s.sessions))
	for _, session := range s.sessions {
		if session.active == 0 && session.queued == 0 {
			continue
		}
		sessions = append(sessions, SessionStats{
			SessionID: session.id,
			Scope:     session.scope,
			Active:    session.active,
			Queued:    session.queued,
		})
	}
	slices.SortFunc(sessions, func(a, b SessionStats) int {
		if a.Scope != b.Scope {
			if a.Scope < b.Scope {
				return -1
			}
			return 1
		}
		if a.SessionID < b.SessionID {
			return -1
		}
		if a.SessionID > b.SessionID {
			return 1
		}
		return 0
	})
	stats.Sessions = sessions
	return stats
}

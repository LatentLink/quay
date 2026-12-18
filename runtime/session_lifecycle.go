package runtime

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/containment"
)

func (s *Session) touch() {
	s.activityMu.Lock()
	s.lastActivity = s.host.now().UTC()
	s.activityMu.Unlock()
}

func (s *Session) lastActiveTime() time.Time {
	s.activityMu.Lock()
	defer s.activityMu.Unlock()
	return s.lastActivity
}

func (s *Session) recentlyActive(window time.Duration, now time.Time) bool {
	if s.activeCount() > 0 {
		return true
	}
	if window <= 0 {
		return false
	}
	last := s.lastActiveTime()
	return !last.IsZero() && now.Sub(last) <= window
}

// makeRoomForSession evicts expired/idle active sessions to honor configured
// session capacity bounds before creating/opening a session. Explicit close and
// snapshot/restore remain available for continuity.
func (s *Session) dataQuarantined() bool {
	return s.context.IsQuarantined() || s.memory.IsQuarantined() || s.host.kvStore.IsQuarantined(s.kvKey())
}

func (h *Host) makeRoomForSession(ctx context.Context, scope string) error {
	if err := engine.ContextError(ctx, "open_session"); err != nil {
		return err
	}
	now := h.now().UTC()
	h.sessionsMu.Lock()
	sessions := make([]*Session, 0, len(h.sessions))
	for _, session := range h.sessions {
		sessions = append(sessions, session)
	}
	h.sessionsMu.Unlock()
	var expired, idle []*Session
	ttl := h.config.SessionIdleTTL
	for _, session := range sessions {
		if session.ref.Scope != scope {
			continue // never evict another agent/scope's sessions
		}
		if session.activeCount() > 0 || session.dataQuarantined() {
			continue
		}
		state, _ := session.containmentStatus()
		if state != containment.StateActive {
			continue
		}
		last := session.lastActiveTime()
		if ttl > 0 && now.Sub(last) >= ttl {
			expired = append(expired, session)
		} else {
			idle = append(idle, session)
		}
	}
	for _, session := range expired {
		h.evictSession(ctx, session)
	}
	h.sessionsMu.Lock()
	count := len(h.sessions)
	scopeCount := 0
	for _, existing := range h.sessions {
		if existing.ref.Scope == scope {
			scopeCount++
		}
	}
	h.sessionsMu.Unlock()
	maxSessions := h.config.MaxSessions
	perScope := h.config.MaxSessionsPerScope
	roomAvailable := func(total, scoped int) bool {
		return (maxSessions <= 0 || total < maxSessions) && (perScope <= 0 || scoped < perScope)
	}
	if roomAvailable(count, scopeCount) {
		return nil
	}
	sort.SliceStable(idle, func(i, j int) bool {
		return idle[i].lastActiveTime().Before(idle[j].lastActiveTime())
	})
	for _, session := range idle {
		if h.evictSession(ctx, session) {
			count--
			scopeCount--
			if roomAvailable(count, scopeCount) {
				return nil
			}
		}
	}
	return engine.NewError(engine.ErrCapacity, engine.CodeCapacity, "open_session",
		fmt.Sprintf("session capacity reached for scope %q (host %d/%d, scope %d/%d) with no evictable idle active sessions",
			scope, count, maxSessions, scopeCount, perScope),
		engine.WithDetail("scope", scope),
		engine.WithDetail("max_sessions", fmt.Sprintf("%d", maxSessions)),
		engine.WithDetail("max_sessions_per_scope", fmt.Sprintf("%d", perScope)))
}

func (h *Host) evictSession(ctx context.Context, session *Session) bool {
	if session == nil || session.activeCount() > 0 || session.dataQuarantined() {
		return false
	}
	if _, contained := h.scopeContained(session.ref.Scope); contained {
		return false
	}
	ref := session.Ref()
	key := sessionKey{scope: ref.Scope, id: ref.SessionID}
	// Preserve a bounded snapshot so automatic eviction is recoverable rather
	// than silent state destruction.
	snapshot, err := session.Snapshot(context.WithoutCancel(ctx))
	if err != nil {
		return false
	}
	h.sessionsMu.Lock()
	current, ok := h.sessions[key]
	if !ok || current != session {
		h.sessionsMu.Unlock()
		return false
	}
	delete(h.sessions, key)
	retained := false
	if h.config.MaxEvictedSnapshots > 0 {
		snapshotBytes := sessionSnapshotBytes(snapshot)
		if snapshotBytes <= h.config.MaxEvictedSnapshotBytes {
			if h.evictedSnapshots == nil {
				h.evictedSnapshots = make(map[sessionKey]SessionSnapshot)
			}
			// Replace any older snapshot for the same key without duplicate order entries.
			if _, exists := h.evictedSnapshots[key]; exists {
				delete(h.evictedSnapshots, key)
				for i, ordered := range h.evictedOrder {
					if ordered == key {
						h.evictedOrder = slices.Delete(h.evictedOrder, i, i+1)
						break
					}
				}
			}
			totalBytes := 0
			for _, existing := range h.evictedSnapshots {
				totalBytes += sessionSnapshotBytes(existing)
			}
			for len(h.evictedOrder) > 0 && (len(h.evictedOrder) >= h.config.MaxEvictedSnapshots || totalBytes+snapshotBytes > h.config.MaxEvictedSnapshotBytes) {
				oldest := h.evictedOrder[0]
				h.evictedOrder = h.evictedOrder[1:]
				if old, ok := h.evictedSnapshots[oldest]; ok {
					totalBytes -= sessionSnapshotBytes(old)
					delete(h.evictedSnapshots, oldest)
				}
			}
			if len(h.evictedOrder) < h.config.MaxEvictedSnapshots && totalBytes+snapshotBytes <= h.config.MaxEvictedSnapshotBytes {
				h.evictedSnapshots[key] = snapshot
				h.evictedOrder = append(h.evictedOrder, key)
				retained = true
			}
		}
	}
	h.sessionsMu.Unlock()
	_ = session.Wipe(context.WithoutCancel(ctx))
	h.accountant.ResetSession(ref.SessionID, ref.Scope)
	h.emit(TelemetryEvent{
		EventType: "session_evicted", Severity: "info", Visibility: TelemetryVisibilityEvaluator,
		SessionID: ref.SessionID,
		Payload:   map[string]any{"scope": ref.Scope, "reason": "idle_or_capacity", "snapshot_retained": retained},
	})
	return true
}

// TakeEvictedSnapshot returns and removes the most recent auto-eviction snapshot
// for a session ref; callers can OpenSession and Rollback it for continuity.
func (h *Host) TakeEvictedSnapshot(ref SessionRef) (SessionSnapshot, bool) {
	key := sessionKey{scope: ref.Scope, id: ref.SessionID}
	h.sessionsMu.Lock()
	defer h.sessionsMu.Unlock()
	if h.closed {
		return SessionSnapshot{}, false
	}
	snapshot, ok := h.evictedSnapshots[key]
	if !ok {
		return SessionSnapshot{}, false
	}
	delete(h.evictedSnapshots, key)
	for i, ordered := range h.evictedOrder {
		if ordered == key {
			h.evictedOrder = slices.Delete(h.evictedOrder, i, i+1)
			break
		}
	}
	return snapshot, true
}

// CloseSession explicitly closes and cleans up one idle session's local state,
// accounting, and KV handles/checkpoints. Active work must finish/cancel first;
// use Snapshot before close for continuity via OpenSession+Rollback.
func (h *Host) CloseSession(ctx context.Context, ref SessionRef) error {
	if err := engine.ContextError(ctx, "close_session"); err != nil {
		return err
	}
	if ref.SessionID == "" {
		return invalid("close_session", "session_id", "must not be empty")
	}
	if err := h.closedError("close_session"); err != nil {
		return err
	}
	h.sessionOpsMu.Lock()
	defer h.sessionOpsMu.Unlock()
	if session, ok := h.existingSessionByKey(sessionKey{scope: ref.Scope, id: ref.SessionID}); ok {
		if session.activeCount() > 0 {
			return engine.NewError(engine.ErrUnavailable, engine.CodeUnavailable, "close_session",
				"session has active requests", engine.WithDetail("session_id", string(ref.SessionID)))
		}
		h.sessionsMu.Lock()
		current, ok := h.sessions[sessionKey{scope: ref.Scope, id: ref.SessionID}]
		if !ok || current != session {
			h.sessionsMu.Unlock()
			return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "close_session", "session not found")
		}
		delete(h.sessions, sessionKey{scope: ref.Scope, id: ref.SessionID})
		h.sessionsMu.Unlock()
		if err := session.Wipe(ctx); err != nil {
			return err
		}
		h.accountant.ResetSession(ref.SessionID, ref.Scope)
		h.emit(TelemetryEvent{
			EventType: "session_closed", Severity: "info", Visibility: TelemetryVisibilityEvaluator,
			SessionID: ref.SessionID, Payload: map[string]any{"scope": ref.Scope},
		})
		return nil
	}
	return engine.NewError(engine.ErrNotFound, engine.CodeNotFound, "close_session", "session not found")
}

// EvictIdleSessions evicts sessions idle for at least the configured
// SessionIdleTTL (active-containment sessions are left for explicit recovery /
// close), returning the evicted session refs.
func (h *Host) EvictIdleSessions(ctx context.Context) []SessionRef {
	if err := engine.ContextError(ctx, "evict_idle_sessions"); err != nil {
		return nil
	}
	h.sessionOpsMu.Lock()
	defer h.sessionOpsMu.Unlock()
	now := h.now().UTC()
	h.sessionsMu.Lock()
	sessions := make([]*Session, 0, len(h.sessions))
	for _, session := range h.sessions {
		sessions = append(sessions, session)
	}
	h.sessionsMu.Unlock()
	evicted := make([]SessionRef, 0)
	for _, session := range sessions {
		if session.activeCount() > 0 || h.config.SessionIdleTTL <= 0 {
			continue
		}
		state, _ := session.containmentStatus()
		if state != containment.StateActive {
			continue
		}
		if now.Sub(session.lastActiveTime()) < h.config.SessionIdleTTL {
			continue
		}
		if h.evictSession(ctx, session) {
			evicted = append(evicted, session.Ref())
		}
	}
	slices.SortFunc(evicted, func(a, b SessionRef) int {
		if a.Scope != b.Scope {
			return sortCompareString(a.Scope, b.Scope)
		}
		return sortCompareString(string(a.SessionID), string(b.SessionID))
	})
	return evicted
}

func sortCompareString(a, b string) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// SessionCount reports the number of open in-memory sessions owned by the host.
func (h *Host) SessionCount() int {
	h.sessionsMu.Lock()
	defer h.sessionsMu.Unlock()
	return len(h.sessions)
}

// AutoEvictIdleSessions returns whether automatic TTL eviction is active based
// on the configured SessionIdleTTL.
func (h *Host) IdleSessionTTL() time.Duration { return h.config.SessionIdleTTL }

func sessionSnapshotBytes(snapshot SessionSnapshot) int {
	total := 0
	for _, entry := range snapshot.Context {
		total += len(entry.Key) + len(entry.Role)
		for _, part := range entry.Parts {
			total += len(part.Text) + len(part.Data) + len(part.Name) + len(part.MIMEType)
		}
	}
	for _, artifact := range snapshot.Memory.Artifacts {
		total += len(artifact.Key) + len(artifact.Value)
	}
	for _, checkpoint := range snapshot.KV.Checkpoints {
		total += len(checkpoint.Data)
	}
	return total
}

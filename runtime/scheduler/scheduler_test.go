package scheduler_test

import (
	"context"
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/scheduler"
)

func TestAdmissionConcurrencyQueuePriorityAndFairness(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	sched, err := scheduler.New(scheduler.Config{MaxConcurrent: 1, MaxQueued: 4}, func() time.Time { return now })
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	first, err := sched.Acquire(t.Context(), scheduler.Request{ID: "r0", SessionID: "a", Scope: "scope"})
	if err != nil {
		t.Fatalf("Acquire(first) = %v", err)
	}
	type outcome struct {
		lease *scheduler.Lease
		err   error
	}
	results := make(chan outcome, 3)
	go func() {
		lease, err := sched.Acquire(t.Context(), scheduler.Request{ID: "r-low", SessionID: "a", Scope: "scope", Priority: 1})
		results <- outcome{lease, err}
	}()
	// Wait until queued so ordering is deterministic.
	deadline := time.Now().Add(time.Second)
	for sched.Snapshot().Queued != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	go func() {
		lease, err := sched.Acquire(t.Context(), scheduler.Request{ID: "r-high", SessionID: "b", Scope: "scope", Priority: 10})
		results <- outcome{lease, err}
	}()
	for {
		snapshot := sched.Snapshot()
		if snapshot.Queued == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("queued waiters did not reach 2: %+v", snapshot)
		}
		time.Sleep(time.Millisecond)
	}
	first.Release()
	firstOut := <-results
	if firstOut.err != nil || firstOut.lease == nil {
		t.Fatalf("first waited outcome = %+v", firstOut)
	}
	if snapshot := sched.Snapshot(); snapshot.Admitted != 2 {
		t.Fatalf("admitted = %d, want 2", snapshot.Admitted)
	}
	// Release high-priority waiter; low-priority should be granted next.
	firstOut.lease.Release()
	secondOut := <-results
	if secondOut.err != nil || secondOut.lease == nil {
		t.Fatalf("second waited outcome = %+v", secondOut)
	}
	secondOut.lease.Release()
	snapshot := sched.Snapshot()
	if snapshot.Admitted != 3 || snapshot.Released != 3 || snapshot.Active != 0 || snapshot.Queued != 0 {
		t.Fatalf("final snapshot = %+v", snapshot)
	}
}

func TestAdmissionQueueFullQuotaDeadlineCancelAndClose(t *testing.T) {
	sched, err := scheduler.New(scheduler.Config{
		MaxConcurrent: 1, MaxQueued: 0, PerSessionMaxConcurrent: 1, PerSessionMaxQueued: 1,
	}, nil)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	first, err := sched.Acquire(t.Context(), scheduler.Request{ID: "r1", SessionID: "a", Scope: "scope"})
	if err != nil {
		t.Fatalf("Acquire(first) = %v", err)
	}
	if _, err := sched.Acquire(t.Context(), scheduler.Request{ID: "r2", SessionID: "a", Scope: "scope"}); !engine.HasCode(err, engine.CodeCapacity) {
		t.Fatalf("Acquire(queue full) = %v, want capacity", err)
	}
	first.Release()

	// Deadline/cancel/close with a bounded queue.
	sched, err = scheduler.New(scheduler.Config{MaxConcurrent: 1, MaxQueued: 1}, nil)
	if err != nil {
		t.Fatalf("New(queue) = %v", err)
	}
	blocker, err := sched.Acquire(t.Context(), scheduler.Request{ID: "r3", SessionID: "a", Scope: "scope"})
	if err != nil {
		t.Fatalf("Acquire(blocker) = %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := sched.Acquire(ctx, scheduler.Request{ID: "r4", SessionID: "b", Scope: "scope"}); !engine.HasCode(err, engine.CodeTimeout) {
		t.Fatalf("Acquire(deadline) = %v, want timeout", err)
	}
	cancelCtx, cancelNow := context.WithCancel(t.Context())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancelNow()
	}()
	if _, err := sched.Acquire(cancelCtx, scheduler.Request{ID: "r5", SessionID: "c", Scope: "scope"}); !engine.HasCode(err, engine.CodeCanceled) {
		t.Fatalf("Acquire(cancel) = %v, want canceled", err)
	}
	blocker.Release()

	// Close rejects a queued waiter.
	blocker, err = sched.Acquire(t.Context(), scheduler.Request{ID: "r6", SessionID: "a", Scope: "scope"})
	if err != nil {
		t.Fatalf("Acquire(blocker2) = %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := sched.Acquire(t.Context(), scheduler.Request{ID: "r7", SessionID: "b", Scope: "scope"})
		done <- err
	}()
	deadline := time.Now().Add(time.Second)
	for sched.Snapshot().Queued != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if err := sched.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if err := <-done; !engine.HasCode(err, engine.CodeUnavailable) {
		t.Fatalf("queued Acquire(close) = %v, want unavailable", err)
	}
	blocker.Release()
}

func TestPerSessionConcurrencyQuotaAndFairness(t *testing.T) {
	sched, err := scheduler.New(scheduler.Config{
		MaxConcurrent: 2, MaxQueued: 4, PerSessionMaxConcurrent: 1, PerSessionMaxQueued: 2,
	}, nil)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	first, err := sched.Acquire(t.Context(), scheduler.Request{ID: "a1", SessionID: "a", Scope: "scope"})
	if err != nil {
		t.Fatalf("Acquire(a1) = %v", err)
	}
	second, err := sched.Acquire(t.Context(), scheduler.Request{ID: "b1", SessionID: "b", Scope: "scope"})
	if err != nil {
		t.Fatalf("Acquire(b1) = %v", err)
	}
	// Session a quota reached while host still has capacity: queues.
	waiter := make(chan *scheduler.Lease, 1)
	go func() {
		lease, err := sched.Acquire(t.Context(), scheduler.Request{ID: "a2", SessionID: "a", Scope: "scope"})
		if err == nil {
			waiter <- lease
		}
	}()
	deadline := time.Now().Add(time.Second)
	for sched.Snapshot().Queued != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if snapshot := sched.Snapshot(); snapshot.Active != 2 || snapshot.Queued != 1 {
		t.Fatalf("quota snapshot = %+v", snapshot)
	}
	first.Release()
	lease := <-waiter
	lease.Release()
	second.Release()
}

func TestIdleSlotsNotStarvedByIneligibleQueuedSession(t *testing.T) {
	sched, err := scheduler.New(scheduler.Config{
		MaxConcurrent: 2, MaxQueued: 2, PerSessionMaxConcurrent: 1, PerSessionMaxQueued: 2,
	}, nil)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	a1, err := sched.Acquire(t.Context(), scheduler.Request{ID: "a1", SessionID: "a", Scope: "scope"})
	if err != nil {
		t.Fatalf("Acquire(a1) = %v", err)
	}
	for _, id := range []string{"a2", "a3"} {
		id := id
		go func() {
			lease, err := sched.Acquire(t.Context(), scheduler.Request{ID: engine.RequestID(id), SessionID: "a", Scope: "scope"})
			if err == nil {
				lease.Release()
			}
		}()
	}
	deadline := time.Now().Add(time.Second)
	for sched.Snapshot().Queued != 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if snapshot := sched.Snapshot(); snapshot.Active != 1 || snapshot.Queued != 2 {
		t.Fatalf("precondition snapshot = %+v", snapshot)
	}
	b, err := sched.Acquire(t.Context(), scheduler.Request{ID: "b1", SessionID: "b", Scope: "scope"})
	if err != nil {
		t.Fatalf("Acquire(b1 with idle slot) = %v, want immediate admission despite full ineligible queue", err)
	}
	b.Release()
	a1.Release()
}

package scheduler_test

import (
	"context"
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/scheduler"
)

func BenchmarkSchedulerAcquireReleaseQueue(b *testing.B) {
	cfg := scheduler.Config{MaxConcurrent: 4, MaxQueued: 1024, PerSessionMaxConcurrent: 2}
	clock := func() time.Time { return time.Unix(1700000000, 0).UTC() }
	s, err := scheduler.New(cfg, clock)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		lease, err := s.Acquire(context.Background(), scheduler.Request{
			ID: engine.RequestID("req"), SessionID: engine.SessionID("session"), Scope: "scope",
		})
		if err != nil {
			b.Fatal(err)
		}
		lease.Release()
	}
}

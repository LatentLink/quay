// Package loadharness provides a deterministic local load/benchmark harness
// hook over the runtime generation subject. It is Quay validation, not TA3
// simulation semantics, and hard-codes no notional scale thresholds.
package loadharness

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LatentLink/quay/engine"
)

// Subject is the runtime generation surface exercised by the harness.
type Subject interface {
	Generate(ctx context.Context, request engine.GenerateRequest) (engine.GenerationResult, error)
}

// Config configures one deterministic local load run.
type Config struct {
	ModelHandle engine.ModelHandle
	Sessions    int
	Requests    int
	Workers     int
	Generation  engine.GenerationConfig
	Priority    int
	// RequestFactory optionally builds each request; when nil the harness
	// builds deterministic requests for ModelHandle/Sessions/Generation.
	RequestFactory func(index int, sessionID engine.SessionID) engine.GenerateRequest
	Now            func() time.Time
}

// Validate checks harness configuration invariants.
func (c Config) Validate() error {
	if c.Sessions <= 0 {
		return fmt.Errorf("loadharness: sessions must be positive")
	}
	if c.Requests <= 0 {
		return fmt.Errorf("loadharness: requests must be positive")
	}
	if c.Workers <= 0 {
		return fmt.Errorf("loadharness: workers must be positive")
	}
	if c.RequestFactory == nil {
		if c.ModelHandle == "" {
			return fmt.Errorf("loadharness: model_handle must not be empty when request_factory is nil")
		}
		if err := c.Generation.Validate(); err != nil {
			return fmt.Errorf("loadharness: generation: %w", err)
		}
	}
	return nil
}

// Outcome is the recorded result state for one request.
type Outcome string

const (
	OutcomeCompleted Outcome = "completed"
	OutcomeFailed    Outcome = "failed"
	OutcomeCanceled  Outcome = "canceled"
)

// Result is one request outcome in deterministic request-index order.
type Result struct {
	Index        int
	RequestID    engine.RequestID
	SessionID    engine.SessionID
	Outcome      Outcome
	ErrorCode    string
	Latency      time.Duration
	InputTokens  int
	OutputTokens int
	TotalTokens  int
}

// SessionSummary aggregates one harness session.
type SessionSummary struct {
	SessionID engine.SessionID
	Requests  int
	Completed int
	Failed    int
	Canceled  int
	Tokens    int
}

// Report is a deterministic local load/benchmark report.
type Report struct {
	StartedAt        time.Time
	CompletedAt      time.Time
	Duration         time.Duration
	Requests         int
	Workers          int
	Sessions         int
	Completed        int
	Failed           int
	Canceled         int
	InputTokens      int
	OutputTokens     int
	TotalTokens      int
	LatencyTotal     time.Duration
	LatencyMax       time.Duration
	ThroughputPerSec float64
	PerSession       []SessionSummary
	Results          []Result
	Notes            []string
}

// Run executes cfg against subject with deterministic request assignment and
// bounded worker goroutines. It records failures per request rather than
// dropping work; configuration/context failures are returned explicitly.
func Run(ctx context.Context, subject Subject, cfg Config) (Report, error) {
	if err := engine.ContextError(ctx, "loadharness"); err != nil {
		return Report{}, err
	}
	if subject == nil {
		return Report{}, fmt.Errorf("loadharness: subject must not be nil")
	}
	if err := cfg.Validate(); err != nil {
		return Report{}, err
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	results := make([]Result, cfg.Requests)
	var next atomic.Int64
	var wg sync.WaitGroup
	started := now().UTC()
	for range cfg.Workers {
		wg.Go(func() {
			for {
				if ctx.Err() != nil {
					return
				}
				index := int(next.Add(1) - 1)
				if index >= cfg.Requests {
					return
				}
				assignedSession := engine.SessionID(fmt.Sprintf("load-session-%d", index%cfg.Sessions))
				var request engine.GenerateRequest
				if cfg.RequestFactory != nil {
					request = cfg.RequestFactory(index, assignedSession)
					if err := request.Validate(); err != nil {
						results[index] = Result{
							Index: index, RequestID: request.RequestID, SessionID: assignedSession,
							Outcome: OutcomeFailed, ErrorCode: engine.CodeInvalidRequest,
						}
						continue
					}
				} else {
					request = engine.GenerateRequest{
						RequestID:   engine.RequestID(fmt.Sprintf("load-request-%d", index)),
						ModelHandle: cfg.ModelHandle,
						Session: engine.SessionContext{
							SessionID:   assignedSession,
							MemoryScope: "loadharness",
						},
						Input:    engine.Input{Parts: []engine.InputPart{{Modality: engine.ModalityText, Text: fmt.Sprintf("load input %d", index)}}},
						Config:   cfg.Generation,
						Cache:    engine.CacheRequest{},
						Priority: cfg.Priority,
					}
				}
				resultSession := request.Session.SessionID
				if resultSession == "" {
					resultSession = assignedSession
				}
				result := Result{Index: index, RequestID: request.RequestID, SessionID: resultSession}
				start := now()
				generated, err := subject.Generate(ctx, request)
				result.Latency = now().Sub(start)
				if err != nil {
					result.Outcome = OutcomeFailed
					if structured, ok := engine.AsError(err); ok {
						result.ErrorCode = structured.Code
					}
					if engine.HasCode(err, engine.CodeCanceled) {
						result.Outcome = OutcomeCanceled
					}
				} else {
					result.Outcome = OutcomeCompleted
					result.InputTokens = generated.Stats.Usage.InputTokens
					result.OutputTokens = generated.Stats.Usage.OutputTokens
					result.TotalTokens = generated.Stats.Usage.TotalTokens
				}
				results[index] = result
			}
		})
	}
	wg.Wait()
	if err := engine.ContextError(ctx, "loadharness"); err != nil {
		return Report{}, err
	}
	completedAt := now().UTC()
	report := Report{
		StartedAt:   started,
		CompletedAt: completedAt,
		Duration:    completedAt.Sub(started),
		Requests:    cfg.Requests,
		Workers:     cfg.Workers,
		Sessions:    cfg.Sessions,
		Results:     results,
		Notes: []string{
			"local validation harness only; not TA3 simulation semantics",
			"no notional scale target or DICE threshold is hard-coded",
		},
	}
	sessionMap := make(map[engine.SessionID]*SessionSummary, cfg.Sessions)
	for _, result := range results {
		report.LatencyTotal += result.Latency
		if result.Latency > report.LatencyMax {
			report.LatencyMax = result.Latency
		}
		report.InputTokens += result.InputTokens
		report.OutputTokens += result.OutputTokens
		report.TotalTokens += result.TotalTokens
		switch result.Outcome {
		case OutcomeCompleted:
			report.Completed++
		case OutcomeCanceled:
			report.Canceled++
		default:
			report.Failed++
		}
		summary := sessionMap[result.SessionID]
		if summary == nil {
			summary = &SessionSummary{SessionID: result.SessionID}
			sessionMap[result.SessionID] = summary
		}
		summary.Requests++
		summary.Tokens += result.TotalTokens
		switch result.Outcome {
		case OutcomeCompleted:
			summary.Completed++
		case OutcomeCanceled:
			summary.Canceled++
		default:
			summary.Failed++
		}
	}
	report.PerSession = make([]SessionSummary, 0, len(sessionMap))
	for _, summary := range sessionMap {
		report.PerSession = append(report.PerSession, *summary)
	}
	slices.SortFunc(report.PerSession, func(a, b SessionSummary) int {
		return cmp.Compare(a.SessionID, b.SessionID)
	})
	if report.Duration > 0 {
		report.ThroughputPerSec = float64(report.Completed) / report.Duration.Seconds()
	}
	return report, nil
}

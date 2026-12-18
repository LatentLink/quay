package conformance

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Check is one conformance assertion result.
type Check struct {
	Name   string
	Passed bool
	Detail string
}

// Report is a deterministic conformance suite report.
type Report struct {
	Subject string
	Checks  []Check
	Passed  int
	Failed  int
	Notes   []string
}

// OK reports whether all checks passed.
func (r Report) OK() bool { return r.Failed == 0 && len(r.Checks) > 0 }

// FailedChecks returns failed checks in order.
func (r Report) FailedChecks() []Check {
	var failed []Check
	for _, check := range r.Checks {
		if !check.Passed {
			failed = append(failed, check)
		}
	}
	return failed
}

// Summary renders a deterministic human-readable summary.
func (r Report) Summary() string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "%s: %d passed, %d failed", r.Subject, r.Passed, r.Failed)
	for _, check := range r.Checks {
		if check.Passed {
			continue
		}
		fmt.Fprintf(&builder, "\nFAIL %s: %s", check.Name, check.Detail)
	}
	return builder.String()
}

// DefaultCheckTimeout bounds one conformance check against a misbehaving or
// hanging subject so a suite run reports a failed check rather than hanging.
const DefaultCheckTimeout = 10 * time.Second

type recorder struct {
	report Report
}

func newRecorder(subject string) *recorder {
	return &recorder{report: Report{
		Subject: subject,
		Notes: []string{
			"local engine/runtime conformance evidence only; no operational certification or DICE program-validation claim",
			"offline suite; no live models or network required",
			"checks distinguish declaration validation from implementing-layer evidence; negative-mutant tests gate cross-boundary claims (see conformance/doc.go)",
		},
	}}
}

func (r *recorder) add(name string, passed bool, detail string) {
	r.report.Checks = append(r.report.Checks, Check{Name: name, Passed: passed, Detail: detail})
	if passed {
		r.report.Passed++
	} else {
		r.report.Failed++
	}
}

func (r *recorder) run(ctx context.Context, name string, fn func(context.Context) error) {
	checkCtx, cancel := context.WithTimeout(ctx, DefaultCheckTimeout)
	defer cancel()
	type outcome struct {
		err   error
		panic any
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				done <- outcome{panic: recovered}
			}
		}()
		done <- outcome{err: fn(checkCtx)}
	}()
	select {
	case result := <-done:
		if result.panic != nil {
			r.add(name, false, fmt.Sprintf("panic: %v", result.panic))
			return
		}
		if result.err != nil {
			r.add(name, false, result.err.Error())
			return
		}
		r.add(name, true, "")
	case <-checkCtx.Done():
		if ctx.Err() != nil {
			r.add(name, false, fmt.Sprintf("check canceled: %v", ctx.Err()))
			return
		}
		r.add(name, false, fmt.Sprintf("check timed out after %s", DefaultCheckTimeout))
	}
}

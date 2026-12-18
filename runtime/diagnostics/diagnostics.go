// Package diagnostics performs deterministic local context-consistency checks
// (stale, conflicting, incomplete, tainted, unauthorized) and surfaces raw
// signals with provenance/confidence/visibility. It implements no fusion,
// consensus, or global-truth policy and never includes artifact values in
// signals.
package diagnostics

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/contextstore"
	"github.com/LatentLink/quay/runtime/measure"
	"github.com/LatentLink/quay/runtime/memory"
)

// SignalKind identifies one diagnostic finding.
type SignalKind string

const (
	SignalStale        SignalKind = "stale"
	SignalConflicting  SignalKind = "conflicting"
	SignalIncomplete   SignalKind = "incomplete"
	SignalTainted      SignalKind = "tainted"
	SignalUnauthorized SignalKind = "unauthorized"
	SignalUnverified   SignalKind = "unverified"
)

// Flags summarize which diagnostic categories are present.
type Flags struct {
	Stale        bool
	Conflicting  bool
	Incomplete   bool
	Tainted      bool
	Unauthorized bool
	Unverified   bool
}

// Signal is one raw diagnostic finding. Values/payloads are deliberately
// omitted to avoid leaking evaluator-only or sensitive content.
type Signal struct {
	Kind       SignalKind
	Key        string
	Source     string
	SourcePeer string
	Provenance engine.Provenance
	Confidence *float64
	Visibility string
	ObservedAt time.Time
	ExpiresAt  time.Time
	Freshness  time.Duration
	Detail     string
}

// Policy configures local checks. RequiredKeys drive incomplete-context checks;
// AllowEvaluator permits evaluator-visible entries without unauthorized flags.
type Policy struct {
	RequiredKeys   []string
	AllowEvaluator bool
	Freshness      time.Duration
}

// Input bundles session-local context/memory state for one check.
type Input struct {
	Context   []contextstore.Entry
	Artifacts []memory.Artifact
}

// Report is a deterministic diagnostic result.
type Report struct {
	SessionID engine.SessionID
	TurnID    engine.TurnID
	Timebase  measure.Timebase
	CheckedAt time.Time
	Flags     Flags
	Signals   []Signal
}

// Check runs local consistency checks over context entries and memory artifacts.
func Check(sessionID engine.SessionID, turnID engine.TurnID, input Input, policy Policy, timebase measure.Timebase, now time.Time) (Report, error) {
	if sessionID == "" {
		return Report{}, fmt.Errorf("diagnostics: session id must not be empty")
	}
	if err := timebase.Validate(); err != nil {
		return Report{}, err
	}
	if policy.Freshness < 0 {
		return Report{}, fmt.Errorf("diagnostics: freshness must be non-negative")
	}
	report := Report{
		SessionID: sessionID,
		TurnID:    turnID,
		Timebase:  timebase,
		CheckedAt: now.UTC(),
		Signals:   make([]Signal, 0),
	}
	activeKeys := make(map[string]struct{})
	contextSignatures := make(map[string]string)
	reportedConflict := make(map[string]bool)

	add := func(signal Signal) {
		switch signal.Kind {
		case SignalStale:
			report.Flags.Stale = true
		case SignalConflicting:
			report.Flags.Conflicting = true
		case SignalIncomplete:
			report.Flags.Incomplete = true
		case SignalTainted:
			report.Flags.Tainted = true
		case SignalUnauthorized:
			report.Flags.Unauthorized = true
		case SignalUnverified:
			report.Flags.Unverified = true
		}
		report.Signals = append(report.Signals, signal)
	}

	for i, entry := range input.Context {
		if entry.Key != "" {
			activeKeys[entry.Key] = struct{}{}
			signature := contextSignature(entry)
			if previous, ok := contextSignatures[entry.Key]; ok && previous != signature && !reportedConflict[entry.Key] {
				reportedConflict[entry.Key] = true
				add(Signal{
					Kind:       SignalConflicting,
					Key:        entry.Key,
					Source:     entry.Provenance.Source,
					Provenance: entry.Provenance,
					Confidence: cloneFloat(entry.Confidence),
					Visibility: entry.Visibility,
					ObservedAt: entry.ObservedAt,
					ExpiresAt:  entry.ExpiresAt,
					Freshness:  entry.Freshness,
					Detail:     "context entries with the same key disagree",
				})
			} else if !ok {
				contextSignatures[entry.Key] = signature
			}
		}
		stale := contextstore.IsStale(entry, now)
		if !stale && policy.Freshness > 0 && !entry.ObservedAt.IsZero() && now.Sub(entry.ObservedAt) > policy.Freshness {
			stale = true
		}
		if stale {
			add(Signal{
				Kind:       SignalStale,
				Key:        entry.Key,
				Source:     entry.Provenance.Source,
				Provenance: entry.Provenance,
				Confidence: cloneFloat(entry.Confidence),
				Visibility: entry.Visibility,
				ObservedAt: entry.ObservedAt,
				ExpiresAt:  entry.ExpiresAt,
				Freshness:  entry.Freshness,
				Detail:     fmt.Sprintf("context entry %d is stale", i),
			})
		}
		if entry.Tainted {
			add(Signal{
				Kind:       SignalTainted,
				Key:        entry.Key,
				Source:     entry.Provenance.Source,
				Provenance: entry.Provenance,
				Confidence: cloneFloat(entry.Confidence),
				Visibility: entry.Visibility,
				ObservedAt: entry.ObservedAt,
				ExpiresAt:  entry.ExpiresAt,
				Freshness:  entry.Freshness,
				Detail:     "context entry is tainted",
			})
		}
		if entry.SourcePeer != "" && !entry.ProvenanceVerified {
			add(Signal{
				Kind:       SignalUnverified,
				Key:        entry.Key,
				Source:     entry.Provenance.Source,
				Provenance: entry.Provenance,
				Confidence: cloneFloat(entry.Confidence),
				Visibility: entry.Visibility,
				ObservedAt: entry.ObservedAt,
				ExpiresAt:  entry.ExpiresAt,
				Freshness:  entry.Freshness,
				SourcePeer: entry.SourcePeer,
				Detail:     "peer provenance is asserted and unverified",
			})
		}
		if entry.Unauthorized || (entry.Visibility == "evaluator" && !policy.AllowEvaluator) {
			add(Signal{
				Kind:       SignalUnauthorized,
				Key:        entry.Key,
				Source:     entry.Provenance.Source,
				Provenance: entry.Provenance,
				Confidence: cloneFloat(entry.Confidence),
				Visibility: entry.Visibility,
				ObservedAt: entry.ObservedAt,
				ExpiresAt:  entry.ExpiresAt,
				Freshness:  entry.Freshness,
				Detail:     "context entry visibility/authorization is not allowed",
			})
		}
	}

	for i, artifact := range input.Artifacts {
		if artifact.Invalidated {
			continue
		}
		activeKeys[artifact.Key] = struct{}{}
		stale := !artifact.ExpiresAt.IsZero() && !now.Before(artifact.ExpiresAt)
		if !stale && artifact.Freshness > 0 && !artifact.ObservedAt.IsZero() && now.Sub(artifact.ObservedAt) > artifact.Freshness {
			stale = true
		}
		if !stale && policy.Freshness > 0 && !artifact.ObservedAt.IsZero() && now.Sub(artifact.ObservedAt) > policy.Freshness {
			stale = true
		}
		if stale {
			add(Signal{
				Kind:       SignalStale,
				Key:        artifact.Key,
				Source:     artifact.Provenance.Source,
				Provenance: artifact.Provenance,
				Confidence: cloneFloat(artifact.Confidence),
				Visibility: string(artifact.Visibility),
				ObservedAt: artifact.ObservedAt,
				ExpiresAt:  artifact.ExpiresAt,
				Freshness:  artifact.Freshness,
				Detail:     fmt.Sprintf("artifact %d is stale", i),
			})
		}
		if artifact.Conflict {
			add(Signal{
				Kind:       SignalConflicting,
				Key:        artifact.Key,
				Source:     artifact.Provenance.Source,
				Provenance: artifact.Provenance,
				Confidence: cloneFloat(artifact.Confidence),
				Visibility: string(artifact.Visibility),
				ObservedAt: artifact.ObservedAt,
				ExpiresAt:  artifact.ExpiresAt,
				Freshness:  artifact.Freshness,
				Detail:     "artifact is marked conflicting",
			})
		}
		if artifact.Tainted {
			add(Signal{
				Kind:       SignalTainted,
				Key:        artifact.Key,
				Source:     artifact.Provenance.Source,
				Provenance: artifact.Provenance,
				Confidence: cloneFloat(artifact.Confidence),
				Visibility: string(artifact.Visibility),
				ObservedAt: artifact.ObservedAt,
				ExpiresAt:  artifact.ExpiresAt,
				Freshness:  artifact.Freshness,
				Detail:     "artifact is tainted",
			})
		}
		if artifact.SourcePeer != "" && !artifact.ProvenanceVerified {
			add(Signal{
				Kind:       SignalUnverified,
				Key:        artifact.Key,
				Source:     artifact.Provenance.Source,
				SourcePeer: artifact.SourcePeer,
				Provenance: artifact.Provenance,
				Confidence: cloneFloat(artifact.Confidence),
				Visibility: string(artifact.Visibility),
				ObservedAt: artifact.ObservedAt,
				ExpiresAt:  artifact.ExpiresAt,
				Freshness:  artifact.Freshness,
				Detail:     "peer provenance is asserted and unverified",
			})
		}
		if artifact.Unauthorized || (artifact.Visibility == memory.VisibilityEvaluator && !policy.AllowEvaluator) {
			add(Signal{
				Kind:       SignalUnauthorized,
				Key:        artifact.Key,
				Source:     artifact.Provenance.Source,
				Provenance: artifact.Provenance,
				Confidence: cloneFloat(artifact.Confidence),
				Visibility: string(artifact.Visibility),
				ObservedAt: artifact.ObservedAt,
				ExpiresAt:  artifact.ExpiresAt,
				Freshness:  artifact.Freshness,
				Detail:     "artifact visibility/authorization is not allowed",
			})
		}
	}

	required := slices.Clone(policy.RequiredKeys)
	slices.Sort(required)
	required = slices.Compact(required)
	for _, key := range required {
		if _, ok := activeKeys[key]; ok {
			continue
		}
		add(Signal{
			Kind:   SignalIncomplete,
			Key:    key,
			Detail: "required context/memory key is missing",
		})
	}

	return report, nil
}

func contextSignature(entry contextstore.Entry) string {
	var builder strings.Builder
	for _, part := range entry.Parts {
		builder.WriteString(string(part.Modality))
		builder.WriteByte(':')
		builder.WriteString(part.Text)
		builder.WriteByte('|')
	}
	builder.WriteString("|source=")
	builder.WriteString(entry.Provenance.Source)
	return builder.String()
}

func cloneFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	return new(*value)
}

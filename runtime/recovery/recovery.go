// Package recovery defines configurable local recovery policy, blast-radius
// evaluation, and per-agent recovery reporting. It implements no mission,
// trust, or route policy; callers/external policy decide when recovery is
// appropriate and the host enforces the configured blast-radius boundary.
package recovery

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/LatentLink/quay/engine"
)

// BlastRadius controls which sessions a local recovery action may affect.
type BlastRadius string

const (
	// BlastRadiusSession allows recovery only when at most the target/one
	// session is affected.
	BlastRadiusSession BlastRadius = "session"
	// BlastRadiusModel allows recovery affecting all sessions bound to the
	// affected model.
	BlastRadiusModel BlastRadius = "model"
	// BlastRadiusHost allows recovery affecting any host-local session.
	BlastRadiusHost BlastRadius = "host"
)

// Valid reports whether b is a known blast-radius policy.
func (b BlastRadius) Valid() bool {
	switch b {
	case BlastRadiusSession, BlastRadiusModel, BlastRadiusHost:
		return true
	default:
		return false
	}
}

// Policy configures host-local recovery blast-radius behavior. Automatic
// recovery is opt-in and never masks an error/failure signal.
type Policy struct {
	BlastRadius          BlastRadius
	AutoRecoverOnFailure bool
	// AutoRecoverCooldown bounds repeated automatic restart attempts per model
	// (zero uses the runtime default).
	AutoRecoverCooldown time.Duration
	// RecentWindow bounds which bound-session activity counts toward recovery
	// blast-radius accounting; zero uses the runtime default, negative values
	// are invalid. It is configurable local policy, not a DICE threshold.
	RecentWindow time.Duration
}

// DefaultPolicy returns the safe fail-closed session-scoped policy.
func DefaultPolicy() Policy {
	return Policy{BlastRadius: BlastRadiusSession, RecentWindow: 5 * time.Minute, AutoRecoverCooldown: 30 * time.Second}
}

// Validate checks policy invariants.
func (p Policy) Validate() error {
	if !p.BlastRadius.Valid() {
		return fmt.Errorf("recovery: unknown blast radius %q", p.BlastRadius)
	}
	if p.RecentWindow < 0 {
		return fmt.Errorf("recovery: recent window must be non-negative")
	}
	if p.AutoRecoverCooldown < 0 {
		return fmt.Errorf("recovery: auto recover cooldown must be non-negative")
	}
	return nil
}

// Action identifies one explicit recovery action.
type Action string

const (
	ActionRestartModel    Action = "restart_model"
	ActionFallbackSession Action = "fallback_session"
)

// Valid reports whether a is a known recovery action.
func (a Action) Valid() bool {
	return a == ActionRestartModel || a == ActionFallbackSession
}

// AffectedSession is per-session accounting for a recovery decision.
type AffectedSession struct {
	SessionID        engine.SessionID
	Scope            string
	ActiveRequests   int
	ContainmentState string
}

// Decision is the blast-radius evaluation result.
type Decision struct {
	Allowed             bool
	RequiredBlastRadius BlastRadius
	Reason              string
	Affected            []AffectedSession
}

// Report records one recovery decision/attempt with affected-session accounting.
type Report struct {
	Timestamp           time.Time
	Action              Action
	ModelID             engine.ModelID
	Handle              engine.ModelHandle
	TargetSessionID     engine.SessionID
	TargetScope         string
	PolicyBlastRadius   BlastRadius
	RequiredBlastRadius BlastRadius
	Allowed             bool
	Completed           bool
	Reason              string
	Affected            []AffectedSession
	Drained             []AffectedSession
	Notified            []AffectedSession
}

// Validate checks report invariants.
func (r Report) Validate() error {
	if !r.Action.Valid() {
		return fmt.Errorf("recovery: invalid action %q", r.Action)
	}
	if r.Timestamp.IsZero() {
		return errors.New("recovery: timestamp must be set")
	}
	if !r.PolicyBlastRadius.Valid() {
		return fmt.Errorf("recovery: invalid policy blast radius %q", r.PolicyBlastRadius)
	}
	if !r.RequiredBlastRadius.Valid() {
		return fmt.Errorf("recovery: invalid required blast radius %q", r.RequiredBlastRadius)
	}
	return nil
}

// Evaluate checks whether policy permits an action for affected sessions.
func Evaluate(policy Policy, action Action, targetSessionID engine.SessionID, targetScope string, affected []AffectedSession) Decision {
	cloned := slices.Clone(affected)
	if err := policy.Validate(); err != nil {
		return Decision{Allowed: false, RequiredBlastRadius: BlastRadiusSession, Reason: err.Error(), Affected: cloned}
	}
	if !action.Valid() {
		return Decision{Allowed: false, RequiredBlastRadius: BlastRadiusSession, Reason: fmt.Sprintf("unknown recovery action %q", action), Affected: cloned}
	}
	if action == ActionFallbackSession {
		if targetSessionID == "" {
			return Decision{Allowed: false, RequiredBlastRadius: BlastRadiusSession, Reason: "fallback session requires a target session", Affected: cloned}
		}
		return Decision{Allowed: true, RequiredBlastRadius: BlastRadiusSession, Affected: cloned}
	}

	required := BlastRadiusSession
	if len(cloned) > 1 {
		required = BlastRadiusModel
	}
	switch policy.BlastRadius {
	case BlastRadiusSession:
		if len(cloned) > 1 {
			return Decision{
				Allowed:             false,
				RequiredBlastRadius: required,
				Reason:              fmt.Sprintf("restart_model would affect %d sessions; policy permits session blast radius only", len(cloned)),
				Affected:            cloned,
			}
		}
		if len(cloned) == 1 && targetSessionID != "" {
			affectedSession := cloned[0]
			if affectedSession.SessionID != targetSessionID || affectedSession.Scope != targetScope {
				return Decision{
					Allowed:             false,
					RequiredBlastRadius: required,
					Reason:              "restart_model would affect a non-target session; policy permits session blast radius only",
					Affected:            cloned,
				}
			}
		}
		return Decision{Allowed: true, RequiredBlastRadius: required, Affected: cloned}
	case BlastRadiusModel, BlastRadiusHost:
		return Decision{Allowed: true, RequiredBlastRadius: required, Affected: cloned}
	default:
		return Decision{Allowed: false, RequiredBlastRadius: BlastRadiusSession, Reason: fmt.Sprintf("unknown blast radius policy %q", policy.BlastRadius), Affected: cloned}
	}
}

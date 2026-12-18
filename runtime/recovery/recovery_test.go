package recovery_test

import (
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/recovery"
)

func TestPolicyBlastRadiusEvaluationAndReportValidation(t *testing.T) {
	affectedOne := []recovery.AffectedSession{{SessionID: "s1", Scope: "a", ActiveRequests: 1, ContainmentState: "active"}}
	affectedTwo := append(append([]recovery.AffectedSession{}, affectedOne...), recovery.AffectedSession{SessionID: "s2", Scope: "a"})

	sessionPolicy := recovery.DefaultPolicy()
	if decision := recovery.Evaluate(sessionPolicy, recovery.ActionRestartModel, "s1", "a", affectedOne); !decision.Allowed || decision.RequiredBlastRadius != recovery.BlastRadiusSession {
		t.Fatalf("single affected restart = %+v", decision)
	}
	if decision := recovery.Evaluate(sessionPolicy, recovery.ActionRestartModel, "s1", "a", affectedTwo); decision.Allowed || decision.RequiredBlastRadius != recovery.BlastRadiusModel {
		t.Fatalf("multi affected session policy = %+v", decision)
	}
	if decision := recovery.Evaluate(sessionPolicy, recovery.ActionRestartModel, "other", "a", affectedOne); decision.Allowed {
		t.Fatalf("non-target affected session accepted: %+v", decision)
	}
	modelPolicy := recovery.Policy{BlastRadius: recovery.BlastRadiusModel}
	if decision := recovery.Evaluate(modelPolicy, recovery.ActionRestartModel, "", "", affectedTwo); !decision.Allowed {
		t.Fatalf("model policy denied = %+v", decision)
	}
	if decision := recovery.Evaluate(sessionPolicy, recovery.ActionFallbackSession, "", "a", affectedOne); decision.Allowed {
		t.Fatalf("fallback without target accepted: %+v", decision)
	}
	if decision := recovery.Evaluate(sessionPolicy, recovery.ActionFallbackSession, "s1", "a", affectedOne); !decision.Allowed {
		t.Fatalf("fallback target denied = %+v", decision)
	}
	if err := (recovery.Policy{BlastRadius: "bogus"}).Validate(); err == nil {
		t.Fatal("invalid policy accepted")
	}
	report := recovery.Report{
		Timestamp: time.Now().UTC(), Action: recovery.ActionRestartModel,
		ModelID: engine.ModelID("m"), PolicyBlastRadius: recovery.BlastRadiusSession,
		RequiredBlastRadius: recovery.BlastRadiusSession, Allowed: true,
	}
	if err := report.Validate(); err != nil {
		t.Fatalf("valid report rejected: %v", err)
	}
}

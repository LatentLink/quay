package control_test

import (
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/control"
)

var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func TestControlStateApplyGatesHistoryRollback(t *testing.T) {
	state := control.NewState(func() time.Time { return fixedTime })
	prov := engine.Provenance{Source: "controller", Version: "1"}
	capabilities := map[string]bool{"role": true, "control_target": true, "intervention": true, "steering": false}

	role1, event, err := state.Apply(control.Message{
		ID: "m1", Kind: control.KindRoleUpdate, Provenance: prov,
		Payload: map[string]any{"name": "scout", "definition": "observe and report"},
	}, capabilities)
	if err != nil || role1.Outcome != control.OutcomeRecorded || role1.Version != 1 || event.Sequence != 1 {
		t.Fatalf("Apply(role1) = %+v, %+v, %v", role1, event, err)
	}
	role2, _, err := state.Apply(control.Message{
		ID: "m2", Kind: control.KindRoleUpdate, Provenance: prov,
		Payload: map[string]any{"name": "scout", "definition": "observe, report, and relay"},
	}, capabilities)
	if err != nil || role2.Version != 2 || len(state.RoleHistory()) != 1 {
		t.Fatalf("Apply(role2) = %+v, %v, history=%+v", role2, err, state.RoleHistory())
	}
	rolled, err := state.RollbackRole(1, prov)
	if err != nil || rolled.Outcome != control.OutcomeRecorded || rolled.Version != 3 || state.Role().Definition != "observe and report" {
		t.Fatalf("RollbackRole() = %+v, %v, role=%+v", rolled, err, state.Role())
	}

	unsupported, _, err := state.Apply(control.Message{
		ID: "m3", Kind: control.KindIntervention, Provenance: prov,
		Payload: map[string]any{"reason": "steer", "hook": "steering"},
	}, capabilities)
	if err != nil || unsupported.Outcome != control.OutcomeUnsupported || unsupported.Hook != "steering" {
		t.Fatalf("Apply(unsupported steering) = %+v, %v", unsupported, err)
	}
	unknown, _, err := state.Apply(control.Message{
		ID: "m4", Kind: "runtime.unknown", Provenance: prov,
	}, capabilities)
	if err != nil || unknown.Outcome != control.OutcomeUnsupported {
		t.Fatalf("Apply(unknown) = %+v, %v", unknown, err)
	}
	refused, _, err := state.Apply(control.Message{
		ID: "m5", Kind: control.KindControlTarget, Provenance: prov,
		Payload: map[string]any{"name": "focus", "value": "sector-1", "hook": "steering"},
	}, capabilities)
	if err != nil || refused.Outcome != control.OutcomeUnsupported {
		t.Fatalf("Apply(unsupported target) = %+v, %v", refused, err)
	}

	if _, _, err := state.Apply(control.Message{
		ID: "m6", Kind: control.KindExpectation, Provenance: prov,
		Payload: map[string]any{"id": "e1", "property": "role_coherence", "description": "stay in role"},
	}, capabilities); err != nil {
		t.Fatalf("Apply(expectation) = %v", err)
	}
	if expectation, ok := state.Expectation("e1"); !ok || expectation.Property != "role_coherence" {
		t.Fatalf("Expectation() = %+v, %v", expectation, ok)
	}
	if _, _, err := state.Apply(control.Message{
		ID: "m7", Kind: control.KindInvariance, Provenance: prov,
		Payload: map[string]any{"id": "i1", "property": "no_effect", "value": true},
	}, capabilities); err != nil {
		t.Fatalf("Apply(invariance) = %v", err)
	}
	if invariance, ok := state.Invariance("i1"); !ok || invariance.Property != "no_effect" {
		t.Fatalf("Invariance() = %+v, %v", invariance, ok)
	}
	if _, _, err := state.Apply(control.Message{
		ID: "m8", Kind: control.KindMissionContext, Provenance: prov,
		Payload: map[string]any{"intent": "survey", "role": "scout"},
	}, capabilities); err != nil {
		t.Fatalf("Apply(mission) = %v", err)
	}
	if mission := state.Mission(); mission.Intent != "survey" || mission.Version != 1 {
		t.Fatalf("Mission() = %+v", mission)
	}
	if len(state.Events()) != 9 {
		t.Fatalf("Events() = %d, want 9 (including rollback audit)", len(state.Events()))
	}

	snapshot := state.Snapshot()
	if _, _, err := state.Apply(control.Message{
		ID: "m9", Kind: control.KindRoleUpdate, Provenance: prov,
		Payload: map[string]any{"name": "lead", "definition": "lead"},
	}, capabilities); err != nil {
		t.Fatalf("Apply(role3) = %v", err)
	}
	if err := state.Restore(snapshot); err != nil {
		t.Fatalf("Restore() = %v", err)
	}
	if state.Role().Definition != "observe and report" || len(state.Events()) != 10 {
		t.Fatalf("Restore() = %+v events=%d, want merged audit 10", state.Role(), len(state.Events()))
	}
	if err := state.Restore(control.Snapshot{Sequence: 0, Events: []control.Event{{Sequence: 1}}}); err == nil {
		t.Fatal("Restore with sequence before event accepted")
	}
}

func TestRefusedRollbackAudited(t *testing.T) {
	state := control.NewState(func() time.Time { return fixedTime })
	before := len(state.Events())
	result, err := state.RollbackRole(99, engine.Provenance{Source: "controller"})
	if err != nil || result.Outcome != control.OutcomeRefused {
		t.Fatalf("RollbackRole(missing) = %+v, %v", result, err)
	}
	if len(state.Events()) != before+1 {
		t.Fatalf("refused rollback not audited: events=%d", len(state.Events()))
	}
	result, err = state.RollbackTarget("missing", 1, engine.Provenance{Source: "controller"})
	if err != nil || result.Outcome != control.OutcomeRefused {
		t.Fatalf("RollbackTarget(missing) = %+v, %v", result, err)
	}
	if len(state.Events()) != before+2 {
		t.Fatalf("refused target rollback not audited: events=%d", len(state.Events()))
	}
}

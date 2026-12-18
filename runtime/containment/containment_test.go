package containment_test

import (
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/containment"
)

var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func TestStateActionsTimelineEgressAndRecovery(t *testing.T) {
	controller := containment.NewController(func() time.Time { return fixedTime }, 2)
	prov := engine.Provenance{Source: "controller"}
	if !controller.EgressAllowed() || controller.State() != containment.StateActive {
		t.Fatalf("initial state = %s egress=%t", controller.State(), controller.EgressAllowed())
	}
	event, err := controller.Apply(containment.ActionFailureSignal, "s1", "", prov, map[string]any{
		"signal_type": "compromise", "message": "peer reported", "secret": "DO-NOT-PERSIST",
	})
	if err != nil || event.State != containment.StateActive || event.FailureType != "compromise" || event.IncidentID == "" {
		t.Fatalf("Apply(failure signal) = %+v, %v", event, err)
	}
	if !controller.EgressAllowed() {
		t.Fatal("failure signal alone changed containment policy")
	}
	contained, err := controller.Apply(containment.ActionQuarantine, "s1", "operator quarantine", prov, nil)
	if err != nil || contained.State != containment.StateQuarantined || controller.EgressAllowed() {
		t.Fatalf("Apply(quarantine) = %+v, %v egress=%t", contained, err, controller.EgressAllowed())
	}
	if contained.IncidentID != event.IncidentID {
		t.Fatalf("quarantine incident = %q, want %q", contained.IncidentID, event.IncidentID)
	}
	if _, err := controller.Apply(containment.ActionContain, "s1", "", prov, nil); err == nil {
		t.Fatal("contain without reason accepted")
	}
	if _, err := controller.Apply("bogus", "s1", "x", prov, nil); err == nil {
		t.Fatal("unknown action accepted")
	}
	recovered, err := controller.Apply(containment.ActionRecover, "s1", "operator reviewed", prov, nil)
	if err != nil || recovered.State != containment.StateActive || !controller.EgressAllowed() {
		t.Fatalf("Apply(recover) = %+v, %v egress=%t", recovered, err, controller.EgressAllowed())
	}
	if recovered.IncidentID != event.IncidentID {
		t.Fatalf("recover incident = %q, want %q", recovered.IncidentID, event.IncidentID)
	}
	events := controller.Events()
	if len(events) != 2 { // bounded to max 2; older failure signal rotated out
		t.Fatalf("Events() len = %d, want bounded 2: %+v", len(events), events)
	}
	snapshot := controller.Snapshot()
	if _, err := controller.Apply(containment.ActionFallback, "s1", "safe mode", prov, nil); err != nil {
		t.Fatalf("Apply(fallback) = %v", err)
	}
	if err := controller.Restore(snapshot); err != nil {
		t.Fatalf("Restore() = %v", err)
	}
	if controller.State() != containment.StateActive || len(controller.Events()) != 2 {
		t.Fatalf("Restore() state=%s events=%d", controller.State(), len(controller.Events()))
	}
}

func TestRejectedActionsIncidentAndRestoreGuards(t *testing.T) {
	controller := containment.NewController(func() time.Time { return fixedTime }, 2)
	prov := engine.Provenance{Source: "controller"}
	if _, err := controller.Apply(containment.ActionContain, "s1", "", prov, nil); err == nil {
		t.Fatal("contain without reason accepted")
	}
	signal, err := controller.Apply(containment.ActionFailureSignal, "s1", "", prov, nil)
	if err != nil || signal.IncidentID != "incident-1" {
		t.Fatalf("failure signal after rejected action = %+v, %v; rejected action consumed an incident id", signal, err)
	}
	if _, err := controller.Apply(containment.ActionRecover, "s1", "", prov, nil); err == nil {
		t.Fatal("recover without reason accepted")
	}
	if _, err := controller.Apply(containment.ActionQuarantine, "s1", "quarantine", prov, nil); err != nil {
		t.Fatalf("quarantine = %v", err)
	}
	if err := controller.Restore(containment.Snapshot{State: containment.StateActive, Sequence: 10}); err == nil {
		t.Fatal("restore cleared active quarantine")
	}
	if _, err := controller.Apply(containment.ActionRecover, "s1", "operator reviewed", prov, nil); err != nil {
		t.Fatalf("recover = %v", err)
	}
	if err := controller.Restore(containment.Snapshot{
		State: containment.StateActive, Sequence: 0,
		Events: []containment.Event{{ID: "containment-1", Action: containment.ActionCancel, State: containment.StateActive}},
	}); err == nil {
		t.Fatal("restore with sequence before event accepted")
	}
	snapshot := containment.Snapshot{
		State: containment.StateActive, Sequence: 20,
		Events: []containment.Event{
			{ID: "containment-1", Action: containment.ActionCancel, State: containment.StateActive},
			{ID: "containment-2", Action: containment.ActionCancel, State: containment.StateActive},
			{ID: "containment-3", Action: containment.ActionCancel, State: containment.StateActive},
		},
	}
	if err := controller.Restore(snapshot); err != nil {
		t.Fatalf("Restore(clamp) = %v", err)
	}
	if events := controller.Events(); len(events) != 2 || events[0].ID != "containment-2" {
		t.Fatalf("Restore(clamp) events = %+v", events)
	}
}

func TestRestoreDoesNotRewindSequenceOrIncidentIDs(t *testing.T) {
	controller := containment.NewController(func() time.Time { return fixedTime }, 16)
	prov := engine.Provenance{Source: "controller"}
	snapshot := controller.Snapshot()
	if _, err := controller.Apply(containment.ActionContain, "s1", "contain", prov, nil); err != nil {
		t.Fatalf("contain = %v", err)
	}
	if _, err := controller.Apply(containment.ActionRecover, "s1", "recover", prov, nil); err != nil {
		t.Fatalf("recover = %v", err)
	}
	if err := controller.Restore(snapshot); err != nil {
		t.Fatalf("Restore() = %v", err)
	}
	if _, err := controller.Apply(containment.ActionContain, "s1", "again", prov, nil); err != nil {
		t.Fatalf("contain(again) = %v", err)
	}
	seen := make(map[string]bool)
	incs := make(map[string]bool)
	for _, event := range controller.Events() {
		if seen[event.ID] {
			t.Fatalf("duplicate containment event id %q", event.ID)
		}
		seen[event.ID] = true
		if event.IncidentID != "" {
			incs[event.IncidentID] = true
		}
	}
	if len(incs) == 0 {
		t.Fatal("missing incident ids")
	}
}

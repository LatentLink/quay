package runtime

import (
	"testing"

	"github.com/LatentLink/quay/engine"
)

func TestM4BeginActiveRejectsContainedSession(t *testing.T) {
	host, err := NewHost()
	if err != nil {
		t.Fatalf("NewHost() = %v", err)
	}
	session, err := host.OpenSession(t.Context(), SessionRef{SessionID: "contained-session"})
	if err != nil {
		t.Fatalf("OpenSession() = %v", err)
	}
	if err := session.QuarantineSession(t.Context(), "operator quarantine", engine.Provenance{Source: "controller"}); err != nil {
		t.Fatalf("QuarantineSession() = %v", err)
	}
	_, finish, err := session.beginActive(t.Context(), "", nil)
	if !engine.HasCode(err, engine.CodeContained) {
		t.Fatalf("beginActive(contained) = %v, want contained", err)
	}
	finish()
	if session.activeCount() != 0 {
		t.Fatalf("active work registered on contained session: %d", session.activeCount())
	}
}

package kv_test

import (
	json "encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/kv"
)

var fixedTime = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func clock() time.Time { return fixedTime }

func TestHandlesIsolationAndRetention(t *testing.T) {
	store, err := kv.NewStore("", 2, clock)
	if err != nil {
		t.Fatalf("NewStore() = %v", err)
	}
	handle, err := store.NewHandle("session-a")
	if err != nil || handle == "" {
		t.Fatalf("NewHandle() = %q, %v", handle, err)
	}
	if err := store.ValidateHandle("session-a", handle); err != nil {
		t.Fatalf("ValidateHandle(session-a) = %v", err)
	}
	if err := store.ValidateHandle("session-b", handle); !errors.Is(err, kv.ErrHandleMismatch) {
		t.Fatalf("ValidateHandle(session-b) = %v, want mismatch", err)
	}
	for _, data := range []string{"one", "two", "three"} {
		if _, err := store.SaveCheckpoint("session-a", []byte(data)); err != nil {
			t.Fatalf("SaveCheckpoint(%q) = %v", data, err)
		}
	}
	checkpoints := store.ListCheckpoints("session-a")
	if len(checkpoints) != 2 || string(checkpoints[0].Data) != "two" || string(checkpoints[1].Data) != "three" {
		t.Fatalf("ListCheckpoints() = %+v, want retention 2 newest", checkpoints)
	}
	if _, err := store.LoadCheckpoint("session-a", "cp-1"); !errors.Is(err, kv.ErrNotFound) {
		t.Fatalf("LoadCheckpoint(pruned) = %v, want not found", err)
	}
	if _, err := store.LoadCheckpoint("session-b", checkpoints[1].ID); !errors.Is(err, kv.ErrNotFound) {
		t.Fatalf("LoadCheckpoint(other session) = %v, want isolated", err)
	}
	if err := store.Quarantine("session-a"); err != nil {
		t.Fatalf("Quarantine() = %v", err)
	}
	if _, err := store.LoadCheckpoint("session-a", "cp-2"); !errors.Is(err, kv.ErrQuarantined) {
		t.Fatalf("LoadCheckpoint(quarantined) = %v, want quarantined", err)
	}
	if err := store.ValidateHandle("session-a", handle); !errors.Is(err, kv.ErrQuarantined) {
		t.Fatalf("ValidateHandle(quarantined) = %v, want quarantined", err)
	}
	for _, listed := range store.ListCheckpoints("session-a") {
		if listed.Data != nil {
			t.Fatalf("ListCheckpoints(quarantined) leaked data: %+v", listed)
		}
	}
	if _, err := store.SaveCheckpoint("session-a", []byte("blocked")); !errors.Is(err, kv.ErrQuarantined) {
		t.Fatalf("SaveCheckpoint(quarantined) = %v, want quarantined", err)
	}
	if err := store.Wipe("session-a"); err != nil {
		t.Fatalf("Wipe() = %v", err)
	}
	if len(store.ListCheckpoints("session-a")) != 0 || store.ValidateHandle("session-a", handle) == nil {
		t.Fatal("Wipe did not clear handles/checkpoints")
	}
}

func TestOnDiskPersistenceReconstructQuarantineAndRollback(t *testing.T) {
	dir := t.TempDir()
	store, err := kv.NewStore(dir, 2, clock)
	if err != nil {
		t.Fatalf("NewStore() = %v", err)
	}
	snapshotBefore := store.Snapshot("session-a")
	cp, err := store.SaveCheckpoint("session-a", []byte("persisted"))
	if err != nil {
		t.Fatalf("SaveCheckpoint() = %v", err)
	}
	snapshotWithCP := store.Snapshot("session-a")

	reopened, err := kv.NewStore(dir, 2, clock)
	if err != nil {
		t.Fatalf("NewStore(reopen) = %v", err)
	}
	loaded, err := reopened.LoadCheckpoint("session-a", cp.ID)
	if err != nil || string(loaded.Data) != "persisted" {
		t.Fatalf("LoadCheckpoint(reopen) = %+v, %v", loaded, err)
	}
	if err := reopened.Quarantine("session-a"); err != nil {
		t.Fatalf("Quarantine() = %v", err)
	}
	reopened2, err := kv.NewStore(dir, 2, clock)
	if err != nil {
		t.Fatalf("NewStore(reopen2) = %v", err)
	}
	if _, err := reopened2.LoadCheckpoint("session-a", cp.ID); !errors.Is(err, kv.ErrQuarantined) {
		t.Fatalf("LoadCheckpoint(reopen quarantine) = %v, want quarantined", err)
	}
	if err := reopened2.Restore("session-a", snapshotWithCP); err != nil {
		t.Fatalf("Restore(with cp) = %v", err)
	}
	if _, err := reopened2.LoadCheckpoint("session-a", cp.ID); err != nil {
		t.Fatalf("LoadCheckpoint(after restore) = %v", err)
	}
	if err := reopened2.Restore("session-a", snapshotBefore); err != nil {
		t.Fatalf("Restore(before) = %v", err)
	}
	if len(reopened2.ListCheckpoints("session-a")) != 0 {
		t.Fatalf("ListCheckpoints(after rollback) = %+v, want empty", reopened2.ListCheckpoints("session-a"))
	}
	if err := reopened2.Wipe("session-a"); err != nil {
		t.Fatalf("Wipe() = %v", err)
	}
	reopened3, err := kv.NewStore(dir, 2, clock)
	if err != nil {
		t.Fatalf("NewStore(reopen3) = %v", err)
	}
	if len(reopened3.ListCheckpoints("session-a")) != 0 {
		t.Fatal("wiped checkpoints reconstructed from disk")
	}
	var _ = engine.KVHandle("")
}

func TestPathTraversalRestoreAndCraftedRecordRejected(t *testing.T) {
	dir := t.TempDir()
	store, err := kv.NewStore(dir, 2, clock)
	if err != nil {
		t.Fatalf("NewStore() = %v", err)
	}
	outside := filepath.Join(filepath.Dir(dir), "evil")
	err = store.Restore("session-a", kv.SessionSnapshot{Checkpoints: []kv.Checkpoint{{ID: "../../evil", Data: []byte("x")}}})
	if err == nil {
		t.Fatal("Restore(path traversal id) accepted")
	}
	if _, statErr := os.Stat(outside + ".json"); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("path traversal wrote outside file: %v", statErr)
	}
	// Craft a record in a different session directory.
	forgedDir := filepath.Join(dir, "forged")
	if err := os.MkdirAll(forgedDir, 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	record := map[string]any{
		"session_id": "session-a", "id": "cp-1", "data": []byte("x"),
		"created_at": fixedTime, "quarantined": false,
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatalf("Marshal() = %v", err)
	}
	if err := os.WriteFile(filepath.Join(forgedDir, "cp-1.json"), encoded, 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	if _, err := kv.NewStore(dir, 2, clock); err == nil {
		t.Fatal("NewStore accepted checkpoint in wrong session directory")
	}
}

func TestRetentionAfterRestartUsesNumericOrder(t *testing.T) {
	dir := t.TempDir()
	store, err := kv.NewStore(dir, 5, clock)
	if err != nil {
		t.Fatalf("NewStore() = %v", err)
	}
	for i := range 12 {
		if _, err := store.SaveCheckpoint("session-a", []byte{byte(i)}); err != nil {
			t.Fatalf("SaveCheckpoint(%d) = %v", i, err)
		}
	}
	reopened, err := kv.NewStore(dir, 5, clock)
	if err != nil {
		t.Fatalf("NewStore(reopen) = %v", err)
	}
	if checkpoints := reopened.ListCheckpoints("session-a"); len(checkpoints) != 5 || checkpoints[0].ID != "cp-8" || checkpoints[4].ID != "cp-12" {
		t.Fatalf("ListCheckpoints(reopen) = %+v, want cp-8..cp-12", checkpoints)
	}
	if _, err := reopened.SaveCheckpoint("session-a", []byte("new")); err != nil {
		t.Fatalf("SaveCheckpoint(after reopen) = %v", err)
	}
	checkpoints := reopened.ListCheckpoints("session-a")
	if len(checkpoints) != 5 || checkpoints[0].ID != "cp-9" || checkpoints[4].ID != "cp-13" {
		t.Fatalf("ListCheckpoints(evicted) = %+v, want cp-9..cp-13", checkpoints)
	}
}

func TestQuarantineMarkerPersistsWithoutCheckpoints(t *testing.T) {
	dir := t.TempDir()
	store, err := kv.NewStore(dir, 2, clock)
	if err != nil {
		t.Fatalf("NewStore() = %v", err)
	}
	if err := store.Quarantine("session-q"); err != nil {
		t.Fatalf("Quarantine() = %v", err)
	}
	reopened, err := kv.NewStore(dir, 2, clock)
	if err != nil {
		t.Fatalf("NewStore(reopen) = %v", err)
	}
	if !reopened.IsQuarantined("session-q") {
		t.Fatal("quarantine marker lost when session has no checkpoints")
	}
	if _, err := reopened.SaveCheckpoint("session-q", []byte("blocked")); !errors.Is(err, kv.ErrQuarantined) {
		t.Fatalf("SaveCheckpoint(quarantined) = %v, want quarantined", err)
	}
	if err := reopened.Wipe("session-q"); err != nil {
		t.Fatalf("Wipe() = %v", err)
	}
	cleared, err := kv.NewStore(dir, 2, clock)
	if err != nil {
		t.Fatalf("NewStore(cleared) = %v", err)
	}
	if cleared.IsQuarantined("session-q") {
		t.Fatal("quarantine marker survived wipe")
	}
}

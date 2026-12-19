package kv_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LatentLink/quay/engine"
	"github.com/LatentLink/quay/runtime/kv"
)

func TestAtomicCheckpointWritesIgnoreCrashTemps(t *testing.T) {
	dir := t.TempDir()
	store, err := kv.NewStore(dir, 8, func() time.Time { return fixedTime })
	if err != nil {
		t.Fatalf("NewStore() = %v", err)
	}
	const workers = 4
	const perWorker = 10
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			session := engine.SessionID("session-" + string(rune('a'+worker)))
			for i := 0; i < perWorker; i++ {
				if _, err := store.SaveCheckpoint(session, []byte("payload")); err != nil {
					t.Errorf("SaveCheckpoint(%s, %d) = %v", session, i, err)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() = %v", err)
	}
	var firstSessionDir string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		sessionDir := filepath.Join(dir, entry.Name())
		if firstSessionDir == "" {
			firstSessionDir = sessionDir
		}
		files, err := os.ReadDir(sessionDir)
		if err != nil {
			t.Fatalf("ReadDir(session) = %v", err)
		}
		for _, file := range files {
			if strings.HasSuffix(file.Name(), ".tmp") {
				t.Fatalf("leftover temp file %q in %s", file.Name(), sessionDir)
			}
			if strings.HasSuffix(file.Name(), ".json") {
				raw, err := os.ReadFile(filepath.Join(sessionDir, file.Name()))
				if err != nil || len(raw) == 0 || !strings.Contains(string(raw), `"session_id"`) {
					t.Fatalf("checkpoint %q truncated/corrupt: %q, %v", file.Name(), raw, err)
				}
			}
		}
	}
	if firstSessionDir == "" {
		t.Fatal("no session directories written")
	}
	// Simulate a crash mid-write leaving only a temp file; reopening must load
	// committed checkpoints and ignore the incomplete temp.
	if err := os.WriteFile(filepath.Join(firstSessionDir, ".checkpoint-123.tmp"), []byte("{truncated"), 0o600); err != nil {
		t.Fatalf("WriteFile(temp) = %v", err)
	}
	reopened, err := kv.NewStore(dir, 8, func() time.Time { return fixedTime })
	if err != nil {
		t.Fatalf("NewStore(reopen) = %v", err)
	}
	if _, err := reopened.SaveCheckpoint("session-new", []byte("ok")); err != nil {
		t.Fatalf("SaveCheckpoint(after reopen) = %v", err)
	}
}

func TestConcurrentSessionsDoNotBlockEachOtherAcrossIO(t *testing.T) {
	dir := t.TempDir()
	store, err := kv.NewStore(dir, 4, func() time.Time { return fixedTime })
	if err != nil {
		t.Fatalf("NewStore() = %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			session := engine.SessionID("session-" + string(rune('a'+i)))
			handle, err := store.NewHandle(session)
			if err != nil {
				t.Errorf("NewHandle() = %v", err)
				return
			}
			if err := store.ValidateHandle(session, handle); err != nil {
				t.Errorf("ValidateHandle() = %v", err)
				return
			}
			for j := 0; j < 5; j++ {
				if _, err := store.SaveCheckpoint(session, []byte("data")); err != nil {
					t.Errorf("SaveCheckpoint() = %v", err)
					return
				}
				if len(store.ListCheckpoints(session)) == 0 {
					t.Errorf("ListCheckpoints() empty")
					return
				}
			}
		}(i)
	}
	wg.Wait()
}

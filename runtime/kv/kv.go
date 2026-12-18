// Package kv manages session-local KV handles and disposable KV checkpoints.
// Checkpoints may be kept in memory or persisted under a caller-supplied local
// directory with session-hashed paths; file names never use raw session IDs.
package kv

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LatentLink/quay/engine"
)

// DefaultRetention is the default number of checkpoints retained per session.
const DefaultRetention = 8

const quarantineMarker = ".quarantine"

var (
	// ErrNotFound reports a missing checkpoint or handle.
	ErrNotFound = errors.New("kv: checkpoint not found")
	// ErrQuarantined reports access to a quarantined session's checkpoints.
	ErrQuarantined = errors.New("kv: session KV state is quarantined")
	// ErrHandleMismatch reports a KV handle owned by another session or unknown.
	ErrHandleMismatch = errors.New("kv: KV handle is not owned by this session")
	// ErrCheckpointTooLarge reports a single checkpoint exceeding the byte cap.
	ErrCheckpointTooLarge = errors.New("kv: checkpoint exceeds configured byte limit")
)

// Checkpoint is one opaque session-local KV snapshot.
type Checkpoint struct {
	ID          string
	Data        []byte
	CreatedAt   time.Time
	Quarantined bool
}

// SessionSnapshot captures KV handles, checkpoints, and quarantine state for
// rollback/export.
type SessionSnapshot struct {
	Handles        []engine.KVHandle
	Checkpoints    []Checkpoint
	Quarantined    bool
	NextHandle     uint64
	NextCheckpoint uint64
}

type fileRecord struct {
	SessionID   string    `json:"session_id"`
	ID          string    `json:"id"`
	Data        []byte    `json:"data"`
	CreatedAt   time.Time `json:"created_at"`
	Quarantined bool      `json:"quarantined"`
}

// Store is a session-scoped KV handle/checkpoint store.
type Store struct {
	mu             sync.Mutex
	now            func() time.Time
	dir            string
	retention      int
	maxBytes       int
	handles        map[engine.SessionID]map[engine.KVHandle]struct{}
	nextHandle     map[engine.SessionID]uint64
	checkpoints    map[engine.SessionID][]Checkpoint
	nextCheckpoint map[engine.SessionID]uint64
	quarantined    map[engine.SessionID]bool
}

// NewStore constructs a KV store. dir may be empty for in-memory operation;
// non-empty dir enables checkpoint persistence and reconstruction.
func NewStore(dir string, retention int, now func() time.Time) (*Store, error) {
	if retention < 0 {
		return nil, fmt.Errorf("kv: retention must be non-negative")
	}
	if retention == 0 {
		retention = DefaultRetention
	}
	if now == nil {
		now = time.Now
	}
	store := &Store{
		now:            func() time.Time { return now().UTC() },
		dir:            dir,
		retention:      retention,
		handles:        make(map[engine.SessionID]map[engine.KVHandle]struct{}),
		nextHandle:     make(map[engine.SessionID]uint64),
		checkpoints:    make(map[engine.SessionID][]Checkpoint),
		nextCheckpoint: make(map[engine.SessionID]uint64),
		quarantined:    make(map[engine.SessionID]bool),
	}
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("kv: create checkpoint directory: %w", err)
		}
		if err := store.loadLocked(); err != nil {
			return nil, err
		}
	}
	return store, nil
}

// SetMaxBytes sets the per-session retained checkpoint byte cap (zero means no
// byte cap beyond retention count). It is configurable local policy.
func (s *Store) SetMaxBytes(maxBytes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maxBytes = maxBytes
}

func (s *Store) loadLocked() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("kv: read checkpoint directory: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(s.dir, entry.Name())
		markerPath := filepath.Join(dir, quarantineMarker)
		if rawMarker, err := os.ReadFile(markerPath); err == nil {
			sessionID := engine.SessionID(strings.TrimSpace(string(rawMarker)))
			if sessionID == "" || shortHash(sessionID) != entry.Name() {
				return fmt.Errorf("kv: quarantine marker belongs to a different session directory")
			}
			s.quarantined[sessionID] = true
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("kv: read quarantine marker: %w", err)
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("kv: read session checkpoint directory: %w", err)
		}
		for _, file := range files {
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, file.Name()))
			if err != nil {
				return fmt.Errorf("kv: read checkpoint: %w", err)
			}
			var record fileRecord
			if err := json.Unmarshal(raw, &record); err != nil {
				return fmt.Errorf("kv: decode checkpoint %q: %w", file.Name(), err)
			}
			if record.SessionID == "" || !validCheckpointID(record.ID) {
				return fmt.Errorf("kv: invalid checkpoint record %q", file.Name())
			}
			sessionID := engine.SessionID(record.SessionID)
			if shortHash(sessionID) != entry.Name() {
				return fmt.Errorf("kv: checkpoint %q belongs to a different session directory", file.Name())
			}
			if file.Name() != record.ID+".json" {
				return fmt.Errorf("kv: checkpoint file %q does not match record id %q", file.Name(), record.ID)
			}
			checkpoint := Checkpoint{
				ID:          record.ID,
				Data:        record.Data,
				CreatedAt:   record.CreatedAt,
				Quarantined: record.Quarantined,
			}
			s.checkpoints[sessionID] = append(s.checkpoints[sessionID], checkpoint)
			if record.Quarantined {
				s.quarantined[sessionID] = true
			}
			if n, ok := checkpointNumber(record.ID); ok && n >= s.nextCheckpoint[sessionID] {
				s.nextCheckpoint[sessionID] = n
			}
		}
	}
	for sessionID := range s.checkpoints {
		slices.SortFunc(s.checkpoints[sessionID], compareCheckpoints)
	}
	return nil
}

func checkpointNumber(id string) (uint64, bool) {
	value, ok := strings.CutPrefix(id, "cp-")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// NewHandle creates a new session-local opaque KV handle.
func (s *Store) NewHandle(sessionID engine.SessionID) (engine.KVHandle, error) {
	if sessionID == "" {
		return "", errors.New("kv: session id must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.quarantined[sessionID] {
		return "", ErrQuarantined
	}
	s.nextHandle[sessionID]++
	handle := engine.KVHandle(fmt.Sprintf("kv-%s-%d", shortHash(sessionID), s.nextHandle[sessionID]))
	if s.handles[sessionID] == nil {
		s.handles[sessionID] = make(map[engine.KVHandle]struct{})
	}
	s.handles[sessionID][handle] = struct{}{}
	return handle, nil
}

// ValidateHandle checks that a non-empty KV handle belongs to the session.
func (s *Store) ValidateHandle(sessionID engine.SessionID, handle engine.KVHandle) error {
	if handle == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.quarantined[sessionID] {
		return ErrQuarantined
	}
	if _, ok := s.handles[sessionID][handle]; !ok {
		return ErrHandleMismatch
	}
	return nil
}

// IsQuarantined reports whether a session's KV state is quarantined.
func (s *Store) IsQuarantined(sessionID engine.SessionID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quarantined[sessionID]
}

// SaveCheckpoint stores an opaque checkpoint and enforces retention.
func (s *Store) SaveCheckpoint(sessionID engine.SessionID, data []byte) (Checkpoint, error) {
	if sessionID == "" {
		return Checkpoint{}, errors.New("kv: session id must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.quarantined[sessionID] {
		return Checkpoint{}, ErrQuarantined
	}
	if s.maxBytes > 0 && len(data) > s.maxBytes {
		return Checkpoint{}, ErrCheckpointTooLarge
	}
	next := s.nextCheckpoint[sessionID] + 1
	id := fmt.Sprintf("cp-%d", next)
	checkpoint := Checkpoint{ID: id, Data: slices.Clone(data), CreatedAt: s.now()}
	if err := s.writeFileLocked(sessionID, checkpoint); err != nil {
		return Checkpoint{}, err
	}
	s.nextCheckpoint[sessionID] = next
	s.checkpoints[sessionID] = append(s.checkpoints[sessionID], checkpoint)
	slices.SortFunc(s.checkpoints[sessionID], compareCheckpoints)
	for len(s.checkpoints[sessionID]) > s.retention {
		oldest := s.checkpoints[sessionID][0]
		if err := s.removeFileLocked(sessionID, oldest.ID); err != nil {
			return Checkpoint{}, err
		}
		s.checkpoints[sessionID] = s.checkpoints[sessionID][1:]
	}
	if s.maxBytes > 0 {
		for checkpointBytes(s.checkpoints[sessionID]) > s.maxBytes && len(s.checkpoints[sessionID]) > 1 {
			oldest := s.checkpoints[sessionID][0]
			if err := s.removeFileLocked(sessionID, oldest.ID); err != nil {
				return Checkpoint{}, err
			}
			s.checkpoints[sessionID] = s.checkpoints[sessionID][1:]
		}
	}
	return cloneCheckpoint(checkpoint), nil
}

// LoadCheckpoint returns a checkpoint unless the session/checkpoint is
// quarantined.
func (s *Store) LoadCheckpoint(sessionID engine.SessionID, id string) (Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.quarantined[sessionID] {
		return Checkpoint{}, ErrQuarantined
	}
	for _, checkpoint := range s.checkpoints[sessionID] {
		if checkpoint.ID != id {
			continue
		}
		if checkpoint.Quarantined {
			return Checkpoint{}, ErrQuarantined
		}
		return cloneCheckpoint(checkpoint), nil
	}
	return Checkpoint{}, ErrNotFound
}

// ListCheckpoints returns checkpoints in deterministic creation order. Data is
// withheld for quarantined sessions/checkpoints; use Snapshot for rollback.
func (s *Store) ListCheckpoints(sessionID engine.SessionID) []Checkpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]Checkpoint, len(s.checkpoints[sessionID]))
	sessionQuarantined := s.quarantined[sessionID]
	for i, checkpoint := range s.checkpoints[sessionID] {
		clone := cloneCheckpoint(checkpoint)
		if sessionQuarantined || clone.Quarantined {
			clone.Data = nil
		}
		result[i] = clone
	}
	slices.SortFunc(result, compareCheckpoints)
	return result
}

// Quarantine marks a session's checkpoints quarantined and blocks future saves.
// A session-level marker is persisted independently of checkpoint records so
// quarantine survives reload even when no checkpoints exist.
func (s *Store) Quarantine(sessionID engine.SessionID) error {
	if sessionID == "" {
		return errors.New("kv: session id must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quarantined[sessionID] = true
	if err := s.writeQuarantineMarkerLocked(sessionID); err != nil {
		return err
	}
	for i := range s.checkpoints[sessionID] {
		s.checkpoints[sessionID][i].Quarantined = true
		if err := s.writeFileLocked(sessionID, s.checkpoints[sessionID][i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) writeQuarantineMarkerLocked(sessionID engine.SessionID) error {
	if s.dir == "" {
		return nil
	}
	dir := s.sessionDir(sessionID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("kv: create session checkpoint directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, quarantineMarker), []byte(sessionID), 0o600); err != nil {
		return fmt.Errorf("kv: write quarantine marker: %w", err)
	}
	return nil
}

// Release clears a session's local data-quarantine marker/checkpoint flags
// while preserving handles and checkpoints. Destructive removal still requires
// Wipe.
func (s *Store) Release(sessionID engine.SessionID) error {
	if sessionID == "" {
		return errors.New("kv: session id must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.quarantined, sessionID)
	for i := range s.checkpoints[sessionID] {
		if !s.checkpoints[sessionID][i].Quarantined {
			continue
		}
		s.checkpoints[sessionID][i].Quarantined = false
		if err := s.writeFileLocked(sessionID, s.checkpoints[sessionID][i]); err != nil {
			return err
		}
	}
	if s.dir != "" {
		marker := filepath.Join(s.sessionDir(sessionID), quarantineMarker)
		if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("kv: remove quarantine marker: %w", err)
		}
	}
	return nil
}

// Wipe deletes all handles and checkpoints for a session and clears quarantine.
func (s *Store) Wipe(sessionID engine.SessionID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.handles, sessionID)
	delete(s.nextHandle, sessionID)
	delete(s.checkpoints, sessionID)
	delete(s.nextCheckpoint, sessionID)
	delete(s.quarantined, sessionID)
	if s.dir == "" {
		return nil
	}
	if err := os.RemoveAll(s.sessionDir(sessionID)); err != nil {
		return fmt.Errorf("kv: wipe session checkpoint directory: %w", err)
	}
	return nil
}

// Snapshot captures handles/checkpoints for rollback/export.
func (s *Store) Snapshot(sessionID engine.SessionID) SessionSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := SessionSnapshot{
		Quarantined:    s.quarantined[sessionID],
		NextHandle:     s.nextHandle[sessionID],
		NextCheckpoint: s.nextCheckpoint[sessionID],
	}
	for handle := range s.handles[sessionID] {
		snapshot.Handles = append(snapshot.Handles, handle)
	}
	slices.Sort(snapshot.Handles)
	for _, checkpoint := range s.checkpoints[sessionID] {
		snapshot.Checkpoints = append(snapshot.Checkpoints, cloneCheckpoint(checkpoint))
	}
	slices.SortFunc(snapshot.Checkpoints, compareCheckpoints)
	return snapshot
}

// Restore replaces session KV state from a snapshot and rewrites persisted
// checkpoint files.
func (s *Store) Restore(sessionID engine.SessionID, snapshot SessionSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	handles := make(map[engine.KVHandle]struct{}, len(snapshot.Handles))
	for _, handle := range snapshot.Handles {
		handles[handle] = struct{}{}
	}
	checkpoints := make([]Checkpoint, len(snapshot.Checkpoints))
	for i, checkpoint := range snapshot.Checkpoints {
		if !validCheckpointID(checkpoint.ID) {
			return fmt.Errorf("kv: invalid checkpoint id %q", checkpoint.ID)
		}
		checkpoints[i] = cloneCheckpoint(checkpoint)
	}
	if s.dir != "" {
		if err := os.RemoveAll(s.sessionDir(sessionID)); err != nil {
			return fmt.Errorf("kv: reset session checkpoint directory: %w", err)
		}
		for _, checkpoint := range checkpoints {
			if err := s.writeFileLocked(sessionID, checkpoint); err != nil {
				return err
			}
		}
		if snapshot.Quarantined {
			if err := s.writeQuarantineMarkerLocked(sessionID); err != nil {
				return err
			}
		}
	}
	s.handles[sessionID] = handles
	s.checkpoints[sessionID] = checkpoints
	s.nextHandle[sessionID] = snapshot.NextHandle
	s.nextCheckpoint[sessionID] = snapshot.NextCheckpoint
	if snapshot.Quarantined {
		s.quarantined[sessionID] = true
	} else {
		delete(s.quarantined, sessionID)
	}
	return nil
}

func checkpointBytes(checkpoints []Checkpoint) int {
	total := 0
	for _, checkpoint := range checkpoints {
		total += len(checkpoint.Data)
	}
	return total
}

func (s *Store) writeFileLocked(sessionID engine.SessionID, checkpoint Checkpoint) error {
	if !validCheckpointID(checkpoint.ID) {
		return fmt.Errorf("kv: invalid checkpoint id %q", checkpoint.ID)
	}
	if s.dir == "" {
		return nil
	}
	dir := s.sessionDir(sessionID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("kv: create session checkpoint directory: %w", err)
	}
	record := fileRecord{
		SessionID:   string(sessionID),
		ID:          checkpoint.ID,
		Data:        checkpoint.Data,
		CreatedAt:   checkpoint.CreatedAt,
		Quarantined: checkpoint.Quarantined,
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("kv: encode checkpoint: %w", err)
	}
	path := filepath.Join(dir, checkpoint.ID+".json")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		return fmt.Errorf("kv: write checkpoint: %w", err)
	}
	return nil
}

func (s *Store) removeFileLocked(sessionID engine.SessionID, id string) error {
	if !validCheckpointID(id) {
		return fmt.Errorf("kv: invalid checkpoint id %q", id)
	}
	if s.dir == "" {
		return nil
	}
	err := os.Remove(filepath.Join(s.sessionDir(sessionID), id+".json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("kv: remove checkpoint: %w", err)
	}
	return nil
}

func (s *Store) sessionDir(sessionID engine.SessionID) string {
	return filepath.Join(s.dir, shortHash(sessionID))
}

func validCheckpointID(id string) bool {
	_, ok := checkpointNumber(id)
	return ok
}

func compareCheckpoints(a, b Checkpoint) int {
	an, aok := checkpointNumber(a.ID)
	bn, bok := checkpointNumber(b.ID)
	if aok && bok && an != bn {
		return cmp.Compare(an, bn)
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Compare(b.CreatedAt)
	}
	return cmp.Compare(a.ID, b.ID)
}

func shortHash(sessionID engine.SessionID) string {
	digest := sha256.Sum256([]byte(sessionID))
	return hex.EncodeToString(digest[:16])
}

func cloneCheckpoint(checkpoint Checkpoint) Checkpoint {
	checkpoint.Data = slices.Clone(checkpoint.Data)
	return checkpoint
}

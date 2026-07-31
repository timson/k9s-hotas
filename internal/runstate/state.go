package runstate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const Version = 1

const StatePathEnv = "K9S_HOTAS_STATE"

const requestsDirectory = "requests"

type Snapshot struct {
	Version            int       `json:"version"`
	PID                int       `json:"pid"`
	MutationsEnabled   bool      `json:"mutationsEnabled"`
	Mode               string    `json:"mode"`
	PendingReplicas    *int      `json:"pendingReplicas,omitempty"`
	AllowScaleToZero   bool      `json:"allowScaleToZero"`
	ScaleProfile       string    `json:"scaleProfile,omitempty"`
	ScaleMin           int       `json:"scaleMin,omitempty"`
	ScaleMax           int       `json:"scaleMax,omitempty"`
	ScaleSource        string    `json:"scaleSource,omitempty"`
	ScaleRequiresAdmin bool      `json:"scaleRequiresAdmin,omitempty"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

type Store struct {
	mu       sync.Mutex
	dir      string
	path     string
	snapshot Snapshot
}

func New(snapshot Snapshot) (*Store, error) {
	dir, err := os.MkdirTemp("", "k9s-hotas-")
	if err != nil {
		return nil, fmt.Errorf("create runtime state directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.Remove(dir)
		return nil, fmt.Errorf("secure runtime state directory: %w", err)
	}
	if err := os.Mkdir(filepath.Join(dir, requestsDirectory), 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("create runtime request directory: %w", err)
	}
	store := &Store{
		dir:      dir,
		path:     filepath.Join(dir, "state.json"),
		snapshot: snapshot,
	}
	store.snapshot.Version = Version
	store.snapshot.PID = os.Getpid()
	if err := store.writeLocked(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return store, nil
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) Update(update func(*Snapshot)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	update(&s.snapshot)
	return s.writeLocked()
}

func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return nil
	}
	err := os.RemoveAll(s.dir)
	s.dir = ""
	s.path = ""
	return err
}

func Read(path string) (Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("read HOTAS runtime state: %w", err)
	}
	var snapshot Snapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return Snapshot{}, fmt.Errorf("decode HOTAS runtime state: %w", err)
	}
	if snapshot.Version != Version {
		return Snapshot{}, fmt.Errorf("unsupported HOTAS runtime state version %d", snapshot.Version)
	}
	return snapshot, nil
}

func (s *Store) writeLocked() error {
	s.snapshot.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(s.snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("encode runtime state: %w", err)
	}
	data = append(data, '\n')
	temp, err := os.CreateTemp(s.dir, ".state-*.json")
	if err != nil {
		return fmt.Errorf("create temporary runtime state: %w", err)
	}
	tempPath := temp.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, s.path); err != nil {
		return fmt.Errorf("replace runtime state: %w", err)
	}
	return nil
}

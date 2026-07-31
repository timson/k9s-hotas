package runstate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type RequestKind string

const (
	RequestScale           RequestKind = "scale"
	RequestRestartWorkload RequestKind = "restart-workload"
	RequestRestartPod      RequestKind = "restart-pod"
	RequestDelete          RequestKind = "delete"
)

type Request struct {
	Version   int             `json:"version"`
	Kind      RequestKind     `json:"kind"`
	CreatedAt time.Time       `json:"createdAt"`
	Target    *ResourceTarget `json:"target,omitempty"`
}

type ResourceTarget struct {
	Group      string `json:"group,omitempty"`
	Version    string `json:"version,omitempty"`
	Resource   string `json:"resource,omitempty"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name,omitempty"`
	Context    string `json:"context,omitempty"`
	Kubeconfig string `json:"kubeconfig,omitempty"`
}

func SubmitRequestFor(statePath string, kind RequestKind, target *ResourceTarget) error {
	if !kind.Valid() {
		return fmt.Errorf("unsupported native k9s request %q", kind)
	}
	state, err := Read(statePath)
	if err != nil {
		return err
	}
	if !state.MutationsEnabled {
		return errors.New("mutations are disabled for this k9s-hotas session")
	}

	request := Request{Version: Version, Kind: kind, CreatedAt: time.Now().UTC(), Target: target}
	data, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("encode native k9s request: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Join(filepath.Dir(statePath), requestsDirectory)
	temporary, err := os.CreateTemp(dir, ".pending-*.json")
	if err != nil {
		return fmt.Errorf("create native k9s request: %w", err)
	}
	temporaryPath := temporary.Name()
	defer func() { _ = os.Remove(temporaryPath) }()
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	name := strings.TrimPrefix(filepath.Base(temporaryPath), ".pending-")
	if err := os.Rename(temporaryPath, filepath.Join(dir, "request-"+name)); err != nil {
		return fmt.Errorf("publish native k9s request: %w", err)
	}
	return nil
}

func (s *Store) DrainRequests() ([]Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return nil, errors.New("runtime state store is closed")
	}
	dir := filepath.Join(s.dir, requestsDirectory)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read native k9s requests: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	requests := make([]Request, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "request-") || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, readErr := os.ReadFile(path)
		removeErr := os.Remove(path)
		if readErr != nil {
			return requests, fmt.Errorf("read native k9s request: %w", readErr)
		}
		if removeErr != nil {
			return requests, fmt.Errorf("consume native k9s request: %w", removeErr)
		}
		var request Request
		if err := json.Unmarshal(data, &request); err != nil {
			return requests, fmt.Errorf("decode native k9s request: %w", err)
		}
		if request.Version != Version {
			return requests, fmt.Errorf("unsupported native k9s request version %d", request.Version)
		}
		if !request.Kind.Valid() {
			return requests, fmt.Errorf("unsupported native k9s request %q", request.Kind)
		}
		requests = append(requests, request)
	}
	return requests, nil
}

func (k RequestKind) Valid() bool {
	switch k {
	case RequestScale, RequestRestartWorkload, RequestRestartPod, RequestDelete:
		return true
	default:
		return false
	}
}

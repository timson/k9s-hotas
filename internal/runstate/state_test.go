package runstate

import (
	"os"
	"testing"
)

func TestStoreRoundTripAndCleanup(t *testing.T) {
	store, err := New(Snapshot{Mode: "safe"})
	if err != nil {
		t.Fatal(err)
	}
	path := store.Path()
	replicas := 5
	if err := store.Update(func(snapshot *Snapshot) {
		snapshot.Mode = "operate"
		snapshot.PendingReplicas = &replicas
	}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Mode != "operate" || snapshot.PendingReplicas == nil || *snapshot.PendingReplicas != 5 {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("state still exists: %v", err)
	}
}

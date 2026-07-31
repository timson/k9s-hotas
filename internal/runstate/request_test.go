package runstate

import "testing"

func TestSubmitAndDrainRequests(t *testing.T) {
	store, err := New(Snapshot{MutationsEnabled: true, Mode: "operate"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	target := &ResourceTarget{
		Group: "apps", Version: "v1", Resource: "deployments",
		Namespace: "default", Name: "api", Context: "kind-test",
	}
	if err := SubmitRequestFor(store.Path(), RequestScale, target); err != nil {
		t.Fatal(err)
	}
	if err := SubmitRequestFor(store.Path(), RequestRestartWorkload, nil); err != nil {
		t.Fatal(err)
	}
	requests, err := store.DrainRequests()
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %#v", requests)
	}
	seen := map[RequestKind]bool{}
	for _, request := range requests {
		seen[request.Kind] = true
	}
	if !seen[RequestScale] || !seen[RequestRestartWorkload] {
		t.Fatalf("requests = %#v", requests)
	}
	for _, request := range requests {
		if request.Kind == RequestScale && (request.Target == nil || request.Target.Name != "api") {
			t.Fatalf("scale target = %#v", request.Target)
		}
	}
	requests, err = store.DrainRequests()
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 0 {
		t.Fatalf("requests were not consumed: %#v", requests)
	}
}

func TestSubmitRequestRequiresMutationSession(t *testing.T) {
	store, err := New(Snapshot{MutationsEnabled: false, Mode: "safe"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := SubmitRequestFor(store.Path(), RequestDelete, nil); err == nil {
		t.Fatal("expected disabled mutation session to reject request")
	}
}

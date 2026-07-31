package safety

import "testing"

func TestGateStartsSafe(t *testing.T) {
	gate := NewGate(true)
	if gate.Mode() != ModeSafe {
		t.Fatalf("mode = %s", gate.Mode())
	}
	if decision := gate.Decide("resource.scale"); !decision.Denied {
		t.Fatal("scale should be denied in SAFE mode")
	}
}

func TestGateMutationModes(t *testing.T) {
	gate := NewGate(true)
	if decision := gate.Decide("mode.operate"); !decision.ModeChanged || decision.Mode != ModeOperate {
		t.Fatalf("operate decision = %#v", decision)
	}
	if decision := gate.Decide("resource.restart"); !decision.Forward {
		t.Fatalf("restart decision = %#v", decision)
	}
	if decision := gate.Decide("resource.delete"); !decision.Denied {
		t.Fatal("delete should require ADMIN")
	}
	gate.Decide("mode.admin")
	if decision := gate.Decide("resource.delete"); !decision.Forward {
		t.Fatalf("delete decision = %#v", decision)
	}
}

func TestGateCannotArmWhenMutationsDisabled(t *testing.T) {
	gate := NewGate(false)
	if decision := gate.Decide("mode.admin"); !decision.Denied || gate.Mode() != ModeSafe {
		t.Fatalf("admin decision = %#v, mode = %s", decision, gate.Mode())
	}
}

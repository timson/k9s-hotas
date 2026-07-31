package scale

import (
	"testing"

	"github.com/timson/k9s-hotas/internal/controller"
)

func TestProfileControllerMapsRangesAndSwitchesLive(t *testing.T) {
	profiles := []Profile{
		{Name: "10", Min: 1, Max: 10},
		{Name: "100", Min: 1, Max: 100},
		{Name: "1000", Min: 1, Max: 1000, RequireAdmin: true},
	}
	profileController, err := NewProfileController(2, -32768, 32767, false, 0, Bounds{Min: 1, Max: 10}, profiles, AutoProfile)
	if err != nil {
		t.Fatal(err)
	}
	if target, changed := profileController.Handle(controller.Event{Kind: controller.EventAxis, Index: 2, Value: 32767}); !changed || target != 10 {
		t.Fatalf("auto maximum = %d, %v", target, changed)
	}
	state, err := profileController.ApplyAction("scale.profile.1000")
	if err != nil {
		t.Fatal(err)
	}
	if state.Target != 1000 || state.Name != "1000" || !state.RequireAdmin {
		t.Fatalf("profile state = %#v", state)
	}
	if state.Label() != "SCALE 1-1000[ADMIN] =1000" {
		t.Fatalf("profile label = %q", state.Label())
	}
	state, err = profileController.ApplyAction("scale.profile.next")
	if err != nil {
		t.Fatal(err)
	}
	if state.Name != "1000" || state.Target != 1000 {
		t.Fatalf("cycled state = %#v", state)
	}
	state, err = profileController.ApplyAction("scale.profile.previous")
	if err != nil {
		t.Fatal(err)
	}
	if state.Name != "100" || state.Target != 100 {
		t.Fatalf("previous state = %#v", state)
	}
}

func TestProfileControllerUsesHPABoundsInAuto(t *testing.T) {
	profileController := newProfileControllerForTest(t, false, 0)
	profileController.Handle(controller.Event{Kind: controller.EventAxis, Index: 2, Value: 0})
	if _, _, err := profileController.SetAutoBounds(Bounds{Min: 3, Max: 23, Source: SourceHPA}); err != nil {
		t.Fatal(err)
	}
	state := profileController.State()
	if state.Target != 13 || state.Bounds.Source != SourceHPA {
		t.Fatalf("HPA state = %#v", state)
	}
	if state.Label() != "SCALE AUTO:HPA 3-23 =13" {
		t.Fatalf("HPA label = %q", state.Label())
	}
}

func TestProfileControllerHysteresisAndInvert(t *testing.T) {
	profileController := newProfileControllerForTest(t, true, 0.05)
	if target, _ := profileController.Handle(controller.Event{Kind: controller.EventAxis, Index: 2, Value: -32768}); target != 10 {
		t.Fatalf("inverted minimum = %d", target)
	}
	if target, changed := profileController.Handle(controller.Event{Kind: controller.EventAxis, Index: 2, Value: -30000}); changed || target != 10 {
		t.Fatalf("inside hysteresis = %d, %v", target, changed)
	}
}

func TestProfileControllerRejectsUnknownProfile(t *testing.T) {
	profileController := newProfileControllerForTest(t, false, 0)
	if _, err := profileController.ApplyAction("scale.profile.missing"); err == nil {
		t.Fatal("expected unknown profile error")
	}
}

func newProfileControllerForTest(t *testing.T, invert bool, hysteresis float64) *ProfileController {
	t.Helper()
	profileController, err := NewProfileController(
		2, -32768, 32767, invert, hysteresis,
		Bounds{Min: 1, Max: 10},
		[]Profile{{Name: "10", Min: 1, Max: 10}, {Name: "100", Min: 1, Max: 100}},
		AutoProfile,
	)
	if err != nil {
		t.Fatal(err)
	}
	return profileController
}

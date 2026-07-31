package mapping

import (
	"testing"
	"time"

	"github.com/timson/k9s-hotas/internal/config"
	"github.com/timson/k9s-hotas/internal/controller"
)

func TestMapperButtonIsEdgeTriggered(t *testing.T) {
	mapper := newTestMapper(t, map[string]config.Binding{
		"button.3": {Action: "item.open"},
	})
	now := time.Unix(100, 0)
	down := controller.Event{Kind: controller.EventButton, Index: 3, Value: 1, At: now}
	if actions := mapper.Handle(down); !equalActions(actions, []string{"item.open"}) {
		t.Fatalf("first down actions = %v", actions)
	}
	if actions := mapper.Handle(down); len(actions) != 0 {
		t.Fatalf("duplicate down actions = %v, want none", actions)
	}
	mapper.Handle(controller.Event{Kind: controller.EventButton, Index: 3, Value: 0, At: now})
	if actions := mapper.Handle(down); !equalActions(actions, []string{"item.open"}) {
		t.Fatalf("down after release actions = %v", actions)
	}
}

func TestMapperHatPressReleaseAndRepeat(t *testing.T) {
	mapper := newTestMapper(t, map[string]config.Binding{
		"hat.0.up": {Action: "nav.up", Repeat: true},
	})
	now := time.Unix(100, 0)
	press := controller.Event{Kind: controller.EventHat, Index: 0, Value: controller.HatUp, At: now}
	if actions := mapper.Handle(press); !equalActions(actions, []string{"nav.up"}) {
		t.Fatalf("press actions = %v", actions)
	}
	if actions := mapper.Tick(now.Add(349 * time.Millisecond)); len(actions) != 0 {
		t.Fatalf("early repeat actions = %v", actions)
	}
	if actions := mapper.Tick(now.Add(350 * time.Millisecond)); !equalActions(actions, []string{"nav.up"}) {
		t.Fatalf("repeat actions = %v", actions)
	}
	mapper.Handle(controller.Event{Kind: controller.EventHat, Index: 0, Value: controller.HatCentered, At: now.Add(time.Second)})
	if actions := mapper.Tick(now.Add(2 * time.Second)); len(actions) != 0 {
		t.Fatalf("actions after release = %v", actions)
	}
}

func TestMapperHoldAction(t *testing.T) {
	mapper := newTestMapper(t, map[string]config.Binding{
		"button.1": {Action: "resource.delete", HoldMS: 1500},
	})
	now := time.Unix(100, 0)
	if actions := mapper.Handle(controller.Event{Kind: controller.EventButton, Index: 1, Value: 1, At: now}); len(actions) != 0 {
		t.Fatalf("hold emitted immediately: %v", actions)
	}
	if actions := mapper.Tick(now.Add(1499 * time.Millisecond)); len(actions) != 0 {
		t.Fatalf("hold emitted early: %v", actions)
	}
	if actions := mapper.Tick(now.Add(1500 * time.Millisecond)); !equalActions(actions, []string{"resource.delete"}) {
		t.Fatalf("hold actions = %v", actions)
	}
	if actions := mapper.Tick(now.Add(3 * time.Second)); len(actions) != 0 {
		t.Fatalf("hold fired more than once: %v", actions)
	}
}

func TestMapperHoldIsCancelledOnRelease(t *testing.T) {
	mapper := newTestMapper(t, map[string]config.Binding{
		"button.1": {Action: "resource.delete", HoldMS: 1500},
	})
	now := time.Unix(100, 0)
	mapper.Handle(controller.Event{Kind: controller.EventButton, Index: 1, Value: 1, At: now})
	mapper.Handle(controller.Event{Kind: controller.EventButton, Index: 1, Value: 0, At: now.Add(time.Second)})
	if actions := mapper.Tick(now.Add(2 * time.Second)); len(actions) != 0 {
		t.Fatalf("released hold emitted actions: %v", actions)
	}
}

func TestMapperRejectsUnknownAction(t *testing.T) {
	_, err := New(map[string]config.Binding{
		"button.1": {Action: "cluster.launch-missiles"},
	}, config.Default().Repeat)
	if err == nil {
		t.Fatal("expected mutating action to be rejected")
	}
}

func TestMapperRejectsUnsafeMutationBinding(t *testing.T) {
	_, err := New(map[string]config.Binding{
		"button.1": {Action: "resource.restart", Repeat: true},
	}, config.Default().Repeat)
	if err == nil {
		t.Fatal("expected repeating mutation to be rejected")
	}

	_, err = New(map[string]config.Binding{
		"button.2": {Action: "resource.delete", HoldMS: config.MinDeleteHoldMS - 1},
	}, config.Default().Repeat)
	if err == nil {
		t.Fatal("expected short delete hold to be rejected")
	}
}

func TestMapperAcceptsScaleProfileActions(t *testing.T) {
	mapper := newTestMapper(t, map[string]config.Binding{
		"button.1": {Action: "scale.profile.next"},
		"button.2": {Action: "scale.profile.1000"},
	})
	actions := mapper.Handle(controller.Event{Kind: controller.EventButton, Index: 2, Value: 1})
	if !equalActions(actions, []string{"scale.profile.1000"}) {
		t.Fatalf("profile actions = %v", actions)
	}
}

func newTestMapper(t *testing.T, bindings map[string]config.Binding) *Mapper {
	t.Helper()
	mapper, err := New(bindings, config.Default().Repeat)
	if err != nil {
		t.Fatal(err)
	}
	return mapper
}

func equalActions(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

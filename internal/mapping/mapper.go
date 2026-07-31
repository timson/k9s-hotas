package mapping

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/timson/k9s-hotas/internal/config"
	"github.com/timson/k9s-hotas/internal/controller"
)

type binding struct {
	input  Input
	action string
	repeat bool
	hold   time.Duration
}

type heldBinding struct {
	binding binding
	next    time.Time
	hold    bool
}

type Mapper struct {
	bindings       map[string]binding
	held           map[string]heldBinding
	pressed        map[string]bool
	hatValues      map[int]int
	repeatDelay    time.Duration
	repeatInterval time.Duration
}

func New(configBindings map[string]config.Binding, repeat config.Repeat) (*Mapper, error) {
	mapper := &Mapper{
		bindings:       make(map[string]binding, len(configBindings)),
		held:           make(map[string]heldBinding),
		pressed:        make(map[string]bool),
		hatValues:      make(map[int]int),
		repeatDelay:    time.Duration(repeat.DelayMS) * time.Millisecond,
		repeatInterval: time.Duration(repeat.IntervalMS) * time.Millisecond,
	}
	keys := make([]string, 0, len(configBindings))
	for key := range configBindings {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		input, err := ParseInput(key)
		if err != nil {
			return nil, err
		}
		configured := configBindings[key]
		if err := validateAction(configured.Action); err != nil {
			return nil, fmt.Errorf("binding %q: %w", key, err)
		}
		if isMutationAction(configured.Action) && configured.Repeat {
			return nil, fmt.Errorf("binding %q cannot repeat mutation action %q", key, configured.Action)
		}
		if configured.Action == "resource.delete" && configured.HoldMS < config.MinDeleteHoldMS {
			return nil, fmt.Errorf("binding %q resource.delete requires holdMs of at least %d", key, config.MinDeleteHoldMS)
		}
		canonical := input.String()
		if _, exists := mapper.bindings[canonical]; exists {
			return nil, fmt.Errorf("duplicate canonical input %q", canonical)
		}
		mapper.bindings[canonical] = binding{
			input:  input,
			action: configured.Action,
			repeat: configured.Repeat,
			hold:   time.Duration(configured.HoldMS) * time.Millisecond,
		}
	}
	return mapper, nil
}

func isMutationAction(action string) bool {
	switch action {
	case "resource.restart", "resource.scale", "resource.delete":
		return true
	default:
		return false
	}
}

func (m *Mapper) Handle(event controller.Event) []string {
	when := event.At
	if when.IsZero() {
		when = time.Now()
	}
	switch event.Kind {
	case controller.EventButton:
		input := Input{Kind: InputButton, Index: event.Index}
		if event.Value == 0 {
			delete(m.held, input.String())
			delete(m.pressed, input.String())
			return nil
		}
		if m.pressed[input.String()] {
			return nil
		}
		m.pressed[input.String()] = true
		return m.press(input, when)
	case controller.EventHat:
		previous := m.hatValues[event.Index]
		m.hatValues[event.Index] = event.Value
		actions := make([]string, 0, 2)
		for _, direction := range []Direction{DirectionUp, DirectionRight, DirectionDown, DirectionLeft} {
			bit, _ := directionBit(direction)
			input := Input{Kind: InputHat, Index: event.Index, Direction: direction}
			wasPressed := previous&bit != 0
			isPressed := event.Value&bit != 0
			switch {
			case !wasPressed && isPressed:
				actions = append(actions, m.press(input, when)...)
			case wasPressed && !isPressed:
				delete(m.held, input.String())
			}
		}
		return actions
	default:
		return nil
	}
}

func (m *Mapper) Tick(now time.Time) []string {
	actions := make([]string, 0, len(m.held))
	for key, held := range m.held {
		if now.Before(held.next) {
			continue
		}
		actions = append(actions, held.binding.action)
		if held.hold {
			delete(m.held, key)
			continue
		}
		held.next = now.Add(m.repeatInterval)
		m.held[key] = held
	}
	sort.Strings(actions)
	return actions
}

func (m *Mapper) press(input Input, when time.Time) []string {
	configured, ok := m.bindings[input.String()]
	if !ok {
		return nil
	}
	if _, alreadyHeld := m.held[input.String()]; alreadyHeld {
		return nil
	}
	if configured.hold > 0 {
		m.held[input.String()] = heldBinding{
			binding: configured,
			next:    when.Add(configured.hold),
			hold:    true,
		}
		return nil
	}
	if configured.repeat {
		m.held[input.String()] = heldBinding{binding: configured, next: when.Add(m.repeatDelay)}
	}
	return []string{configured.action}
}

func validateAction(action string) error {
	switch action {
	case "nav.up", "nav.down", "nav.left", "nav.right",
		"page.up", "page.down", "item.open", "item.mark", "view.back",
		"resource.next", "resource.previous",
		"mode.safe", "mode.operate", "mode.admin",
		"resource.restart", "resource.scale", "resource.delete":
		return nil
	}
	if strings.HasPrefix(action, "scale.profile.") && len(strings.TrimPrefix(action, "scale.profile.")) > 0 {
		return nil
	}
	if strings.HasPrefix(action, "view.") && len(strings.TrimPrefix(action, "view.")) > 0 {
		return nil
	}
	return fmt.Errorf("unsupported read-only action %q", action)
}

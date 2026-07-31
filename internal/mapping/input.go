package mapping

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/timson/k9s-hotas/internal/controller"
)

type InputKind string

const (
	InputButton InputKind = "button"
	InputHat    InputKind = "hat"
)

type Direction string

const (
	DirectionUp    Direction = "up"
	DirectionRight Direction = "right"
	DirectionDown  Direction = "down"
	DirectionLeft  Direction = "left"
)

type Input struct {
	Kind      InputKind
	Index     int
	Direction Direction
}

func ParseInput(value string) (Input, error) {
	parts := strings.Split(value, ".")
	if len(parts) < 2 {
		return Input{}, fmt.Errorf("invalid input %q; expected button.N or hat.N.DIRECTION", value)
	}
	index, err := strconv.Atoi(parts[1])
	if err != nil || index < 0 {
		return Input{}, fmt.Errorf("invalid input index in %q", value)
	}
	switch InputKind(parts[0]) {
	case InputButton:
		if len(parts) != 2 {
			return Input{}, fmt.Errorf("invalid button input %q; expected button.N", value)
		}
		return Input{Kind: InputButton, Index: index}, nil
	case InputHat:
		if len(parts) != 3 {
			return Input{}, fmt.Errorf("invalid hat input %q; expected hat.N.DIRECTION", value)
		}
		direction := Direction(parts[2])
		if _, ok := directionBit(direction); !ok {
			return Input{}, fmt.Errorf("invalid hat direction %q", parts[2])
		}
		return Input{Kind: InputHat, Index: index, Direction: direction}, nil
	default:
		return Input{}, fmt.Errorf("unsupported input type %q", parts[0])
	}
}

func (i Input) String() string {
	if i.Kind == InputHat {
		return fmt.Sprintf("hat.%d.%s", i.Index, i.Direction)
	}
	return fmt.Sprintf("button.%d", i.Index)
}

func PressedInputs(event controller.Event, previousHat int) []Input {
	switch event.Kind {
	case controller.EventButton:
		if event.Value == 0 {
			return nil
		}
		return []Input{{Kind: InputButton, Index: event.Index}}
	case controller.EventHat:
		inputs := make([]Input, 0, 2)
		for _, direction := range []Direction{DirectionUp, DirectionRight, DirectionDown, DirectionLeft} {
			bit, _ := directionBit(direction)
			if event.Value&bit != 0 && previousHat&bit == 0 {
				inputs = append(inputs, Input{Kind: InputHat, Index: event.Index, Direction: direction})
			}
		}
		return inputs
	default:
		return nil
	}
}

func directionBit(direction Direction) (int, bool) {
	switch direction {
	case DirectionUp:
		return controller.HatUp, true
	case DirectionRight:
		return controller.HatRight, true
	case DirectionDown:
		return controller.HatDown, true
	case DirectionLeft:
		return controller.HatLeft, true
	default:
		return 0, false
	}
}

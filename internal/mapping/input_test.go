package mapping

import (
	"testing"

	"github.com/timson/k9s-hotas/internal/controller"
)

func TestParseInput(t *testing.T) {
	tests := map[string]Input{
		"button.12": {Kind: InputButton, Index: 12},
		"hat.1.up":  {Kind: InputHat, Index: 1, Direction: DirectionUp},
	}
	for value, expected := range tests {
		actual, err := ParseInput(value)
		if err != nil {
			t.Fatalf("ParseInput(%q) error = %v", value, err)
		}
		if actual != expected {
			t.Fatalf("ParseInput(%q) = %#v, want %#v", value, actual, expected)
		}
	}
}

func TestPressedInputsHandlesHatDiagonals(t *testing.T) {
	event := controller.Event{Kind: controller.EventHat, Index: 0, Value: controller.HatUp | controller.HatRight}
	inputs := PressedInputs(event, controller.HatUp)
	if len(inputs) != 1 || inputs[0].String() != "hat.0.right" {
		t.Fatalf("PressedInputs() = %#v, want hat.0.right", inputs)
	}
}

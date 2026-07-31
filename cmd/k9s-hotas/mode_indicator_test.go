package main

import (
	"testing"

	"github.com/timson/k9s-hotas/internal/safety"
)

func TestModeTitle(t *testing.T) {
	tests := map[safety.Mode]string{
		safety.ModeSafe:    "[SAFE] K9s HOTAS | SCALE AUTO:FALLBACK 1-10",
		safety.ModeOperate: "[OPERATE] K9s HOTAS | SCALE AUTO:FALLBACK 1-10",
		safety.ModeAdmin:   "[ADMIN] K9s HOTAS | SCALE AUTO:FALLBACK 1-10",
		"unexpected":       "[UNKNOWN] K9s HOTAS | SCALE AUTO:FALLBACK 1-10",
	}
	for mode, expected := range tests {
		if actual := modeTitle(mode, "SCALE AUTO:FALLBACK 1-10"); actual != expected {
			t.Errorf("modeTitle(%q) = %q, want %q", mode, actual, expected)
		}
	}
}

func TestTerminalTitleSequence(t *testing.T) {
	const expected = "\x1b]0;[ADMIN] K9s HOTAS\x07"
	if actual := terminalTitleSequence("[ADMIN] K9s HOTAS"); actual != expected {
		t.Fatalf("terminalTitleSequence() = %q, want %q", actual, expected)
	}
}

package k9s

import (
	"bytes"
	"strings"
	"testing"
)

func TestEncoderNavigation(t *testing.T) {
	encoder, err := NewEncoder([]string{"po"})
	if err != nil {
		t.Fatal(err)
	}
	keys, err := encoder.Encode("nav.down")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(keys, []byte("\x1b[B")) {
		t.Fatalf("keys = %q", keys)
	}
}

func TestEncoderResourceRing(t *testing.T) {
	encoder, err := NewEncoder([]string{"po", "dp", "sts"})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		action string
		want   string
	}{
		{"resource.next", ":po\r"},
		{"resource.next", ":dp\r"},
		{"resource.previous", ":po\r"},
		{"resource.previous", ":sts\r"},
	}
	for _, test := range tests {
		keys, err := encoder.Encode(test.action)
		if err != nil {
			t.Fatal(err)
		}
		if string(keys) != test.want {
			t.Fatalf("Encode(%q) = %q, want %q", test.action, keys, test.want)
		}
	}
}

func TestEncoderRejectsUnsafeResource(t *testing.T) {
	if _, err := NewEncoder([]string{"po\r:quit"}); err == nil {
		t.Fatal("expected unsafe resource error")
	}
}

func TestEncoderUsesReservedPluginShortcuts(t *testing.T) {
	encoder, err := NewEncoder([]string{"po"})
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]byte{
		"resource.restart": 0x19,
		"resource.scale":   0x16,
		"resource.delete":  0x02,
	}
	for action, expected := range tests {
		keys, err := encoder.Encode(action)
		if err != nil {
			t.Fatal(err)
		}
		if len(keys) != 1 || keys[0] != expected {
			t.Fatalf("Encode(%q) = %v", action, keys)
		}
	}
}

func TestMergeEnvironmentOverridesExistingValue(t *testing.T) {
	merged := mergeEnvironment(
		[]string{"PATH=/bin", "K9S_HOTAS_STATE=stale"},
		map[string]string{"K9S_HOTAS_STATE": "/tmp/current"},
	)
	if len(merged) != 2 || merged[0] != "PATH=/bin" || merged[1] != "K9S_HOTAS_STATE=/tmp/current" {
		t.Fatalf("merged environment = %v", merged)
	}
}

func TestSessionObservesPhysicalKeyboardInput(t *testing.T) {
	var output bytes.Buffer
	session := &Session{
		writer:    &lockedWriter{writer: &output},
		userInput: make(chan []byte, 1),
	}
	go session.copyUserInput(strings.NewReader("\x1b[B\r"))
	observed := <-session.UserInput()
	if string(observed) != "\x1b[B\r" {
		t.Fatalf("observed input = %q", observed)
	}
	if output.String() != "\x1b[B\r" {
		t.Fatalf("forwarded input = %q", output.String())
	}
}

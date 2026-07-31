package k9s

import (
	"bytes"
	"testing"
	"time"

	"github.com/timson/k9s-hotas/internal/runstate"
)

func TestNativeScaleDialogReceivesThrottleInput(t *testing.T) {
	var dialogs NativeDialogs
	now := time.Unix(100, 0)
	keys, err := dialogs.Open(runstate.RequestScale, intPointerCopy(3), now)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(keys, []byte{'s', 0x15, '3'}) {
		t.Fatalf("open keys = %v", keys)
	}
	keys = dialogs.UpdateScaleTarget(12, now.Add(time.Second))
	if !bytes.Equal(keys, []byte{0x15, '1', '2'}) {
		t.Fatalf("target keys = %v", keys)
	}
}

func TestNativeScaleStopsEditingWhenFocusLeavesInput(t *testing.T) {
	var dialogs NativeDialogs
	now := time.Unix(100, 0)
	if _, err := dialogs.Open(runstate.RequestScale, intPointerCopy(3), now); err != nil {
		t.Fatal(err)
	}
	dialogs.ObserveMappedAction("nav.down")
	if keys := dialogs.UpdateScaleTarget(5, now.Add(time.Second)); len(keys) != 0 {
		t.Fatalf("throttle wrote after focus left input: %v", keys)
	}
	if !dialogs.Active() {
		t.Fatal("dialog should remain tracked until OK or Cancel is activated")
	}
	dialogs.ObserveMappedAction("item.open")
	if dialogs.Active() {
		t.Fatal("dialog should close after activating OK")
	}
}

func TestNativeRequestsUseK9sShortcuts(t *testing.T) {
	tests := []struct {
		kind runstate.RequestKind
		want []byte
	}{
		{runstate.RequestRestartWorkload, []byte{'r'}},
		{runstate.RequestRestartPod, []byte{0x04}},
		{runstate.RequestDelete, []byte{0x04}},
	}
	for _, test := range tests {
		var dialogs NativeDialogs
		got, err := dialogs.Open(test.kind, nil, time.Unix(100, 0))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, test.want) {
			t.Fatalf("Open(%q) = %v, want %v", test.kind, got, test.want)
		}
	}
}

func TestPhysicalKeyboardCanConfirmNativeScale(t *testing.T) {
	var dialogs NativeDialogs
	now := time.Unix(100, 0)
	if _, err := dialogs.Open(runstate.RequestScale, intPointerCopy(3), now); err != nil {
		t.Fatal(err)
	}
	dialogs.ObserveUserInput([]byte("\x1b[B"))
	dialogs.ObserveUserInput([]byte("\r"))
	if dialogs.Active() {
		t.Fatal("keyboard Down and Enter did not finish native scale dialog tracking")
	}
}

func TestMappedHatAndOpenConfirmNativeDelete(t *testing.T) {
	var dialogs NativeDialogs
	if _, err := dialogs.Open(runstate.RequestDelete, nil, time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	dialogs.ObserveMappedAction("nav.down")
	dialogs.ObserveMappedAction("item.open")
	if dialogs.Active() {
		t.Fatal("mapped Down and Open did not finish native delete dialog tracking")
	}
}

func TestNativeDialogExpires(t *testing.T) {
	var dialogs NativeDialogs
	now := time.Unix(100, 0)
	if _, err := dialogs.Open(runstate.RequestDelete, nil, now); err != nil {
		t.Fatal(err)
	}
	if keys := dialogs.CancelExpired(now.Add(nativeDialogTimeout)); !bytes.Equal(keys, []byte{0x1b}) {
		t.Fatalf("expiry keys = %v", keys)
	}
	if dialogs.Active() {
		t.Fatal("stale dialog remained active")
	}
}

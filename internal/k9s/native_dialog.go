package k9s

import (
	"bytes"
	"fmt"
	"strconv"
	"time"

	"github.com/timson/k9s-hotas/internal/runstate"
)

const nativeDialogTimeout = 30 * time.Second

type NativeDialogs struct {
	active       bool
	kind         runstate.RequestKind
	scaleEditing bool
	scaleTarget  *int
	focus        int
	elementCount int
	okIndex      int
	cancelIndex  int
	dropdownOpen bool
	expiresAt    time.Time
}

func (d *NativeDialogs) Open(kind runstate.RequestKind, scaleTarget *int, now time.Time) ([]byte, error) {
	d.reset()
	d.active = true
	d.kind = kind
	d.expiresAt = now.Add(nativeDialogTimeout)

	switch kind {
	case runstate.RequestScale:
		d.scaleEditing = true
		d.focus, d.elementCount, d.okIndex, d.cancelIndex = 0, 3, 1, 2
		keys := []byte{'s'}
		if scaleTarget != nil {
			target := *scaleTarget
			d.scaleTarget = &target
			keys = append(keys, replaceInput(target)...)
		}
		return keys, nil
	case runstate.RequestRestartWorkload:
		d.focus, d.elementCount, d.okIndex, d.cancelIndex = 1, 3, 2, 1
		return []byte{'r'}, nil
	case runstate.RequestRestartPod, runstate.RequestDelete:
		d.focus, d.elementCount, d.okIndex, d.cancelIndex = 2, 4, 3, 2
		return []byte{0x04}, nil // Ctrl-D opens k9s's native Delete dialog.
	default:
		d.reset()
		return nil, fmt.Errorf("unsupported native k9s request %q", kind)
	}
}

func (d *NativeDialogs) UpdateScaleTarget(target int, now time.Time) []byte {
	if !d.active || d.kind != runstate.RequestScale || !d.scaleEditing {
		return nil
	}
	if d.scaleTarget != nil && *d.scaleTarget == target {
		return nil
	}
	d.scaleTarget = intPointerCopy(target)
	d.expiresAt = now.Add(nativeDialogTimeout)
	return replaceInput(target)
}

func (d *NativeDialogs) ObserveMappedAction(action string) {
	if !d.active {
		return
	}
	switch action {
	case "view.back":
		if d.dropdownOpen {
			d.dropdownOpen = false
		} else {
			d.reset()
		}
	case "item.open":
		d.observeEnter()
	case "nav.up":
		d.moveFocus(-1)
	case "nav.down":
		d.moveFocus(1)
	case "nav.left":
		d.moveHorizontal(-1)
	case "nav.right":
		d.moveHorizontal(1)
	case "item.mark":
		if (d.kind == runstate.RequestDelete || d.kind == runstate.RequestRestartPod) && d.focus == 0 {
			d.dropdownOpen = true
		}
	}
}

func (d *NativeDialogs) ObserveUserInput(data []byte) {
	if !d.active || len(data) == 0 {
		return
	}
	if bytes.Contains(data, []byte{0x03}) {
		d.reset()
		return
	}
	if bytes.Equal(data, []byte{0x1b}) {
		d.reset()
		return
	}
	switch {
	case bytes.Contains(data, []byte("\x1b[Z")):
		d.moveFocus(-1)
	case bytes.Contains(data, []byte("\x1b[A")):
		d.moveFocus(-1)
	case bytes.Contains(data, []byte("\x1b[B")):
		d.moveFocus(1)
	case bytes.Contains(data, []byte("\x1b[C")):
		d.moveHorizontal(1)
	case bytes.Contains(data, []byte("\x1b[D")):
		d.moveHorizontal(-1)
	case bytes.Contains(data, []byte("\t")):
		d.moveFocus(1)
	case bytes.Contains(data, []byte{0x1b}):
		// A terminal may split an arrow escape sequence across reads. Stop scale
		// editing immediately, but let the timeout or a mapped Back action resolve
		// whether this was a standalone Escape.
		d.scaleEditing = false
	}
	for _, value := range data {
		if value == '\r' || value == '\n' {
			d.observeEnter()
			if !d.active {
				return
			}
		}
	}
}

func (d *NativeDialogs) Cancel() []byte {
	if !d.active {
		return nil
	}
	d.reset()
	return []byte{0x1b}
}

func (d *NativeDialogs) Active() bool {
	return d.active
}

func (d *NativeDialogs) Current() (runstate.RequestKind, *int, bool) {
	if !d.active {
		return "", nil, false
	}
	var target *int
	if d.scaleTarget != nil {
		target = intPointerCopy(*d.scaleTarget)
	}
	return d.kind, target, true
}

func (d *NativeDialogs) CancelExpired(now time.Time) []byte {
	if !d.active || d.expiresAt.IsZero() || now.Before(d.expiresAt) {
		return nil
	}
	return d.Cancel()
}

func (d *NativeDialogs) observeEnter() {
	if d.dropdownOpen {
		d.dropdownOpen = false
		return
	}
	if d.focus == d.okIndex || d.focus == d.cancelIndex {
		d.reset()
		return
	}
	if d.kind == runstate.RequestScale || d.kind == runstate.RequestRestartWorkload {
		d.focus = (d.focus + 1) % d.elementCount
		d.scaleEditing = false
		return
	}
	if (d.kind == runstate.RequestDelete || d.kind == runstate.RequestRestartPod) && d.focus == 0 {
		d.dropdownOpen = true
	}
}

func (d *NativeDialogs) moveFocus(direction int) {
	if d.dropdownOpen {
		return
	}
	if (d.kind == runstate.RequestDelete || d.kind == runstate.RequestRestartPod) && d.focus == 0 && direction > 0 {
		d.dropdownOpen = true
		return
	}
	d.focus = (d.focus + direction + d.elementCount) % d.elementCount
	if d.kind == runstate.RequestScale {
		d.scaleEditing = d.focus == 0
	}
}

func (d *NativeDialogs) moveHorizontal(direction int) {
	if d.dropdownOpen {
		return
	}
	if (d.kind == runstate.RequestScale || d.kind == runstate.RequestRestartWorkload) && d.focus == 0 {
		return
	}
	d.moveFocus(direction)
}

func (d *NativeDialogs) reset() {
	d.active = false
	d.kind = ""
	d.scaleEditing = false
	d.scaleTarget = nil
	d.focus = 0
	d.elementCount = 0
	d.okIndex = 0
	d.cancelIndex = 0
	d.dropdownOpen = false
	d.expiresAt = time.Time{}
}

func replaceInput(target int) []byte {
	return append([]byte{0x15}, strconv.Itoa(target)...) // Ctrl-U, then replica digits.
}

func intPointerCopy(value int) *int {
	return &value
}

package controller

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

type SDL struct {
	joystick *sdl.Joystick
	info     DeviceInfo
	closed   bool
}

func NewSDL() (*SDL, error) {
	if err := sdl.Init(sdl.INIT_JOYSTICK | sdl.INIT_EVENTS); err != nil {
		return nil, fmt.Errorf("initialize SDL joystick subsystem: %w", err)
	}
	sdl.JoystickEventState(sdl.ENABLE)
	return &SDL{}, nil
}

func (b *SDL) Close() {
	if b.closed {
		return
	}
	b.closed = true
	if b.joystick != nil {
		b.joystick.Close()
		b.joystick = nil
	}
	sdl.Quit()
}

func (b *SDL) List() []DeviceInfo {
	count := sdl.NumJoysticks()
	devices := make([]DeviceInfo, 0, count)
	for index := range count {
		joystick := sdl.JoystickOpen(index)
		devices = append(devices, deviceInfo(index, joystick))
		if joystick != nil {
			joystick.Close()
		}
	}
	return devices
}

func (b *SDL) Open(selector Selector) (DeviceInfo, error) {
	if b.joystick != nil {
		return DeviceInfo{}, errors.New("a joystick is already open")
	}

	devices := b.List()
	if len(devices) == 0 {
		return DeviceInfo{}, errors.New("no SDL joysticks found; connect a joystick or HOTAS and try again")
	}

	matches := make([]DeviceInfo, 0, len(devices))
	for _, info := range devices {
		if selector.Empty() || selector.Matches(info) {
			matches = append(matches, info)
		}
	}
	if len(matches) == 0 {
		return DeviceInfo{}, fmt.Errorf("no joystick matched selector; available devices: %s", summarizeDevices(devices))
	}
	if len(matches) > 1 {
		return DeviceInfo{}, fmt.Errorf("selector matched %d joysticks; choose an index or GUID: %s", len(matches), summarizeDevices(matches))
	}

	joystick := sdl.JoystickOpen(matches[0].Index)
	if joystick == nil {
		return DeviceInfo{}, fmt.Errorf("open joystick %d: %w", matches[0].Index, sdl.GetError())
	}
	b.joystick = joystick
	b.info = deviceInfo(matches[0].Index, joystick)
	return b.info, nil
}

func (b *SDL) Snapshot() (Snapshot, error) {
	if b.joystick == nil {
		return Snapshot{}, errors.New("no joystick is open")
	}
	sdl.JoystickUpdate()
	snapshot := Snapshot{
		Axes:    make([]int16, b.info.Axes),
		Hats:    make([]uint8, b.info.Hats),
		Buttons: make([]uint8, b.info.Buttons),
	}
	for i := range snapshot.Axes {
		snapshot.Axes[i] = b.joystick.Axis(i)
	}
	for i := range snapshot.Hats {
		snapshot.Hats[i] = b.joystick.Hat(i)
	}
	for i := range snapshot.Buttons {
		snapshot.Buttons[i] = b.joystick.Button(i)
	}
	return snapshot, nil
}

func (b *SDL) Poll(timeout time.Duration) (Event, bool, error) {
	if b.joystick == nil {
		return Event{}, false, errors.New("no joystick is open")
	}
	if timeout < 0 {
		timeout = 0
	}
	event := sdl.WaitEventTimeout(int(timeout.Milliseconds()))
	if event == nil {
		return Event{}, false, nil
	}
	now := time.Now()
	instanceID := sdl.JoystickID(b.info.InstanceID)
	switch e := event.(type) {
	case *sdl.JoyAxisEvent:
		if e.Which != instanceID {
			return Event{}, false, nil
		}
		return Event{Kind: EventAxis, DeviceID: int32(e.Which), Index: int(e.Axis), Value: int(e.Value), At: now}, true, nil
	case *sdl.JoyButtonEvent:
		if e.Which != instanceID {
			return Event{}, false, nil
		}
		return Event{Kind: EventButton, DeviceID: int32(e.Which), Index: int(e.Button), Value: int(e.State), At: now}, true, nil
	case *sdl.JoyHatEvent:
		if e.Which != instanceID {
			return Event{}, false, nil
		}
		return Event{Kind: EventHat, DeviceID: int32(e.Which), Index: int(e.Hat), Value: int(e.Value), At: now}, true, nil
	case *sdl.JoyDeviceRemovedEvent:
		if e.Which != instanceID {
			return Event{}, false, nil
		}
		return Event{Kind: EventDisconnected, DeviceID: int32(e.Which), At: now}, true, nil
	default:
		return Event{}, false, nil
	}
}

func deviceInfo(index int, joystick *sdl.Joystick) DeviceInfo {
	info := DeviceInfo{
		Index:          index,
		InstanceID:     int32(sdl.JoystickGetDeviceInstanceID(index)),
		Name:           sdl.JoystickNameForIndex(index),
		GUID:           sdl.JoystickGetGUIDString(sdl.JoystickGetDeviceGUID(index)),
		Vendor:         uint16(sdl.JoystickGetDeviceVendor(index)),
		Product:        uint16(sdl.JoystickGetDeviceProduct(index)),
		ProductVersion: uint16(sdl.JoystickGetDeviceProductVersion(index)),
		Type:           joystickTypeName(sdl.JoystickGetDeviceType(index)),
	}
	if joystick != nil {
		info.InstanceID = int32(joystick.InstanceID())
		info.Name = joystick.Name()
		info.GUID = sdl.JoystickGetGUIDString(joystick.GUID())
		info.Vendor = uint16(joystick.Vendor())
		info.Product = uint16(joystick.Product())
		info.ProductVersion = uint16(joystick.ProductVersion())
		info.Type = joystickTypeName(joystick.Type())
		info.Axes = joystick.NumAxes()
		info.Hats = joystick.NumHats()
		info.Buttons = joystick.NumButtons()
	}
	return info
}

func joystickTypeName(value sdl.JoystickType) string {
	switch value {
	case sdl.JOYSTICK_TYPE_GAMECONTROLLER:
		return "game-controller"
	case sdl.JOYSTICK_TYPE_WHEEL:
		return "wheel"
	case sdl.JOYSTICK_TYPE_ARCADE_STICK:
		return "arcade-stick"
	case sdl.JOYSTICK_TYPE_FLIGHT_STICK:
		return "flight-stick"
	case sdl.JOYSTICK_TYPE_DANCE_PAD:
		return "dance-pad"
	case sdl.JOYSTICK_TYPE_GUITAR:
		return "guitar"
	case sdl.JOYSTICK_TYPE_DRUM_KIT:
		return "drum-kit"
	case sdl.JOYSTICK_TYPE_ARCADE_PAD:
		return "arcade-pad"
	case sdl.JOYSTICK_TYPE_THROTTLE:
		return "throttle"
	default:
		return "unknown"
	}
}

func summarizeDevices(devices []DeviceInfo) string {
	parts := make([]string, 0, len(devices))
	for _, info := range devices {
		parts = append(parts, fmt.Sprintf("[%d] %q (%s)", info.Index, info.Name, info.GUID))
	}
	return strings.Join(parts, ", ")
}

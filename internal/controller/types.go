package controller

import (
	"fmt"
	"strings"
	"time"
)

type EventKind string

const (
	EventAxis         EventKind = "axis"
	EventButton       EventKind = "button"
	EventHat          EventKind = "hat"
	EventDisconnected EventKind = "disconnected"
)

const (
	HatCentered = 0
	HatUp       = 1
	HatRight    = 2
	HatDown     = 4
	HatLeft     = 8
)

type Event struct {
	Kind     EventKind
	DeviceID int32
	Index    int
	Value    int
	At       time.Time
}

type DeviceInfo struct {
	Index          int
	InstanceID     int32
	Name           string
	GUID           string
	Vendor         uint16
	Product        uint16
	ProductVersion uint16
	Type           string
	Axes           int
	Hats           int
	Buttons        int
}

func (d DeviceInfo) String() string {
	return fmt.Sprintf(
		"[%d] %s guid=%s usb=%04x:%04x version=%04x type=%s axes=%d hats=%d buttons=%d",
		d.Index,
		d.Name,
		d.GUID,
		d.Vendor,
		d.Product,
		d.ProductVersion,
		d.Type,
		d.Axes,
		d.Hats,
		d.Buttons,
	)
}

type Selector struct {
	Index        *int
	GUID         string
	NameContains string
}

func (s Selector) Empty() bool {
	return s.Index == nil && s.GUID == "" && s.NameContains == ""
}

func (s Selector) Matches(info DeviceInfo) bool {
	if s.GUID != "" {
		return strings.EqualFold(s.GUID, info.GUID)
	}
	if s.NameContains != "" {
		return strings.Contains(strings.ToLower(info.Name), strings.ToLower(s.NameContains))
	}
	// Index is a fallback selector. A GUID or name remains stable when USB
	// enumeration order changes.
	if s.Index != nil && info.Index != *s.Index {
		return false
	}
	return true
}

type Snapshot struct {
	Axes    []int16
	Hats    []uint8
	Buttons []uint8
}

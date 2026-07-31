package main

import (
	"fmt"
	"io"
	"time"

	"golang.org/x/term"

	"github.com/timson/k9s-hotas/internal/safety"
)

const modeTitleRefreshInterval = 2 * time.Second

type modeIndicator struct {
	writer      io.Writer
	enabled     bool
	mode        safety.Mode
	scale       string
	lastRefresh time.Time
}

func newModeIndicator(writer io.Writer, enabled bool) *modeIndicator {
	indicator := &modeIndicator{writer: writer}
	if !enabled || writer == nil {
		return indicator
	}
	fileDescriptor, ok := writer.(interface{ Fd() uintptr })
	indicator.enabled = ok && term.IsTerminal(int(fileDescriptor.Fd()))
	return indicator
}

func (i *modeIndicator) Set(mode safety.Mode, scale string, now time.Time) {
	if !i.enabled {
		return
	}
	i.mode = mode
	i.scale = scale
	i.lastRefresh = now
	_, _ = fmt.Fprint(i.writer, terminalTitleSequence(modeTitle(mode, scale)))
}

func (i *modeIndicator) Refresh(mode safety.Mode, scale string, now time.Time) {
	if !i.enabled {
		return
	}
	if mode != i.mode || scale != i.scale || now.Sub(i.lastRefresh) >= modeTitleRefreshInterval {
		i.Set(mode, scale, now)
	}
}

func (i *modeIndicator) Stop() {
	if !i.enabled {
		return
	}
	_, _ = fmt.Fprint(i.writer, terminalTitleSequence("[STOPPED] K9s HOTAS"))
}

func modeTitle(mode safety.Mode, scale string) string {
	var title string
	switch mode {
	case safety.ModeSafe:
		title = "[SAFE] K9s HOTAS"
	case safety.ModeOperate:
		title = "[OPERATE] K9s HOTAS"
	case safety.ModeAdmin:
		title = "[ADMIN] K9s HOTAS"
	default:
		title = "[UNKNOWN] K9s HOTAS"
	}
	if scale != "" {
		title += " | " + scale
	}
	return title
}

func terminalTitleSequence(title string) string {
	return "\x1b]0;" + title + "\x07"
}

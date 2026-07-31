package safety

import "fmt"

type Mode string

const (
	ModeSafe    Mode = "safe"
	ModeOperate Mode = "operate"
	ModeAdmin   Mode = "admin"
)

type Decision struct {
	Forward     bool
	Denied      bool
	Reason      string
	Mode        Mode
	ModeChanged bool
}

type Gate struct {
	mutationsEnabled bool
	mode             Mode
}

func NewGate(mutationsEnabled bool) *Gate {
	return &Gate{mutationsEnabled: mutationsEnabled, mode: ModeSafe}
}

func (g *Gate) Mode() Mode {
	return g.mode
}

func (g *Gate) Decide(action string) Decision {
	switch action {
	case "mode.safe":
		return g.setMode(ModeSafe)
	case "mode.operate":
		if !g.mutationsEnabled {
			return g.deny("mutations were not enabled at launch")
		}
		return g.setMode(ModeOperate)
	case "mode.admin":
		if !g.mutationsEnabled {
			return g.deny("mutations were not enabled at launch")
		}
		return g.setMode(ModeAdmin)
	case "resource.restart", "resource.scale":
		if !g.mutationsEnabled {
			return g.deny("mutations were not enabled at launch")
		}
		if g.mode == ModeSafe {
			return g.deny(fmt.Sprintf("%s requires OPERATE or ADMIN mode", action))
		}
		return Decision{Forward: true, Mode: g.mode}
	case "resource.delete":
		if !g.mutationsEnabled {
			return g.deny("mutations were not enabled at launch")
		}
		if g.mode != ModeAdmin {
			return g.deny("resource.delete requires ADMIN mode")
		}
		return Decision{Forward: true, Mode: g.mode}
	default:
		return Decision{Forward: true, Mode: g.mode}
	}
}

func (g *Gate) setMode(mode Mode) Decision {
	changed := g.mode != mode
	g.mode = mode
	return Decision{Mode: mode, ModeChanged: changed}
}

func (g *Gate) deny(reason string) Decision {
	return Decision{Denied: true, Reason: reason, Mode: g.mode}
}

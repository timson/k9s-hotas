package scale

import (
	"fmt"
	"math"
	"strings"

	"github.com/timson/k9s-hotas/internal/controller"
)

const (
	AutoProfile         = "auto"
	ProfileActionPrefix = "scale.profile."
	SourceFallback      = "fallback"
	SourceHPA           = "hpa"
)

type Bounds struct {
	Min    int
	Max    int
	Source string
}

type Profile struct {
	Name         string
	Min          int
	Max          int
	RequireAdmin bool
}

type ProfileState struct {
	Name         string
	Bounds       Bounds
	Target       int
	HasTarget    bool
	RequireAdmin bool
}

func (s ProfileState) Label() string {
	target := ""
	if s.HasTarget {
		target = fmt.Sprintf(" =%d", s.Target)
	}
	if s.Name == AutoProfile {
		if s.Bounds.Source == SourceHPA {
			return fmt.Sprintf("SCALE AUTO:HPA %d-%d%s", s.Bounds.Min, s.Bounds.Max, target)
		}
		return fmt.Sprintf("SCALE AUTO:FALLBACK %d-%d%s", s.Bounds.Min, s.Bounds.Max, target)
	}
	admin := ""
	if s.RequireAdmin {
		admin = "[ADMIN]"
	}
	return fmt.Sprintf("SCALE %d-%d%s%s", s.Bounds.Min, s.Bounds.Max, admin, target)
}

type ProfileController struct {
	axis             int
	invert           bool
	minRaw           int
	maxRaw           int
	hysteresis       float64
	fallback         Bounds
	autoBounds       Bounds
	profiles         map[string]Profile
	order            []string
	active           string
	normalized       float64
	acceptedPosition float64
	hasAxis          bool
	target           int
	hasTarget        bool
}

func NewProfileController(
	axis, minRaw, maxRaw int,
	invert bool,
	hysteresis float64,
	fallback Bounds,
	profiles []Profile,
	defaultProfile string,
) (*ProfileController, error) {
	if axis < 0 {
		return nil, fmt.Errorf("axis must be zero or greater")
	}
	if maxRaw <= minRaw {
		return nil, fmt.Errorf("maxRaw must be greater than minRaw")
	}
	if hysteresis < 0 || hysteresis >= 0.5 {
		return nil, fmt.Errorf("hysteresis must be between zero and 0.5")
	}
	if err := validateBounds(fallback); err != nil {
		return nil, fmt.Errorf("fallback bounds: %w", err)
	}
	configured := make(map[string]Profile, len(profiles))
	order := make([]string, 0, len(profiles)+1)
	order = append(order, AutoProfile)
	for _, profile := range profiles {
		if profile.Name == "" || profile.Name == AutoProfile {
			return nil, fmt.Errorf("invalid profile name %q", profile.Name)
		}
		if _, exists := configured[profile.Name]; exists {
			return nil, fmt.Errorf("duplicate profile %q", profile.Name)
		}
		if err := validateBounds(Bounds{Min: profile.Min, Max: profile.Max}); err != nil {
			return nil, fmt.Errorf("profile %q: %w", profile.Name, err)
		}
		configured[profile.Name] = profile
		order = append(order, profile.Name)
	}
	if len(configured) == 0 {
		return nil, fmt.Errorf("at least one manual profile is required")
	}
	if defaultProfile != AutoProfile {
		if _, exists := configured[defaultProfile]; !exists {
			return nil, fmt.Errorf("unknown default profile %q", defaultProfile)
		}
	}
	fallback.Source = SourceFallback
	return &ProfileController{
		axis:       axis,
		invert:     invert,
		minRaw:     minRaw,
		maxRaw:     maxRaw,
		hysteresis: hysteresis,
		fallback:   fallback,
		autoBounds: fallback,
		profiles:   configured,
		order:      order,
		active:     defaultProfile,
	}, nil
}

func IsProfileAction(action string) bool {
	return strings.HasPrefix(action, ProfileActionPrefix) && len(strings.TrimPrefix(action, ProfileActionPrefix)) > 0
}

func (c *ProfileController) Handle(event controller.Event) (target int, changed bool) {
	if event.Kind != controller.EventAxis || event.Index != c.axis {
		state := c.State()
		return state.Target, false
	}
	normalized := float64(event.Value-c.minRaw) / float64(c.maxRaw-c.minRaw)
	normalized = math.Max(0, math.Min(1, normalized))
	if c.invert {
		normalized = 1 - normalized
	}
	c.normalized = normalized
	if !c.hasAxis {
		c.hasAxis = true
		return c.recalculate(true)
	}
	return c.recalculate(false)
}

func (c *ProfileController) ApplyAction(action string) (ProfileState, error) {
	if !IsProfileAction(action) {
		return c.State(), fmt.Errorf("not a scale profile action %q", action)
	}
	selection := strings.TrimPrefix(action, ProfileActionPrefix)
	switch selection {
	case "next":
		index := c.activeIndex()
		if index < len(c.order)-1 {
			c.active = c.order[index+1]
		}
	case "previous":
		index := c.activeIndex()
		if index > 0 {
			c.active = c.order[index-1]
		}
	case AutoProfile:
		c.active = AutoProfile
	default:
		if _, exists := c.profiles[selection]; !exists {
			return c.State(), fmt.Errorf("unknown scale profile %q", selection)
		}
		c.active = selection
	}
	_, _ = c.recalculate(true)
	return c.State(), nil
}

func (c *ProfileController) SetAutoBounds(bounds Bounds) (target int, changed bool, err error) {
	if err := validateBounds(bounds); err != nil {
		return c.target, false, err
	}
	if bounds.Source == "" {
		bounds.Source = SourceHPA
	}
	c.autoBounds = bounds
	if c.active != AutoProfile {
		return c.target, false, nil
	}
	target, changed = c.recalculate(true)
	return target, changed, nil
}

func (c *ProfileController) ResetAutoBounds() (target int, changed bool) {
	c.autoBounds = c.fallback
	if c.active != AutoProfile {
		return c.target, false
	}
	return c.recalculate(true)
}

func (c *ProfileController) State() ProfileState {
	return ProfileState{
		Name:         c.active,
		Bounds:       c.currentBounds(),
		Target:       c.target,
		HasTarget:    c.hasTarget,
		RequireAdmin: c.currentRequiresAdmin(),
	}
}

func (c *ProfileController) recalculate(force bool) (target int, changed bool) {
	if !c.hasAxis {
		return c.target, false
	}
	bounds := c.currentBounds()
	desired := bounds.Min
	if bounds.Max > bounds.Min {
		desired += int(math.Round(c.normalized * float64(bounds.Max-bounds.Min)))
	}
	if c.hasTarget && desired == c.target {
		return c.target, false
	}
	if !force && c.hasTarget && math.Abs(c.normalized-c.acceptedPosition) < c.hysteresis {
		return c.target, false
	}
	changed = !c.hasTarget || desired != c.target
	c.target = desired
	c.hasTarget = true
	c.acceptedPosition = c.normalized
	return c.target, changed
}

func (c *ProfileController) currentBounds() Bounds {
	if c.active == AutoProfile {
		return c.autoBounds
	}
	profile := c.profiles[c.active]
	return Bounds{Min: profile.Min, Max: profile.Max, Source: profile.Name}
}

func (c *ProfileController) currentRequiresAdmin() bool {
	if c.active == AutoProfile {
		return false
	}
	return c.profiles[c.active].RequireAdmin
}

func (c *ProfileController) activeIndex() int {
	for index, name := range c.order {
		if name == c.active {
			return index
		}
	}
	return 0
}

func validateBounds(bounds Bounds) error {
	if bounds.Min < 0 {
		return fmt.Errorf("minimum replicas cannot be negative")
	}
	if bounds.Max < bounds.Min {
		return fmt.Errorf("maximum replicas must be greater than or equal to minimum")
	}
	return nil
}

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const CurrentVersion = 1

const MinDeleteHoldMS = 1000

const AutoScaleProfile = "auto"

var scaleProfileNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Config struct {
	Version   int                `yaml:"version"`
	Device    Device             `yaml:"device"`
	Repeat    Repeat             `yaml:"repeat"`
	Resources []string           `yaml:"resources"`
	Bindings  map[string]Binding `yaml:"bindings"`
	K9s       K9s                `yaml:"k9s"`
	Mutations Mutations          `yaml:"mutations"`
	Scale     Scale              `yaml:"scale"`
}

type Device struct {
	Index        *int   `yaml:"index,omitempty"`
	GUID         string `yaml:"guid,omitempty"`
	NameContains string `yaml:"nameContains,omitempty"`
}

type Repeat struct {
	DelayMS    int `yaml:"delayMs"`
	IntervalMS int `yaml:"intervalMs"`
}

type Binding struct {
	Action string `yaml:"action"`
	Repeat bool   `yaml:"repeat,omitempty"`
	HoldMS int    `yaml:"holdMs,omitempty"`
}

type K9s struct {
	Binary string   `yaml:"binary"`
	Args   []string `yaml:"args,omitempty"`
}

type Mutations struct {
	Enabled bool `yaml:"enabled"`
}

type Scale struct {
	Axis           *int           `yaml:"axis,omitempty"`
	Invert         bool           `yaml:"invert,omitempty"`
	MinRaw         int            `yaml:"minRaw"`
	MaxRaw         int            `yaml:"maxRaw"`
	Hysteresis     float64        `yaml:"hysteresis"`
	AllowZero      bool           `yaml:"allowZero,omitempty"`
	DefaultProfile string         `yaml:"defaultProfile"`
	Auto           ScaleAuto      `yaml:"auto"`
	Profiles       []ScaleProfile `yaml:"profiles"`
}

type ScaleAuto struct {
	DiscoverHPA bool   `yaml:"discoverHPA"`
	MinReplicas int    `yaml:"minReplicas"`
	MaxReplicas int    `yaml:"maxReplicas"`
	Kubectl     string `yaml:"kubectl"`
	TimeoutMS   int    `yaml:"timeoutMs"`
}

type ScaleProfile struct {
	Name         string `yaml:"name"`
	MinReplicas  int    `yaml:"minReplicas"`
	MaxReplicas  int    `yaml:"maxReplicas"`
	RequireAdmin bool   `yaml:"requireAdmin,omitempty"`
}

func Default() Config {
	return Config{
		Version: CurrentVersion,
		Repeat: Repeat{
			DelayMS:    350,
			IntervalMS: 90,
		},
		Resources: []string{"ns", "po", "dp", "sts", "ds", "svc", "ing", "cm", "secret", "job", "cj", "node"},
		Bindings:  make(map[string]Binding),
		K9s: K9s{
			Binary: "k9s",
		},
		Scale: Scale{
			MinRaw:         -32768,
			MaxRaw:         32767,
			Hysteresis:     0.001,
			DefaultProfile: AutoScaleProfile,
			Auto: ScaleAuto{
				DiscoverHPA: true,
				MinReplicas: 1,
				MaxReplicas: 10,
				Kubectl:     "kubectl",
				TimeoutMS:   2000,
			},
			Profiles: []ScaleProfile{
				{Name: "10", MinReplicas: 1, MaxReplicas: 10},
				{Name: "100", MinReplicas: 1, MaxReplicas: 100},
				{Name: "1000", MinReplicas: 1, MaxReplicas: 1000, RequireAdmin: true},
				{Name: "10000", MinReplicas: 1, MaxReplicas: 10000, RequireAdmin: true},
			},
		},
	}
}

func Load(path string) (Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open config %q: %w", path, err)
	}
	defer func() { _ = file.Close() }()

	config := Default()
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil {
		return Config{}, fmt.Errorf("decode config %q: %w", path, err)
	}
	if err := config.Validate(); err != nil {
		return Config{}, fmt.Errorf("validate config %q: %w", path, err)
	}
	return config, nil
}

func (c Config) Validate() error {
	if c.Version != CurrentVersion {
		return fmt.Errorf("unsupported version %d (expected %d)", c.Version, CurrentVersion)
	}
	if c.Device.Index != nil && *c.Device.Index < 0 {
		return errors.New("device.index must be zero or greater")
	}
	if c.Repeat.DelayMS < 0 {
		return errors.New("repeat.delayMs must be zero or greater")
	}
	if c.Repeat.IntervalMS <= 0 {
		return errors.New("repeat.intervalMs must be greater than zero")
	}
	if len(c.Resources) == 0 {
		return errors.New("resources must contain at least one k9s resource or alias")
	}
	if c.K9s.Binary == "" {
		return errors.New("k9s.binary is required")
	}
	for input, binding := range c.Bindings {
		if input == "" {
			return errors.New("binding input cannot be empty")
		}
		if binding.Action == "" {
			return fmt.Errorf("binding %q has no action", input)
		}
		if binding.HoldMS < 0 {
			return fmt.Errorf("binding %q holdMs must be zero or greater", input)
		}
		if binding.HoldMS > 0 && binding.Repeat {
			return fmt.Errorf("binding %q cannot use holdMs and repeat together", input)
		}
		if isMutationAction(binding.Action) && binding.Repeat {
			return fmt.Errorf("binding %q cannot repeat mutation action %q", input, binding.Action)
		}
		if binding.Action == "resource.delete" && binding.HoldMS < MinDeleteHoldMS {
			return fmt.Errorf("binding %q resource.delete requires holdMs of at least %d", input, MinDeleteHoldMS)
		}
	}
	if c.Scale.Axis != nil && *c.Scale.Axis < 0 {
		return errors.New("scale.axis must be zero or greater")
	}
	if c.Scale.MaxRaw <= c.Scale.MinRaw {
		return errors.New("scale.maxRaw must be greater than scale.minRaw")
	}
	if c.Scale.Hysteresis < 0 || c.Scale.Hysteresis >= 0.5 {
		return errors.New("scale.hysteresis must be between 0 and 0.5")
	}
	if c.Scale.DefaultProfile == "" {
		return errors.New("scale.defaultProfile is required")
	}
	if err := validateReplicaBounds("scale.auto", c.Scale.Auto.MinReplicas, c.Scale.Auto.MaxReplicas, c.Scale.AllowZero); err != nil {
		return err
	}
	if c.Scale.Auto.DiscoverHPA && c.Scale.Auto.Kubectl == "" {
		return errors.New("scale.auto.kubectl is required when discoverHPA is true")
	}
	if c.Scale.Auto.TimeoutMS <= 0 {
		return errors.New("scale.auto.timeoutMs must be greater than zero")
	}
	if len(c.Scale.Profiles) == 0 {
		return errors.New("scale.profiles must not be empty")
	}
	profiles := make(map[string]bool, len(c.Scale.Profiles))
	for index, profile := range c.Scale.Profiles {
		path := fmt.Sprintf("scale.profiles[%d]", index)
		if !scaleProfileNamePattern.MatchString(profile.Name) {
			return fmt.Errorf("%s.name %q must contain only letters, digits, underscore, or hyphen", path, profile.Name)
		}
		if strings.EqualFold(profile.Name, AutoScaleProfile) || profile.Name == "next" || profile.Name == "previous" {
			return fmt.Errorf("%s.name %q is reserved", path, profile.Name)
		}
		if profiles[profile.Name] {
			return fmt.Errorf("duplicate scale profile %q", profile.Name)
		}
		profiles[profile.Name] = true
		if err := validateReplicaBounds(path, profile.MinReplicas, profile.MaxReplicas, c.Scale.AllowZero); err != nil {
			return err
		}
	}
	if c.Scale.DefaultProfile != AutoScaleProfile && !profiles[c.Scale.DefaultProfile] {
		return fmt.Errorf("scale.defaultProfile %q does not match a configured profile", c.Scale.DefaultProfile)
	}
	for input, binding := range c.Bindings {
		if !strings.HasPrefix(binding.Action, "scale.profile.") {
			continue
		}
		name := strings.TrimPrefix(binding.Action, "scale.profile.")
		if name != AutoScaleProfile && name != "next" && name != "previous" && !profiles[name] {
			return fmt.Errorf("binding %q selects unknown scale profile %q", input, name)
		}
	}
	return nil
}

func validateReplicaBounds(path string, minReplicas, maxReplicas int, allowZero bool) error {
	if minReplicas < 0 {
		return fmt.Errorf("%s.minReplicas cannot be negative", path)
	}
	if maxReplicas < minReplicas {
		return fmt.Errorf("%s.maxReplicas must be greater than or equal to minReplicas", path)
	}
	if minReplicas == 0 && !allowZero {
		return fmt.Errorf("%s.minReplicas is zero but scale.allowZero is false", path)
	}
	return nil
}

func isMutationAction(action string) bool {
	switch action {
	case "resource.restart", "resource.scale", "resource.delete":
		return true
	default:
		return false
	}
}

func Save(path string, config Config) error {
	if err := config.Validate(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config directory %q: %w", dir, err)
	}

	temp, err := os.CreateTemp(dir, ".k9s-hotas-*.yaml")
	if err != nil {
		return fmt.Errorf("create temporary config: %w", err)
	}
	tempPath := temp.Name()
	defer func() { _ = os.Remove(tempPath) }()

	encoder := yaml.NewEncoder(temp)
	encoder.SetIndent(2)
	encodeErr := encoder.Encode(config)
	closeErr := temp.Close()
	if encodeErr != nil {
		return fmt.Errorf("encode config: %w", encodeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close temporary config: %w", closeErr)
	}
	if err := os.Chmod(tempPath, 0o600); err != nil {
		return fmt.Errorf("set config permissions: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace config %q: %w", path, err)
	}
	return nil
}

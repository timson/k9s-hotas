package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecodeRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unknown.yaml")
	if err := os.WriteFile(path, []byte("version: 1\nunknown: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected an unknown-field error")
	}
}

func TestExampleConfigIsValid(t *testing.T) {
	if _, err := Load(filepath.Join("..", "..", "configs", "stecs.example.yaml")); err != nil {
		t.Fatal(err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	config := Default()
	index := 2
	config.Device.Index = &index
	config.Device.GUID = "abc123"
	config.Bindings["button.7"] = Binding{Action: "item.open"}

	path := filepath.Join(t.TempDir(), "nested", "stecs.yaml")
	if err := Save(path, config); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded.Device.Index == nil || *loaded.Device.Index != index {
		t.Fatalf("loaded index = %v, want %d", loaded.Device.Index, index)
	}
	if loaded.Bindings["button.7"].Action != "item.open" {
		t.Fatalf("loaded binding = %#v", loaded.Bindings["button.7"])
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestValidateRejectsNegativeDeviceIndex(t *testing.T) {
	config := Default()
	index := -1
	config.Device.Index = &index
	if err := config.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidateRequiresHeldNonRepeatingDelete(t *testing.T) {
	config := Default()
	config.Bindings["button.9"] = Binding{Action: "resource.delete"}
	if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "holdMs") {
		t.Fatalf("unheld delete error = %v", err)
	}

	config.Bindings["button.9"] = Binding{Action: "resource.delete", HoldMS: MinDeleteHoldMS, Repeat: true}
	if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "repeat") {
		t.Fatalf("repeating delete error = %v", err)
	}
}

func TestDefaultScaleProfiles(t *testing.T) {
	config := Default()
	if config.Scale.DefaultProfile != AutoScaleProfile {
		t.Fatalf("default scale profile = %q", config.Scale.DefaultProfile)
	}
	if len(config.Scale.Profiles) != 4 {
		t.Fatalf("scale profiles = %#v", config.Scale.Profiles)
	}
	if config.Scale.Profiles[3].MaxReplicas != 10000 {
		t.Fatalf("largest scale profile = %#v", config.Scale.Profiles[3])
	}
	if !config.Scale.Profiles[2].RequireAdmin || !config.Scale.Profiles[3].RequireAdmin {
		t.Fatalf("large scale profiles must default to ADMIN-only: %#v", config.Scale.Profiles)
	}
}

func TestValidateScaleProfilesAndBindings(t *testing.T) {
	config := Default()
	config.Bindings["button.40"] = Binding{Action: "scale.profile.1000"}
	if err := config.Validate(); err != nil {
		t.Fatalf("valid profile binding rejected: %v", err)
	}

	config.Bindings["button.40"] = Binding{Action: "scale.profile.missing"}
	if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "unknown scale profile") {
		t.Fatalf("unknown profile error = %v", err)
	}

	config = Default()
	config.Scale.Profiles[1].Name = config.Scale.Profiles[0].Name
	if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate profile error = %v", err)
	}
}

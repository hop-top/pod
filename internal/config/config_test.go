package config

import (
	"os"
	"path/filepath"
	"testing"
)

func setTestConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	return dir
}

func TestInit_CreatesConfigFile(t *testing.T) {
	dir := setTestConfigDir(t)
	if err := Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	path := filepath.Join(dir, "pod", "config.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config file not created: %v", err)
	}
}

func TestInit_Idempotent(t *testing.T) {
	setTestConfigDir(t)
	if err := Init(); err != nil {
		t.Fatalf("first Init() error: %v", err)
	}
	// Set a value, then re-init — should preserve it.
	if err := Set(KeyNameDict, "nato"); err != nil {
		t.Fatalf("Set() error: %v", err)
	}
	if err := Init(); err != nil {
		t.Fatalf("second Init() error: %v", err)
	}
	v, err := Get(KeyNameDict)
	if err != nil {
		t.Fatalf("Get() error: %v", err)
	}
	if v != "nato" {
		t.Errorf("Init clobbered value: got %q, want %q", v, "nato")
	}
}

func TestGetSet_RoundTrip(t *testing.T) {
	setTestConfigDir(t)
	if err := Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	tests := []struct {
		key   string
		value string
	}{
		{KeyNameDict, "pokemon"},
		{KeyNameFmt, "%name%-%seq%"},
		{KeyLaunchTool, "cursor"},
		{KeyVLLMBuild, "nightly"},
		{KeyEnvSync, "true"},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			if err := Set(tt.key, tt.value); err != nil {
				t.Fatalf("Set(%q, %q) error: %v",
					tt.key, tt.value, err)
			}
			got, err := Get(tt.key)
			if err != nil {
				t.Fatalf("Get(%q) error: %v", tt.key, err)
			}
			if got != tt.value {
				t.Errorf("Get(%q) = %q, want %q",
					tt.key, got, tt.value)
			}
		})
	}
}

func TestGet_UnknownKey(t *testing.T) {
	setTestConfigDir(t)
	_, err := Get("does.not.exist")
	if err == nil {
		t.Fatal("Get(unknown) should return error")
	}
}

func TestSet_UnknownKey(t *testing.T) {
	setTestConfigDir(t)
	err := Set("does.not.exist", "val")
	if err == nil {
		t.Fatal("Set(unknown) should return error")
	}
}

func TestSet_EnvSync_InvalidBool(t *testing.T) {
	setTestConfigDir(t)
	if err := Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	err := Set(KeyEnvSync, "maybe")
	if err == nil {
		t.Fatal("Set(env.sync, invalid) should return error")
	}
}

func TestList_AllDefaults(t *testing.T) {
	setTestConfigDir(t)
	if err := Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	pairs, err := List()
	if err != nil {
		t.Fatalf("List() error: %v", err)
	}
	if len(pairs) != len(defaults) {
		t.Fatalf("List() returned %d pairs, want %d",
			len(pairs), len(defaults))
	}
	// Check sorted order.
	for i := 1; i < len(pairs); i++ {
		if pairs[i][0] < pairs[i-1][0] {
			t.Errorf("List() not sorted: %q before %q",
				pairs[i-1][0], pairs[i][0])
		}
	}
	// Verify defaults.
	for _, p := range pairs {
		want, ok := defaults[p[0]]
		if !ok {
			t.Errorf("unexpected key %q in List()", p[0])
			continue
		}
		if p[1] != want {
			t.Errorf("List()[%q] = %q, want %q",
				p[0], p[1], want)
		}
	}
}

func TestGetBool(t *testing.T) {
	setTestConfigDir(t)
	if err := Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	v, err := GetBool(KeyEnvSync)
	if err != nil {
		t.Fatalf("GetBool() error: %v", err)
	}
	if v != false {
		t.Error("GetBool(env.sync) default should be false")
	}
	if err := Set(KeyEnvSync, "true"); err != nil {
		t.Fatalf("Set() error: %v", err)
	}
	v, err = GetBool(KeyEnvSync)
	if err != nil {
		t.Fatalf("GetBool() error: %v", err)
	}
	if v != true {
		t.Error("GetBool(env.sync) should be true after set")
	}
}

func TestLoad_DefaultsWithNoFile(t *testing.T) {
	setTestConfigDir(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Pod.Name.Dict != "docker" {
		t.Errorf("default dict = %q, want docker",
			cfg.Pod.Name.Dict)
	}
	if cfg.Pod.Name.Fmt != "%name%" {
		t.Errorf("default fmt = %q, want %%name%%",
			cfg.Pod.Name.Fmt)
	}
}

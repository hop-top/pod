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
		{KeyComputerUseEnabled, "true"},
		{KeyComputerUseIdleTimeout, "60"},
		{KeyComputerUsePort, "5900"},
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

func TestSet_ComputerUse_InvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{"enabled non-bool", KeyComputerUseEnabled, "maybe"},
		{"enabled numeric", KeyComputerUseEnabled, "1"},
		{"enabled empty", KeyComputerUseEnabled, ""},
		{"idle-timeout non-numeric", KeyComputerUseIdleTimeout, "soon"},
		{"idle-timeout negative", KeyComputerUseIdleTimeout, "-1"},
		{"idle-timeout float", KeyComputerUseIdleTimeout, "1.5"},
		{"idle-timeout empty", KeyComputerUseIdleTimeout, ""},
		{"port non-numeric", KeyComputerUsePort, "auto"},
		{"port negative", KeyComputerUsePort, "-8080"},
		{"port empty", KeyComputerUsePort, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTestConfigDir(t)
			if err := Init(); err != nil {
				t.Fatalf("Init() error: %v", err)
			}
			if err := Set(tt.key, tt.value); err == nil {
				t.Fatalf("Set(%q, %q) should return error",
					tt.key, tt.value)
			}
			// Value must be unchanged after a rejected write.
			got, err := Get(tt.key)
			if err != nil {
				t.Fatalf("Get(%q) error: %v", tt.key, err)
			}
			if got != defaults[tt.key] {
				t.Errorf("Get(%q) = %q after rejected Set, want %q",
					tt.key, got, defaults[tt.key])
			}
		})
	}
}

func TestSet_ComputerUse_ValidValues(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
		want  string
	}{
		{"enabled true", KeyComputerUseEnabled, "true", "true"},
		{"enabled false", KeyComputerUseEnabled, "false", "false"},
		{"enabled mixed case", KeyComputerUseEnabled, "TRUE", "true"},
		{"idle-timeout zero", KeyComputerUseIdleTimeout, "0", "0"},
		{"idle-timeout padded", KeyComputerUseIdleTimeout, " 900 ", "900"},
		{"port zero", KeyComputerUsePort, "0", "0"},
		{"port high", KeyComputerUsePort, "65535", "65535"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTestConfigDir(t)
			if err := Init(); err != nil {
				t.Fatalf("Init() error: %v", err)
			}
			if err := Set(tt.key, tt.value); err != nil {
				t.Fatalf("Set(%q, %q) error: %v",
					tt.key, tt.value, err)
			}
			got, err := Get(tt.key)
			if err != nil {
				t.Fatalf("Get(%q) error: %v", tt.key, err)
			}
			if got != tt.want {
				t.Errorf("Get(%q) = %q, want %q",
					tt.key, got, tt.want)
			}
		})
	}
}

func TestComputerUse_Defaults(t *testing.T) {
	setTestConfigDir(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	tests := []struct {
		key  string
		got  string
		want string
	}{
		{KeyComputerUseEnabled, cfg.ComputerUse.Enabled, "false"},
		{KeyComputerUseIdleTimeout, cfg.ComputerUse.IdleTimeout, "1800"},
		{KeyComputerUsePort, cfg.ComputerUse.Port, "0"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s default = %q, want %q",
				tt.key, tt.got, tt.want)
		}
		if defaults[tt.key] != tt.want {
			t.Errorf("defaults[%q] = %q, want %q",
				tt.key, defaults[tt.key], tt.want)
		}
	}
}

func TestComputerUse_SurvivesRoundTripToDisk(t *testing.T) {
	setTestConfigDir(t)
	if err := Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	if err := Set(KeyComputerUsePort, "0"); err != nil {
		t.Fatalf("Set() error: %v", err)
	}
	// Re-init must not clobber an explicit zero.
	if err := Init(); err != nil {
		t.Fatalf("second Init() error: %v", err)
	}
	n, err := GetInt(KeyComputerUsePort)
	if err != nil {
		t.Fatalf("GetInt() error: %v", err)
	}
	if n != 0 {
		t.Errorf("GetInt(%q) = %d, want 0", KeyComputerUsePort, n)
	}
}

func TestGetInt(t *testing.T) {
	setTestConfigDir(t)
	if err := Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	tests := []struct {
		name    string
		key     string
		set     string
		want    int
		wantErr bool
	}{
		{"idle-timeout default", KeyComputerUseIdleTimeout, "", 1800, false},
		{"idle-timeout set", KeyComputerUseIdleTimeout, "300", 300, false},
		{"port default", KeyComputerUsePort, "", 0, false},
		{"port set", KeyComputerUsePort, "7900", 7900, false},
		{"non-numeric key", KeyNameDict, "", 0, true},
		{"unknown key", "does.not.exist", "", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.set != "" {
				if err := Set(tt.key, tt.set); err != nil {
					t.Fatalf("Set() error: %v", err)
				}
			}
			got, err := GetInt(tt.key)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("GetInt(%q) should return error",
						tt.key)
				}
				return
			}
			if err != nil {
				t.Fatalf("GetInt(%q) error: %v", tt.key, err)
			}
			if got != tt.want {
				t.Errorf("GetInt(%q) = %d, want %d",
					tt.key, got, tt.want)
			}
		})
	}
}

func TestGetBool_ComputerUseEnabled(t *testing.T) {
	setTestConfigDir(t)
	if err := Init(); err != nil {
		t.Fatalf("Init() error: %v", err)
	}
	v, err := GetBool(KeyComputerUseEnabled)
	if err != nil {
		t.Fatalf("GetBool() error: %v", err)
	}
	if v {
		t.Error("computer-use.enabled default should be false")
	}
	if err := Set(KeyComputerUseEnabled, "true"); err != nil {
		t.Fatalf("Set() error: %v", err)
	}
	v, err = GetBool(KeyComputerUseEnabled)
	if err != nil {
		t.Fatalf("GetBool() error: %v", err)
	}
	if !v {
		t.Error("computer-use.enabled should be true after set")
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

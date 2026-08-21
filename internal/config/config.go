// Package config wraps kit/config for pod-specific settings.
//
// Configuration is stored as YAML in the XDG config directory
// (~/.config/pod/config.yaml). Keys are exposed as struct fields
// and accessed via Get/Set helpers that operate on dot-separated
// paths (e.g. "pod.name.dict").
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	kitconfig "hop.top/kit/go/core/config"
)

// Key constants for dot-separated config paths.
const (
	KeyNameDict   = "pod.name.dict"
	KeyNameFmt    = "pod.name.fmt"
	KeyLaunchTool = "launch.tool"
	KeyVLLMBuild  = "vllm.build"
	KeyEnvSync    = "env.sync"

	// KeyComputerUseEnabled controls whether new pods get the
	// computer-use capability by default.
	KeyComputerUseEnabled = "computer-use.enabled"
	// KeyComputerUseIdleTimeout is how many seconds an idle
	// viewer session survives before teardown.
	KeyComputerUseIdleTimeout = "computer-use.idle-timeout"
	// KeyComputerUsePort is the local port for the forwarded
	// viewer; 0 means auto-pick.
	KeyComputerUsePort = "computer-use.port"
	// KeyComputerUseEventLog is a path viewer lifecycle events are
	// appended to as JSONL. Empty means no event log, which is the
	// default: events are observation, and a pod must run without
	// anything listening.
	KeyComputerUseEventLog = "computer-use.event-log"
)

// defaults maps each config key to its default value.
var defaults = map[string]string{
	KeyNameDict:               "docker",
	KeyNameFmt:                "%name%",
	KeyLaunchTool:             "-",
	KeyVLLMBuild:              "release",
	KeyEnvSync:                "false",
	KeyComputerUseEnabled:     "false",
	KeyComputerUseIdleTimeout: "1800",
	KeyComputerUsePort:        "0",
	KeyComputerUseEventLog:    "",
}

// Config is the YAML-serialisable pod configuration.
type Config struct {
	Pod         podSection         `yaml:"pod,omitempty"`
	Launch      launchSection      `yaml:"launch,omitempty"`
	VLLM        vllmSection        `yaml:"vllm,omitempty"`
	Env         envSection         `yaml:"env,omitempty"`
	ComputerUse computerUseSection `yaml:"computer-use,omitempty"`
}

type podSection struct {
	Name nameSection `yaml:"name,omitempty"`
}

type nameSection struct {
	Dict string `yaml:"dict,omitempty"`
	Fmt  string `yaml:"fmt,omitempty"`
}

type launchSection struct {
	Tool string `yaml:"tool,omitempty"`
}

type vllmSection struct {
	Build string `yaml:"build,omitempty"`
}

type envSection struct {
	Sync string `yaml:"sync,omitempty"`
}

// computerUseSection holds the view-only display settings.
// Numeric values are stored as strings, like every other key;
// read them through GetInt.
type computerUseSection struct {
	Enabled     string `yaml:"enabled,omitempty"`
	IdleTimeout string `yaml:"idle-timeout,omitempty"`
	Port        string `yaml:"port,omitempty"`
	EventLog    string `yaml:"event-log,omitempty"`
}

// configDir returns the XDG config directory for pod.
func configDir() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("home dir: %w", err)
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "pod"), nil
}

// configPath returns the full path to the config file.
func configPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yaml"), nil
}

// Load reads the pod configuration, applying defaults for any
// missing fields.
func Load() (*Config, error) {
	cfg := applyDefaults()
	path, err := configPath()
	if err != nil {
		return nil, fmt.Errorf("config path: %w", err)
	}
	err = kitconfig.Load(cfg, kitconfig.Options{
		UserConfigPath: path,
	})
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	return cfg, nil
}

// applyDefaults returns a Config with all default values set.
func applyDefaults() *Config {
	return &Config{
		Pod: podSection{
			Name: nameSection{
				Dict: defaults[KeyNameDict],
				Fmt:  defaults[KeyNameFmt],
			},
		},
		Launch: launchSection{Tool: defaults[KeyLaunchTool]},
		VLLM:   vllmSection{Build: defaults[KeyVLLMBuild]},
		Env:    envSection{Sync: defaults[KeyEnvSync]},
		ComputerUse: computerUseSection{
			Enabled:     defaults[KeyComputerUseEnabled],
			IdleTimeout: defaults[KeyComputerUseIdleTimeout],
			Port:        defaults[KeyComputerUsePort],
		},
	}
}

// Init bootstraps the config file with defaults. Existing values
// are preserved (idempotent).
func Init() error {
	path, err := configPath()
	if err != nil {
		return err
	}
	// Load existing config (defaults fill gaps).
	cfg := applyDefaults()
	if err := kitconfig.Load(cfg, kitconfig.Options{
		UserConfigPath: path,
	}); err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	return save(cfg, path)
}

// Get returns the value for a dot-separated config key.
func Get(key string) (string, error) {
	cfg, err := Load()
	if err != nil {
		return "", err
	}
	v, ok := getField(cfg, key)
	if !ok {
		return "", fmt.Errorf("unknown config key: %q", key)
	}
	return v, nil
}

// Set writes a dot-separated config key to the given value.
func Set(key, value string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	if err := setField(cfg, key, value); err != nil {
		return err
	}
	path, err := configPath()
	if err != nil {
		return err
	}
	return save(cfg, path)
}

// List returns all config key-value pairs sorted by key.
func List() ([][2]string, error) {
	cfg, err := Load()
	if err != nil {
		return nil, err
	}
	pairs := allFields(cfg)
	sort.Slice(pairs, func(i, j int) bool {
		return pairs[i][0] < pairs[j][0]
	})
	return pairs, nil
}

// save writes the config struct to the given path as YAML.
func save(cfg *Config, path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	return os.WriteFile(path, data, 0o644)
}

// getField reads a config value by dot-path.
func getField(cfg *Config, key string) (string, bool) {
	switch key {
	case KeyNameDict:
		return cfg.Pod.Name.Dict, true
	case KeyNameFmt:
		return cfg.Pod.Name.Fmt, true
	case KeyLaunchTool:
		return cfg.Launch.Tool, true
	case KeyVLLMBuild:
		return cfg.VLLM.Build, true
	case KeyEnvSync:
		return cfg.Env.Sync, true
	case KeyComputerUseEnabled:
		return cfg.ComputerUse.Enabled, true
	case KeyComputerUseIdleTimeout:
		return cfg.ComputerUse.IdleTimeout, true
	case KeyComputerUsePort:
		return cfg.ComputerUse.Port, true
	case KeyComputerUseEventLog:
		return cfg.ComputerUse.EventLog, true
	default:
		return "", false
	}
}

// setField writes a config value by dot-path. Returns an error
// for unknown keys or invalid values.
func setField(cfg *Config, key, value string) error {
	switch key {
	case KeyNameDict:
		cfg.Pod.Name.Dict = value
	case KeyNameFmt:
		cfg.Pod.Name.Fmt = value
	case KeyLaunchTool:
		cfg.Launch.Tool = value
	case KeyVLLMBuild:
		cfg.VLLM.Build = value
	case KeyEnvSync:
		v, err := parseBoolValue(key, value)
		if err != nil {
			return err
		}
		cfg.Env.Sync = v
	case KeyComputerUseEnabled:
		v, err := parseBoolValue(key, value)
		if err != nil {
			return err
		}
		cfg.ComputerUse.Enabled = v
	case KeyComputerUseIdleTimeout:
		v, err := parseNonNegativeIntValue(key, value)
		if err != nil {
			return err
		}
		cfg.ComputerUse.IdleTimeout = v
	case KeyComputerUseEventLog:
		cfg.ComputerUse.EventLog = value
	case KeyComputerUsePort:
		v, err := parseNonNegativeIntValue(key, value)
		if err != nil {
			return err
		}
		cfg.ComputerUse.Port = v
	default:
		return fmt.Errorf(
			"unknown config key: %q", key)
	}
	return nil
}

// parseBoolValue normalises a bool-ish setting to "true"/"false"
// and rejects anything else.
func parseBoolValue(key, value string) (string, error) {
	v := strings.ToLower(value)
	if v != "true" && v != "false" {
		return "", fmt.Errorf(
			"invalid boolean value for %q: %q (want true or false)",
			key, value)
	}
	return v, nil
}

// parseNonNegativeIntValue normalises an integer setting and
// rejects non-numeric or negative input.
func parseNonNegativeIntValue(key, value string) (string, error) {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return "", fmt.Errorf(
			"invalid integer value for %q: %q", key, value)
	}
	if n < 0 {
		return "", fmt.Errorf(
			"invalid value for %q: %q must not be negative",
			key, value)
	}
	return strconv.Itoa(n), nil
}

// allFields returns every config key-value pair.
func allFields(cfg *Config) [][2]string {
	return [][2]string{
		{KeyComputerUseEnabled, cfg.ComputerUse.Enabled},
		{KeyComputerUseIdleTimeout, cfg.ComputerUse.IdleTimeout},
		{KeyComputerUseEventLog, cfg.ComputerUse.EventLog},
		{KeyComputerUsePort, cfg.ComputerUse.Port},
		{KeyEnvSync, cfg.Env.Sync},
		{KeyLaunchTool, cfg.Launch.Tool},
		{KeyNameDict, cfg.Pod.Name.Dict},
		{KeyNameFmt, cfg.Pod.Name.Fmt},
		{KeyVLLMBuild, cfg.VLLM.Build},
	}
}

// GetBool is a convenience for reading boolean config values.
func GetBool(key string) (bool, error) {
	v, err := Get(key)
	if err != nil {
		return false, err
	}
	return strconv.ParseBool(v)
}

// GetInt is a convenience for reading integer config values.
func GetInt(key string) (int, error) {
	v, err := Get(key)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf(
			"invalid integer value for %q: %q", key, v)
	}
	return n, nil
}

package ssh

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"hop.top/pod/internal/domain"
)

// validPodName matches safe pod names for SSH config.
var validPodName = regexp.MustCompile(
	`^[a-zA-Z0-9._-]+$`,
)

const (
	markerStart = "# pod-managed-start"
	markerEnd   = "# pod-managed-end"
	hostPrefix  = "pod-"
)

// ConfigManager reads and writes SSH config entries for pods
// inside a managed block delimited by marker comments.
type ConfigManager struct {
	// Path to ~/.ssh/config (overridable for tests).
	Path string
}

// NewConfigManager returns a manager targeting the default
// SSH config path.
func NewConfigManager() (*ConfigManager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf(
			"resolve home dir: %w", err,
		)
	}
	return &ConfigManager{
		Path: filepath.Join(home, ".ssh", "config"),
	}, nil
}

// Upsert adds or updates the SSH config entry for a pod.
// It preserves all content outside the managed block.
func (m *ConfigManager) Upsert(
	pod *domain.Pod, cfg *domain.SSHConfig,
) error {
	if !validPodName.MatchString(pod.Name) {
		return fmt.Errorf(
			"invalid pod name for SSH config: %q",
			pod.Name,
		)
	}

	content, err := m.readOrCreate()
	if err != nil {
		return err
	}

	before, managed, after := m.splitBlocks(content)
	entries := m.parseEntries(managed)

	host := hostPrefix + pod.Name
	entries[host] = m.buildEntry(host, cfg)

	managed = m.renderEntries(entries)
	return m.write(before, managed, after)
}

// Remove deletes the SSH config entry for a pod. No-op if
// absent.
func (m *ConfigManager) Remove(pod *domain.Pod) error {
	content, err := m.readFile()
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	before, managed, after := m.splitBlocks(content)
	entries := m.parseEntries(managed)

	host := hostPrefix + pod.Name
	delete(entries, host)

	managed = m.renderEntries(entries)
	return m.write(before, managed, after)
}

// readOrCreate reads the SSH config or creates the parent
// directory and returns empty content.
func (m *ConfigManager) readOrCreate() (string, error) {
	content, err := m.readFile()
	if err != nil {
		if os.IsNotExist(err) {
			dir := filepath.Dir(m.Path)
			if mkErr := os.MkdirAll(dir, 0700); mkErr != nil {
				return "", mkErr
			}
			return "", nil
		}
		return "", err
	}
	return content, nil
}

func (m *ConfigManager) readFile() (string, error) {
	data, err := os.ReadFile(m.Path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// splitBlocks separates content into before-managed,
// managed, and after-managed sections.
func (m *ConfigManager) splitBlocks(
	content string,
) (before, managed, after string) {
	startIdx := strings.Index(content, markerStart)
	if startIdx == -1 {
		return content, "", ""
	}

	endIdx := strings.Index(
		content[startIdx:], markerEnd,
	)
	if endIdx == -1 {
		return content, "", ""
	}
	endIdx += startIdx

	before = content[:startIdx]
	// skip past markerStart line
	mStart := startIdx + len(markerStart)
	if mStart < len(content) && content[mStart] == '\n' {
		mStart++
	}
	managed = content[mStart:endIdx]
	// skip past markerEnd line
	mEnd := endIdx + len(markerEnd)
	if mEnd < len(content) && content[mEnd] == '\n' {
		mEnd++
	}
	after = content[mEnd:]

	return before, managed, after
}

// parseEntries extracts Host blocks from the managed
// section keyed by host alias.
func (m *ConfigManager) parseEntries(
	managed string,
) map[string]string {
	entries := make(map[string]string)
	if strings.TrimSpace(managed) == "" {
		return entries
	}

	lines := strings.Split(managed, "\n")
	var currentHost string
	var block []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Host ") {
			if currentHost != "" {
				entries[currentHost] = strings.Join(
					block, "\n",
				)
			}
			currentHost = strings.TrimPrefix(trimmed, "Host ")
			block = []string{line}
		} else if currentHost != "" {
			block = append(block, line)
		}
	}
	if currentHost != "" {
		entries[currentHost] = strings.Join(block, "\n")
	}

	return entries
}

// buildEntry creates the SSH config block for a pod.
func (m *ConfigManager) buildEntry(
	host string, cfg *domain.SSHConfig,
) string {
	port := cfg.Port
	if port == 0 {
		port = 22
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Host %s\n", host)
	fmt.Fprintf(&b, "  HostName %s\n", cfg.Host)
	if cfg.User != "" {
		fmt.Fprintf(&b, "  User %s\n", cfg.User)
	}
	fmt.Fprintf(&b, "  Port %d\n", port)
	if cfg.KeyPath != "" {
		fmt.Fprintf(&b, "  IdentityFile %s\n", cfg.KeyPath)
	}
	if cfg.ProxyCommand != "" {
		fmt.Fprintf(&b, "  ProxyCommand %s\n", cfg.ProxyCommand)
	}
	if cfg.KnownHostsFile == "" {
		b.WriteString("  StrictHostKeyChecking no\n")
		b.WriteString("  UserKnownHostsFile /dev/null")
		return b.String()
	}
	policy := cfg.HostKeyPolicy
	if policy == "" {
		policy = "yes"
	}
	fmt.Fprintf(&b, "  StrictHostKeyChecking %s\n", policy)
	if cfg.HostKeyAlias != "" {
		fmt.Fprintf(&b, "  HostKeyAlias %s\n", cfg.HostKeyAlias)
	}
	kh := cfg.KnownHostsFile
	if strings.ContainsAny(kh, " \t") {
		kh = `"` + kh + `"`
	}
	fmt.Fprintf(&b, "  UserKnownHostsFile %s", kh)
	return b.String()
}

// renderEntries joins all entries back into the managed
// block content.
func (m *ConfigManager) renderEntries(
	entries map[string]string,
) string {
	if len(entries) == 0 {
		return ""
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var parts []string
	for _, k := range keys {
		parts = append(parts, entries[k])
	}
	return strings.Join(parts, "\n")
}

// write atomically writes the SSH config via a temp file.
func (m *ConfigManager) write(
	before, managed, after string,
) error {
	var b strings.Builder
	b.WriteString(strings.TrimRight(before, "\n"))
	if b.Len() > 0 {
		b.WriteString("\n\n")
	}
	b.WriteString(markerStart + "\n")
	if managed != "" {
		b.WriteString(managed + "\n")
	}
	b.WriteString(markerEnd + "\n")
	if trimmed := strings.TrimLeft(after, "\n"); trimmed != "" {
		b.WriteString("\n" + trimmed)
	}

	dir := filepath.Dir(m.Path)
	tmp, err := os.CreateTemp(dir, ".ssh-config-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()

	if _, err := tmp.WriteString(b.String()); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}

	return os.Rename(tmpPath, m.Path)
}

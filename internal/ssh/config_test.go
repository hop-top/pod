package ssh

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

func testPod(name string) *domain.Pod {
	return &domain.Pod{ID: "test-id", Name: name}
}

func testSSHConfig() *domain.SSHConfig {
	return &domain.SSHConfig{
		Host:    "10.0.0.1",
		Port:    22,
		User:    "ubuntu",
		KeyPath: "/home/user/.ssh/id_rsa",
	}
}

func newTestConfigManager(t *testing.T) *ConfigManager {
	t.Helper()
	dir := t.TempDir()
	return &ConfigManager{
		Path: filepath.Join(dir, ".ssh", "config"),
	}
}

func readConfig(t *testing.T, m *ConfigManager) string {
	t.Helper()
	data, err := os.ReadFile(m.Path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	return string(data)
}

func TestConfigManager_Upsert_CreatesFile(t *testing.T) {
	m := newTestConfigManager(t)
	pod := testPod("quiet-raven")
	cfg := testSSHConfig()

	if err := m.Upsert(pod, cfg); err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	content := readConfig(t, m)
	if !strings.Contains(content, "Host pod-quiet-raven") {
		t.Error("missing Host entry")
	}
	if !strings.Contains(content, "HostName 10.0.0.1") {
		t.Error("missing HostName")
	}
	if !strings.Contains(content, markerStart) {
		t.Error("missing start marker")
	}
	if !strings.Contains(content, markerEnd) {
		t.Error("missing end marker")
	}
}

func TestConfigManager_Upsert_UpdatesExisting(t *testing.T) {
	m := newTestConfigManager(t)
	pod := testPod("quiet-raven")

	cfg1 := &domain.SSHConfig{
		Host: "10.0.0.1", Port: 22,
		User: "ubuntu", KeyPath: "/tmp/key1",
	}
	if err := m.Upsert(pod, cfg1); err != nil {
		t.Fatalf("first Upsert: %v", err)
	}

	cfg2 := &domain.SSHConfig{
		Host: "10.0.0.2", Port: 2222,
		User: "root", KeyPath: "/tmp/key2",
	}
	if err := m.Upsert(pod, cfg2); err != nil {
		t.Fatalf("second Upsert: %v", err)
	}

	content := readConfig(t, m)
	if strings.Contains(content, "10.0.0.1") {
		t.Error("old HostName still present")
	}
	if !strings.Contains(content, "HostName 10.0.0.2") {
		t.Error("new HostName missing")
	}
	if !strings.Contains(content, "Port 2222") {
		t.Error("new Port missing")
	}
}

func TestConfigManager_Upsert_PreservesUserContent(
	t *testing.T,
) {
	m := newTestConfigManager(t)
	dir := filepath.Dir(m.Path)
	os.MkdirAll(dir, 0700)

	existing := "Host my-server\n  HostName 192.168.1.1\n"
	os.WriteFile(m.Path, []byte(existing), 0600)

	pod := testPod("raven")
	cfg := testSSHConfig()
	if err := m.Upsert(pod, cfg); err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	content := readConfig(t, m)
	if !strings.Contains(content, "Host my-server") {
		t.Error("user content lost")
	}
	if !strings.Contains(content, "Host pod-raven") {
		t.Error("managed entry missing")
	}
}

func TestConfigManager_Remove(t *testing.T) {
	m := newTestConfigManager(t)
	pod := testPod("quiet-raven")
	cfg := testSSHConfig()

	if err := m.Upsert(pod, cfg); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if err := m.Remove(pod); err != nil {
		t.Fatalf("Remove: %v", err)
	}

	content := readConfig(t, m)
	if strings.Contains(content, "pod-quiet-raven") {
		t.Error("entry should be removed")
	}
}

func TestConfigManager_Remove_NoFile(t *testing.T) {
	m := newTestConfigManager(t)
	pod := testPod("nonexistent")

	if err := m.Remove(pod); err != nil {
		t.Fatalf("Remove on missing file: %v", err)
	}
}

func TestConfigManager_MultiplePods(t *testing.T) {
	m := newTestConfigManager(t)
	cfg := testSSHConfig()

	pod1 := testPod("alpha")
	pod2 := testPod("bravo")

	if err := m.Upsert(pod1, cfg); err != nil {
		t.Fatalf("Upsert alpha: %v", err)
	}
	if err := m.Upsert(pod2, cfg); err != nil {
		t.Fatalf("Upsert bravo: %v", err)
	}

	content := readConfig(t, m)
	if !strings.Contains(content, "Host pod-alpha") {
		t.Error("missing pod-alpha")
	}
	if !strings.Contains(content, "Host pod-bravo") {
		t.Error("missing pod-bravo")
	}

	// remove one, keep other
	if err := m.Remove(pod1); err != nil {
		t.Fatalf("Remove alpha: %v", err)
	}
	content = readConfig(t, m)
	if strings.Contains(content, "pod-alpha") {
		t.Error("pod-alpha should be removed")
	}
	if !strings.Contains(content, "pod-bravo") {
		t.Error("pod-bravo should remain")
	}
}

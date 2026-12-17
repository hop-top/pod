package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSpec(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pod.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad_PlacementBlock(t *testing.T) {
	res, err := Load(writeSpec(t, `
name: x
provider: aws
placement:
  template: site-gpu
  template_version: $Latest
  network: subnet-0a
  firewalls: [sg-1, sg-2]
  identity_profile: role
  labels: {team: ml}
  public_ip: false
  connect: host
  connect_host: "pod-{name}.mesh"
`))
	if err != nil {
		t.Fatal(err)
	}
	p := res.Spec.Placement
	if p == nil || p.Template != "site-gpu" || p.TemplateVersion != "$Latest" ||
		p.Network != "subnet-0a" || len(p.Firewalls) != 2 || p.IdentityProfile != "role" ||
		p.Labels["team"] != "ml" || p.PublicIP == nil || *p.PublicIP ||
		p.Connect != "host" || p.ConnectHost != "pod-{name}.mesh" {
		t.Errorf("placement = %+v", p)
	}
}

func TestLoad_PlacementInvalid(t *testing.T) {
	_, err := Load(writeSpec(t, "name: x\nplacement:\n  connect: mesh\n"))
	if err == nil || !strings.Contains(err.Error(), "placement.connect") {
		t.Fatalf("err = %v", err)
	}
}

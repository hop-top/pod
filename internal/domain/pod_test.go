package domain

import (
	"testing"

	kitdomain "hop.top/kit/go/runtime/domain"
)

func TestPod_ImplementsEntity(t *testing.T) {
	var _ kitdomain.Entity = Pod{}
	p := Pod{ID: "pod-123"}
	if got := p.GetID(); got != "pod-123" {
		t.Errorf("GetID() = %q, want %q", got, "pod-123")
	}
}

func TestPodStatus_StringRoundTrip(t *testing.T) {
	tests := []struct {
		status PodStatus
		str    string
	}{
		{StatusProvisioning, "provisioning"},
		{StatusRunning, "running"},
		{StatusStopped, "stopped"},
		{StatusDestroyed, "destroyed"},
	}
	for _, tt := range tests {
		t.Run(tt.str, func(t *testing.T) {
			if got := tt.status.String(); got != tt.str {
				t.Errorf("String() = %q, want %q", got, tt.str)
			}
			parsed, err := ParsePodStatus(tt.str)
			if err != nil {
				t.Fatalf("ParsePodStatus(%q) error: %v", tt.str, err)
			}
			if parsed != tt.status {
				t.Errorf("ParsePodStatus(%q) = %d, want %d",
					tt.str, parsed, tt.status)
			}
		})
	}
}

func TestPodStatus_ParseUnknown(t *testing.T) {
	_, err := ParsePodStatus("bogus")
	if err == nil {
		t.Error("expected error for unknown status")
	}
}

func TestPodStatus_StringOutOfRange(t *testing.T) {
	s := PodStatus(99)
	got := s.String()
	if got != "PodStatus(99)" {
		t.Errorf("String() = %q, want %q", got, "PodStatus(99)")
	}
}

func TestPodStatus_StringNegative(t *testing.T) {
	s := PodStatus(-1)
	got := s.String()
	if got != "PodStatus(-1)" {
		t.Errorf("String() = %q, want %q", got, "PodStatus(-1)")
	}
}

func TestPodProvider_StringRoundTrip(t *testing.T) {
	tests := []struct {
		provider PodProvider
		str      string
	}{
		{ProviderSkyPilot, "skypilot"},
		{ProviderSSH, "ssh"},
		{ProviderMock, "mock"},
		{ProviderDaytona, "daytona"},
		{ProviderE2B, "e2b"},
		{ProviderSprites, "sprites"},
		{ProviderRunpod, "runpod"},
		{ProviderModal, "modal"},
		{ProviderExeDev, "exedev"},
		{ProviderOpenShell, "openshell"},
	}
	for _, tt := range tests {
		t.Run(tt.str, func(t *testing.T) {
			if got := tt.provider.String(); got != tt.str {
				t.Errorf("String() = %q, want %q", got, tt.str)
			}
			parsed, err := ParsePodProvider(tt.str)
			if err != nil {
				t.Fatalf("ParsePodProvider(%q) error: %v",
					tt.str, err)
			}
			if parsed != tt.provider {
				t.Errorf("ParsePodProvider(%q) = %d, want %d",
					tt.str, parsed, tt.provider)
			}
		})
	}
}

func TestPodProvider_ParseUnknown(t *testing.T) {
	_, err := ParsePodProvider("azure")
	if err == nil {
		t.Error("expected error for unknown provider")
	}
}

func TestPodProvider_StringOutOfRange(t *testing.T) {
	p := PodProvider(99)
	got := p.String()
	if got != "PodProvider(99)" {
		t.Errorf("String() = %q, want %q", got, "PodProvider(99)")
	}
}

func TestPodProvider_StringNegative(t *testing.T) {
	p := PodProvider(-1)
	got := p.String()
	if got != "PodProvider(-1)" {
		t.Errorf("String() = %q, want %q", got, "PodProvider(-1)")
	}
}

func TestPodQuery_EmbedsDomainQuery(t *testing.T) {
	q := PodQuery{
		Query:  kitdomain.Query{Limit: 10, Offset: 5},
		Status: ptrStatus(StatusRunning),
	}
	if q.Limit != 10 {
		t.Errorf("Limit = %d, want 10", q.Limit)
	}
	if q.Offset != 5 {
		t.Errorf("Offset = %d, want 5", q.Offset)
	}
	if *q.Status != StatusRunning {
		t.Errorf("Status = %v, want running", *q.Status)
	}
}

func TestPod_ZeroValue(t *testing.T) {
	var p Pod
	if p.GetID() != "" {
		t.Error("zero Pod should have empty ID")
	}
	if p.Status != StatusProvisioning {
		t.Errorf("zero Pod status = %v, want provisioning",
			p.Status)
	}
}

func ptrStatus(s PodStatus) *PodStatus { return &s }

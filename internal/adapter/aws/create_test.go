package aws

import (
	"context"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

func TestParseInstanceID(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"run-instances", `{"Instances":[{"InstanceId":"i-0abc123","State":{"Name":"pending"}}]}`, "i-0abc123"},
		{"empty", ``, ""},
		{"not json", `i-0abc`, ""},
		{"no instances", `{"Instances":[]}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseInstanceID(tc.in); got != tc.want {
				t.Errorf("parseInstanceID = %q; want %q", got, tc.want)
			}
		})
	}
}

func TestCreate_ReturnsParsedID(t *testing.T) {
	f := &connFake{stdout: `{"Instances":[{"InstanceId":"i-0def"}]}`}
	pod, _, err := New(WithRunner(f)).Create(context.Background(), poddomain.PodSpec{Name: "x"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.ID != "i-0def" || pod.Metadata["instance"] != "i-0def" {
		t.Errorf("pod = %+v", pod)
	}
	if !strings.Contains(f.line(0), "--output json") {
		t.Errorf("argv %q lacks --output json", f.line(0))
	}
}

func TestCreate_NoIDIsAnError(t *testing.T) {
	f := &connFake{stdout: `{"Instances":[]}`}
	if _, _, err := New(WithRunner(f)).Create(context.Background(), poddomain.PodSpec{Name: "x"}); err == nil {
		t.Fatal("Create succeeded without an instance id")
	}
}

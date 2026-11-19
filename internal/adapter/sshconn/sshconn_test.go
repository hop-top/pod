package sshconn

import (
	"context"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

type rec struct{ calls [][]string }

func (r *rec) Run(_ context.Context, name string, args ...string) (string, string, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return "out", "", nil
}

func line(r *rec, i int) string { return strings.Join(r.calls[i], " ") }

func TestExecUserAndKey(t *testing.T) {
	r := &rec{}
	c := New(poddomain.SSHConfig{Host: "1.2.3.4", User: "ubuntu", KeyPath: "/k"}, r)
	if _, _, err := c.Exec(context.Background(), "id"); err != nil {
		t.Fatal(err)
	}
	l := line(r, 0)
	for _, w := range []string{"ssh ", "-p 22", "-i /k", "ubuntu@1.2.3.4 id"} {
		if !strings.Contains(l, w) {
			t.Errorf("missing %q in %s", w, l)
		}
	}
}

func TestProxyAndAliasPropagate(t *testing.T) {
	r := &rec{}
	c := New(poddomain.SSHConfig{Host: "alias", ProxyCommand: "nc %h 9"}, r)
	_, _, _ = c.Exec(context.Background(), "id")
	_ = c.Upload(context.Background(), "/l", "/r")
	_ = c.Download(context.Background(), "/r", "/l")
	for i := range r.calls {
		l := line(r, i)
		if !strings.Contains(l, "ProxyCommand=nc %h 9") {
			t.Errorf("no proxy: %s", l)
		}
		if strings.Contains(l, "@") {
			t.Errorf("alias has @: %s", l)
		}
	}
	if !strings.HasSuffix(line(r, 1), "/l alias:/r") {
		t.Errorf("upload: %s", line(r, 1))
	}
}

func TestForwardArgs(t *testing.T) {
	r := &rec{}
	c := New(poddomain.SSHConfig{Host: "h", User: "u"}, r)
	cl, err := c.Forward(context.Background(), 8080, 80)
	if err != nil {
		t.Fatal(err)
	}
	_ = cl.Close()
	if !c.CanForward() {
		t.Error("CanForward false")
	}
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"ec2-1.compute.aws.com\t1.2.3.4\n": "ec2-1.compute.aws.com",
		"None\t1.2.3.4":                    "1.2.3.4",
		"None None":                        "",
		"":                                 "",
		"  5.6.7.8\n":                      "5.6.7.8",
	} {
		if got := Address(in); got != want {
			t.Errorf("Address(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestValidID(t *testing.T) {
	if ValidID("i-0abc") != nil || ValidID("web-1") != nil {
		t.Error("good ids rejected")
	}
	for _, bad := range []string{"", "--x", "a b"} {
		if ValidID(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

package svcreg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"hop.top/pod/internal/svcreg"
)

func entry(instance string) svcreg.Entry {
	return svcreg.Entry{
		Tool:        "hsd",
		Instance:    instance,
		Kind:        svcreg.KindRemote,
		Transport:   svcreg.TransportUnix,
		Address:     "/tmp/pod/hsd.sock",
		TokenRef:    "file:///tmp/pod/token",
		PublishedAt: time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC),
		Owner:       svcreg.Owner{PID: 4242, Forwarder: "ssh"},
	}
}

func store(t *testing.T) *svcreg.Store {
	t.Helper()
	return svcreg.NewStore(filepath.Join(t.TempDir(), "registry", "registry.json"))
}

func TestUpsertWritesSpecShape(t *testing.T) {
	s := store(t)
	if err := s.Upsert(entry("alpha/devcontainer")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Version int              `json:"version"`
		Entries []map[string]any `json:"entries"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != 1 || len(doc.Entries) != 1 {
		t.Fatalf("doc = %s", raw)
	}
	e := doc.Entries[0]
	for k, want := range map[string]any{
		"tool": "hsd", "instance": "alpha/devcontainer", "kind": "remote",
		"transport": "unix", "address": "/tmp/pod/hsd.sock",
		"token_ref": "file:///tmp/pod/token",
	} {
		if e[k] != want {
			t.Errorf("%s = %v, want %v", k, e[k], want)
		}
	}
	owner := e["owner"].(map[string]any)
	if owner["pid"].(float64) != 4242 || owner["forwarder"] != "ssh" {
		t.Errorf("owner = %v", owner)
	}
}

func TestModes(t *testing.T) {
	s := store(t)
	if err := s.Upsert(entry("a/devcontainer")); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(s.Path())
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %o", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(s.Path()))
	if di.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %o", di.Mode().Perm())
	}
}

func TestUpsertReplacesSameKeyKeepsOthersSorted(t *testing.T) {
	s := store(t)
	for _, in := range []string{"b/devcontainer", "a/devcontainer"} {
		if err := s.Upsert(entry(in)); err != nil {
			t.Fatal(err)
		}
	}
	e := entry("a/devcontainer")
	e.Address = "/tmp/other.sock"
	if err := s.Upsert(e); err != nil {
		t.Fatal(err)
	}
	r, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Entries) != 2 || r.Entries[0].Instance != "a/devcontainer" ||
		r.Entries[0].Address != "/tmp/other.sock" ||
		r.Entries[1].Instance != "b/devcontainer" {
		t.Fatalf("entries = %+v", r.Entries)
	}
}

func TestRemove(t *testing.T) {
	s := store(t)
	_ = s.Upsert(entry("a/devcontainer"))
	_ = s.Upsert(entry("b/devcontainer"))
	found, err := s.Remove("hsd", "a/devcontainer")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	found, err = s.Remove("hsd", "a/devcontainer")
	if err != nil || found {
		t.Fatalf("second remove: found=%v err=%v", found, err)
	}
	r, _ := s.Read()
	if len(r.Entries) != 1 || r.Entries[0].Instance != "b/devcontainer" {
		t.Fatalf("entries = %+v", r.Entries)
	}
}

func TestMissingFileIsEmpty(t *testing.T) {
	r, err := store(t).Read()
	if err != nil || len(r.Entries) != 0 {
		t.Fatalf("r=%+v err=%v", r, err)
	}
}

func TestRemoveOnMissingFileWritesNothing(t *testing.T) {
	s := store(t)
	found, err := s.Remove("hsd", "x/y")
	if err != nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if _, err := os.Stat(s.Path()); err == nil {
		t.Error("remove created a registry file")
	}
}

func TestValidateRejects(t *testing.T) {
	cases := map[string]func(*svcreg.Entry){
		"bad tool":            func(e *svcreg.Entry) { e.Tool = "HSD" },
		"bad instance":        func(e *svcreg.Entry) { e.Instance = "/x" },
		"bad kind":            func(e *svcreg.Entry) { e.Kind = "x" },
		"relative unix path":  func(e *svcreg.Entry) { e.Address = "hsd.sock" },
		"inline token":        func(e *svcreg.Entry) { e.TokenRef = "hsd_abcdef" },
		"unknown scheme":      func(e *svcreg.Entry) { e.TokenRef = "https://x/y" },
		"relative file ref":   func(e *svcreg.Entry) { e.TokenRef = "file://x/y" },
		"no owner no expiry":  func(e *svcreg.Entry) { e.Owner = svcreg.Owner{} },
		"zero published_at":   func(e *svcreg.Entry) { e.PublishedAt = time.Time{} },
		"nonloopback no tls":  func(e *svcreg.Entry) { e.Transport = svcreg.TransportTCP; e.Address = "10.0.0.2:80" },
		"tls on unix":         func(e *svcreg.Entry) { e.TLS = true },
		"dek_path no slash":   func(e *svcreg.Entry) { e.DekPath = "v1/dek" },
		"bad health":          func(e *svcreg.Entry) { e.Health.Status = "great" },
		"negative pid":        func(e *svcreg.Entry) { e.Owner.PID = -1 },
		"empty token payload": func(e *svcreg.Entry) { e.TokenRef = "file:" },
	}
	for name, mut := range cases {
		e := entry("a/devcontainer")
		mut(&e)
		if err := e.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestInvalidEntryLeavesFileUntouched(t *testing.T) {
	s := store(t)
	_ = s.Upsert(entry("a/devcontainer"))
	before, _ := os.ReadFile(s.Path())
	bad := entry("b/devcontainer")
	bad.TokenRef = "hsd_secretvalue"
	if err := s.Upsert(bad); err == nil {
		t.Fatal("accepted bare token")
	}
	after, _ := os.ReadFile(s.Path())
	if string(before) != string(after) {
		t.Error("file changed")
	}
	if strings.Contains(string(after), "hsd_secretvalue") {
		t.Error("secret reached the file")
	}
}

func TestReadSkipsInvalidAndRejectsNewerVersion(t *testing.T) {
	s := store(t)
	if err := os.MkdirAll(filepath.Dir(s.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	doc := `{"version":1,"entries":[{"tool":"HSD"},` +
		`{"tool":"hsd","instance":"a/b","kind":"remote","transport":"unix",` +
		`"address":"/s","published_at":"2026-11-19T10:00:00Z","owner":{"pid":1},"future":1}]}`
	if err := os.WriteFile(s.Path(), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := s.Read()
	if err != nil || len(r.Entries) != 1 || len(r.Skipped) != 1 {
		t.Fatalf("r=%+v err=%v", r, err)
	}
	if err := os.WriteFile(s.Path(), []byte(`{"version":2,"entries":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(); err == nil {
		t.Error("newer version accepted")
	}
}

func TestConcurrentWritersLoseNothing(t *testing.T) {
	s := store(t)
	var wg sync.WaitGroup
	const n = 12
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A second Store on the same path models a second process.
			st := svcreg.NewStore(s.Path())
			in := "p" + string(rune('a'+i)) + "/devcontainer"
			if err := st.Upsert(entry(in)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	r, err := s.Read()
	if err != nil || len(r.Entries) != n {
		t.Fatalf("entries=%d err=%v", len(r.Entries), err)
	}
}

func TestNoTempFilesLeft(t *testing.T) {
	s := store(t)
	_ = s.Upsert(entry("a/devcontainer"))
	_, _ = s.Remove("hsd", "a/devcontainer")
	ents, _ := os.ReadDir(filepath.Dir(s.Path()))
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("leftover %s", e.Name())
		}
	}
}

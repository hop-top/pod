package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"hop.top/kit/go/core/xdg"
)

// SecretStore keeps each pod's declared secrets: names, harnesses and
// source references. Never values. One 0600 JSON file per pod in a
// 0700 directory.
type SecretStore struct{ Dir string }

// DefaultSecretStore is <XDG state>/pod/secrets.
func DefaultSecretStore() (*SecretStore, error) {
	st, err := xdg.StateDir("pod")
	if err != nil {
		return nil, err
	}
	return &SecretStore{Dir: filepath.Join(st, "secrets")}, nil
}

type secretFile struct {
	Pod     string           `json:"pod"`
	Secrets []DeclaredSecret `json:"secrets"`
}

func (s *SecretStore) path(pod string) (string, error) {
	if pod == "" || unsafeName.ReplaceAllString(pod, "-") != pod {
		return "", fmt.Errorf("invalid pod name %q for the secret store", pod)
	}
	return filepath.Join(s.Dir, pod+".json"), nil
}

// Load returns the pod's declared secrets, each re-validated: a file
// edited by hand to name an undeclared env or a rotating-login source
// is refused, not skipped.
func (s *SecretStore) Load(pod string) ([]DeclaredSecret, error) {
	p, err := s.path(pod)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f secretFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("secret store %s: %w", p, err)
	}
	if err := validateDeclared(f.Secrets); err != nil {
		return nil, fmt.Errorf("secret store %s: %w", p, err)
	}
	return f.Secrets, nil
}

func (s *SecretStore) save(pod string, ds []DeclaredSecret) error {
	p, err := s.path(pod)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(s.Dir, 0o700); err != nil {
		return err
	}
	sort.Slice(ds, func(i, j int) bool {
		if ds[i].Harness != ds[j].Harness {
			return ds[i].Harness < ds[j].Harness
		}
		return ds[i].Env < ds[j].Env
	})
	b, err := json.MarshalIndent(secretFile{Pod: pod, Secrets: ds}, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Put adds or replaces the declaration for harness/env.
func (s *SecretStore) Put(pod string, d DeclaredSecret) error {
	if err := d.Validate(); err != nil {
		return err
	}
	ds, err := s.Load(pod)
	if err != nil {
		return err
	}
	out := ds[:0:0]
	for _, e := range ds {
		if e.Harness != d.Harness || e.Env != d.Env {
			out = append(out, e)
		}
	}
	return s.save(pod, append(out, d))
}

// Remove drops the declaration; it reports whether one existed.
func (s *SecretStore) Remove(pod, harness, env string) (bool, error) {
	ds, err := s.Load(pod)
	if err != nil {
		return false, err
	}
	out := ds[:0:0]
	found := false
	for _, e := range ds {
		if e.Harness == harness && e.Env == env {
			found = true
			continue
		}
		out = append(out, e)
	}
	if !found {
		return false, nil
	}
	return true, s.save(pod, out)
}

// SessionCredential is the session-spec shape hsd takes: the env name
// and the file holding its value. The path is the only thing that
// crosses into a spec.
type SessionCredential struct {
	Env  string `json:"env"`
	File string `json:"file"`
}

// SessionCredentials is the credentials list for a session of harness.
func SessionCredentials(ds []DeclaredSecret, harness string) []SessionCredential {
	out := []SessionCredential{}
	for _, d := range ds {
		if d.Harness == harness {
			out = append(out, SessionCredential{Env: d.Env, File: d.Path()})
		}
	}
	return out
}

// Pods lists the pods that have a declaration file, sorted.
func (s *SecretStore) Pods() ([]string, error) {
	ents, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if n, ok := strings.CutSuffix(e.Name(), ".json"); ok && !e.IsDir() {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out, nil
}

// Package svcreg writes entries into hop's service registry file.
//
// It implements only the writer half of the registry format (JSON
// file, exclusive flock on a sibling lock file, atomic replace, token
// references never values) so pod can publish the forwarded endpoint
// of a sandbox supervisor without importing hop's internal package.
// The format is owned by hop (docs/dev/service-registry-format.md in
// the hop repo); this copy follows version 1.
//
// This package is a stopgap: when the registry format moves to a
// shared module, delete it and import that instead.
package svcreg

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Version is the registry file schema version this writer targets.
const Version = 1

type (
	Kind      string
	Transport string
	Status    string
)

const (
	KindLocal  Kind = "local"
	KindRemote Kind = "remote"

	TransportUnix Transport = "unix"
	TransportTCP  Transport = "tcp"

	HealthUp      Status = "up"
	HealthDown    Status = "down"
	HealthUnknown Status = "unknown"
)

// Health is advisory only.
type Health struct {
	Status    Status    `json:"status"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
}

// Owner is the process that keeps the entry true: for a forwarded
// remote endpoint, the tunnel.
type Owner struct {
	PID       int    `json:"pid,omitempty"`
	Host      string `json:"host,omitempty"`
	Forwarder string `json:"forwarder,omitempty"`
}

// Entry is one service instance; (Tool, Instance) is the key.
type Entry struct {
	Tool        string     `json:"tool"`
	Instance    string     `json:"instance"`
	Kind        Kind       `json:"kind"`
	Transport   Transport  `json:"transport"`
	Address     string     `json:"address"`
	TLS         bool       `json:"tls,omitempty"`
	DekPath     string     `json:"dek_path,omitempty"`
	TokenRef    string     `json:"token_ref,omitempty"`
	Health      Health     `json:"health,omitzero"`
	PublishedAt time.Time  `json:"published_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	Owner       Owner      `json:"owner,omitzero"`
}

var (
	toolRe     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	instanceRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)
	envRe      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Validate checks the entry against the format rules.
func (e Entry) Validate() error {
	if !toolRe.MatchString(e.Tool) {
		return fmt.Errorf("tool %q: want [a-z][a-z0-9-]*", e.Tool)
	}
	if !instanceRe.MatchString(e.Instance) {
		return fmt.Errorf("instance %q: want [A-Za-z0-9][A-Za-z0-9._/-]*", e.Instance)
	}
	if e.Kind != KindLocal && e.Kind != KindRemote {
		return fmt.Errorf("kind %q: want local|remote", e.Kind)
	}
	if err := e.validateAddress(); err != nil {
		return err
	}
	if e.DekPath != "" && !strings.HasPrefix(e.DekPath, "/") {
		return fmt.Errorf("dek_path %q: must start with /", e.DekPath)
	}
	if e.TokenRef != "" {
		if err := ValidateTokenRef(e.TokenRef); err != nil {
			return err
		}
	}
	switch e.Health.Status {
	case "", HealthUp, HealthDown, HealthUnknown:
	default:
		return fmt.Errorf("health.status %q: want up|down|unknown", e.Health.Status)
	}
	if e.PublishedAt.IsZero() {
		return errors.New("published_at required")
	}
	if e.Owner.PID < 0 {
		return errors.New("owner.pid negative")
	}
	if e.Owner.PID == 0 && e.ExpiresAt == nil {
		return errors.New("owner.pid or expires_at required: entry would never go stale")
	}
	return nil
}

func (e Entry) validateAddress() error {
	switch e.Transport {
	case TransportUnix:
		if !strings.HasPrefix(e.Address, "/") {
			return fmt.Errorf("address %q: unix path must be absolute", e.Address)
		}
		if e.TLS {
			return errors.New("tls not applicable to unix transport")
		}
	case TransportTCP:
		host, port, err := net.SplitHostPort(e.Address)
		if err != nil || host == "" || port == "" {
			return fmt.Errorf("address %q: want host:port", e.Address)
		}
		if !e.TLS && !isLoopback(host) {
			return fmt.Errorf("address %q: non-loopback tcp requires tls", e.Address)
		}
	default:
		return fmt.Errorf("transport %q: want unix|tcp", e.Transport)
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ValidateTokenRef accepts references only (file:///abs, env:NAME,
// keychain:svc/acct, aps:profile/key); a bare value is rejected so a
// secret cannot land in the file by mistake. The error never echoes
// the rejected string.
func ValidateTokenRef(ref string) error {
	scheme, rest, ok := strings.Cut(ref, ":")
	if !ok || rest == "" {
		return errors.New("token_ref: want <scheme>:<ref>, never a token value")
	}
	switch scheme {
	case "file":
		if !strings.HasPrefix(rest, "///") {
			return errors.New("token_ref: file ref must be file:///absolute/path")
		}
	case "env":
		if !envRe.MatchString(rest) {
			return errors.New("token_ref: env ref must be a variable name")
		}
	case "keychain", "aps":
		if strings.HasPrefix(rest, "//") {
			return fmt.Errorf("token_ref: bad %s ref", scheme)
		}
	default:
		return errors.New("token_ref: scheme not one of file, env, keychain, aps")
	}
	return nil
}

// FileRef is the file:/// token reference for an absolute path.
func FileRef(abs string) string { return "file://" + abs }

// Registry is the decoded file.
type Registry struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
	// Skipped counts invalid or duplicate entries dropped by Read.
	Skipped []error `json:"-"`
}

// Get returns one instance.
func (r *Registry) Get(tool, instance string) (Entry, bool) {
	for _, e := range r.Entries {
		if e.Tool == tool && e.Instance == instance {
			return e, true
		}
	}
	return Entry{}, false
}

// ErrUnsupportedVersion: the file is newer than this writer.
var ErrUnsupportedVersion = errors.New("svcreg: unsupported registry version")

// Store reads and writes one registry file. Writers serialise on an
// exclusive lock on <path>.lock, re-read inside the lock, then replace
// the file atomically. Readers take no lock.
type Store struct{ path string }

// NewStore returns a store on path.
func NewStore(path string) *Store { return &Store{path: path} }

// Path is the registry file path.
func (s *Store) Path() string { return s.path }

// Read decodes the file. A missing file is an empty registry; invalid
// entries are skipped and listed in Skipped.
func (s *Store) Read() (*Registry, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Registry{Version: Version}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read registry: %w", err)
	}
	var raw struct {
		Version int               `json:"version"`
		Entries []json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse registry: %w", err)
	}
	if raw.Version < 1 {
		return nil, errors.New("parse registry: version missing")
	}
	if raw.Version > Version {
		return nil, fmt.Errorf("%w: %d > %d", ErrUnsupportedVersion, raw.Version, Version)
	}
	r := &Registry{Version: raw.Version}
	seen := map[[2]string]bool{}
	for _, rm := range raw.Entries {
		var e Entry
		if err := json.Unmarshal(rm, &e); err != nil {
			r.Skipped = append(r.Skipped, err)
			continue
		}
		if err := e.Validate(); err != nil {
			r.Skipped = append(r.Skipped, err)
			continue
		}
		k := [2]string{e.Tool, e.Instance}
		if seen[k] {
			r.Skipped = append(r.Skipped, errors.New("duplicate (tool, instance)"))
			continue
		}
		seen[k] = true
		r.Entries = append(r.Entries, e)
	}
	return r, nil
}

// Upsert validates and inserts or replaces by (tool, instance). An
// invalid entry leaves the file untouched.
func (s *Store) Upsert(e Entry) error {
	if err := e.Validate(); err != nil {
		return err
	}
	return s.update(func(r *Registry) bool {
		for i := range r.Entries {
			if r.Entries[i].Tool == e.Tool && r.Entries[i].Instance == e.Instance {
				r.Entries[i] = e
				return true
			}
		}
		r.Entries = append(r.Entries, e)
		return true
	})
}

// Remove deletes one instance and reports whether it existed. A
// missing entry writes nothing.
func (s *Store) Remove(tool, instance string) (bool, error) {
	var found bool
	err := s.update(func(r *Registry) bool {
		out := r.Entries[:0]
		for _, e := range r.Entries {
			if e.Tool == tool && e.Instance == instance {
				found = true
				continue
			}
			out = append(out, e)
		}
		r.Entries = out
		return found
	})
	return found, err
}

func (s *Store) update(mutate func(*Registry) bool) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("mkdir registry: %w", err)
	}
	unlock, err := lockFile(s.path + ".lock")
	if err != nil {
		return fmt.Errorf("lock registry: %w", err)
	}
	defer unlock()
	r, err := s.Read()
	if err != nil {
		return err
	}
	if !mutate(r) {
		return nil
	}
	return s.write(r)
}

func (s *Store) write(r *Registry) error {
	sort.Slice(r.Entries, func(i, j int) bool {
		a, b := r.Entries[i], r.Entries[j]
		if a.Tool != b.Tool {
			return a.Tool < b.Tool
		}
		return a.Instance < b.Instance
	})
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	r.Version = Version
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal registry: %w", err)
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create tmp: %w", err)
	}
	name := tmp.Name()
	fail := func(err error) error { tmp.Close(); os.Remove(name); return err }
	if err := tmp.Chmod(0o600); err != nil {
		return fail(err)
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, s.path); err != nil {
		os.Remove(name)
		return fmt.Errorf("rename: %w", err)
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

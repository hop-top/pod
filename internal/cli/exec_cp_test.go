package cli_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
)

type recordedUpload struct {
	local      string
	remote     string
	tarEntries map[string]string
}

type recordedDownload struct {
	remote string
	local  string
}

type execCpConnector struct {
	mu        sync.Mutex
	execCmds  []string
	uploads   []recordedUpload
	downloads []recordedDownload

	execFn     func(ctx context.Context, cmd string) (string, string, error)
	uploadFn   func(ctx context.Context, local, remote string) error
	downloadFn func(ctx context.Context, remote, local string) error
}

func (c *execCpConnector) Exec(ctx context.Context, cmd string) (string, string, error) {
	c.mu.Lock()
	c.execCmds = append(c.execCmds, cmd)
	fn := c.execFn
	c.mu.Unlock()
	if fn != nil {
		return fn(ctx, cmd)
	}
	return "ok\n", "", nil
}

func (c *execCpConnector) Upload(ctx context.Context, local, remote string) error {
	rec := recordedUpload{local: local, remote: remote}
	if strings.HasSuffix(remote, ".tar.gz") {
		if entries, err := readTarGzEntries(local); err == nil {
			rec.tarEntries = entries
		}
	}
	c.mu.Lock()
	c.uploads = append(c.uploads, rec)
	fn := c.uploadFn
	c.mu.Unlock()
	if fn != nil {
		return fn(ctx, local, remote)
	}
	return nil
}

func (c *execCpConnector) Download(ctx context.Context, remote, local string) error {
	c.mu.Lock()
	c.downloads = append(c.downloads, recordedDownload{remote: remote, local: local})
	fn := c.downloadFn
	c.mu.Unlock()
	if fn != nil {
		return fn(ctx, remote, local)
	}
	return nil
}

func (c *execCpConnector) Forward(_ context.Context, _, _ int) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

func (c *execCpConnector) SSHConfig() *domain.SSHConfig { return nil }

type execCpAdapter struct {
	*mock.Adapter
	conn *execCpConnector
}

func (a *execCpAdapter) Create(ctx context.Context, spec domain.PodSpec) (*domain.Pod, domain.Connector, error) {
	p, _, err := a.Adapter.Create(ctx, spec)
	if err != nil {
		return nil, nil, err
	}
	return p, a.conn, nil
}

func (a *execCpAdapter) Start(ctx context.Context, id string) (domain.Connector, error) {
	if _, err := a.Adapter.Start(ctx, id); err != nil {
		return nil, err
	}
	return a.conn, nil
}

func (a *execCpAdapter) Connect(ctx context.Context, id string) (domain.Connector, error) {
	if _, err := a.Adapter.Connect(ctx, id); err != nil {
		return nil, err
	}
	return a.conn, nil
}

func testExecCpApp(t *testing.T) (*cli.App, *execCpConnector) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	conn := &execCpConnector{}
	adapter := &execCpAdapter{
		Adapter: mock.New(nil, nil),
		conn:    conn,
	}
	comp, err := domain.Bootstrap(dbPath, nil, adapter)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return cli.New(comp), conn
}

func runExecCp(t *testing.T, app *cli.App, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errb bytes.Buffer
	app.Root.Cmd.SetOut(&out)
	app.Root.Cmd.SetErr(&errb)
	app.Root.Cmd.SetArgs(args)
	err = app.Root.Cmd.ExecuteContext(context.Background())
	return out.String(), errb.String(), err
}

func readTarGzEntries(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gzr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gzr.Close()
	tr := tar.NewReader(gzr)
	entries := make(map[string]string)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeReg {
			b, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			entries[hdr.Name] = string(b)
		}
	}
	return entries, nil
}

func TestExecCwdEnvAndEnvFilePrecedence(t *testing.T) {
	app, conn := testExecCpApp(t)
	if _, err := run(t, app, "create", "dev-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}

	envFile := filepath.Join(t.TempDir(), "vars.env")
	content := strings.Join([]string{
		"# comment line",
		"",
		"  # indented comment",
		"export ALPHA=from-file",
		"SHARED=from-file",
		"ZETA=plain",
	}, "\n")
	if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, err := runExecCp(t, app,
		"exec",
		"--cwd", "/work/o'reilly dir",
		"--env-file", envFile,
		"--env", "SHARED=first",
		"--env", "SHARED=second",
		"--env", "COMMA=a,b'c",
		"dev-pod", "--", "env", "-0",
	)
	if err != nil {
		t.Fatalf("exec: %v", err)
	}
	if len(conn.execCmds) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(conn.execCmds))
	}
	want := "export ALPHA='from-file'" +
		" && export COMMA='a,b'\\''c'" +
		" && export SHARED='second'" +
		" && export ZETA='plain'" +
		" && cd -- '/work/o'\\''reilly dir'" +
		" && 'env' '-0'"
	if conn.execCmds[0] != want {
		t.Fatalf("cmdStr =\n  %s\nwant:\n  %s", conn.execCmds[0], want)
	}
}

func TestExecEnvValidationErrors(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		fileBody string
		wantCode string
		wantExit int
	}{
		{
			name:     "invalid env key",
			args:     []string{"exec", "--env", "1BAD=val", "p", "--", "true"},
			wantCode: output.CodeUsage,
			wantExit: 2,
		},
		{
			name:     "missing equals in env",
			args:     []string{"exec", "--env", "NOEQUALS", "p", "--", "true"},
			wantCode: output.CodeUsage,
			wantExit: 2,
		},
		{
			name:     "invalid key in env-file",
			fileBody: "BAD-KEY=1\n",
			wantCode: output.CodeUsage,
			wantExit: 2,
		},
		{
			name:     "missing equals in env-file",
			fileBody: "ONLYKEY\n",
			wantCode: output.CodeUsage,
			wantExit: 2,
		},
		{
			name:     "missing env-file",
			args:     []string{"exec", "--env-file", "/nonexistent/pod-exec-test.env", "p", "--", "true"},
			wantCode: output.CodeNotFound,
			wantExit: 3,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, conn := testExecCpApp(t)
			if _, err := run(t, app, "create", "p", "--provider", "mock"); err != nil {
				t.Fatalf("create: %v", err)
			}
			args := tc.args
			if tc.fileBody != "" {
				f := filepath.Join(t.TempDir(), "bad.env")
				if err := os.WriteFile(f, []byte(tc.fileBody), 0o600); err != nil {
					t.Fatal(err)
				}
				args = []string{"exec", "--env-file", f, "p", "--", "true"}
			}
			_, _, err := runExecCp(t, app, args...)
			env := envelope(t, err)
			if env.Code != tc.wantCode || env.ExitCode != tc.wantExit {
				t.Fatalf("got %+v, want %s/%d", env, tc.wantCode, tc.wantExit)
			}
			if len(conn.execCmds) != 0 {
				t.Fatalf("connector Exec called despite invalid env: %v", conn.execCmds)
			}
		})
	}
}

func TestExecActivePodFallbackAndArgValidation(t *testing.T) {
	t.Run("active pod with dash", func(t *testing.T) {
		app, conn := testExecCpApp(t)
		if _, err := run(t, app, "create", "act-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		if _, _, err := runExecCp(t, app, "exec", "--", "echo", "hi"); err != nil {
			t.Fatalf("exec active: %v", err)
		}
		if len(conn.execCmds) != 1 || conn.execCmds[0] != "'echo' 'hi'" {
			t.Fatalf("execCmds = %v", conn.execCmds)
		}
	})

	t.Run("no active pod with dash", func(t *testing.T) {
		app, _ := testExecCpApp(t)
		_, _, err := runExecCp(t, app, "exec", "--", "echo", "hi")
		env := envelope(t, err)
		if env.Code != output.CodeNotFound || env.ExitCode != 3 {
			t.Fatalf("got %+v, want NOT_FOUND/3", env)
		}
	})

	badInvocations := []struct {
		name string
		args []string
	}{
		{"too many args before dash", []string{"exec", "p1", "p2", "--", "echo", "hi"}},
		{"no command after dash with pod", []string{"exec", "p1", "--"}},
		{"no command after dash active", []string{"exec", "--"}},
		{"only pod without dash", []string{"exec", "p1"}},
		{"no args", []string{"exec"}},
	}
	for _, tc := range badInvocations {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := testExecCpApp(t)
			_, _, err := runExecCp(t, app, tc.args...)
			env := envelope(t, err)
			if env.Code != output.CodeUsage || env.ExitCode != 2 {
				t.Fatalf("got %+v, want USAGE/2", env)
			}
		})
	}
}

func TestExecFormatJSONAndNonZeroExitPropagation(t *testing.T) {
	realExit7 := exec.Command("sh", "-c", "exit 7").Run()
	if realExit7 == nil {
		t.Fatal("expected exit 7 error")
	}

	t.Run("json with non-zero exit", func(t *testing.T) {
		app, conn := testExecCpApp(t)
		if _, err := run(t, app, "create", "j-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		conn.execFn = func(_ context.Context, _ string) (string, string, error) {
			return "partial out\n", "boom\n", realExit7
		}

		stdout, _, err := runExecCp(t, app, "exec", "--format", "json", "j-pod", "--", "false")
		env := envelope(t, err)
		if env.Code != output.CodeGeneric || env.ExitCode != 7 {
			t.Fatalf("envelope = %+v, want GENERIC/7", env)
		}

		var doc struct {
			Pod      string `json:"pod"`
			Command  string `json:"command"`
			Stdout   string `json:"stdout"`
			Stderr   string `json:"stderr"`
			ExitCode int    `json:"exit_code"`
		}
		if jsonErr := json.Unmarshal([]byte(stdout), &doc); jsonErr != nil {
			t.Fatalf("stdout not JSON: %v\n%s", jsonErr, stdout)
		}
		if doc.Pod != "j-pod" || doc.Command != "false" ||
			doc.Stdout != "partial out\n" || doc.Stderr != "boom\n" || doc.ExitCode != 7 {
			t.Fatalf("unexpected doc: %+v", doc)
		}
	})

	t.Run("text splits stdout and stderr on non-zero exit", func(t *testing.T) {
		app, conn := testExecCpApp(t)
		if _, err := run(t, app, "create", "t-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		conn.execFn = func(_ context.Context, _ string) (string, string, error) {
			return "hello\n", "warn\n", realExit7
		}

		stdout, stderr, err := runExecCp(t, app, "exec", "t-pod", "--", "cmd")
		env := envelope(t, err)
		if env.ExitCode != 7 {
			t.Fatalf("exit code = %d, want 7", env.ExitCode)
		}
		if stdout != "hello\n" || !strings.HasPrefix(stderr, "warn\n") {
			t.Fatalf("stdout=%q stderr=%q", stdout, stderr)
		}
	})

	t.Run("stopped pod conflict", func(t *testing.T) {
		app, _ := testExecCpApp(t)
		if _, err := run(t, app, "create", "s-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		if _, err := run(t, app, "stop", "s-pod", "--note", "pause"); err != nil {
			t.Fatalf("stop: %v", err)
		}
		_, _, err := runExecCp(t, app, "exec", "s-pod", "--", "true")
		env := envelope(t, err)
		if env.Code != output.CodeConflict || env.ExitCode != 4 {
			t.Fatalf("got %+v, want CONFLICT/4", env)
		}
	})

	t.Run("yaml success", func(t *testing.T) {
		app, conn := testExecCpApp(t)
		if _, err := run(t, app, "create", "y-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		conn.execFn = func(_ context.Context, _ string) (string, string, error) {
			return "ok\n", "", nil
		}
		stdout, _, err := runExecCp(t, app, "exec", "--format", "yaml", "y-pod", "--", "echo", "ok")
		if err != nil {
			t.Fatalf("exec yaml: %v", err)
		}
		if !strings.Contains(stdout, "pod: y-pod") || !strings.Contains(stdout, "exit_code: 0") {
			t.Fatalf("unexpected yaml:\n%s", stdout)
		}
	})
}

func TestCpFileUploadAndDownload(t *testing.T) {
	t.Run("upload file json", func(t *testing.T) {
		app, conn := testExecCpApp(t)
		if _, err := run(t, app, "create", "cp-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		localFile := filepath.Join(t.TempDir(), "data.txt")
		if err := os.WriteFile(localFile, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}

		stdout, _, err := runExecCp(t, app, "cp", localFile, "cp-pod:/tmp/data.txt", "--format", "json")
		if err != nil {
			t.Fatalf("cp upload: %v", err)
		}
		if len(conn.uploads) != 1 || conn.uploads[0].local != localFile || conn.uploads[0].remote != "/tmp/data.txt" {
			t.Fatalf("uploads = %+v", conn.uploads)
		}

		var doc struct {
			Direction string `json:"direction"`
			Pod       string `json:"pod"`
			Local     string `json:"local"`
			Remote    string `json:"remote"`
			Kind      string `json:"kind"`
		}
		if jsonErr := json.Unmarshal([]byte(stdout), &doc); jsonErr != nil {
			t.Fatalf("stdout not JSON: %v\n%s", jsonErr, stdout)
		}
		if doc.Direction != "upload" || doc.Pod != "cp-pod" ||
			doc.Local != localFile || doc.Remote != "/tmp/data.txt" || doc.Kind != "file" {
			t.Fatalf("doc = %+v", doc)
		}
	})

	t.Run("upload missing local file", func(t *testing.T) {
		app, _ := testExecCpApp(t)
		if _, err := run(t, app, "create", "cp-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		missing := filepath.Join(t.TempDir(), "nope.txt")
		_, _, err := runExecCp(t, app, "cp", missing, "cp-pod:/tmp/nope.txt")
		env := envelope(t, err)
		if env.Code != output.CodeNotFound || env.ExitCode != 3 {
			t.Fatalf("got %+v, want NOT_FOUND/3", env)
		}
	})

	t.Run("download file json", func(t *testing.T) {
		app, conn := testExecCpApp(t)
		if _, err := run(t, app, "create", "cp-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		dst := filepath.Join(t.TempDir(), "out.txt")

		stdout, _, err := runExecCp(t, app, "cp", "cp-pod:/var/log/app.log", dst, "--format", "json")
		if err != nil {
			t.Fatalf("cp download: %v", err)
		}
		if len(conn.downloads) != 1 || conn.downloads[0].remote != "/var/log/app.log" || conn.downloads[0].local != dst {
			t.Fatalf("downloads = %+v", conn.downloads)
		}

		var doc struct {
			Direction string `json:"direction"`
			Pod       string `json:"pod"`
			Local     string `json:"local"`
			Remote    string `json:"remote"`
			Kind      string `json:"kind"`
		}
		if jsonErr := json.Unmarshal([]byte(stdout), &doc); jsonErr != nil {
			t.Fatalf("stdout not JSON: %v\n%s", jsonErr, stdout)
		}
		if doc.Direction != "download" || doc.Pod != "cp-pod" ||
			doc.Local != dst || doc.Remote != "/var/log/app.log" || doc.Kind != "file" {
			t.Fatalf("doc = %+v", doc)
		}
	})

	t.Run("local path with colon after slash", func(t *testing.T) {
		app, conn := testExecCpApp(t)
		if _, err := run(t, app, "create", "cp-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		localFile := filepath.Join(t.TempDir(), "a:b.txt")
		if err := os.WriteFile(localFile, []byte("ok"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runExecCp(t, app, "cp", localFile, "cp-pod:/tmp/ab.txt"); err != nil {
			t.Fatalf("cp colon-in-local: %v", err)
		}
		if len(conn.uploads) != 1 || conn.uploads[0].local != localFile {
			t.Fatalf("uploads = %+v", conn.uploads)
		}
	})
}

func TestCpDirectoryUploadTarAndExtract(t *testing.T) {
	t.Run("success archives uploads extracts", func(t *testing.T) {
		app, conn := testExecCpApp(t)
		if _, err := run(t, app, "create", "dir-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}

		srcDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(srcDir, "root.txt"), []byte("root-content"), 0o600); err != nil {
			t.Fatal(err)
		}
		subDir := filepath.Join(srcDir, "nested")
		if err := os.MkdirAll(subDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subDir, "leaf.txt"), []byte("leaf-content"), 0o600); err != nil {
			t.Fatal(err)
		}

		stdout, _, err := runExecCp(t, app, "cp", srcDir, "dir-pod:/workspace/app", "--format", "json")
		if err != nil {
			t.Fatalf("cp dir: %v", err)
		}

		if len(conn.uploads) != 1 {
			t.Fatalf("uploads = %d, want 1", len(conn.uploads))
		}
		up := conn.uploads[0]
		if !strings.HasPrefix(up.remote, "/tmp/.pod-cp-") || !strings.HasSuffix(up.remote, ".tar.gz") {
			t.Fatalf("unexpected remote archive path: %q", up.remote)
		}
		if up.tarEntries["root.txt"] != "root-content" || up.tarEntries["nested/leaf.txt"] != "leaf-content" {
			t.Fatalf("unexpected tar entries: %+v", up.tarEntries)
		}
		// Local temp archive must be cleaned up.
		if _, statErr := os.Stat(up.local); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("temp archive %q not removed", up.local)
		}

		if len(conn.execCmds) != 1 {
			t.Fatalf("exec calls = %d, want 1", len(conn.execCmds))
		}
		wantExec := "mkdir -p '/workspace/app' && tar -xzf '" + up.remote + "' -C '/workspace/app' && rm -f '" + up.remote + "'"
		if conn.execCmds[0] != wantExec {
			t.Fatalf("extract cmd =\n  %s\nwant:\n  %s", conn.execCmds[0], wantExec)
		}

		var doc struct {
			Direction string `json:"direction"`
			Kind      string `json:"kind"`
		}
		if jsonErr := json.Unmarshal([]byte(stdout), &doc); jsonErr != nil {
			t.Fatalf("stdout not JSON: %v\n%s", jsonErr, stdout)
		}
		if doc.Direction != "upload" || doc.Kind != "dir" {
			t.Fatalf("doc = %+v", doc)
		}
	})

	t.Run("extract failure cleans up remote archive", func(t *testing.T) {
		app, conn := testExecCpApp(t)
		if _, err := run(t, app, "create", "dir-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		srcDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		calls := 0
		conn.execFn = func(_ context.Context, _ string) (string, string, error) {
			calls++
			if calls == 1 {
				return "", "tar: disk full", errors.New("exit status 1")
			}
			return "", "", nil
		}

		_, _, err := runExecCp(t, app, "cp", srcDir, "dir-pod:/workspace/app")
		env := envelope(t, err)
		if env.Code != output.CodeGeneric || env.ExitCode != 1 {
			t.Fatalf("got %+v, want GENERIC/1", env)
		}
		if len(conn.execCmds) != 2 || !strings.HasPrefix(conn.execCmds[1], "rm -f '/tmp/.pod-cp-") {
			t.Fatalf("expected cleanup rm -f call, got %v", conn.execCmds)
		}
	})
}

func TestCpValidationAndStoppedPod(t *testing.T) {
	badSpecs := []struct {
		name string
		src  string
		dst  string
	}{
		{"both local", "./a", "./b"},
		{"both remote", "p1:/a", "p2:/b"},
		{"empty pod name", ":/tmp/a", "./b"},
		{"empty remote path", "p1:", "./b"},
		{"bare windows drive and local", "C:", "./b"},
	}
	for _, tc := range badSpecs {
		t.Run(tc.name, func(t *testing.T) {
			app, _ := testExecCpApp(t)
			_, _, err := runExecCp(t, app, "cp", tc.src, tc.dst)
			env := envelope(t, err)
			if env.Code != output.CodeUsage || env.ExitCode != 2 {
				t.Fatalf("got %+v, want USAGE/2", env)
			}
		})
	}

	t.Run("stopped pod conflict", func(t *testing.T) {
		app, _ := testExecCpApp(t)
		if _, err := run(t, app, "create", "stop-pod", "--provider", "mock"); err != nil {
			t.Fatalf("create: %v", err)
		}
		if _, err := run(t, app, "stop", "stop-pod", "--note", "pause"); err != nil {
			t.Fatalf("stop: %v", err)
		}
		_, _, err := runExecCp(t, app, "cp", "stop-pod:/tmp/a", filepath.Join(t.TempDir(), "a"))
		env := envelope(t, err)
		if env.Code != output.CodeConflict || env.ExitCode != 4 {
			t.Fatalf("got %+v, want CONFLICT/4", env)
		}
	})

	t.Run("capabilities includes cp", func(t *testing.T) {
		stdout, _, err := runS(t, "capabilities", "--format", "json")
		if err != nil {
			t.Fatalf("capabilities: %v", err)
		}
		if !strings.Contains(stdout, `"pod cp"`) {
			t.Fatalf("capabilities missing pod cp")
		}
	})
}

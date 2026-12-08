package cli

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// cpResult is the structured document rendered for `pod cp` under
// --format json or --format yaml.
type cpResult struct {
	Direction string `json:"direction" yaml:"direction"`
	Pod       string `json:"pod"       yaml:"pod"`
	Local     string `json:"local"     yaml:"local"`
	Remote    string `json:"remote"    yaml:"remote"`
	Kind      string `json:"kind"      yaml:"kind"`
}

func (a *App) newCpCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cp <src> <dst>",
		Short: "Copy files or directories between local machine and a pod",
		Long: `Copy a file or directory to or from a running pod using <pod>:<path> syntax.

Exactly one of <src> or <dst> must be a remote pod path. Copying a local
directory archives it as a compressed tar stream, transfers it via the pod's
adapter connector, and extracts it into the remote destination directory.`,
		Args: cobra.ExactArgs(2),
		RunE: a.runCp,
	}

	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runCp(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	format := a.Root.Viper.GetString("format")

	srcPod, srcPath, srcRemote, err := parseCpEndpoint(args[0])
	if err != nil {
		return err
	}
	dstPod, dstPath, dstRemote, err := parseCpEndpoint(args[1])
	if err != nil {
		return err
	}

	if srcRemote == dstRemote {
		msg := "neither source nor destination is a remote pod path (expected one <pod>:<path>)"
		if srcRemote {
			msg = "both source and destination are remote pod paths (pod-to-pod copy is not supported)"
		}
		return &output.Error{
			Code:         output.CodeUsage,
			Message:      msg,
			SuggestedFix: "specify exactly one remote endpoint as <pod>:<path>, e.g. `pod cp ./file mypod:/tmp/file` or `pod cp mypod:/tmp/file ./file`",
			ExitCode:     2,
		}
	}

	var (
		podName    string
		localPath  string
		remotePath string
		direction  string
	)
	if dstRemote {
		direction = "upload"
		podName = dstPod
		localPath = srcPath
		remotePath = dstPath
	} else {
		direction = "download"
		podName = srcPod
		remotePath = srcPath
		localPath = dstPath
	}

	r, err := resolveConnector(ctx, a.Comp, podName)
	if err != nil {
		return err
	}
	if r.Pod.Status != domain.StatusRunning {
		return &output.Error{
			Code:         output.CodeConflict,
			Message:      fmt.Sprintf("pod %q is %s (must be running to copy files)", r.Pod.Name, r.Pod.Status),
			SuggestedFix: fmt.Sprintf("run `pod start %s` first", r.Pod.Name),
			ExitCode:     4,
		}
	}

	kind := "file"
	if direction == "upload" {
		info, statErr := os.Stat(localPath)
		if statErr != nil {
			return &output.Error{
				Code:     output.CodeNotFound,
				Message:  fmt.Sprintf("local path %q: %v", localPath, statErr),
				ExitCode: 3,
			}
		}
		if info.IsDir() {
			kind = "dir"
			if err := uploadDirectory(ctx, r, localPath, remotePath); err != nil {
				return err
			}
		} else {
			if err := r.Conn.Upload(ctx, localPath, remotePath); err != nil {
				return &output.Error{
					Code:     output.CodeGeneric,
					Message:  fmt.Sprintf("upload to pod %q: %v", r.Pod.Name, err),
					ExitCode: 1,
				}
			}
		}
	} else {
		if err := r.Conn.Download(ctx, remotePath, localPath); err != nil {
			return &output.Error{
				Code:     output.CodeGeneric,
				Message:  fmt.Sprintf("download from pod %q: %v", r.Pod.Name, err),
				ExitCode: 1,
			}
		}
		if info, statErr := os.Stat(localPath); statErr == nil && info.IsDir() {
			kind = "dir"
		}
	}

	res := cpResult{
		Direction: direction,
		Pod:       r.Pod.Name,
		Local:     localPath,
		Remote:    remotePath,
		Kind:      kind,
	}

	switch format {
	case output.JSON, output.YAML:
		return output.Render(cmd.OutOrStdout(), format, res)
	default:
		if direction == "upload" {
			cmd.Printf("Copied %s -> %s:%s\n", res.Local, res.Pod, res.Remote)
		} else {
			cmd.Printf("Copied %s:%s -> %s\n", res.Pod, res.Remote, res.Local)
		}
		return nil
	}
}

// parseCpEndpoint classifies spec as local or remote (<pod>:<path>).
// A spec is remote iff ':' appears before any '/' or '\' (excluding bare
// Windows drive letters such as "C:" or "C:\..."), with non-empty pod and path.
func parseCpEndpoint(spec string) (podName, path string, isRemote bool, err error) {
	if spec == "" {
		return "", "", false, &output.Error{
			Code:         output.CodeUsage,
			Message:      "copy path cannot be empty",
			SuggestedFix: "pass both <src> and <dst>, with one in <pod>:<path> format",
			ExitCode:     2,
		}
	}

	colon := strings.IndexByte(spec, ':')
	if colon < 0 {
		return "", spec, false, nil
	}
	if slash := strings.IndexAny(spec, "/\\"); slash >= 0 && slash < colon {
		return "", spec, false, nil
	}
	if colon == 1 && isASCIILetter(spec[0]) && (len(spec) == 2 || spec[2] == '\\') {
		return "", spec, false, nil
	}

	podName = spec[:colon]
	path = spec[colon+1:]
	if podName == "" {
		return "", "", false, &output.Error{
			Code:         output.CodeUsage,
			Message:      fmt.Sprintf("missing pod name in remote path %q", spec),
			SuggestedFix: "use <pod>:<path> syntax, e.g. mypod:/tmp/file",
			ExitCode:     2,
		}
	}
	if path == "" {
		return "", "", false, &output.Error{
			Code:         output.CodeUsage,
			Message:      fmt.Sprintf("missing remote path in %q", spec),
			SuggestedFix: "use <pod>:<path> syntax, e.g. mypod:/tmp/file",
			ExitCode:     2,
		}
	}
	return podName, path, true, nil
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func uploadDirectory(
	ctx context.Context,
	r resolvedConnector,
	localDir, remoteDir string,
) error {
	archivePath, err := archiveDirToTarGz(localDir)
	if err != nil {
		return &output.Error{
			Code:     output.CodeGeneric,
			Message:  fmt.Sprintf("archive local directory %q: %v", localDir, err),
			ExitCode: 1,
		}
	}
	defer func() { _ = os.Remove(archivePath) }()

	remoteTmp, err := randomRemoteArchivePath()
	if err != nil {
		return &output.Error{
			Code:     output.CodeGeneric,
			Message:  fmt.Sprintf("generate temporary archive name: %v", err),
			ExitCode: 1,
		}
	}

	if err := r.Conn.Upload(ctx, archivePath, remoteTmp); err != nil {
		return &output.Error{
			Code:     output.CodeGeneric,
			Message:  fmt.Sprintf("upload directory archive to pod %q: %v", r.Pod.Name, err),
			ExitCode: 1,
		}
	}

	qRemote := shellQuote(remoteDir)
	qTmp := shellQuote(remoteTmp)
	extractCmd := fmt.Sprintf("mkdir -p %s && tar -xzf %s -C %s && rm -f %s", qRemote, qTmp, qRemote, qTmp)
	_, stderr, execErr := r.Conn.Exec(ctx, extractCmd)
	if execErr != nil {
		_, _, _ = r.Conn.Exec(ctx, "rm -f "+qTmp)
		msg := fmt.Sprintf("extract archive into %q on pod %q: %v", remoteDir, r.Pod.Name, execErr)
		if s := strings.TrimSpace(stderr); s != "" {
			msg += " (" + s + ")"
		}
		return &output.Error{
			Code:     output.CodeGeneric,
			Message:  msg,
			ExitCode: 1,
		}
	}
	return nil
}

func randomRemoteArchivePath() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("/tmp/.pod-cp-%s.tar.gz", hex.EncodeToString(b[:])), nil
}

func archiveDirToTarGz(srcDir string) (archivePath string, retErr error) {
	tmpFile, err := os.CreateTemp("", "pod-cp-*.tar.gz")
	if err != nil {
		return "", err
	}
	archivePath = tmpFile.Name()
	defer func() {
		if retErr != nil {
			_ = tmpFile.Close()
			_ = os.Remove(archivePath)
		}
	}()

	gzw := gzip.NewWriter(tmpFile)
	tw := tar.NewWriter(gzw)

	walkErr := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		var link string
		if info.Mode()&os.ModeSymlink != 0 {
			link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}

		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if info.IsDir() && !strings.HasSuffix(hdr.Name, "/") {
			hdr.Name += "/"
		}

		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if walkErr != nil {
		return "", walkErr
	}

	if err := tw.Close(); err != nil {
		return "", err
	}
	if err := gzw.Close(); err != nil {
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		return "", err
	}
	return archivePath, nil
}

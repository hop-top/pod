package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

func (a *App) newUploadCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upload <name> <local-path> <remote-path>",
		Short: "Upload a local file to a running pod",
		Long: `Transfer a local file to a running pod via its adapter connector
without placing file contents on a remote command line.`,
		Args: cobra.ExactArgs(3),
		RunE: a.runUpload,
	}

	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runUpload(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	podName, localPath, remotePath := args[0], args[1], args[2]

	info, err := os.Stat(localPath)
	if err != nil {
		return &output.Error{
			Code:     output.CodeNotFound,
			Message:  fmt.Sprintf("local path %q: %v", localPath, err),
			ExitCode: 3,
		}
	}
	if info.IsDir() {
		return &output.Error{
			Code:     output.CodeUsage,
			Message:  fmt.Sprintf("local path %q is a directory (upload expects a file)", localPath),
			ExitCode: 2,
		}
	}

	r, err := resolveConnector(ctx, a.Comp, podName)
	if err != nil {
		return err
	}
	if r.Pod.Status != domain.StatusRunning {
		return &output.Error{
			Code:         output.CodeConflict,
			Message:      fmt.Sprintf("pod %q is %s (must be running to upload)", r.Pod.Name, r.Pod.Status),
			SuggestedFix: fmt.Sprintf("run `pod start %s` first", r.Pod.Name),
			ExitCode:     4,
		}
	}

	if err := r.Conn.Upload(ctx, localPath, remotePath); err != nil {
		return &output.Error{
			Code:     output.CodeGeneric,
			Message:  fmt.Sprintf("upload to pod %q: %v", r.Pod.Name, err),
			ExitCode: 1,
		}
	}

	// Human format stays silent on success; json/yaml get a result
	// document.
	format := a.Root.Viper.GetString("format")
	if format == output.JSON || format == output.YAML {
		return output.Render(cmd.OutOrStdout(), format, uploadResult{
			Pod:      r.Pod.Name,
			Local:    localPath,
			Remote:   remotePath,
			Uploaded: true,
		})
	}
	return nil
}

// uploadResult is the --format json|yaml document of `pod upload`.
type uploadResult struct {
	Pod      string `json:"pod"      yaml:"pod"`
	Local    string `json:"local"    yaml:"local"`
	Remote   string `json:"remote"   yaml:"remote"`
	Uploaded bool   `json:"uploaded" yaml:"uploaded"`
}

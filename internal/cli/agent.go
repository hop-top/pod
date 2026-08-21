package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	kitcli "hop.top/kit/go/console/cli"
	"hop.top/pod/internal/launch"
)

func (a *App) newAgentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Chat with a deployed model",
		Long: `Agent opens an interactive chat session with a model
running on a pod. The model is accessed via its OpenAI-
compatible /v1/chat/completions endpoint.

Use --context to inject local files into the conversation
as system context.`,
		RunE: a.runAgent,
	}

	cmd.Flags().String(
		"model", "",
		"target model name",
	)
	cmd.Flags().String(
		"pod", "",
		"explicit pod name",
	)
	cmd.Flags().String(
		"context", "",
		"path to inject as context (file or directory)",
	)

	kitcli.SetSideEffect(cmd, kitcli.SideEffectInteractive)
	kitcli.SetIdempotency(cmd, kitcli.IdempotencyNo)
	kitcli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runAgent(
	cmd *cobra.Command,
	_ []string,
) error {
	ctx := cmd.Context()

	modelName, _ := cmd.Flags().GetString("model")
	podName, _ := cmd.Flags().GetString("pod")
	ctxPath, _ := cmd.Flags().GetString("context")

	svc := a.launchService(cmd)

	target, err := svc.ResolveTarget(
		ctx, modelName, podName,
	)
	if err != nil {
		return err
	}

	if target.Port == 0 {
		return fmt.Errorf(
			"no model port resolved on %s; "+
				"deploy a model first",
			target.PodName,
		)
	}

	// The agent command assumes localhost access. A port-
	// forward must be established before connecting.
	// TODO: add port-forward support to pod agent.
	baseURL := fmt.Sprintf(
		"http://localhost:%d", target.Port,
	)

	// Warn: no automatic port-forward yet.
	cmd.PrintErrln(
		"Note: port-forward required — run " +
			"`pod forward <pod> <port>:<port>` " +
			"first, or add port-forward support " +
			"to pod agent",
	)

	var contextFiles []string
	if ctxPath != "" {
		files, err := collectContextFiles(ctxPath)
		if err != nil {
			return fmt.Errorf("context: %w", err)
		}
		contextFiles = files
		cmd.Printf("Context: %s (%d files)\n",
			ctxPath, len(contextFiles),
		)
	}

	cmd.Printf("Connecting to %s on %s...\n",
		target.ModelID, target.PodName,
	)

	agent := launch.NewAgent(baseURL, target.APIKey)
	return agent.Chat(ctx, target.ModelID, contextFiles)
}

// collectContextFiles gathers file paths from a path.
// If path is a file, returns it; if a directory, walks
// and collects supported extensions.
func collectContextFiles(
	path string,
) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}

	if !info.IsDir() {
		return []string{path}, nil
	}

	var files []string
	supported := map[string]bool{
		".go": true, ".md": true, ".yaml": true,
		".json": true, ".txt": true, ".py": true,
		".ts": true, ".js": true, ".rs": true,
	}

	err = filepath.Walk(
		path,
		func(p string, fi os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if fi.IsDir() {
				return nil
			}
			ext := filepath.Ext(p)
			if supported[ext] {
				files = append(files, p)
			}
			return nil
		},
	)

	return files, err
}

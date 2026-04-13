package cli

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	podconfig "hop.top/pod/internal/config"
)

// adapterInstallInfo maps provider name to install instructions.
var adapterInstallInfo = map[string]struct {
	Binary  string   // binary to check in PATH
	EnvVar  string   // env var to check (e.g., API key)
	Install []string // install commands
	Setup   string   // post-install setup hint
}{
	"skypilot": {
		Binary:  "sky",
		Install: []string{"pip install 'skypilot[all]'"},
		Setup:   "Configure cloud credentials.",
	},
	"daytona": {
		Binary: "daytona",
		Install: []string{
			"curl -sf https://get.daytona.io | sudo bash",
		},
		Setup: "Run: daytona server start",
	},
	"e2b": {
		EnvVar: "E2B_API_KEY",
		Install: []string{
			"pip install e2b",
		},
		Setup: "Set E2B_API_KEY. Get key at https://e2b.dev",
	},
	"docker": {
		Binary: "docker",
		Install: []string{
			"# Install Docker: " +
				"https://docs.docker.com/get-docker/",
		},
		Setup: "Install nvidia-container-toolkit for " +
			"GPU support:\n  " +
			"https://docs.nvidia.com/" +
			"datacenter/cloud-native/" +
			"container-toolkit/install-guide.html",
	},
	"ssh": {
		Binary: "ssh",
		Setup:  "Built-in. No install needed.",
	},
	"mock": {
		Setup: "Built-in. No install needed.",
	},
}

// AutoInstallConfigKey is the config key that controls
// whether adapter auto-install prompts are skipped.
const AutoInstallConfigKey = "adapter.auto-install"

func (a *App) newAdapterCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "adapter",
		Short: "Manage compute adapters",
	}

	cmd.AddCommand(a.newAdapterListCmd())
	cmd.AddCommand(a.newAdapterInstallCmd())
	return cmd
}

func (a *App) newAdapterListCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List available adapters and status",
		RunE: func(cmd *cobra.Command, _ []string) error {
			for name, info := range adapterInstallInfo {
				status := "not installed"
				if info.Binary != "" {
					if _, err := exec.LookPath(
						info.Binary,
					); err == nil {
						status = "installed"
					}
				}
				if info.EnvVar != "" {
					if os.Getenv(info.EnvVar) != "" {
						status = "configured"
					}
				}
				if name == "mock" || name == "ssh" {
					status = "built-in"
				}
				fmt.Fprintf(cmd.OutOrStdout(),
					"%-10s %s\n", name, status,
				)
			}
			return nil
		},
	}
}

func (a *App) newAdapterInstallCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "install <adapter>",
		Short: "Install an adapter's prerequisites",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAdapterInstall(
				cmd, args[0], false,
			)
		},
	}
}

// PromptAdapterInstall is called when a command fails due
// to a missing adapter binary. Offers to auto-install if
// the user approves (or if adapter.auto-install is true).
//
// Returns true if install succeeded and caller should retry.
func PromptAdapterInstall(
	cmd *cobra.Command, provider string,
) bool {
	info, ok := adapterInstallInfo[provider]
	if !ok || len(info.Install) == 0 {
		return false
	}

	// Check config: auto-install allowed?
	cfg, err := podconfig.Load()
	autoApproved := err == nil && cfg != nil &&
		isAutoInstallEnabled(cfg)

	if !autoApproved {
		fmt.Fprintf(cmd.ErrOrStderr(),
			"\nAdapter %q is not installed.\n"+
				"Install now? [y/N] ", provider,
		)
		reader := bufio.NewReader(os.Stdin)
		answer, _ := reader.ReadString('\n')
		answer = strings.TrimSpace(
			strings.ToLower(answer),
		)
		if answer != "y" && answer != "yes" {
			fmt.Fprintf(cmd.ErrOrStderr(),
				"Skipped. Install manually:\n"+
					"  pod adapter install %s\n",
				provider,
			)
			return false
		}
	}

	err = runAdapterInstall(cmd, provider, autoApproved)
	return err == nil
}

func runAdapterInstall(
	cmd *cobra.Command, name string, silent bool,
) error {
	info, ok := adapterInstallInfo[name]
	if !ok {
		return fmt.Errorf("unknown adapter: %q", name)
	}

	if name == "mock" || name == "ssh" {
		fmt.Fprintln(cmd.OutOrStdout(), info.Setup)
		return nil
	}

	for _, c := range info.Install {
		if !silent {
			fmt.Fprintf(cmd.OutOrStdout(),
				"Running: %s\n", c,
			)
		}
		p := exec.Command("sh", "-c", c)
		p.Stdout = os.Stdout
		p.Stderr = os.Stderr
		if err := p.Run(); err != nil {
			return fmt.Errorf(
				"install %s failed: %w", name, err,
			)
		}
	}

	if info.Setup != "" {
		fmt.Fprintf(cmd.OutOrStdout(),
			"\nSetup: %s\n", info.Setup,
		)
	}
	return nil
}

// isAutoInstallEnabled checks adapter.auto-install config.
func isAutoInstallEnabled(cfg interface{}) bool {
	// cfg is a map from podconfig.Load — check the key.
	if m, ok := cfg.(map[string]interface{}); ok {
		if v, exists := m[AutoInstallConfigKey]; exists {
			if b, ok := v.(bool); ok {
				return b
			}
		}
	}
	return false
}

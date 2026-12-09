package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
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
		// Pure-Go HTTP client built into pod: nothing to
		// install, only the API key to configure.
		EnvVar: "E2B_API_KEY",
		Setup: "Nothing to install; the E2B client is " +
			"built into pod.\nSet E2B_API_KEY. " +
			"Get a key at https://e2b.dev",
	},
	"runloop": {
		// Pure-Go HTTP client built into pod: nothing to
		// install, only the API key to configure.
		EnvVar: "RUNLOOP_API_KEY",
		Setup: "Nothing to install; the Runloop client is " +
			"built into pod.\nSet RUNLOOP_API_KEY. " +
			"Get a key at https://platform.runloop.ai",
	},
	"runpod": {
		// Pure-Go HTTP client built into pod: nothing to
		// install, only the API key to configure.
		EnvVar: "RUNPOD_API_KEY",
		Setup: "Nothing to install; the Runpod client is " +
			"built into pod.\nSet RUNPOD_API_KEY. " +
			"Get a key at https://www.console.runpod.io/" +
			"user/settings",
	},
	"sprites": {
		// Pure-Go SDK built into pod: nothing to
		// install, only the token to configure.
		EnvVar: "SPRITE_TOKEN",
		Setup: "Nothing to install; the Sprites client is " +
			"built into pod.\nSprites authenticates through " +
			"your Fly.io account: run `sprite org auth`, " +
			"then set SPRITE_TOKEN.\nSee " +
			"https://docs.sprites.dev/cli/authentication/",
	},
	"exedev": {
		// Pure-Go HTTP client built into pod: nothing to
		// install, only the API key to configure.
		EnvVar: "EXE_DEV_API_KEY",
		Setup: "Nothing to install; the exe.dev client is " +
			"built into pod.\nMint a scoped token with " +
			"`ssh exe.dev ssh-key generate-api-key " +
			"--label=pod --cmds=new,ls,rm,restart,whoami " +
			"--exp=never`, then set EXE_DEV_API_KEY.",
	},
	"modal": {
		// SDK-based (gRPC): nothing to install, only
		// credentials to configure.
		EnvVar: "MODAL_TOKEN_ID",
		Setup: "Nothing to install; the Modal SDK is " +
			"built into pod.\nAuthenticate with " +
			"`pip install modal && modal token new` " +
			"(writes ~/.modal.toml), or set " +
			"MODAL_TOKEN_ID and MODAL_TOKEN_SECRET.",
	},
	"openshell": {
		Binary: "openshell",
		Install: []string{
			"curl -LsSf https://raw.githubusercontent.com/ai-openshell/openshell/v0.1.10/install.sh | OPENSHELL_VERSION=v0.1.10 sh",
		},
		Setup: "Run: openshell status",
	},
	"docker": {
		Binary:  "docker",
		Install: []string{},
		Setup: "Install Docker: " +
			"https://docs.docker.com/get-docker/" +
			"\nFor GPU support, install " +
			"nvidia-container-toolkit:\n  " +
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

// adapterRow is the table/json/yaml serialisation for adapter list.
type adapterRow struct {
	Name   string `table:"NAME"   json:"name"   yaml:"name"`
	Status string `table:"STATUS" json:"status" yaml:"status"`
}

func (a *App) newAdapterCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "adapter",
		Short: "Manage compute adapters",
		Long: `Adapter groups the compute-adapter management commands.

  pod adapter list             adapters and their install status
  pod adapter install <name>   install an adapter's prerequisites`,
	}

	cmd.AddCommand(a.newAdapterListCmd())
	cmd.AddCommand(a.newAdapterInstallCmd())

	// Runnable group (help path): kit's shape pass treats a depth-1
	// runnable node as a top-level verb needing this annotation.
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) newAdapterListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List available adapters and status",
		Long: `List every known compute adapter with its install status:
built-in, installed, configured, or not installed. Rows are
sorted by adapter name; --format json emits them as a JSON
array for automation.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			names := make([]string, 0, len(adapterInstallInfo))
			for name := range adapterInstallInfo {
				names = append(names, name)
			}
			sort.Strings(names)

			rows := make([]adapterRow, 0, len(names))
			for _, name := range names {
				info := adapterInstallInfo[name]
				status := "not installed"
				if info.Binary == "" && info.EnvVar != "" {
					// Nothing installable (built-in client);
					// the env var is the whole requirement.
					status = "not configured"
				}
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
				rows = append(rows, adapterRow{
					Name:   name,
					Status: status,
				})
			}
			return output.Dispatch(cmd, a.Root.Viper, rows)
		},
	}

	cli.SetSideEffect(cmd, cli.SideEffectRead)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	return cmd
}

func (a *App) newAdapterInstallCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "install <adapter>",
		Short: "Install an adapter's prerequisites",
		Long: `Install runs the shell commands that provision an adapter's
prerequisites (package installs, downloads), then prints the
post-install setup hint.

Use --dry-run to preview the commands without executing them.
Unknown adapter names are an error (exit 3); run
'pod adapter list' for the valid set.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			info, ok := adapterInstallInfo[name]
			if !ok {
				return &output.Error{
					Code:         output.CodeNotFound,
					Message:      fmt.Sprintf("unknown adapter %q", name),
					SuggestedFix: "run `pod adapter list` to see available adapters",
					ExitCode:     3,
				}
			}

			if cli.IsDryRun(cmd) {
				format := a.Root.Viper.GetString("format")
				effects := make([]cli.Effect, 0, len(info.Install))
				for _, c := range info.Install {
					effects = append(effects, cli.Effect{
						Kind:       "exec",
						Target:     c,
						Reversible: false,
						Detail:     "install prerequisite for " + name,
					})
				}
				plan := cli.Plan{
					Command:     "pod adapter install",
					Args:        map[string]any{"adapter": name},
					Effects:     effects,
					GeneratedAt: time.Now().UTC(),
				}
				return output.RenderPlan(cmd.OutOrStdout(), format, plan)
			}

			format := a.Root.Viper.GetString("format")
			if format == output.JSON || format == output.YAML {
				// stdout carries only the result document: prose and
				// child output go to stderr.
				res, err := runAdapterInstall(
					name, false, cmd.ErrOrStderr(), cmd.ErrOrStderr(),
				)
				if err != nil {
					return err
				}
				return output.Render(cmd.OutOrStdout(), format, res)
			}
			_, err := runAdapterInstall(
				name, false, cmd.OutOrStdout(), os.Stdout,
			)
			return err
		},
	}

	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	return cmd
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
		// Never block on a prompt without a TTY: agents cannot
		// answer y/n, so fall through to the manual-install hint.
		if fi, statErr := os.Stdin.Stat(); statErr != nil ||
			fi.Mode()&os.ModeCharDevice == 0 {
			fmt.Fprintf(cmd.ErrOrStderr(),
				"Adapter %q is not installed. Install manually:\n"+
					"  pod adapter install %s\n",
				provider, provider,
			)
			return false
		}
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

	// Another command owns stdout here: all install prose is stderr.
	_, err = runAdapterInstall(
		provider, autoApproved, cmd.ErrOrStderr(), cmd.ErrOrStderr(),
	)
	return err == nil
}

// adapterInstallResult is the --format json|yaml document of
// `pod adapter install`.
type adapterInstallResult struct {
	Adapter  string   `json:"adapter"  yaml:"adapter"`
	Commands []string `json:"commands" yaml:"commands"`
	Setup    string   `json:"setup"    yaml:"setup"`
}

// runAdapterInstall runs the adapter's install commands. prose
// receives the progress and setup lines (silent suppresses the
// "Running" lines); childOut receives the commands' own stdout.
func runAdapterInstall(
	name string, silent bool, prose, childOut io.Writer,
) (adapterInstallResult, error) {
	res := adapterInstallResult{
		Adapter: name, Commands: []string{},
	}
	info, ok := adapterInstallInfo[name]
	if !ok {
		return res, &output.Error{
			Code:         output.CodeNotFound,
			Message:      fmt.Sprintf("unknown adapter %q", name),
			SuggestedFix: "run `pod adapter list` to see available adapters",
			ExitCode:     3,
		}
	}
	res.Setup = info.Setup

	if name == "mock" || name == "ssh" {
		fmt.Fprintln(prose, info.Setup)
		return res, nil
	}

	for _, c := range info.Install {
		if !silent {
			fmt.Fprintf(prose, "Running: %s\n", c)
		}
		// c is a compile-time constant from adapterInstallInfo
		// (some entries are pipelines, hence the shell). User
		// input only selects the map entry above; it is never
		// interpolated into the command string.
		p := exec.Command("sh", "-c", c)
		p.Stdout = childOut
		p.Stderr = os.Stderr
		if err := p.Run(); err != nil {
			return res, fmt.Errorf(
				"install %s failed: %w", name, err,
			)
		}
		res.Commands = append(res.Commands, c)
	}

	if info.Setup != "" {
		fmt.Fprintf(prose, "\nSetup: %s\n", info.Setup)
	}
	return res, nil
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

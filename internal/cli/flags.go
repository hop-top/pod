// Package cli implements the pod command-line interface using
// kit/cli. All cloud operations go through PodService.
package cli

import "github.com/spf13/cobra"

// addSpecFlags registers create-time pod spec flags on cmd.
// Dry-run is NOT registered here: kit's global persistent
// --dry-run (ADR-0020) is inherited by every subcommand.
func addSpecFlags(cmd *cobra.Command) {
	cmd.Flags().StringP("file", "f", "",
		"Path to pod.yaml spec file")
	cmd.Flags().String("name", "",
		"Pod name (overrides spec file)")
	cmd.Flags().String("provider", "",
		"Compute provider (skypilot, ssh, mock, daytona, "+
			"e2b, docker, digitalocean, hetzner, gcp, aws, "+
			"runloop, sprites, runpod, modal)")
	cmd.Flags().String("image", "",
		"Container image")
	cmd.Flags().Int("cpu", 0,
		"Number of vCPUs")
	cmd.Flags().Int("ram", 0,
		"RAM in GB")
	cmd.Flags().Int("disk", 0,
		"Disk size in GB")
	cmd.Flags().String("gpu", "",
		"GPU type (e.g. A100, H100)")
	cmd.Flags().Int("gpu-count", 0,
		"Number of GPUs")
	cmd.Flags().Bool("computer-use", false,
		"Provision a virtual display an agent can drive")
}

// addDestroyFlags registers destroy-specific flags.
func addDestroyFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("force", false,
		"Skip the interactive confirmation prompt "+
			"(non-interactive runs require --confirm=yes instead)")
	cmd.Flags().Bool("keep-storage", false,
		"Preserve attached storage volumes")
}

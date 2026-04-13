package top

import (
	"fmt"
	"io"
	"os"
	"strings"
)

const barWidth = 10

// Render writes a formatted metric snapshot to the writer.
func Render(w io.Writer, snap MetricSnapshot, podHeader string, gpusOnly bool) {
	noColor := os.Getenv("NO_COLOR") != ""

	fmt.Fprintf(w, "POD: %s\n\n", podHeader)

	// GPU section
	if len(snap.GPUs) == 0 {
		fmt.Fprintln(w, "(no GPUs detected)")
	} else {
		for _, g := range snap.GPUs {
			bar := renderBar(g.Utilization, noColor)
			fmt.Fprintf(w,
				"GPU%-2d %s %3.0f%%   VRAM %.1f/%.1f GB   Temp %dC\n",
				g.Index, bar, g.Utilization,
				g.VRAMUsed, g.VRAMTotal, g.Temperature,
			)
		}
	}

	if gpusOnly {
		return
	}

	// CPU + Memory
	cpuBar := renderBar(snap.CPU.Percent, noColor)
	fmt.Fprintf(w,
		"CPU   %s %3.0f%%   MEM  %.1f/%.1f GB\n",
		cpuBar, snap.CPU.Percent,
		snap.Memory.UsedGB, snap.Memory.TotalGB,
	)

	// Disk
	diskPct := 0.0
	if snap.Disk.TotalGB > 0 {
		diskPct = (snap.Disk.UsedGB / snap.Disk.TotalGB) * 100
	}
	diskBar := renderBar(diskPct, noColor)
	fmt.Fprintf(w,
		"DISK  %s %3.0f%%   %.0fG/%.1fT\n",
		diskBar, diskPct,
		snap.Disk.UsedGB, snap.Disk.TotalGB/1000.0,
	)

	// Network
	if !snap.Network.Available {
		fmt.Fprintln(w, "NET   ↓ N/A  ↑ N/A")
	} else {
		fmt.Fprintf(w,
			"NET   ↓ %s  ↑ %s\n",
			formatBytes(snap.Network.RxBytesPerSec),
			formatBytes(snap.Network.TxBytesPerSec),
		)
	}
}

func renderBar(pct float64, noColor bool) string {
	filled := int(pct / 100.0 * float64(barWidth))
	if filled > barWidth {
		filled = barWidth
	}
	if filled < 0 {
		filled = 0
	}
	bar := strings.Repeat("#", filled) +
		strings.Repeat(".", barWidth-filled)

	if noColor {
		return "[" + bar + "]"
	}
	color := "\033[32m" // green
	if pct >= 85 {
		color = "\033[31m" // red
	} else if pct >= 60 {
		color = "\033[33m" // yellow
	}
	return "[" + color + bar + "\033[0m]"
}

func formatBytes(bps float64) string {
	switch {
	case bps >= 1e9:
		return fmt.Sprintf("%.1f GB/s", bps/1e9)
	case bps >= 1e6:
		return fmt.Sprintf("%.1f MB/s", bps/1e6)
	case bps >= 1e3:
		return fmt.Sprintf("%.1f KB/s", bps/1e3)
	default:
		return fmt.Sprintf("%.0f B/s", bps)
	}
}

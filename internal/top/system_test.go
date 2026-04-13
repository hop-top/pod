package top

import (
	"math"
	"testing"

	"hop.top/pod/tests/testutil"
)

func TestParseCPU(t *testing.T) {
	line := testutil.LoadFixture(
		t, "proc/cpu-stat.txt",
	)
	idle, total, err := ParseCPU(line)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if math.Abs(idle-500) > 0.1 {
		t.Errorf("idle = %.1f, want 500", idle)
	}
	if math.Abs(total-2000) > 0.1 {
		t.Errorf("total = %.1f, want 2000", total)
	}
}

func TestParseCPU_BadLine(t *testing.T) {
	_, _, err := ParseCPU("not a cpu line")
	if err == nil {
		t.Error("expected error")
	}
}

func TestParseMemory(t *testing.T) {
	input := testutil.LoadFixture(
		t, "proc/meminfo.txt",
	)

	mem, err := ParseMemory(input)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	// 65536000 kB ~ 62.5 GB
	if mem.TotalGB < 62.0 || mem.TotalGB > 63.0 {
		t.Errorf(
			"TotalGB = %.1f, want ~62.5", mem.TotalGB,
		)
	}
	// Used = 65536000 - 52428800 = 13107200 kB ~ 12.5 GB
	if mem.UsedGB < 12.0 || mem.UsedGB > 13.0 {
		t.Errorf(
			"UsedGB = %.1f, want ~12.5", mem.UsedGB,
		)
	}
}

func TestParseMemory_MissingFields(t *testing.T) {
	_, err := ParseMemory(
		"MemTotal:       65536000 kB\n",
	)
	if err == nil {
		t.Error("expected error for missing MemAvailable")
	}
	_, err = ParseMemory("")
	if err == nil {
		t.Error("expected error for empty input")
	}
}

func TestParseDisk(t *testing.T) {
	line := testutil.LoadFixture(t, "df/root.txt")
	disk, err := ParseDisk(line)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	// 214748364800 bytes ~ 214.7 GB
	if disk.TotalGB < 214.0 || disk.TotalGB > 215.0 {
		t.Errorf(
			"TotalGB = %.1f, want ~214.7", disk.TotalGB,
		)
	}
	// 42949672960 bytes ~ 42.9 GB
	if disk.UsedGB < 42.0 || disk.UsedGB > 43.0 {
		t.Errorf(
			"UsedGB = %.1f, want ~42.9", disk.UsedGB,
		)
	}
}

func TestParseNetwork(t *testing.T) {
	input := testutil.LoadFixture(
		t, "net/proc-net-dev.txt",
	)

	rx, tx, err := ParseNetwork(input)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if rx != 5000000 {
		t.Errorf("rx = %d, want 5000000", rx)
	}
	if tx != 2000000 {
		t.Errorf("tx = %d, want 2000000", tx)
	}
}

func TestParseNetwork_SkipsLo(t *testing.T) {
	input := testutil.LoadFixture(
		t, "net/lo-only.txt",
	)
	rx, tx, _ := ParseNetwork(input)
	if rx != 0 || tx != 0 {
		t.Errorf(
			"lo should be skipped: rx=%d tx=%d",
			rx, tx,
		)
	}
}

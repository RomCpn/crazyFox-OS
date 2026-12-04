package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMemMB(t *testing.T) {
	meminfo = filepath.Join(t.TempDir(), "meminfo")
	defer func() { meminfo = "/proc/meminfo" }()
	_ = os.WriteFile(meminfo, []byte("MemTotal:        2048000 kB\nMemFree: 1 kB\nSwapTotal:       1048576 kB\n"), 0o644)
	if MemTotalMB() != 2000 || MemMB("SwapTotal") != 1024 || MemMB("Absent") != 0 {
		t.Fatal(MemTotalMB(), MemMB("SwapTotal"))
	}
}

func TestDisk(t *testing.T) {
	d, err := DiskOf(t.TempDir())
	if err != nil || d.Total <= 0 || d.Free > d.Total || d.Used > d.Total {
		t.Fatal(d, err)
	}
	if FreeBytes("/absent/x") != 0 {
		t.Fatal("absent")
	}
}

package sysfs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProcStatsReaderCPUMemAndWholeDiskFiltering(t *testing.T) {
	procDir := t.TempDir()

	// Sample 1
	_ = os.WriteFile(filepath.Join(procDir, "stat"), []byte("cpu  1000 0 500 8500 0 0 0 0 0 0\n"), 0o644)
	_ = os.WriteFile(filepath.Join(procDir, "meminfo"), []byte(
		"MemTotal:        8192000 kB\nMemFree:         1000000 kB\nMemAvailable:    4096000 kB\n",
	), 0o644)
	// Include whole disks (sata1, nvme0n1) PLUS partitions & md/dm devices that MUST be excluded
	_ = os.WriteFile(filepath.Join(procDir, "diskstats"), []byte(
		"   8 0 sata1 10 0 2048 0 10 0 1024 0 0 0 0\n"+
			"   8 1 sata1p1 10 0 2048 0 10 0 1024 0 0 0 0\n"+
			" 259 0 nvme0n1 10 0 4096 0 10 0 2048 0 0 0 0\n"+
			" 259 1 nvme0n1p1 10 0 4096 0 10 0 2048 0 0 0 0\n"+
			"   9 2 md2 10 0 6144 0 10 0 3072 0 0 0 0\n"+
			" 253 0 dm-0 10 0 6144 0 10 0 3072 0 0 0 0\n"+
			"   7 0 loop0 10 0 99999 0 10 0 99999 0 0 0 0\n",
	), 0o644)

	r := NewProcStatsReader(procDir)
	t0 := time.Now()
	s1 := r.Read(t0)
	if s1.MemUsagePercent == nil || *s1.MemUsagePercent != 50.0 || *s1.MemTotalMB != 8000 || *s1.MemUsedMB != 4000 {
		t.Fatalf("unexpected sample 1 mem: %+v", s1)
	}
	if s1.CPUUsagePercent != nil || s1.DiskReadMBs != nil {
		t.Fatalf("expected nil delta metrics on first sample, got %+v", s1)
	}

	// Sample 2 (+2s): CPU +200 user, +50 sys, +750 idle => 250/1000 = 25.0%
	// Disks: sata1 read +40960 sectors (20 MB), nvme0n1 write +20480 sectors (10 MB) over 2s => 10.0 MB/s read, 5.0 MB/s write
	// Partitions/md/dm also increase by huge numbers and must NOT affect the total!
	_ = os.WriteFile(filepath.Join(procDir, "stat"), []byte("cpu  1200 0 550 9250 0 0 0 0 0 0\n"), 0o644)
	_ = os.WriteFile(filepath.Join(procDir, "diskstats"), []byte(
		"   8 0 sata1 20 0 43008 0 10 0 1024 0 0 0 0\n"+
			"   8 1 sata1p1 20 0 43008 0 10 0 1024 0 0 0 0\n"+
			" 259 0 nvme0n1 10 0 4096 0 20 0 22528 0 0 0 0\n"+
			" 259 1 nvme0n1p1 10 0 4096 0 20 0 22528 0 0 0 0\n"+
			"   9 2 md2 50 0 999999 0 50 0 999999 0 0 0 0\n"+
			" 253 0 dm-0 50 0 999999 0 50 0 999999 0 0 0 0\n",
	), 0o644)

	s2 := r.Read(t0.Add(2 * time.Second))
	if s2.CPUUsagePercent == nil || *s2.CPUUsagePercent != 25.0 {
		t.Fatalf("expected cpu_usage_percent=25.0, got %v", s2.CPUUsagePercent)
	}
	if s2.DiskReadMBs == nil || *s2.DiskReadMBs != 10.0 {
		t.Fatalf("expected disk_read_mbs=10.0 (no double-count), got %v", s2.DiskReadMBs)
	}
	if s2.DiskWriteMBs == nil || *s2.DiskWriteMBs != 5.0 {
		t.Fatalf("expected disk_write_mbs=5.0 (no double-count), got %v", s2.DiskWriteMBs)
	}
}

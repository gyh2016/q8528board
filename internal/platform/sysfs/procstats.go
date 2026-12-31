package sysfs

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"q8528board/internal/platform"
)

// wholeDiskRE matches physical whole-disk block devices in /proc/diskstats while
// excluding partitions (sata1p1, sda1, nvme0n1p1) and stacked virtual devices (md*, dm-*, loop*, zram*)
// to avoid double-counting I/O on Synology DSM RAID/LVM stacks.
var wholeDiskRE = regexp.MustCompile(`^(sata[0-9]+|sd[a-z]+|nvme[0-9]+n[0-9]+|hd[a-z]+|vd[a-z]+)$`)

type cpuCounters struct {
	total uint64
	idle  uint64
}

type diskCounters struct {
	readSectors  uint64
	writeSectors uint64
	at           time.Time
}

// ProcStatsReader computes host-wide CPU %, memory usage, and physical disk read/write MB/s
// purely from read-only /proc files with zero extra container privileges.
type ProcStatsReader struct {
	procRoot string

	mu          sync.Mutex
	hasPrevCPU  bool
	prevCPU     cpuCounters
	hasPrevDisk bool
	prevDisk    diskCounters
}

func NewProcStatsReader(procRoot string) *ProcStatsReader {
	if procRoot == "" {
		procRoot = "/proc"
	}
	return &ProcStatsReader{procRoot: procRoot}
}

func (r *ProcStatsReader) Read(now time.Time) platform.SystemTelemetry {
	var out platform.SystemTelemetry

	if cur, ok := readProcStat(filepath.Join(r.procRoot, "stat")); ok {
		r.mu.Lock()
		if r.hasPrevCPU && cur.total > r.prevCPU.total {
			deltaTotal := cur.total - r.prevCPU.total
			deltaIdle := uint64(0)
			if cur.idle >= r.prevCPU.idle {
				deltaIdle = cur.idle - r.prevCPU.idle
			}
			busy := float64(deltaTotal-minUint64(deltaTotal, deltaIdle)) / float64(deltaTotal) * 100.0
			pct := round1Clamp(busy, 0, 100)
			out.CPUUsagePercent = &pct
		}
		r.prevCPU = cur
		r.hasPrevCPU = true
		r.mu.Unlock()
	}

	if usedMB, totalMB, pct, ok := readProcMeminfo(filepath.Join(r.procRoot, "meminfo")); ok {
		out.MemUsedMB = &usedMB
		out.MemTotalMB = &totalMB
		out.MemUsagePercent = &pct
	}

	if readSec, writeSec, ok := readProcDiskstats(filepath.Join(r.procRoot, "diskstats")); ok {
		r.mu.Lock()
		if r.hasPrevDisk {
			dt := now.Sub(r.prevDisk.at).Seconds()
			if dt >= 0.2 {
				var dRead, dWrite uint64
				if readSec >= r.prevDisk.readSectors {
					dRead = readSec - r.prevDisk.readSectors
				}
				if writeSec >= r.prevDisk.writeSectors {
					dWrite = writeSec - r.prevDisk.writeSectors
				}
				// Linux /proc/diskstats sector unit is always 512 bytes.
				rMB := round1(float64(dRead) * 512.0 / (1024.0 * 1024.0) / dt)
				wMB := round1(float64(dWrite) * 512.0 / (1024.0 * 1024.0) / dt)
				out.DiskReadMBs = &rMB
				out.DiskWriteMBs = &wMB
			}
		}
		r.prevDisk = diskCounters{
			readSectors:  readSec,
			writeSectors: writeSec,
			at:           now,
		}
		r.hasPrevDisk = true
		r.mu.Unlock()
	}

	return out
}

func readProcStat(path string) (cpuCounters, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return cpuCounters{}, false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return cpuCounters{}, false
		}
		var vals []uint64
		for _, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				break
			}
			vals = append(vals, v)
		}
		if len(vals) < 4 {
			return cpuCounters{}, false
		}
		var total uint64
		for _, v := range vals {
			total += v
		}
		idle := vals[3]
		if len(vals) > 4 {
			idle += vals[4] // iowait
		}
		return cpuCounters{total: total, idle: idle}, true
	}
	return cpuCounters{}, false
}

func readProcMeminfo(path string) (usedMB, totalMB int64, pct float64, ok bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, 0, false
	}
	var memTotal, memAvail, memFree, buffers, cached int64
	var hasAvail bool
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			memTotal = v
		case "MemAvailable:":
			memAvail = v
			hasAvail = true
		case "MemFree:":
			memFree = v
		case "Buffers:":
			buffers = v
		case "Cached:":
			cached = v
		}
	}
	if memTotal <= 0 {
		return 0, 0, 0, false
	}
	if !hasAvail {
		memAvail = memFree + buffers + cached
	}
	if memAvail > memTotal {
		memAvail = memTotal
	}
	if memAvail < 0 {
		memAvail = 0
	}
	usedKB := memTotal - memAvail
	usedMB = usedKB / 1024
	totalMB = memTotal / 1024
	pct = round1Clamp(float64(usedKB)/float64(memTotal)*100.0, 0, 100)
	return usedMB, totalMB, pct, true
}

func readProcDiskstats(path string) (readSectors, writeSectors uint64, ok bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false
	}
	matchedAny := false
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		dev := fields[2]
		if !wholeDiskRE.MatchString(dev) {
			continue
		}
		// fields[5] = sectors read, fields[9] = sectors written
		rs, err1 := strconv.ParseUint(fields[5], 10, 64)
		ws, err2 := strconv.ParseUint(fields[9], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		readSectors += rs
		writeSectors += ws
		matchedAny = true
	}
	return readSectors, writeSectors, matchedAny
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round1Clamp(v, minV, maxV float64) float64 {
	if v < minV {
		v = minV
	}
	if v > maxV {
		v = maxV
	}
	return round1(v)
}

func minUint64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

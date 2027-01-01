package sysfs

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// hwmonPaths caches discovered sysfs directories by driver name.
type hwmonPaths struct {
	cpuDir      string
	cpuDriver   string
	qnap8528Dir string
}

// discoverHwmon dynamically scans <sysRoot>/class/hwmon/hwmon* by reading each
// node's "name" file. This avoids hardcoding hwmon0/1/2 which drift across reboots.
// Supports Intel coretemp and AMD k10temp/zenpower/k8temp, and ignores acpitz.
func discoverHwmon(sysRoot string) hwmonPaths {
	var paths hwmonPaths
	pattern := filepath.Join(sysRoot, "class", "hwmon", "hwmon*")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return paths
	}
	sort.Strings(matches)

	for _, dir := range matches {
		name, ok := readTrimmed(filepath.Join(dir, "name"))
		if !ok {
			continue
		}
		switch name {
		case "coretemp", "k10temp", "zenpower", "k8temp":
			if paths.cpuDir == "" {
				paths.cpuDir = dir
				paths.cpuDriver = name
			}
		case "qnap8528":
			if paths.qnap8528Dir == "" {
				paths.qnap8528Dir = dir
			}
		case "acpitz":
			// Constant dummy thermal zone on many NAS boards; intentionally ignored.
		}
	}
	return paths
}

// indexedInput represents a numerically indexed sysfs hwmon attribute (e.g. temp6_input -> Index 6).
type indexedInput struct {
	Index int
	Path  string
}

func scanIndexedInputs(dir, prefix, suffix string) []indexedInput {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []indexedInput
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
			continue
		}
		mid := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
		idx, err := strconv.Atoi(mid)
		if err != nil || idx <= 0 {
			continue
		}
		out = append(out, indexedInput{
			Index: idx,
			Path:  filepath.Join(dir, name),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Index < out[j].Index
	})
	return out
}

// validateCached verifies that a cached hwmon dir still exists and reports expectedName.
func validateCached(dir, expectedName string) bool {
	if dir == "" {
		return false
	}
	name, ok := readTrimmed(filepath.Join(dir, "name"))
	return ok && name == expectedName
}

func readTrimmed(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

func readInt(path string) (*int, bool) {
	s, ok := readTrimmed(path)
	if !ok || s == "" {
		return nil, false
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return nil, false
	}
	return &v, true
}

func readInt64(path string) (*int64, bool) {
	s, ok := readTrimmed(path)
	if !ok || s == "" {
		return nil, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil, false
	}
	return &v, true
}

// readMilliCelsius reads a hwmon temp*_input file (millidegrees C) and returns °C rounded to 0.1.
func readMilliCelsius(path string) (*float64, bool) {
	raw, ok := readInt(path)
	if !ok {
		return nil, false
	}
	c := float64(*raw) / 1000.0
	rounded := float64(int(c*10+0.5)) / 10.0
	if c < 0 {
		rounded = float64(int(c*10-0.5)) / 10.0
	}
	return &rounded, true
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

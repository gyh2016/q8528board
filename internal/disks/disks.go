package disks

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"q8528board/internal/platform"
	"q8528board/internal/sse"
)

const (
	KindHDD  = "hdd"
	KindNVMe = "nvme"
)

// DiskReading represents a single disk's temperature and power state.
type DiskReading struct {
	Device  string   `json:"device"`
	Kind    string   `json:"kind"` // hdd | nvme
	Model   string   `json:"model,omitempty"`
	TempC   *float64 `json:"temp_c"`
	Standby bool     `json:"standby"`
	Source  string   `json:"source"` // hwmon | state_file | smartctl | mock
}

// Snapshot holds all discovered disk readings and aggregated maxima.
type Snapshot struct {
	Available       bool          `json:"available"`
	HDDMax          *float64      `json:"hdd_max"`
	NVMeMax         *float64      `json:"nvme_max"`
	Items           []DiskReading `json:"items"`
	PollIntervalSec int           `json:"poll_interval_sec"`
	SmartctlEnabled bool          `json:"smartctl_enabled"`
	Sources         []string      `json:"sources"`
	Warnings        []string      `json:"warnings,omitempty"`
	UpdatedAt       int64         `json:"updated_at"`
}

// Options configures low-frequency disk temperature collection.
type Options struct {
	SysRoot      string
	DevRoot      string
	StateFile    string
	Smartctl     bool
	PollInterval time.Duration
	Mock         bool
}

// Service manages low-frequency disk temperature sampling and caches results in RAM.
type Service struct {
	opts      Options
	hub       *sse.Hub
	startTime time.Time

	mu     sync.RWMutex
	cached Snapshot
}

// NewService creates a Disk Temperature Service (minimum poll interval enforced at 60s).
func NewService(opts Options, hub *sse.Hub) *Service {
	if opts.PollInterval < 60*time.Second {
		opts.PollInterval = 60 * time.Second
	}
	return &Service{
		opts:      opts,
		hub:       hub,
		startTime: time.Now(),
		cached: Snapshot{
			Items:           []DiskReading{},
			Sources:         []string{},
			PollIntervalSec: int(opts.PollInterval.Seconds()),
			SmartctlEnabled: opts.Smartctl,
		},
	}
}

// Run samples disk temperatures once at startup and then every PollInterval (default 60s).
func (s *Service) Run(ctx context.Context) {
	s.SampleOnce(ctx)

	interval := s.opts.PollInterval
	if s.opts.Mock {
		// Faster refresh in local mock mode so charts show smooth variation.
		interval = 10 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.SampleOnce(ctx)
		}
	}
}

// SampleOnce performs one disk collection pass and updates the RAM cache.
func (s *Service) SampleOnce(ctx context.Context) Snapshot {
	var snap Snapshot
	if s.opts.Mock {
		snap = s.sampleMock()
	} else {
		snap = s.sampleLive(ctx)
	}

	s.mu.Lock()
	s.cached = snap
	s.mu.Unlock()

	if s.hub != nil {
		s.hub.Broadcast("disks_updated", snap)
	}
	return snap
}

// Snapshot returns the most recent cached disk readings (zero I/O).
func (s *Service) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cached
}

// EnrichTelemetry attaches cached HDDMax and NVMeMax onto live TelemetrySnapshots in O(1) RAM.
func (s *Service) EnrichTelemetry(_ context.Context, snap *platform.TelemetrySnapshot) {
	ds := s.Snapshot()
	if ds.HDDMax != nil {
		v := *ds.HDDMax
		snap.Temperatures.HDDMax = &v
	}
	if ds.NVMeMax != nil {
		v := *ds.NVMeMax
		snap.Temperatures.NVMeMax = &v
	}
}

func (s *Service) sampleMock() Snapshot {
	sec := time.Since(s.startTime).Seconds()
	wave := math.Sin(sec / 40.0)
	t1 := round1(36.0 + wave*1.2)
	t2 := round1(37.5 + wave*1.4)
	t4 := round1(35.0 + wave*0.9)
	n1 := round1(44.5 + wave*2.2)
	n2 := round1(46.0 + wave*2.5)

	items := []DiskReading{
		{Device: "sata1", Kind: KindHDD, Model: "WD Red Plus 8TB (Mock)", TempC: &t1, Source: "mock"},
		{Device: "sata2", Kind: KindHDD, Model: "WD Red Plus 8TB (Mock)", TempC: &t2, Source: "mock"},
		{Device: "sata3", Kind: KindHDD, Model: "Seagate IronWolf 8TB (Mock)", TempC: nil, Standby: true, Source: "mock"},
		{Device: "sata4", Kind: KindHDD, Model: "Seagate IronWolf 8TB (Mock)", TempC: &t4, Source: "mock"},
		{Device: "nvme0n1", Kind: KindNVMe, Model: "Samsung 980 PRO 1TB (Mock)", TempC: &n1, Source: "mock"},
		{Device: "nvme1n1", Kind: KindNVMe, Model: "WD Black SN850X 2TB (Mock)", TempC: &n2, Source: "mock"},
	}

	return buildSnapshot(items, nil, nil, int(s.opts.PollInterval.Seconds()), s.opts.Smartctl, []string{"mock"}, nil)
}

func (s *Service) sampleLive(ctx context.Context) Snapshot {
	byDev := make(map[string]DiskReading)
	sourceSet := make(map[string]bool)
	var warnings []string

	// Tier 1: Zero-privilege kernel hwmon (nvme & drivetemp) via existing /host/sys:ro
	if hwItems := readSysfsDiskHwmon(s.opts.SysRoot); len(hwItems) > 0 {
		sourceSet["hwmon"] = true
		for _, it := range hwItems {
			byDev[it.Device] = it
		}
	}

	// Tier 2: Optional zero-privilege read-only host state file (e.g. /host/tmp/qnap8528_disks.json)
	var fileHDDMax, fileNVMeMax *float64
	if s.opts.StateFile != "" {
		maxAge := 3 * s.opts.PollInterval
		if maxAge < 10*time.Minute {
			maxAge = 10 * time.Minute
		}
		if fItems, fHdd, fNvme, ok := readStateFile(s.opts.StateFile, maxAge); ok {
			sourceSet["state_file"] = true
			fileHDDMax = fHdd
			fileNVMeMax = fNvme
			for _, it := range fItems {
				byDev[it.Device] = it
			}
		}
	}

	// Tier 3: Optional standby-safe smartctl (explicitly opted in via Q8528_DISK_SMARTCTL=true)
	if s.opts.Smartctl {
		devRoot := resolveSmartctlDevRoot(s.opts.DevRoot)
		smItems, smWarns := readSmartctlDisks(ctx, devRoot, s.opts.SysRoot)
		if len(smItems) > 0 {
			sourceSet["smartctl"] = true
			for _, it := range smItems {
				if existing, exists := byDev[it.Device]; exists && existing.TempC != nil && it.TempC == nil && !it.Standby {
					continue
				}
				byDev[it.Device] = it
			}
		}
		warnings = append(warnings, smWarns...)
	}

	items := make([]DiskReading, 0, len(byDev))
	for _, it := range byDev {
		items = append(items, it)
	}
	sources := make([]string, 0, len(sourceSet))
	for k := range sourceSet {
		sources = append(sources, k)
	}
	sort.Strings(sources)

	return buildSnapshot(items, fileHDDMax, fileNVMeMax, int(s.opts.PollInterval.Seconds()), s.opts.Smartctl, sources, warnings)
}

func buildSnapshot(items []DiskReading, fallbackHDD, fallbackNVMe *float64, pollSec int, smartctl bool, sources []string, warnings []string) Snapshot {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].Device < items[j].Device
	})

	var hddMax, nvmeMax *float64
	for _, it := range items {
		if it.TempC == nil {
			continue
		}
		v := *it.TempC
		switch it.Kind {
		case KindHDD:
			if hddMax == nil || v > *hddMax {
				c := v
				hddMax = &c
			}
		case KindNVMe:
			if nvmeMax == nil || v > *nvmeMax {
				c := v
				nvmeMax = &c
			}
		}
	}

	if hddMax == nil && fallbackHDD != nil {
		v := *fallbackHDD
		hddMax = &v
	}
	if nvmeMax == nil && fallbackNVMe != nil {
		v := *fallbackNVMe
		nvmeMax = &v
	}

	return Snapshot{
		Available:       len(items) > 0 || hddMax != nil || nvmeMax != nil,
		HDDMax:          hddMax,
		NVMeMax:         nvmeMax,
		Items:           items,
		PollIntervalSec: pollSec,
		SmartctlEnabled: smartctl,
		Sources:         sources,
		Warnings:        warnings,
		UpdatedAt:       time.Now().UnixMilli(),
	}
}

// readSysfsDiskHwmon scans <sysRoot>/class/hwmon/hwmon* for native kernel nvme & drivetemp nodes.
func readSysfsDiskHwmon(sysRoot string) []DiskReading {
	if sysRoot == "" {
		return nil
	}
	matches, err := filepath.Glob(filepath.Join(sysRoot, "class", "hwmon", "hwmon*"))
	if err != nil {
		return nil
	}
	sort.Strings(matches)

	var out []DiskReading
	for _, dir := range matches {
		name, ok := readTrimmed(filepath.Join(dir, "name"))
		if !ok {
			continue
		}
		switch name {
		case "nvme":
			temp, ok := readMilliC(filepath.Join(dir, "temp1_input"))
			if !ok {
				continue
			}
			model, _ := readTrimmed(filepath.Join(dir, "device", "model"))
			devName := resolveNVMeName(dir)
			out = append(out, DiskReading{
				Device: devName,
				Kind:   KindNVMe,
				Model:  model,
				TempC:  &temp,
				Source: "hwmon",
			})
		case "drivetemp":
			model, _ := readTrimmed(filepath.Join(dir, "device", "model"))
			devName := resolveBlockName(dir)
			temp, ok := readMilliC(filepath.Join(dir, "temp1_input"))
			if ok {
				out = append(out, DiskReading{
					Device: devName,
					Kind:   KindHDD,
					Model:  model,
					TempC:  &temp,
					Source: "hwmon",
				})
			} else if devName != "" {
				// Kernel drivetemp fails temp1_input read when a SATA drive is in standby without waking it.
				out = append(out, DiskReading{
					Device:  devName,
					Kind:    KindHDD,
					Model:   model,
					TempC:   nil,
					Standby: true,
					Source:  "hwmon",
				})
			}
		}
	}
	return out
}

func resolveNVMeName(hwmonDir string) string {
	devDir := filepath.Join(hwmonDir, "device")
	if entries, err := os.ReadDir(devDir); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "nvme") && strings.Contains(e.Name(), "n") {
				return e.Name()
			}
		}
	}
	if target, err := filepath.EvalSymlinks(devDir); err == nil {
		base := filepath.Base(target)
		if strings.HasPrefix(base, "nvme") {
			return base
		}
	}
	return filepath.Base(hwmonDir)
}

func resolveBlockName(hwmonDir string) string {
	blockDir := filepath.Join(hwmonDir, "device", "block")
	if entries, err := os.ReadDir(blockDir); err == nil {
		for _, e := range entries {
			if e.Name() != "" {
				return e.Name()
			}
		}
	}
	return filepath.Base(hwmonDir)
}

type stateFileJSON struct {
	HDDMax  *float64      `json:"hdd_max"`
	NVMeMax *float64      `json:"nvme_max"`
	Items   []DiskReading `json:"items"`
}

// readStateFile parses an optional host-generated JSON or KEY=VALUE disk temperature file.
func readStateFile(path string, maxAge time.Duration) (items []DiskReading, hddMax, nvmeMax *float64, ok bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil, nil, nil, false
	}
	if maxAge > 0 && time.Since(info.ModTime()) > maxAge {
		return nil, nil, nil, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil, false
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, nil, nil, false
	}

	if strings.HasPrefix(trimmed, "{") {
		var parsed stateFileJSON
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			return nil, nil, nil, false
		}
		for i := range parsed.Items {
			if parsed.Items[i].Source == "" {
				parsed.Items[i].Source = "state_file"
			}
		}
		return parsed.Items, parsed.HDDMax, parsed.NVMeMax, true
	}

	// Simple KEY=VALUE fallback (e.g., HDD_MAX=37, NVME_MAX=44, sata1=36, sata3=standby)
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.TrimSpace(parts[0])
		v := strings.TrimSpace(parts[1])
		switch strings.ToUpper(k) {
		case "HDD_MAX":
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				val := round1(f)
				hddMax = &val
				ok = true
			}
		case "NVME_MAX":
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				val := round1(f)
				nvmeMax = &val
				ok = true
			}
		default:
			kind := KindHDD
			if strings.HasPrefix(strings.ToLower(k), "nvme") {
				kind = KindNVMe
			}
			if strings.EqualFold(v, "standby") || strings.EqualFold(v, "sleep") {
				items = append(items, DiskReading{Device: k, Kind: kind, Standby: true, Source: "state_file"})
				ok = true
			} else if f, err := strconv.ParseFloat(v, 64); err == nil {
				val := round1(f)
				items = append(items, DiskReading{Device: k, Kind: kind, TempC: &val, Source: "state_file"})
				ok = true
			}
		}
	}
	return items, hddMax, nvmeMax, ok
}

var (
	sataBaseRE     = regexp.MustCompile(`^(sata[0-9]+|sd[a-z]+)$`)
	synoSataBaseRE = regexp.MustCompile(`^sata[0-9]+$`)
	nvmeNsBaseRE   = regexp.MustCompile(`^nvme[0-9]+n[0-9]+$`)
	nvmeCtrlBaseRE = regexp.MustCompile(`^nvme[0-9]+$`)
	smartTempRE    = regexp.MustCompile(`(?m)^\s*(194|190)\s+\S+\s+\S+\s+\S+\s+\S+\s+\S+\s+\S+\s+\S+\s+\S+\s+([0-9]+)`)
	nvmeTempRE     = regexp.MustCompile(`(?m)^Temperature:\s+([0-9]+)\s+Celsius`)
	modelLineRE    = regexp.MustCompile(`(?m)^(?:Device Model|Model Number):\s+(.+)$`)
	leadingIntRE   = regexp.MustCompile(`^\s*([0-9]+)`)
)

type smartctlJSON struct {
	ModelName   string `json:"model_name"`
	DeviceModel string `json:"device_model"`
	PowerMode   string `json:"power_mode"`
	Temperature *struct {
		Current *float64 `json:"current"`
	} `json:"temperature"`
	AtaSmartAttributes *struct {
		Table []struct {
			ID  int `json:"id"`
			Raw struct {
				Value  int64  `json:"value"`
				String string `json:"string"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	NvmeSmartHealthLog *struct {
		Temperature *float64 `json:"temperature"`
	} `json:"nvme_smart_health_information_log"`
	Smartctl *struct {
		ExitStatus int `json:"exit_status"`
		Messages   []struct {
			String   string `json:"string"`
			Severity string `json:"severity"`
		} `json:"messages"`
	} `json:"smartctl"`
}

type smartctlResult struct {
	Model   string
	TempC   *float64
	Standby bool
	ErrMsg  string
}

func resolveSmartctlDevRoot(configured string) string {
	if configured != "" {
		return configured
	}
	if info, err := os.Stat("/host/dev"); err == nil && info.IsDir() {
		return "/host/dev"
	}
	return "/dev"
}

// isRemovableOrUSBDisk skips USB sticks / RR boot sticks exposed as /dev/sd* when the entire
// host /dev directory is mounted into the container, avoiding spurious SMART warnings.
func isRemovableOrUSBDisk(sysRoot, base string) bool {
	if sysRoot == "" || !strings.HasPrefix(base, "sd") {
		return false
	}
	blockPath := filepath.Join(sysRoot, "block", base)
	if rem, ok := readTrimmed(filepath.Join(blockPath, "removable")); ok && rem == "1" {
		return true
	}
	if link, err := os.Readlink(blockPath); err == nil {
		if strings.Contains(strings.ToLower(link), "/usb") {
			return true
		}
	}
	return false
}

func discoverSmartctlDevices(candidates []string, sysRoot string) []string {
	seen := make(map[string]bool)
	nvmeNsCtrls := make(map[string]bool)
	var out []string

	for _, c := range candidates {
		base := filepath.Base(c)
		if nvmeNsBaseRE.MatchString(base) {
			// e.g. /host/dev/nvme0n1 -> controller /host/dev/nvme0
			if nIdx := strings.Index(base[4:], "n"); nIdx > 0 {
				nvmeNsCtrls[filepath.Join(filepath.Dir(c), base[:4+nIdx])] = true
			}
		}
	}

	for _, c := range candidates {
		if seen[c] {
			continue
		}
		base := filepath.Base(c)
		switch {
		case sataBaseRE.MatchString(base):
			if isRemovableOrUSBDisk(sysRoot, base) {
				continue
			}
			seen[c] = true
			out = append(out, c)
		case nvmeNsBaseRE.MatchString(base):
			seen[c] = true
			out = append(out, c)
		case nvmeCtrlBaseRE.MatchString(base):
			// Skip controller char device if a namespace block device (e.g. nvme0n1) is already present.
			if nvmeNsCtrls[c] {
				continue
			}
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

func smartctlArgsForDevice(dev string, forceSAT bool) []string {
	base := filepath.Base(dev)
	if nvmeNsBaseRE.MatchString(base) || nvmeCtrlBaseRE.MatchString(base) {
		return []string{"-j", "-d", "nvme", "-A", "-i", dev}
	}
	// Synology DSM exposes SATA bays as sata1..N, which upstream smartctl cannot
	// autodetect without explicit -d sat.
	if forceSAT || synoSataBaseRE.MatchString(base) {
		return []string{"-j", "-d", "sat", "-A", "-i", "-n", "standby", dev}
	}
	return []string{"-j", "-A", "-i", "-n", "standby", dev}
}

func readSmartctlDisks(ctx context.Context, devRoot, sysRoot string) ([]DiskReading, []string) {
	bin, err := exec.LookPath("smartctl")
	if err != nil {
		return nil, []string{"容器内未找到 smartctl 可执行文件"}
	}

	var rawCandidates []string
	for _, pat := range []string{"sata*", "sd*", "nvme*"} {
		matches, _ := filepath.Glob(filepath.Join(devRoot, pat))
		rawCandidates = append(rawCandidates, matches...)
	}
	devs := discoverSmartctlDevices(rawCandidates, sysRoot)
	if len(devs) == 0 {
		return nil, []string{fmt.Sprintf("已开启 Q8528_DISK_SMARTCTL，但在 %s 下未发现可测温的 sata*/sd*/nvme* 整盘节点", devRoot)}
	}

	var out []DiskReading
	var warnings []string

	for _, dev := range devs {
		base := filepath.Base(dev)
		isNVMe := nvmeNsBaseRE.MatchString(base) || nvmeCtrlBaseRE.MatchString(base)
		res := runSmartctl(ctx, bin, dev, false, isNVMe)
		// Fallback to explicit -d sat for sd* if autodetection fails.
		if !isNVMe && !synoSataBaseRE.MatchString(base) && !res.Standby && res.TempC == nil &&
			strings.Contains(strings.ToLower(res.ErrMsg), "unable to detect device type") {
			res = runSmartctl(ctx, bin, dev, true, false)
		}

		if !isNVMe && res.Standby {
			out = append(out, DiskReading{
				Device:  base,
				Kind:    KindHDD,
				Model:   res.Model,
				Standby: true,
				Source:  "smartctl",
			})
			continue
		}

		if res.TempC != nil {
			kind := KindHDD
			if isNVMe {
				kind = KindNVMe
			}
			out = append(out, DiskReading{
				Device: base,
				Kind:   kind,
				Model:  res.Model,
				TempC:  res.TempC,
				Source: "smartctl",
			})
			continue
		}

		if res.ErrMsg != "" {
			warnings = append(warnings, formatSmartctlWarning(base, isNVMe, res.ErrMsg))
		}
	}
	return out, warnings
}

func runSmartctl(ctx context.Context, bin, dev string, forceSAT, isNVMe bool) smartctlResult {
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args := smartctlArgsForDevice(dev, forceSAT)
	cmd := exec.CommandContext(callCtx, bin, args...)
	raw, _ := cmd.CombinedOutput()
	return parseSmartctlResult(string(raw), isNVMe)
}

func formatSmartctlWarning(dev string, isNVMe bool, msg string) string {
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "permission denied") || strings.Contains(lower, "operation not permitted") {
		hint := "cap_add: [SYS_RAWIO] 与 device_cgroup_rules: ['b 8:* r']"
		if isNVMe {
			hint = "cap_add: [SYS_RAWIO, SYS_ADMIN] 与 device_cgroup_rules: ['b 259:* r']"
		}
		return fmt.Sprintf("%s 无权限读取 SMART（请检查 docker-compose.yml 是否配置 %s）：%s", dev, hint, msg)
	}
	return fmt.Sprintf("%s 读取 SMART 失败：%s", dev, msg)
}

func parseSmartctlResult(output string, isNVMe bool) smartctlResult {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return smartctlResult{ErrMsg: "smartctl 无输出"}
	}

	if strings.HasPrefix(trimmed, "{") {
		var j smartctlJSON
		if err := json.Unmarshal([]byte(trimmed), &j); err == nil {
			res := smartctlResult{
				Model: strings.TrimSpace(j.ModelName),
			}
			if res.Model == "" {
				res.Model = strings.TrimSpace(j.DeviceModel)
			}

			// Collect diagnostic messages & check explicit STANDBY/SLEEP notices.
			var msgs []string
			if j.Smartctl != nil {
				for _, m := range j.Smartctl.Messages {
					s := strings.TrimSpace(m.String)
					if s != "" {
						msgs = append(msgs, s)
					}
				}
			}
			if isStandbyText(j.PowerMode) || isStandbyMessages(msgs) {
				res.Standby = true
				return res
			}

			if temp, ok := extractJSONTemp(&j); ok {
				res.TempC = &temp
				return res
			}

			if len(msgs) > 0 {
				res.ErrMsg = msgs[0]
			} else {
				res.ErrMsg = "未解析到温度字段"
			}
			return res
		}
	}

	// Plain-text fallback parser
	res := smartctlResult{}
	if isStandbyText(trimmed) {
		res.Standby = true
		return res
	}
	if m := modelLineRE.FindStringSubmatch(trimmed); len(m) > 1 {
		res.Model = strings.TrimSpace(m[1])
	}
	if temp, ok := parseSmartctlTemp(trimmed, isNVMe); ok {
		res.TempC = &temp
		return res
	}
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "smartctl ") && !strings.HasPrefix(line, "Copyright") {
			res.ErrMsg = line
			break
		}
	}
	return res
}

func extractJSONTemp(j *smartctlJSON) (float64, bool) {
	if j.Temperature != nil && j.Temperature.Current != nil {
		v := round1(*j.Temperature.Current)
		if v > 0 && v < 150 {
			return v, true
		}
	}
	if j.NvmeSmartHealthLog != nil && j.NvmeSmartHealthLog.Temperature != nil {
		v := round1(*j.NvmeSmartHealthLog.Temperature)
		if v > 0 && v < 150 {
			return v, true
		}
	}
	if j.AtaSmartAttributes != nil {
		// Prefer attribute 194 (Temperature_Celsius), fall back to 190 (Airflow_Temperature_Cel).
		for _, wantID := range []int{194, 190} {
			for _, attr := range j.AtaSmartAttributes.Table {
				if attr.ID != wantID {
					continue
				}
				if m := leadingIntRE.FindStringSubmatch(attr.Raw.String); len(m) > 1 {
					if v, err := strconv.ParseFloat(m[1], 64); err == nil && v > 0 && v < 150 {
						return round1(v), true
					}
				}
				lowByte := float64(attr.Raw.Value & 0xff)
				if lowByte > 0 && lowByte < 150 {
					return round1(lowByte), true
				}
			}
		}
	}
	return 0, false
}

func isStandbyText(s string) bool {
	upper := strings.ToUpper(s)
	// Guard against permission/open errors ever matching standby.
	if strings.Contains(upper, "PERMISSION DENIED") || strings.Contains(upper, "OPERATION NOT PERMITTED") {
		return false
	}
	return strings.Contains(upper, "STANDBY") || strings.Contains(upper, "SLEEP")
}

func isStandbyMessages(msgs []string) bool {
	for _, m := range msgs {
		if isStandbyText(m) {
			return true
		}
	}
	return false
}

func parseSmartctlTemp(output string, isNVMe bool) (float64, bool) {
	if isNVMe {
		if m := nvmeTempRE.FindStringSubmatch(output); len(m) > 1 {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				return round1(v), true
			}
		}
	}
	if m := smartTempRE.FindStringSubmatch(output); len(m) > 2 {
		if v, err := strconv.ParseFloat(m[2], 64); err == nil {
			return round1(v), true
		}
	}
	if m := nvmeTempRE.FindStringSubmatch(output); len(m) > 1 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return round1(v), true
		}
	}
	return 0, false
}

func readTrimmed(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

func readMilliC(path string) (float64, bool) {
	s, ok := readTrimmed(path)
	if !ok || s == "" {
		return 0, false
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return round1(float64(v) / 1000.0), true
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

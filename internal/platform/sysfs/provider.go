package sysfs

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"q8528board/internal/platform"
)

// Provider reads live QNAP IT8528 hardware sensors exclusively via read-only sysfs.
// It NEVER writes to pwm*, pwm*_enable, or any hwmon node.
type Provider struct {
	sysRoot   string
	procStats *ProcStatsReader

	mu     sync.Mutex
	cached hwmonPaths
}

// NewProvider creates a read-only sysfs + /proc HardwareProvider.
func NewProvider(sysRoot, procRoot string) *Provider {
	return &Provider{
		sysRoot:   sysRoot,
		procStats: NewProcStatsReader(procRoot),
	}
}

func (p *Provider) Mode() string {
	return "live"
}

func (p *Provider) resolvePaths() hwmonPaths {
	p.mu.Lock()
	defer p.mu.Unlock()

	cpuValid := p.cached.cpuDir != "" && validateCached(p.cached.cpuDir, p.cached.cpuDriver)
	ecValid := validateCached(p.cached.qnap8528Dir, "qnap8528")
	if !cpuValid || !ecValid {
		p.cached = discoverHwmon(p.sysRoot)
	}
	return p.cached
}

func (p *Provider) throttlePath() string {
	return filepath.Join(p.sysRoot, "devices", "system", "cpu", "cpu0", "thermal_throttle", "package_throttle_count")
}

// ProbeCapabilities checks actual sysfs node presence without hardcoding indices.
func (p *Provider) ProbeCapabilities(_ context.Context) platform.SensorCapabilities {
	paths := p.resolvePaths()
	caps := platform.SensorCapabilities{
		CoretempDetected:       paths.cpuDir != "",
		CPUSensorDriver:        paths.cpuDriver,
		Qnap8528HwmonDetected:  paths.qnap8528Dir != "",
		ThrottleCountSupported: fileExists(p.throttlePath()),
	}
	if paths.cpuDir != "" {
		_, cores, _ := readCPUTemps(paths.cpuDir, paths.cpuDriver)
		caps.CPUCoreCount = len(cores)
	}
	if paths.qnap8528Dir != "" {
		fans, _ := readECFans(paths.qnap8528Dir)
		caps.FanCount = len(fans)
		for _, f := range fans {
			if f.Fault != nil {
				caps.FanFaultSupported = true
			}
			if f.PWMEnable != nil {
				caps.PWMEnableSupported = true
			}
		}
		if !caps.PWMEnableSupported && fileExists(filepath.Join(paths.qnap8528Dir, "pwm1_enable")) {
			caps.PWMEnableSupported = true
		}
		ecTemps, _, _ := readECTemps(paths.qnap8528Dir)
		caps.ECTempCount = len(ecTemps)
	}
	return caps
}

// ReadTelemetry reads CPU (coretemp/k10temp), qnap8528 hwmon (all fans & EC temps), and CPU throttle counters.
func (p *Provider) ReadTelemetry(_ context.Context) (platform.TelemetrySnapshot, error) {
	paths := p.resolvePaths()
	snap := platform.TelemetrySnapshot{
		TS: time.Now().UnixMilli(),
		Temperatures: platform.Temperatures{
			CPUCores: []float64{},
		},
		Fan: platform.FanTelemetry{
			ControlMode: "unknown",
		},
	}

	if paths.cpuDir != "" {
		pkg, cores, maxCore := readCPUTemps(paths.cpuDir, paths.cpuDriver)
		snap.Temperatures.CPUPkg = pkg
		snap.Temperatures.CPUCores = cores
		snap.Temperatures.CPUMax = maxCore
	}

	if paths.qnap8528Dir != "" {
		ecTemps, sysTemp, caseTemp := readECTemps(paths.qnap8528Dir)
		snap.Temperatures.ECTemps = ecTemps
		snap.Temperatures.Sys = sysTemp
		snap.Temperatures.Case = caseTemp

		fans, primary := readECFans(paths.qnap8528Dir)
		snap.Fans = fans
		snap.Fan = primary
	}

	if throttle, ok := readInt64(p.throttlePath()); ok {
		snap.CPU.PackageThrottleCount = throttle
	}

	if p.procStats != nil {
		snap.System = p.procStats.Read(time.Now())
	}

	return snap, nil
}

// readCPUTemps supports both Intel coretemp (any core count) and AMD k10temp/zenpower/k8temp.
func readCPUTemps(cpuDir, driver string) (pkg *float64, cores []float64, maxCore *float64) {
	cores = []float64{}
	inputs := scanIndexedInputs(cpuDir, "temp", "_input")
	if len(inputs) == 0 {
		return nil, cores, nil
	}

	type tempSample struct {
		index int
		label string
		val   float64
	}
	var samples []tempSample
	hasLabels := false
	for _, in := range inputs {
		v, ok := readMilliCelsius(in.Path)
		if !ok {
			continue
		}
		lbl, _ := readTrimmed(filepath.Join(cpuDir, fmt.Sprintf("temp%d_label", in.Index)))
		if lbl != "" {
			hasLabels = true
		}
		samples = append(samples, tempSample{index: in.Index, label: lbl, val: *v})
	}
	if len(samples) == 0 {
		return nil, cores, nil
	}

	recordCore := func(v float64) {
		cores = append(cores, v)
		if maxCore == nil || v > *maxCore {
			c := v
			maxCore = &c
		}
	}

	if driver == "k10temp" || driver == "zenpower" || driver == "k8temp" {
		var tdie, tctl *float64
		for _, s := range samples {
			lower := strings.ToLower(s.label)
			v := s.val
			switch {
			case lower == "tdie":
				tdie = &v
			case lower == "tctl":
				tctl = &v
			case strings.HasPrefix(lower, "tccd"):
				recordCore(v)
			}
		}
		switch {
		case tdie != nil:
			pkg = tdie
		case tctl != nil:
			pkg = tctl
		default:
			v := samples[0].val
			pkg = &v
		}
		if maxCore == nil && pkg != nil {
			v := *pkg
			maxCore = &v
		}
		return pkg, cores, maxCore
	}

	// Intel coretemp (and generic fallback)
	if hasLabels {
		for _, s := range samples {
			lower := strings.ToLower(s.label)
			v := s.val
			switch {
			case strings.HasPrefix(lower, "package"):
				if pkg == nil {
					pkg = &v
				}
			case strings.HasPrefix(lower, "core"):
				recordCore(v)
			}
		}
		if pkg == nil {
			if maxCore != nil {
				v := *maxCore
				pkg = &v
			} else {
				v := samples[0].val
				pkg = &v
			}
		}
		if maxCore == nil && pkg != nil {
			v := *pkg
			maxCore = &v
		}
		return pkg, cores, maxCore
	}

	// No temp*_label files present: temp1 is package, temp2..N are individual cores.
	for _, s := range samples {
		v := s.val
		if s.index == 1 && pkg == nil {
			pkg = &v
		} else {
			recordCore(v)
		}
	}
	if pkg == nil && maxCore != nil {
		v := *maxCore
		pkg = &v
	}
	if maxCore == nil && pkg != nil {
		v := *pkg
		maxCore = &v
	}
	return pkg, cores, maxCore
}

// readECTemps dynamically enumerates all qnap8528 temp*_input channels, automatically
// ignoring unconnected stub sensors (e.g. constant <= 2.5°C placeholders like temp11/temp12 on TS-466C).
func readECTemps(ecDir string) (channels []platform.ECTempChannel, sysTemp *float64, caseTemp *float64) {
	inputs := scanIndexedInputs(ecDir, "temp", "_input")
	for _, in := range inputs {
		v, ok := readMilliCelsius(in.Path)
		if !ok {
			continue
		}
		// Unconnected EC sensors return <= 2°C placeholders or out-of-range values (>= 125°C).
		if *v <= 2.5 || *v >= 125.0 {
			continue
		}

		id := "temp" + strconv.Itoa(in.Index)
		label, _ := readTrimmed(filepath.Join(ecDir, fmt.Sprintf("temp%d_label", in.Index)))
		if label == "" {
			switch in.Index {
			case 1:
				label = "主板 SYS"
			case 6:
				label = "机箱 CASE"
			default:
				label = fmt.Sprintf("EC 通道 %d", in.Index)
			}
		}

		val := *v
		channels = append(channels, platform.ECTempChannel{
			ID:    id,
			Label: label,
			TempC: val,
		})

		if in.Index == 1 && sysTemp == nil {
			c := val
			sysTemp = &c
		}
		if in.Index == 6 && caseTemp == nil {
			c := val
			caseTemp = &c
		}
	}

	// Fallback mapping for QNAP boards whose mainboard/case sensors use different EC channel numbers.
	if sysTemp == nil && len(channels) > 0 {
		c := channels[0].TempC
		sysTemp = &c
	}
	if caseTemp == nil && len(channels) > 1 {
		for _, ch := range channels {
			if ch.ID != "temp1" {
				c := ch.TempC
				caseTemp = &c
				break
			}
		}
	}
	return channels, sysTemp, caseTemp
}

// readECFans dynamically enumerates all qnap8528 fan*_input channels and associated PWM/fault nodes.
func readECFans(ecDir string) (fans []platform.FanChannel, primary platform.FanTelemetry) {
	primary = platform.FanTelemetry{ControlMode: "unknown"}
	inputs := scanIndexedInputs(ecDir, "fan", "_input")

	for _, in := range inputs {
		rpm, ok := readInt(in.Path)
		if !ok {
			continue
		}
		id := "fan" + strconv.Itoa(in.Index)
		label, _ := readTrimmed(filepath.Join(ecDir, fmt.Sprintf("fan%d_label", in.Index)))
		if label == "" {
			label = fmt.Sprintf("风扇 %d", in.Index)
		}

		ch := platform.FanChannel{
			ID:    id,
			Label: label,
			RPM:   rpm,
		}
		if pwm, ok := readInt(filepath.Join(ecDir, fmt.Sprintf("pwm%d", in.Index))); ok {
			ch.PWM = pwm
			pct := math.Round(float64(*pwm)/255.0*1000.0) / 10.0
			ch.PWMPercent = &pct
		}
		if enable, ok := readInt(filepath.Join(ecDir, fmt.Sprintf("pwm%d_enable", in.Index))); ok {
			ch.PWMEnable = enable
			ch.ControlMode = platform.ControlModeFromPWMEnable(enable)
		}
		if faultRaw, ok := readInt(filepath.Join(ecDir, fmt.Sprintf("fan%d_fault", in.Index))); ok {
			fault := *faultRaw != 0
			ch.Fault = &fault
		}
		fans = append(fans, ch)
	}

	if len(fans) > 0 {
		first := fans[0]
		primary.RPM = first.RPM
		primary.PWM = first.PWM
		primary.PWMPercent = first.PWMPercent
		primary.PWMEnable = first.PWMEnable
		if first.ControlMode != "" {
			primary.ControlMode = first.ControlMode
		}
		primary.Fault = first.Fault
	}

	// Ensure pwm1/pwm1_enable are still read even if fan1_input is temporarily missing.
	if primary.PWM == nil {
		if pwm, ok := readInt(filepath.Join(ecDir, "pwm1")); ok {
			primary.PWM = pwm
			pct := math.Round(float64(*pwm)/255.0*1000.0) / 10.0
			primary.PWMPercent = &pct
		}
	}
	if primary.PWMEnable == nil {
		if enable, ok := readInt(filepath.Join(ecDir, "pwm1_enable")); ok {
			primary.PWMEnable = enable
			primary.ControlMode = platform.ControlModeFromPWMEnable(enable)
		}
	}
	return fans, primary
}

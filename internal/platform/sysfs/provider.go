package sysfs

import (
	"context"
	"math"
	"path/filepath"
	"sync"
	"time"

	"q8528board/internal/platform"
)

// Provider reads live TS-466C hardware sensors exclusively via read-only sysfs.
// It NEVER writes to pwm1, pwm1_enable, or any hwmon node.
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

	if !validateCached(p.cached.coretempDir, "coretemp") || !validateCached(p.cached.qnap8528Dir, "qnap8528") {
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
		CoretempDetected:       paths.coretempDir != "",
		Qnap8528HwmonDetected:  paths.qnap8528Dir != "",
		ThrottleCountSupported: fileExists(p.throttlePath()),
	}
	if paths.qnap8528Dir != "" {
		caps.FanFaultSupported = fileExists(filepath.Join(paths.qnap8528Dir, "fan1_fault"))
		caps.PWMEnableSupported = fileExists(filepath.Join(paths.qnap8528Dir, "pwm1_enable"))
	}
	return caps
}

// ReadTelemetry reads coretemp, qnap8528 hwmon, and CPU throttle counters.
// On TS-466C, qnap8528 temp11_input and temp12_input are unconnected 2°C placeholders and are ignored.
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

	if paths.coretempDir != "" {
		if pkg, ok := readMilliCelsius(filepath.Join(paths.coretempDir, "temp1_input")); ok {
			snap.Temperatures.CPUPkg = pkg
		}
		var maxCore *float64
		for idx := 2; idx <= 5; idx++ {
			name := "temp" + string(rune('0'+idx)) + "_input"
			if c, ok := readMilliCelsius(filepath.Join(paths.coretempDir, name)); ok {
				snap.Temperatures.CPUCores = append(snap.Temperatures.CPUCores, *c)
				if maxCore == nil || *c > *maxCore {
					v := *c
					maxCore = &v
				}
			}
		}
		snap.Temperatures.CPUMax = maxCore
	}

	if paths.qnap8528Dir != "" {
		if sysTemp, ok := readMilliCelsius(filepath.Join(paths.qnap8528Dir, "temp1_input")); ok {
			snap.Temperatures.Sys = sysTemp
		}
		if caseTemp, ok := readMilliCelsius(filepath.Join(paths.qnap8528Dir, "temp6_input")); ok {
			snap.Temperatures.Case = caseTemp
		}
		// temp11_input and temp12_input are intentionally omitted (constant 2000 mC placeholders).

		if rpm, ok := readInt(filepath.Join(paths.qnap8528Dir, "fan1_input")); ok {
			snap.Fan.RPM = rpm
		}
		if pwm, ok := readInt(filepath.Join(paths.qnap8528Dir, "pwm1")); ok {
			snap.Fan.PWM = pwm
			pct := math.Round(float64(*pwm)/255.0*1000.0) / 10.0
			snap.Fan.PWMPercent = &pct
		}
		if enable, ok := readInt(filepath.Join(paths.qnap8528Dir, "pwm1_enable")); ok {
			snap.Fan.PWMEnable = enable
			snap.Fan.ControlMode = platform.ControlModeFromPWMEnable(enable)
		}
		if faultRaw, ok := readInt(filepath.Join(paths.qnap8528Dir, "fan1_fault")); ok {
			fault := *faultRaw != 0
			snap.Fan.Fault = &fault
		}
	}

	if throttle, ok := readInt64(p.throttlePath()); ok {
		snap.CPU.PackageThrottleCount = throttle
	}

	if p.procStats != nil {
		snap.System = p.procStats.Read(time.Now())
	}

	return snap, nil
}

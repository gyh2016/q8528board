package mock

import (
	"context"
	"fmt"
	"math"
	"os"
	"sync"
	"time"

	"q8528board/internal/fanconf"
	"q8528board/internal/platform"
)

// Provider simulates a TS-466C hardware platform AND the host fan_ctrl.sh daemon
// for full local closed-loop development on macOS / non-NAS machines.
type Provider struct {
	confPath string
	logPath  string

	mu            sync.Mutex
	startTime     time.Time
	cfg           fanconf.FanConfig
	lastConfMtime int64
	currentPWM    int
	pwmEnable     int
	throttleCount int64
	fanFault      bool
}

// NewProvider initializes the mock provider and prepares default fan.conf and log files if absent.
func NewProvider(confPath, logPath string) (*Provider, error) {
	defaultCfg := fanconf.DefaultConfig()
	if _, err := os.Stat(confPath); os.IsNotExist(err) {
		raw := fanconf.FormatCanonical(defaultCfg)
		if err := os.WriteFile(confPath, raw, 0o644); err != nil {
			return nil, fmt.Errorf("create mock fan.conf: %w", err)
		}
	}

	cfg := defaultCfg
	var mtime int64
	if info, err := os.Stat(confPath); err == nil {
		mtime = info.ModTime().UnixNano()
		if raw, err := os.ReadFile(confPath); err == nil {
			if parsed, err := fanconf.Parse(raw); err == nil {
				cfg = parsed
			}
		}
	}

	p := &Provider{
		confPath:      confPath,
		logPath:       logPath,
		startTime:     time.Now(),
		cfg:           cfg,
		lastConfMtime: mtime,
		currentPWM:    96,
		pwmEnable:     1,
	}
	if cfg.Mode == fanconf.ModeEC {
		p.pwmEnable = 2
	}

	p.appendLog("[INFO]   qnap8528 mock fan_ctrl started (hwmon=mock/hwmon2, coretemp=mock/hwmon1)")
	p.appendLog(fmt.Sprintf("[INFO]   loaded %s: MODE=%s MIN_PWM=%d MAX_PWM=%d INTERVAL=%d",
		confPath, cfg.Mode, cfg.MinPWM, cfg.MaxPWM, cfg.Interval))

	return p, nil
}

func (p *Provider) Mode() string {
	return "mock"
}

// RunSimulator mimics host fan_ctrl.sh polling fan.conf mtime and updating PWM.
func (p *Provider) RunSimulator(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	tickCount := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tickCount++
			p.checkReload()
			if tickCount%2 == 0 {
				p.stepFanControl(tickCount%20 == 0)
			}
		}
	}
}

func (p *Provider) checkReload() {
	info, err := os.Stat(p.confPath)
	if err != nil {
		return
	}
	mtime := info.ModTime().UnixNano()

	p.mu.Lock()
	if mtime == p.lastConfMtime {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	raw, err := os.ReadFile(p.confPath)
	if err != nil {
		return
	}
	parsed, err := fanconf.Parse(raw)
	if err != nil {
		p.appendLog(fmt.Sprintf("[ERROR]  reload failed: %v", err))
		return
	}
	if err := fanconf.Validate(parsed); err != nil {
		p.appendLog(fmt.Sprintf("[ERROR]  validation failed: %v", err))
		return
	}

	p.mu.Lock()
	prevMode := p.cfg.Mode
	p.cfg = parsed
	p.lastConfMtime = mtime
	if parsed.Mode == fanconf.ModeEC {
		p.pwmEnable = 2
	} else {
		p.pwmEnable = 1
	}
	p.mu.Unlock()

	p.appendLog(fmt.Sprintf("[RELOAD] fan.conf mtime changed (%d), validating...", mtime))
	p.appendLog(fmt.Sprintf("[RELOAD] Loaded fan.conf: MODE=%s FIXED_PWM=%d MIN_PWM=%d MAX_PWM=%d CURVE_CPU_PKG=%s",
		parsed.Mode, parsed.FixedPWM, parsed.MinPWM, parsed.MaxPWM, fanconf.FormatCurve(parsed.Curves.CPUPkg)))
	p.appendLog("[INFO]   Synced fan.conf to /volume1/Backup/qnap8528/fan.conf")
	if prevMode != parsed.Mode {
		p.appendLog(fmt.Sprintf("[MODE]   switched %s -> %s (pwm1_enable=%d)", prevMode, parsed.Mode, p.pwmEnable))
	}
	p.stepFanControl(true)
}

func (p *Provider) sampleTemps(now time.Time) (cpuPkg float64, cores []float64, cpuMax float64, sys float64, caseTemp float64) {
	sec := now.Sub(p.startTime).Seconds()
	// Smooth wave across ~56..72C so the live marker glides visibly along CURVE_CPU_PKG (60..95C).
	wave := math.Sin(sec/28.0)*7.5 + math.Sin(sec/9.5)*2.0
	cpuPkg = round1(63.5 + wave)
	offsets := []float64{-2.2, 0.4, -0.8, -2.7}
	cores = make([]float64, 4)
	cpuMax = -999
	for i, off := range offsets {
		c := round1(cpuPkg + off + math.Cos(sec/7.0+float64(i))*0.4)
		cores[i] = c
		if c > cpuMax {
			cpuMax = c
		}
	}
	sys = round1(41.5 + wave*0.32)
	caseTemp = round1(35.5 + wave*0.18)
	return
}

func (p *Provider) stepFanControl(logState bool) {
	cpuPkg, _, cpuMax, sys, caseTemp := p.sampleTemps(time.Now())

	p.mu.Lock()
	cfg := p.cfg
	var target int
	switch cfg.Mode {
	case fanconf.ModeFixed:
		p.pwmEnable = 1
		target = cfg.FixedPWM
	case fanconf.ModeEC:
		p.pwmEnable = 2
		// Simulated EC auto curve
		target = int(math.Round(70 + math.Max(0, cpuPkg-45)*2.6))
		if target < 70 {
			target = 70
		}
		if target > 220 {
			target = 220
		}
	default:
		p.pwmEnable = 1
		res := fanconf.EvalAll(cfg, fanconf.ChannelTemps{
			CPUPkg: &cpuPkg,
			Sys:    &sys,
			CPUMax: &cpuMax,
			Case:   &caseTemp,
		})
		target = res.TargetPWM
	}

	// Smooth ramp down using DOWN_STEP, immediate ramp up.
	if target >= p.currentPWM {
		p.currentPWM = target
	} else {
		step := cfg.DownStep
		if step < 1 {
			step = 8
		}
		p.currentPWM -= step
		if p.currentPWM < target {
			p.currentPWM = target
		}
	}
	applied := p.currentPWM
	p.mu.Unlock()

	if logState {
		rpm := pwmToRPM(applied)
		p.appendLog(fmt.Sprintf("[STATE]  mode=%s cpu_pkg=%.1fC sys=%.1fC case=%.1fC target_pwm=%d applied_pwm=%d rpm=%d",
			cfg.Mode, cpuPkg, sys, caseTemp, target, applied, rpm))
	}
}

func (p *Provider) ProbeCapabilities(_ context.Context) platform.SensorCapabilities {
	return platform.SensorCapabilities{
		CoretempDetected:       true,
		CPUSensorDriver:        "coretemp",
		CPUCoreCount:           4,
		Qnap8528HwmonDetected:  true,
		FanCount:               1,
		ECTempCount:            2,
		FanFaultSupported:      true,
		PWMEnableSupported:     true,
		ThrottleCountSupported: true,
	}
}

func (p *Provider) ReadTelemetry(_ context.Context) (platform.TelemetrySnapshot, error) {
	now := time.Now()
	cpuPkg, cores, cpuMax, sys, caseTemp := p.sampleTemps(now)

	p.mu.Lock()
	pwm := p.currentPWM
	pwmEnable := p.pwmEnable
	throttle := p.throttleCount
	fault := p.fanFault
	p.mu.Unlock()

	rpm := pwmToRPM(pwm)
	pct := round1(float64(pwm) / 255.0 * 100.0)
	ctrlMode := platform.ControlModeFromPWMEnable(&pwmEnable)

	// Realistic correlated CPU/memory/disk I/O telemetry for local mock preview.
	sec := now.Sub(p.startTime).Seconds()
	cpuUsage := round1(math.Max(4, math.Min(96, 38.0+math.Sin(sec/28.0)*28.0+math.Sin(sec/6.5)*11.0)))
	memTotal := int64(8192)
	memPct := round1(44.0 + math.Sin(sec/65.0)*6.5)
	memUsed := int64(math.Round(float64(memTotal) * memPct / 100.0))
	diskRead := round1(math.Max(0, 42.0+math.Sin(sec/17.0)*38.0+math.Cos(sec/5.5)*18.0))
	diskWrite := round1(math.Max(0, 24.0+math.Cos(sec/21.0)*26.0+math.Sin(sec/7.0)*14.0))

	return platform.TelemetrySnapshot{
		TS: now.UnixMilli(),
		Temperatures: platform.Temperatures{
			CPUPkg:   &cpuPkg,
			CPUCores: cores,
			CPUMax:   &cpuMax,
			Sys:      &sys,
			Case:     &caseTemp,
			ECTemps: []platform.ECTempChannel{
				{ID: "temp1", Label: "主板 SYS", TempC: sys},
				{ID: "temp6", Label: "机箱 CASE", TempC: caseTemp},
			},
		},
		Fan: platform.FanTelemetry{
			RPM:         &rpm,
			PWM:         &pwm,
			PWMPercent:  &pct,
			PWMEnable:   &pwmEnable,
			ControlMode: ctrlMode,
			Fault:       &fault,
		},
		Fans: []platform.FanChannel{
			{
				ID:          "fan1",
				Label:       "风扇 1",
				RPM:         &rpm,
				PWM:         &pwm,
				PWMPercent:  &pct,
				PWMEnable:   &pwmEnable,
				ControlMode: ctrlMode,
				Fault:       &fault,
			},
		},
		CPU: platform.CPUTelemetry{
			PackageThrottleCount: &throttle,
		},
		System: platform.SystemTelemetry{
			CPUUsagePercent: &cpuUsage,
			MemUsagePercent: &memPct,
			MemUsedMB:       &memUsed,
			MemTotalMB:      &memTotal,
			DiskReadMBs:     &diskRead,
			DiskWriteMBs:    &diskWrite,
		},
	}, nil
}

func (p *Provider) appendLog(msg string) {
	if p.logPath == "" {
		return
	}
	f, err := os.OpenFile(p.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}

func pwmToRPM(pwm int) int {
	return fanconf.MeasuredRPMForPWM(pwm)
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

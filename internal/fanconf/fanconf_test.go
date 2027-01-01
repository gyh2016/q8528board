package fanconf

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestParseAndRenderPreservesCommentsAndUnknownKeys(t *testing.T) {
	input := `# TS-466C host fan config
MODE=auto                # auto | fixed | ec
FIXED_PWM=120            # 40~255
INTERVAL=5
DISK_INTERVAL=60
MIN_PWM=76
MAX_PWM=255
DOWN_STEP=8
HYSTERESIS=4
CUSTOM_HOST_FLAG=keep_me

CURVE_CPU_PKG=60:76,70:116,80:166,90:226,95:255
CURVE_SYS=48:145,55:210
CURVE_CPU_MAX=
CURVE_CASE=
CURVE_HDD_MAX=
CURVE_NVME_MAX=
`
	cfg, err := Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if cfg.Mode != ModeAuto || cfg.MinPWM != 76 || len(cfg.Curves.CPUPkg) != 5 || len(cfg.Curves.Sys) != 2 {
		t.Fatalf("unexpected parsed config: %+v", cfg)
	}
	if len(cfg.Curves.Case) != 0 {
		t.Fatalf("expected empty CASE curve, got %+v", cfg.Curves.Case)
	}

	cfg.Mode = ModeFixed
	cfg.FixedPWM = 140
	rendered := string(RenderPreservingComments([]byte(input), cfg))
	if !strings.Contains(rendered, "MODE=fixed  # auto | fixed | ec") {
		t.Fatalf("expected inline comment preserved, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "CUSTOM_HOST_FLAG=keep_me") {
		t.Fatalf("expected unknown host key preserved, got:\n%s", rendered)
	}

	reparsed, err := Parse([]byte(rendered))
	if err != nil {
		t.Fatalf("re-parse failed: %v", err)
	}
	if reparsed.Mode != ModeFixed || reparsed.FixedPWM != 140 {
		t.Fatalf("roundtrip mismatch: %+v", reparsed)
	}
}

func TestValidateRejectsInvalidCases(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*FanConfig)
		field  string
	}{
		{
			name:   "invalid mode",
			mutate: func(c *FanConfig) { c.Mode = "manual" },
			field:  "mode",
		},
		{
			name:   "fixed pwm below 40",
			mutate: func(c *FanConfig) { c.FixedPWM = 0 },
			field:  "fixed_pwm",
		},
		{
			name:   "min greater than max",
			mutate: func(c *FanConfig) { c.MinPWM = 200; c.MaxPWM = 150 },
			field:  "max_pwm",
		},
		{
			name: "curve pwm below 40",
			mutate: func(c *FanConfig) {
				c.Curves.CPUPkg = []CurvePoint{{Temp: 50, PWM: 30}}
			},
			field: "curves.cpu_pkg",
		},
		{
			name: "curve temp not strictly ascending",
			mutate: func(c *FanConfig) {
				c.Curves.Sys = []CurvePoint{{Temp: 50, PWM: 100}, {Temp: 50, PWM: 150}}
			},
			field: "curves.sys",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tc.mutate(&cfg)
			err := Validate(cfg)
			if err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Field != tc.field {
				t.Fatalf("expected field %q, got %v", tc.field, err)
			}
		})
	}
}

func TestEvalCurveAndAll(t *testing.T) {
	cfg := DefaultConfig()
	if got := EvalCurve(cfg.Curves.CPUPkg, 59.9); got != 0 {
		t.Fatalf("below first point must return 0, got %d", got)
	}
	if got := EvalCurve(cfg.Curves.CPUPkg, 65.0); got != 96 {
		t.Fatalf("midpoint 65C between 60:76 and 70:116 must return 96, got %d", got)
	}
	if got := EvalCurve(cfg.Curves.CPUPkg, 102.0); got != 255 {
		t.Fatalf("above last point must hold 255, got %d", got)
	}

	cpu := 65.0
	sys := 42.0
	res := EvalAll(cfg, ChannelTemps{CPUPkg: &cpu, Sys: &sys})
	if res.TargetPWM != 96 || res.DominantChannel != "cpu_pkg" {
		t.Fatalf("unexpected EvalAll result: %+v", res)
	}

	// Below all thresholds should clamp to MinPWM (76)
	coolCPU := 45.0
	resCool := EvalAll(cfg, ChannelTemps{CPUPkg: &coolCPU, Sys: &sys})
	if resCool.TargetPWM != 76 {
		t.Fatalf("expected clamp to MinPWM 76, got %d", resCool.TargetPWM)
	}
}

func TestStoreSavePreservesInode(t *testing.T) {
	dir := t.TempDir()
	primary := filepath.Join(dir, "fan.conf")

	initial := FormatCanonical(DefaultConfig())
	if err := os.WriteFile(primary, initial, 0o644); err != nil {
		t.Fatal(err)
	}

	inodeOf := func(p string) uint64 {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			t.Skip("syscall.Stat_t unavailable")
		}
		return st.Ino
	}

	beforePrimaryIno := inodeOf(primary)

	store := NewStore(primary)
	cfg, meta, err := store.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if !meta.Writable {
		t.Fatalf("unexpected meta: %+v", meta)
	}

	// Shorter content to verify Truncate trims leftover tail bytes cleanly while preserving inode.
	cfg.Mode = ModeEC
	cfg.Curves.CPUPkg = []CurvePoint{{Temp: 60, PWM: 80}}
	res, err := store.Save(cfg, &meta.Mtime)
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if res.ExpectedReloadSec != cfg.Interval {
		t.Fatalf("unexpected SaveResult: %+v", res)
	}

	if got := inodeOf(primary); got != beforePrimaryIno {
		t.Fatalf("primary inode changed! before=%d after=%d", beforePrimaryIno, got)
	}

	// Verify re-read has no leftover bytes from previous longer file.
	reloaded, meta2, err := store.Load()
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if reloaded.Mode != ModeEC || len(reloaded.Curves.CPUPkg) != 1 {
		t.Fatalf("unexpected reloaded state: %+v meta=%+v", reloaded, meta2)
	}

	// Verify optimistic mtime conflict check.
	stale := meta2.Mtime - 10
	if _, err := store.Save(reloaded, &stale); !errors.Is(err, ErrMtimeConflict) {
		t.Fatalf("expected ErrMtimeConflict, got %v", err)
	}
}

func TestCalibrationConversionAndRoundtrip(t *testing.T) {
	// Exact empirical anchor points must roundtrip losslessly
	for _, pt := range ControlCalibration {
		if gotPWM := RPMToPWM(pt.RPM); gotPWM != pt.PWM {
			t.Fatalf("RPMToPWM(%d) = %d, want %d", pt.RPM, gotPWM, pt.PWM)
		}
		if gotRPM := PWMToRPM(pt.PWM); gotRPM != pt.RPM {
			t.Fatalf("PWMToRPM(%d) = %d, want %d", pt.PWM, gotRPM, pt.RPM)
		}
	}

	// Default TS-466C curve PWM values must roundtrip cleanly through RPM view
	def := DefaultConfig()
	for _, pt := range def.Curves.CPUPkg {
		rpm := PWMToRPM(pt.PWM)
		if back := RPMToPWM(rpm); back != pt.PWM {
			t.Fatalf("roundtrip drift for PWM %d -> %d RPM -> PWM %d", pt.PWM, rpm, back)
		}
	}

	// Bounds enforcement
	low := 850
	if _, err := ConvertRPMInput(def, &low, nil, nil, nil); err == nil {
		t.Fatalf("expected error for RPM below 900")
	}
	high := 2600
	if _, err := ConvertRPMInput(def, &high, nil, nil, nil); err == nil {
		t.Fatalf("expected error for RPM above 2500")
	}
}

func TestTesterSwitchesSpeedPreservesInodeAndRestores(t *testing.T) {
	dir := t.TempDir()
	primary := filepath.Join(dir, "fan.conf")

	origBytes := FormatCanonical(DefaultConfig())
	if err := os.WriteFile(primary, origBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	inodeOf := func(p string) uint64 {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			t.Skip("syscall.Stat_t unavailable")
		}
		return st.Ino
	}
	beforeIno := inodeOf(primary)

	store := NewStore(primary)
	tester := NewTester(store, nil)

	// Start first test at 1464 RPM (-> PWM 130)
	rpm1 := 1464
	st1, err := tester.Start(TestRequest{RPM: &rpm1, DurationSec: 20, Label: "Node 1"}, 0)
	if err != nil {
		t.Fatalf("Start 1 failed: %v", err)
	}
	if !st1.Active || st1.TargetPWM != 130 || st1.TargetRPM != 1464 {
		t.Fatalf("unexpected test status 1: %+v", st1)
	}

	// Switch to second speed 2102 RPM (-> PWM 200) without losing original auto config
	rpm2 := 2102
	st2, err := tester.Start(TestRequest{RPM: &rpm2, DurationSec: 20, Label: "Node 2"}, 0)
	if err != nil {
		t.Fatalf("Start 2 failed: %v", err)
	}
	if st2.TargetPWM != 200 {
		t.Fatalf("expected PWM 200, got %+v", st2)
	}

	// Primary must have MODE=fixed FIXED_PWM=200 and retain exact inode
	curPrimary, _, err := store.Load()
	if err != nil || curPrimary.Mode != ModeFixed || curPrimary.FixedPWM != 200 {
		t.Fatalf("unexpected primary during test: %+v err=%v", curPrimary, err)
	}
	if got := inodeOf(primary); got != beforeIno {
		t.Fatalf("primary inode changed during test: before=%d after=%d", beforeIno, got)
	}

	// Stop must restore exact original fan.conf bytes
	stStop, err := tester.Stop()
	if err != nil || stStop.Active {
		t.Fatalf("Stop failed: st=%+v err=%v", stStop, err)
	}
	restoredRaw, _ := os.ReadFile(primary)
	if string(restoredRaw) != string(origBytes) {
		t.Fatalf("expected exact original bytes restored:\ngot:\n%s\nwant:\n%s", restoredRaw, origBytes)
	}
}

func TestTesterTelemetryPhaseTransitions(t *testing.T) {
	dir := t.TempDir()
	primary := filepath.Join(dir, "fan.conf")
	if err := os.WriteFile(primary, FormatCanonical(DefaultConfig()), 0o644); err != nil {
		t.Fatal(err)
	}

	var phases []string
	tester := NewTester(NewStore(primary), func(st TestStatus) {
		phases = append(phases, st.Phase)
	})
	defer tester.Shutdown()

	targetRPM := 1749 // -> PWM 160
	st, err := tester.Start(TestRequest{RPM: &targetRPM, DurationSec: 30, Label: "Test"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != TestPhaseWaitingHost || st.ExpiresAt != 0 || st.RemainingSec != 30 {
		t.Fatalf("expected waiting_host before host applies, got %+v", st)
	}

	// Host hasn't applied yet (still PWM 96 / 1100 RPM) -> remains waiting_host
	pwmOld, rpmOld, en1 := 96, 1100, 1
	tester.ObserveTelemetry(&pwmOld, &rpmOld, &en1)
	if got := tester.Status(); got.Phase != TestPhaseWaitingHost || got.ExpiresAt != 0 {
		t.Fatalf("expected still waiting_host, got %+v", got)
	}

	// Host applied quantized PWM 159 (within +-4 of 160), fan still ramping (1350 RPM) -> ramping
	pwmApplied, rpmRamping := 159, 1350
	tester.ObserveTelemetry(&pwmApplied, &rpmRamping, &en1)
	if got := tester.Status(); got.Phase != TestPhaseRamping || got.ExpiresAt != 0 {
		t.Fatalf("expected ramping phase before RPM settles, got %+v", got)
	}

	// Fan settles near 1749 RPM (1720 RPM) -> running + full 30s countdown starts now!
	rpmSettled := 1720
	tester.ObserveTelemetry(&pwmApplied, &rpmSettled, &en1)
	got := tester.Status()
	if got.Phase != TestPhaseRunning || got.ExpiresAt == 0 || got.RemainingSec < 29 {
		t.Fatalf("expected running phase with full countdown started, got %+v", got)
	}

	if len(phases) != 3 || phases[0] != TestPhaseWaitingHost || phases[1] != TestPhaseRamping || phases[2] != TestPhaseRunning {
		t.Fatalf("unexpected phase sequence: %v", phases)
	}
}

func TestResolveCalibrationModelAwareAndCustomSpecs(t *testing.T) {
	// Auto-detect TS-466C via VPD model or SAQ94 mainboard
	cal466, err := ResolveCalibration("", "TS-466C", "SAQ94", false)
	if err != nil || !cal466.Available || cal466.Source != "preset_ts466c" {
		t.Fatalf("expected TS-466C preset auto-enabled, got %+v err=%v", cal466, err)
	}

	// Unknown/other QNAP model defaults cleanly to PWM-only (Available=false)
	cal664, err := ResolveCalibration("", "TS-664", "Q0700", false)
	if err != nil || cal664.Available || cal664.Source != "none" {
		t.Fatalf("expected non-TS-466C model to disable RPM calibration by default, got %+v err=%v", cal664, err)
	}
	rpm := 1200
	if _, err := cal664.ConvertRPMInput(DefaultConfig(), &rpm, nil, nil, nil); err == nil {
		t.Fatalf("expected ConvertRPMInput to fail when calibration is disabled")
	}

	// Custom inline PWM:RPM calibration points
	custom, err := ParseCalibrationSpec("60:700,140:1400,255:2200")
	if err != nil || !custom.Available || custom.Source != "custom" || custom.MinRPM() != 700 || custom.MaxRPM() != 2200 {
		t.Fatalf("unexpected custom inline calibration: %+v err=%v", custom, err)
	}
	if got := custom.RPMToPWM(1400); got != 140 {
		t.Fatalf("custom RPMToPWM(1400) = %d, want 140", got)
	}

	// Reject non-monotonic custom calibration
	if _, err := ParseCalibrationSpec("60:1200,120:900,255:2000"); err == nil {
		t.Fatalf("expected error for non-monotonic RPM calibration")
	}

	// Custom JSON file calibration
	jsonPath := filepath.Join(t.TempDir(), "cal.json")
	_ = os.WriteFile(jsonPath, []byte(`{"profile_name":"Noctua NF-A12","points":[{"pwm":50,"rpm":600},{"pwm":255,"rpm":2000}]}`), 0o644)
	fromFile, err := ParseCalibrationSpec(jsonPath)
	if err != nil || !fromFile.Available || fromFile.ProfileName != "Noctua NF-A12" || fromFile.MinRPM() != 600 || fromFile.MaxRPM() != 2000 {
		t.Fatalf("unexpected JSON file calibration: %+v err=%v", fromFile, err)
	}
}

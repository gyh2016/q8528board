package fanconf

import (
	"fmt"
	"math"
	"sync"
	"time"
)

const (
	DefaultTestDurationSec = 30
	MinTestDurationSec     = 10
	MaxTestDurationSec     = 120

	TestPhaseIdle        = "idle"
	TestPhaseWaitingHost = "waiting_host"
	TestPhaseRamping     = "ramping"
	TestPhaseRunning     = "running"

	pwmMatchTolerance = 4 // qnap8528 EC quantizes PWM to integer 0..100% (~2.55 steps)
	rampSettleMaxSec  = 5
)

// TestRequest describes a temporary fan speed preview request.
// Clients may specify RPM (900..2500, backend converts to PWM) or raw PWM (40..255).
type TestRequest struct {
	RPM         *int   `json:"rpm,omitempty"`
	PWM         *int   `json:"pwm,omitempty"`
	DurationSec int    `json:"duration_sec,omitempty"`
	Label       string `json:"label,omitempty"`
}

// TestStatus reports the active or idle state of temporary acoustic testing.
type TestStatus struct {
	Active           bool   `json:"active"`
	Phase            string `json:"phase"` // idle | waiting_host | ramping | running
	TargetRPM        int    `json:"target_rpm,omitempty"`
	TargetPWM        int    `json:"target_pwm,omitempty"`
	DurationSec      int    `json:"duration_sec,omitempty"`
	ExpectedApplySec int    `json:"expected_apply_sec,omitempty"`
	RemainingSec     int    `json:"remaining_sec,omitempty"`
	StartedAt        int64  `json:"started_at,omitempty"`
	AppliedAt        int64  `json:"applied_at,omitempty"`
	ExpiresAt        int64  `json:"expires_at,omitempty"`
	ApplyTimedOut    bool   `json:"apply_timed_out,omitempty"`
	RestoredMtime    int64  `json:"restored_mtime,omitempty"`
	Label            string `json:"label,omitempty"`
	LogCursor        int64  `json:"log_cursor,omitempty"`
	RestoreError     string `json:"restore_error,omitempty"`
}

// Tester orchestrates safe, auto-restoring temporary fan speed tests exclusively
// via primary fan.conf (never writing pwm1 directly).
type Tester struct {
	store       *Store
	onChange    func(TestStatus)
	calResolver func() CalibrationProfile

	mu                sync.Mutex
	active            bool
	phase             string
	savedRaw          []byte
	savedCfg          FanConfig
	savedMtime        int64
	lastPreTestMtime  int64
	lastRestoredMtime int64
	targetRPM         int
	targetPWM        int
	durationSec      int
	expectedApplySec int
	label            string
	startedAt        time.Time
	rampedAt         time.Time
	appliedAt        time.Time
	expiresAt        time.Time
	applyTimedOut    bool
	logCursor        int64
	timer            *time.Timer
}

// NewTester creates a temporary speed tester backed by store.
func NewTester(store *Store, onChange func(TestStatus)) *Tester {
	return &Tester{
		store:    store,
		onChange: onChange,
	}
}

// SetCalibrationResolver injects a model-aware / custom calibration resolver.
func (t *Tester) SetCalibrationResolver(fn func() CalibrationProfile) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calResolver = fn
}

func (t *Tester) resolveCalibration() CalibrationProfile {
	t.mu.Lock()
	fn := t.calResolver
	t.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return TS466CCalibration()
}

// Start applies a temporary fixed fan speed via primary fan.conf and schedules automatic restoration.
func (t *Tester) Start(req TestRequest, logCursor int64) (TestStatus, error) {
	cal := t.resolveCalibration()
	var targetPWM, targetRPM int

	switch {
	case req.RPM != nil:
		if !cal.Available {
			return TestStatus{}, &ValidationError{
				Field:   "rpm",
				Message: "当前机型未配置风扇校准表，请直接按 PWM 占空比启动试速",
			}
		}
		if *req.RPM < cal.MinRPM() || *req.RPM > cal.MaxRPM() {
			return TestStatus{}, &ValidationError{
				Field:   "rpm",
				Message: fmt.Sprintf("试速目标转速必须在 %d~%d RPM 之间", cal.MinRPM(), cal.MaxRPM()),
			}
		}
		targetRPM = *req.RPM
		targetPWM = cal.RPMToPWM(targetRPM)
	case req.PWM != nil:
		if *req.PWM < MinSafePWM || *req.PWM > MaxSafePWM {
			return TestStatus{}, &ValidationError{
				Field:   "pwm",
				Message: fmt.Sprintf("试速目标 PWM 必须在 %d~%d 之间", MinSafePWM, MaxSafePWM),
			}
		}
		targetPWM = *req.PWM
		if cal.Available {
			targetRPM = cal.PWMToRPM(targetPWM)
		}
	default:
		return TestStatus{}, &ValidationError{
			Field:   "rpm",
			Message: "必须指定试速目标转速 (rpm) 或占空比 (pwm)",
		}
	}

	durSec := req.DurationSec
	if durSec == 0 {
		durSec = DefaultTestDurationSec
	}
	if durSec < MinTestDurationSec || durSec > MaxTestDurationSec {
		return TestStatus{}, &ValidationError{
			Field:   "duration_sec",
			Message: fmt.Sprintf("试速时长必须在 %d~%d 秒之间", MinTestDurationSec, MaxTestDurationSec),
		}
	}

	t.mu.Lock()
	var baseRaw []byte
	var baseCfg FanConfig
	var baseMtime int64

	if t.active {
		// Preserve the original pre-test fan.conf snapshot across consecutive test speed switches.
		baseRaw = t.savedRaw
		baseCfg = t.savedCfg
		baseMtime = t.savedMtime
	} else {
		raw, mtime, err := t.store.ReadRaw()
		if err != nil {
			t.mu.Unlock()
			return TestStatus{}, err
		}
		parsed, err := Parse(raw)
		if err != nil {
			t.mu.Unlock()
			return TestStatus{}, err
		}
		baseRaw = raw
		baseCfg = parsed
		baseMtime = mtime
	}

	testCfg := baseCfg
	testCfg.Mode = ModeFixed
	testCfg.FixedPWM = targetPWM
	// Speed up host mtime polling during temporary preview (restored verbatim when test ends).
	if testCfg.Interval > 2 {
		testCfg.Interval = 2
	}

	rendered := RenderPreservingComments(baseRaw, testCfg)
	if _, err := t.store.WriteRawInPlace(rendered); err != nil {
		t.mu.Unlock()
		return TestStatus{}, err
	}

	if t.timer != nil {
		t.timer.Stop()
	}

	now := time.Now()
	// First switch waits up to original host INTERVAL; subsequent switches during an active
	// test only wait up to the temporary 2s interval.
	expectedApply := baseCfg.Interval
	if t.active && expectedApply > 2 {
		expectedApply = 2
	}
	if expectedApply < 2 {
		expectedApply = 2
	}
	applyFallbackSec := expectedApply + 6
	if applyFallbackSec < 10 {
		applyFallbackSec = 10
	}

	t.active = true
	t.phase = TestPhaseWaitingHost
	t.savedRaw = baseRaw
	t.savedCfg = baseCfg
	t.savedMtime = baseMtime
	t.targetRPM = targetRPM
	t.targetPWM = targetPWM
	t.durationSec = durSec
	t.expectedApplySec = expectedApply
	t.label = req.Label
	t.logCursor = logCursor
	t.startedAt = now
	t.rampedAt = time.Time{}
	t.appliedAt = time.Time{}
	t.expiresAt = time.Time{}
	t.applyTimedOut = false
	// Safety fallback: even if sensors are unavailable or host script never changes pwm1,
	// transition to running after applyFallbackSec so auto-restore is always guaranteed.
	t.timer = time.AfterFunc(time.Duration(applyFallbackSec)*time.Second, t.onApplyFallback)

	status := t.statusLocked()
	cb := t.onChange
	t.mu.Unlock()

	if cb != nil {
		cb(status)
	}
	return status, nil
}

// ObserveTelemetry advances a temporary speed test through waiting_host -> ramping -> running
// based on live hwmon readings, starting the full listening countdown only once the fan reaches
// the target speed.
func (t *Tester) ObserveTelemetry(pwm *int, rpm *int, pwmEnable *int) {
	t.mu.Lock()
	if !t.active || (t.phase != TestPhaseWaitingHost && t.phase != TestPhaseRamping) {
		t.mu.Unlock()
		return
	}

	pwmMatched := pwm != nil && intAbs(*pwm-t.targetPWM) <= pwmMatchTolerance &&
		(pwmEnable == nil || *pwmEnable == 1)

	rpmMatched := false
	if t.targetRPM > 0 {
		rpmTol := int(math.Max(120, float64(t.targetRPM)*0.08))
		rpmMatched = rpm == nil || intAbs(*rpm-t.targetRPM) <= rpmTol
	}

	now := time.Now()
	changed := false

	switch t.phase {
	case TestPhaseWaitingHost:
		if pwmMatched {
			if rpmMatched {
				t.enterRunningLocked(now, false)
				changed = true
			} else {
				t.phase = TestPhaseRamping
				t.rampedAt = now
				if t.timer != nil {
					t.timer.Stop()
				}
				t.timer = time.AfterFunc(rampSettleMaxSec*time.Second, t.onRampSettled)
				changed = true
			}
		}
	case TestPhaseRamping:
		if rpmMatched || now.Sub(t.rampedAt) >= rampSettleMaxSec*time.Second {
			t.enterRunningLocked(now, false)
			changed = true
		}
	}

	var status TestStatus
	var cb func(TestStatus)
	if changed {
		status = t.statusLocked()
		cb = t.onChange
	}
	t.mu.Unlock()

	if changed && cb != nil {
		cb(status)
	}
}

func (t *Tester) onApplyFallback() {
	t.mu.Lock()
	if !t.active || t.phase != TestPhaseWaitingHost {
		t.mu.Unlock()
		return
	}
	t.enterRunningLocked(time.Now(), true)
	status := t.statusLocked()
	cb := t.onChange
	t.mu.Unlock()

	if cb != nil {
		cb(status)
	}
}

func (t *Tester) onRampSettled() {
	t.mu.Lock()
	if !t.active || t.phase != TestPhaseRamping {
		t.mu.Unlock()
		return
	}
	t.enterRunningLocked(time.Now(), false)
	status := t.statusLocked()
	cb := t.onChange
	t.mu.Unlock()

	if cb != nil {
		cb(status)
	}
}

func (t *Tester) enterRunningLocked(now time.Time, timedOut bool) {
	if t.timer != nil {
		t.timer.Stop()
	}
	t.phase = TestPhaseRunning
	t.appliedAt = now
	t.expiresAt = now.Add(time.Duration(t.durationSec) * time.Second)
	t.applyTimedOut = timedOut
	t.timer = time.AfterFunc(time.Duration(t.durationSec)*time.Second, t.autoRestore)
}

func intAbs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Stop immediately cancels an active temporary test and restores the original fan.conf bytes in-place.
func (t *Tester) Stop() (TestStatus, error) {
	t.mu.Lock()
	if !t.active {
		t.mu.Unlock()
		return TestStatus{Active: false, Phase: TestPhaseIdle}, nil
	}
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	rawToRestore := t.savedRaw
	preTestMtime := t.savedMtime
	t.clearLocked()
	cb := t.onChange
	t.mu.Unlock()

	var restoredMtime int64
	var restoreErr error
	if len(rawToRestore) > 0 {
		restoredMtime, restoreErr = t.store.WriteRawInPlace(rawToRestore)
	}

	if restoreErr == nil && restoredMtime > 0 {
		t.mu.Lock()
		t.lastPreTestMtime = preTestMtime
		t.lastRestoredMtime = restoredMtime
		t.mu.Unlock()
	}

	status := TestStatus{
		Active:        false,
		Phase:         TestPhaseIdle,
		RestoredMtime: restoredMtime,
	}
	if restoreErr != nil {
		status.RestoreError = restoreErr.Error()
	}
	if cb != nil {
		cb(status)
	}
	return status, restoreErr
}

// ResolveExpectedMtime maps a client's pre-test mtime to the post-restore mtime
// when our own Tester.Stop() bumped fan.conf's mtime without any external edit.
func (t *Tester) ResolveExpectedMtime(expected *int64) *int64 {
	if expected == nil || *expected <= 0 {
		return expected
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lastPreTestMtime > 0 && t.lastRestoredMtime > 0 && *expected == t.lastPreTestMtime {
		v := t.lastRestoredMtime
		return &v
	}
	return expected
}

// CancelForSave aborts any active test timer right before an explicit user config save,
// ensuring the timer never later overwrites the newly saved config.
func (t *Tester) CancelForSave() {
	t.mu.Lock()
	if !t.active {
		t.mu.Unlock()
		return
	}
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.clearLocked()
	cb := t.onChange
	t.mu.Unlock()

	if cb != nil {
		cb(TestStatus{Active: false, Phase: TestPhaseIdle})
	}
}

// Shutdown restores original fan.conf if a temporary test is running during process exit.
func (t *Tester) Shutdown() {
	_, _ = t.Stop()
}

// PreTestSnapshot returns the user's real pre-test FanConfig and mtime when a test is active,
// so reloading the UI during a test never overwrites the editor with temporary MODE=fixed.
func (t *Tester) PreTestSnapshot() (FanConfig, int64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active {
		return FanConfig{}, 0, false
	}
	return t.savedCfg, t.savedMtime, true
}

// Status returns the current test status with live remaining seconds.
func (t *Tester) Status() TestStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statusLocked()
}

func (t *Tester) autoRestore() {
	_, _ = t.Stop()
}

func (t *Tester) clearLocked() {
	t.active = false
	t.phase = TestPhaseIdle
	t.savedRaw = nil
	t.savedCfg = FanConfig{}
	t.savedMtime = 0
	t.targetRPM = 0
	t.targetPWM = 0
	t.durationSec = 0
	t.expectedApplySec = 0
	t.label = ""
	t.startedAt = time.Time{}
	t.rampedAt = time.Time{}
	t.appliedAt = time.Time{}
	t.expiresAt = time.Time{}
	t.applyTimedOut = false
	t.logCursor = 0
}

func (t *Tester) statusLocked() TestStatus {
	if !t.active {
		return TestStatus{Active: false, Phase: TestPhaseIdle}
	}
	st := TestStatus{
		Active:           true,
		Phase:            t.phase,
		TargetRPM:        t.targetRPM,
		TargetPWM:        t.targetPWM,
		DurationSec:      t.durationSec,
		ExpectedApplySec: t.expectedApplySec,
		StartedAt:        t.startedAt.UnixMilli(),
		ApplyTimedOut:    t.applyTimedOut,
		Label:            t.label,
		LogCursor:        t.logCursor,
	}
	if !t.appliedAt.IsZero() {
		st.AppliedAt = t.appliedAt.UnixMilli()
	}
	if t.phase == TestPhaseRunning && !t.expiresAt.IsZero() {
		rem := int(math.Ceil(time.Until(t.expiresAt).Seconds()))
		if rem < 0 {
			rem = 0
		}
		st.RemainingSec = rem
		st.ExpiresAt = t.expiresAt.UnixMilli()
	} else {
		// Countdown has not begun yet; display full listening duration until speed stabilizes.
		st.RemainingSec = t.durationSec
	}
	return st
}

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"q8528board/internal/fanconf"
	"q8528board/internal/logtail"
	"q8528board/internal/platform"
	"q8528board/internal/sse"
)

// FanModule manages fan.conf read/write, backend RPM<->PWM calibration,
// temporary acoustic speed previews, and host fan_ctrl.sh log inspection.
// It NEVER writes directly to hwmon pwm1 or pwm1_enable.
type FanModule struct {
	store       *fanconf.Store
	tester      *fanconf.Tester
	logPath     string
	hub         *sse.Hub
	calResolver func() fanconf.CalibrationProfile
}

func NewFanModule(store *fanconf.Store, logPath string, hub *sse.Hub) *FanModule {
	m := &FanModule{
		store:   store,
		logPath: logPath,
		hub:     hub,
	}
	m.tester = fanconf.NewTester(store, func(st fanconf.TestStatus) {
		if hub != nil {
			hub.Broadcast("fan_test_updated", st)
		}
	})
	return m
}

// SetCalibrationResolver injects a model-aware / custom calibration resolver used across config & acoustic tests.
func (m *FanModule) SetCalibrationResolver(fn func() fanconf.CalibrationProfile) {
	m.calResolver = fn
	if m.tester != nil {
		m.tester.SetCalibrationResolver(fn)
	}
}

func (m *FanModule) activeCalibration() fanconf.CalibrationProfile {
	if m.calResolver != nil {
		return m.calResolver()
	}
	return fanconf.TS466CCalibration()
}

// Shutdown restores original fan.conf if a temporary speed test is active on exit.
func (m *FanModule) Shutdown() {
	if m.tester != nil {
		m.tester.Shutdown()
	}
}

// ObserveTelemetry feeds live hwmon snapshots into the temporary speed tester
// so acoustic countdown begins once host fan_ctrl.sh applies the speed and RPM settles.
func (m *FanModule) ObserveTelemetry(snap platform.TelemetrySnapshot) {
	if m.tester != nil {
		m.tester.ObserveTelemetry(snap.Fan.PWM, snap.Fan.RPM, snap.Fan.PWMEnable)
	}
}

func (m *FanModule) Name() string {
	return "fan"
}

func (m *FanModule) Status() ModuleStatus {
	writable := m.store.Status()
	return ModuleStatus{
		Enabled:  true,
		Ready:    true,
		Writable: writable,
	}
}

func (m *FanModule) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/fan/config", m.handleGetConfig)
	mux.HandleFunc("PUT /api/v1/fan/config", m.handlePutConfig)
	mux.HandleFunc("GET /api/v1/fan/logs", m.handleGetLogs)
	mux.HandleFunc("GET /api/v1/fan/test", m.handleGetTest)
	mux.HandleFunc("POST /api/v1/fan/test", m.handleStartTest)
	mux.HandleFunc("DELETE /api/v1/fan/test", m.handleStopTest)
}

type fanConfigResponse struct {
	fanconf.FanConfig
	Meta        fanconf.Meta             `json:"meta"`
	Calibration fanconf.CalibrationInfo  `json:"calibration"`
	RPMView     fanconf.FanConfigRPMView `json:"rpm_view"`
	Test        fanconf.TestStatus       `json:"test"`
	HostBackup  logtail.HostBackupStatus `json:"host_backup"`
}

type putFanConfigRequest struct {
	fanconf.FanConfig
	InputUnit     string             `json:"input_unit,omitempty"` // "rpm" | "pwm"
	FixedRPM      *int               `json:"fixed_rpm,omitempty"`
	MinRPM        *int               `json:"min_rpm,omitempty"`
	MaxRPM        *int               `json:"max_rpm,omitempty"`
	CurvesRPM     *fanconf.CurvesRPM `json:"curves_rpm,omitempty"`
	ExpectedMtime *int64             `json:"expected_mtime,omitempty"`
}

type putFanConfigResponse struct {
	Saved             bool                     `json:"saved"`
	Mtime             int64                    `json:"mtime"`
	ExpectedReloadSec int                      `json:"expected_reload_sec"`
	LogCursor         int64                    `json:"log_cursor"`
	AppliedConfig     fanconf.FanConfig        `json:"applied_config"`
	RPMView           fanconf.FanConfigRPMView `json:"rpm_view"`
}

func (m *FanModule) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	cfg, meta, err := m.store.Load()
	if err != nil {
		if errors.Is(err, fanconf.ErrNotFound) {
			writeError(w, http.StatusNotFound, "CONFIG_NOT_FOUND", "未找到宿主机 fan.conf，请检查容器挂载路径", "")
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "读取 fan.conf 失败: "+err.Error(), "")
		return
	}

	// While a temporary speed preview is active, expose the user's real pre-test config
	// so page refreshes never clobber their curves with temporary MODE=fixed.
	if savedCfg, savedMtime, ok := m.tester.PreTestSnapshot(); ok {
		cfg = savedCfg
		meta.Mtime = savedMtime
	}

	cal := m.activeCalibration()
	writeJSON(w, http.StatusOK, fanConfigResponse{
		FanConfig:   cfg,
		Meta:        meta,
		Calibration: cal.Info(),
		RPMView:     cal.ToRPMView(cfg),
		Test:        m.tester.Status(),
		HostBackup:  logtail.ReadLatestHostBackupStatus(m.logPath),
	})
}

func (m *FanModule) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	var req putFanConfigRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "请求体 JSON 格式错误: "+err.Error(), "")
		return
	}

	cal := m.activeCalibration()
	cfgToSave := req.FanConfig
	if req.InputUnit == "rpm" {
		converted, err := cal.ConvertRPMInput(cfgToSave, req.FixedRPM, req.MinRPM, req.MaxRPM, req.CurvesRPM)
		if err != nil {
			var valErr *fanconf.ValidationError
			if errors.As(err, &valErr) {
				writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", valErr.Message, valErr.Field)
				return
			}
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error(), "")
			return
		}
		cfgToSave = converted
	}

	// Validate before cancelling any active temporary test so invalid saves don't abort a running test.
	cfgToSave.Normalize()
	if err := fanconf.Validate(cfgToSave); err != nil {
		var valErr *fanconf.ValidationError
		if errors.As(err, &valErr) {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", valErr.Message, valErr.Field)
			return
		}
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error(), "")
		return
	}

	// If a temporary acoustic test is running, cancel its auto-restore timer and compare
	// expected_mtime against the pre-test mtime instead of the temporary override's mtime.
	expectedMtime := req.ExpectedMtime
	if _, savedMtime, active := m.tester.PreTestSnapshot(); active {
		if expectedMtime != nil && *expectedMtime > 0 && *expectedMtime != savedMtime {
			writeError(w, http.StatusConflict, "CONFLICT_MTIME", "fan.conf 已被外部修改，请先刷新配置后再保存", "")
			return
		}
		m.tester.CancelForSave()
		expectedMtime = nil
	} else {
		// Avoid false 409 conflict if the client's mtime predates our own Tester.Stop() restore.
		expectedMtime = m.tester.ResolveExpectedMtime(expectedMtime)
	}

	// Capture log byte offset right before modifying fan.conf so the frontend can
	// track only newly appended reload lines from host fan_ctrl.sh.
	logCursor, _ := logtail.CurrentOffset(m.logPath)

	res, err := m.store.Save(cfgToSave, expectedMtime)
	if err != nil {
		var valErr *fanconf.ValidationError
		switch {
		case errors.As(err, &valErr):
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", valErr.Message, valErr.Field)
		case errors.Is(err, fanconf.ErrMtimeConflict):
			writeError(w, http.StatusConflict, "CONFLICT_MTIME", "fan.conf 已被外部修改，请先刷新配置后再保存", "")
		case errors.Is(err, fanconf.ErrReadOnly):
			writeError(w, http.StatusForbidden, "READ_ONLY_MOUNT", "fan.conf 为只读挂载或无写权限，无法保存", "")
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "写入 fan.conf 失败: "+err.Error(), "")
		}
		return
	}

	if m.hub != nil {
		m.hub.Broadcast("fan_config_updated", map[string]any{
			"mtime": res.Mtime,
			"mode":  cfgToSave.Mode,
		})
	}

	writeJSON(w, http.StatusOK, putFanConfigResponse{
		Saved:             true,
		Mtime:             res.Mtime,
		ExpectedReloadSec: res.ExpectedReloadSec,
		LogCursor:         logCursor,
		AppliedConfig:     cfgToSave,
		RPMView:           cal.ToRPMView(cfgToSave),
	})
}

func (m *FanModule) handleGetTest(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, m.tester.Status())
}

func (m *FanModule) handleStartTest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var req fanconf.TestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "试速请求 JSON 格式错误: "+err.Error(), "")
		return
	}

	logCursor, _ := logtail.CurrentOffset(m.logPath)
	st, err := m.tester.Start(req, logCursor)
	if err != nil {
		var valErr *fanconf.ValidationError
		switch {
		case errors.As(err, &valErr):
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", valErr.Message, valErr.Field)
		case errors.Is(err, fanconf.ErrNotFound):
			writeError(w, http.StatusNotFound, "CONFIG_NOT_FOUND", "未找到宿主机 fan.conf，无法启动试速", "")
		case errors.Is(err, fanconf.ErrReadOnly):
			writeError(w, http.StatusForbidden, "READ_ONLY_MOUNT", "fan.conf 为只读挂载，无法启动临时试速", "")
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "启动临时试速失败: "+err.Error(), "")
		}
		return
	}

	writeJSON(w, http.StatusOK, st)
}

func (m *FanModule) handleStopTest(w http.ResponseWriter, _ *http.Request) {
	st, err := m.tester.Stop()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "恢复原 fan.conf 失败: "+err.Error(), "")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

type fanLogsResponse struct {
	logtail.Result
	HostBackup *logtail.HostBackupStatus `json:"host_backup,omitempty"`
}

func (m *FanModule) handleGetLogs(w http.ResponseWriter, r *http.Request) {
	lines := 100
	if raw := r.URL.Query().Get("lines"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			lines = n
		}
	}

	if rawOffset := r.URL.Query().Get("after_offset"); rawOffset != "" {
		offset, err := strconv.ParseInt(rawOffset, 10, 64)
		if err != nil || offset < 0 {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "after_offset 必须为非负整数", "after_offset")
			return
		}
		res, err := logtail.ReadAfterOffset(m.logPath, offset, lines)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "读取温控日志失败: "+err.Error(), "")
			return
		}
		writeJSON(w, http.StatusOK, fanLogsResponse{
			Result:     res,
			HostBackup: logtail.ParseHostBackupStatusOptional(res.Lines),
		})
		return
	}

	res, err := logtail.ReadTail(m.logPath, lines)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "读取温控日志失败: "+err.Error(), "")
		return
	}
	writeJSON(w, http.StatusOK, fanLogsResponse{
		Result:     res,
		HostBackup: logtail.ParseHostBackupStatusOptional(res.Lines),
	})
}

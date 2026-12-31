package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"q8528board/internal/leds"
	"q8528board/internal/sse"
)

// LEDsModule exposes front panel brightness, status LED, USB LED, and disk slot LED controls.
type LEDsModule struct {
	ctrl leds.Controller
	hub  *sse.Hub
}

func NewLEDsModule(ctrl leds.Controller, hub *sse.Hub) *LEDsModule {
	return &LEDsModule{ctrl: ctrl, hub: hub}
}

func (m *LEDsModule) Name() string {
	return "leds"
}

func (m *LEDsModule) Status() ModuleStatus {
	avail, writable := m.ctrl.Status()
	return ModuleStatus{
		Enabled:  avail,
		Ready:    avail,
		Writable: writable,
	}
}

func (m *LEDsModule) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/leds", m.handleGet)
	mux.HandleFunc("PUT /api/v1/leds/panel-brightness", m.handlePanelBrightness)
	mux.HandleFunc("PUT /api/v1/leds/{id}", m.handleSetMode)
	mux.HandleFunc("POST /api/v1/leds/reset", m.handleReset)
	mux.HandleFunc("POST /api/v1/leds/init-defaults", m.handleInitDefaults)
}

func (m *LEDsModule) broadcast(snap leds.Snapshot) {
	if m.hub != nil {
		m.hub.Broadcast("led_updated", snap)
	}
}

func (m *LEDsModule) handleGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, m.ctrl.Snapshot())
}

type panelBrightnessRequest struct {
	Brightness *int  `json:"brightness,omitempty"`
	NightMode  *bool `json:"night_mode,omitempty"`
	Preview    bool  `json:"preview,omitempty"`
}

func (m *LEDsModule) handlePanelBrightness(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req panelBrightnessRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "请求体 JSON 格式错误", "")
		return
	}

	var (
		snap leds.Snapshot
		err  error
	)
	switch {
	case req.NightMode != nil:
		snap, err = m.ctrl.SetNightMode(*req.NightMode)
	case req.Brightness != nil:
		if req.Preview {
			snap, err = m.ctrl.PreviewPanelBrightness(*req.Brightness)
		} else {
			snap, err = m.ctrl.SetPanelBrightness(*req.Brightness)
		}
	default:
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "必须指定 brightness 或 night_mode", "brightness")
		return
	}

	if err != nil {
		m.writeLEDError(w, err)
		return
	}
	m.broadcast(snap)
	writeJSON(w, http.StatusOK, snap)
}

type setLEDModeRequest struct {
	Mode       string `json:"mode"`
	DelayOnMs  int    `json:"delay_on_ms,omitempty"`
	DelayOffMs int    `json:"delay_off_ms,omitempty"`
}

func (m *LEDsModule) handleSetMode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req setLEDModeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "请求体 JSON 格式错误", "")
		return
	}

	snap, err := m.ctrl.SetMode(id, req.Mode, req.DelayOnMs, req.DelayOffMs)
	if err != nil {
		m.writeLEDError(w, err)
		return
	}
	m.broadcast(snap)
	writeJSON(w, http.StatusOK, snap)
}

func (m *LEDsModule) handleReset(w http.ResponseWriter, _ *http.Request) {
	snap, err := m.ctrl.ResetIndicators()
	if err != nil {
		m.writeLEDError(w, err)
		return
	}
	m.broadcast(snap)
	writeJSON(w, http.StatusOK, snap)
}

func (m *LEDsModule) handleInitDefaults(w http.ResponseWriter, _ *http.Request) {
	snap, err := m.ctrl.InitDefaults()
	if err != nil {
		m.writeLEDError(w, err)
		return
	}
	m.broadcast(snap)
	writeJSON(w, http.StatusOK, snap)
}

func (m *LEDsModule) writeLEDError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, leds.ErrReadOnly):
		writeError(w, http.StatusForbidden, "READ_ONLY_MOUNT", "LED 目录为只读挂载或无写权限，请在 docker-compose.yml 挂载 /sys/devices/platform/qnap8528/leds:/host/leds:rw", "")
	case errors.Is(err, leds.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "未找到对应的 LED 硬件节点", "")
	case errors.Is(err, leds.ErrInvalid):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error(), "")
	default:
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "写入 LED 节点失败: "+err.Error(), "")
	}
}

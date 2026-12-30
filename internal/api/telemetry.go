package api

import (
	"net/http"
	"strconv"
	"time"

	"q8528board/internal/collector"
	"q8528board/internal/sse"
)

// TelemetryModule serves real-time hardware metrics, memory history, and the unified SSE bus.
type TelemetryModule struct {
	collector *collector.Collector
	hub       *sse.Hub
}

func NewTelemetryModule(c *collector.Collector, hub *sse.Hub) *TelemetryModule {
	return &TelemetryModule{
		collector: c,
		hub:       hub,
	}
}

func (m *TelemetryModule) Name() string {
	return "telemetry"
}

func (m *TelemetryModule) Status() ModuleStatus {
	return ModuleStatus{
		Enabled: true,
		Ready:   true,
	}
}

func (m *TelemetryModule) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/telemetry/current", m.handleCurrent)
	mux.HandleFunc("GET /api/v1/telemetry/history", m.handleHistory)
	mux.Handle("GET /api/v1/events", m.hub)
}

func (m *TelemetryModule) handleCurrent(w http.ResponseWriter, r *http.Request) {
	snap, err := m.collector.Latest(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "SYSFS_UNAVAILABLE", "无法读取硬件传感器数据", "")
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (m *TelemetryModule) handleHistory(w http.ResponseWriter, r *http.Request) {
	var window time.Duration
	if raw := r.URL.Query().Get("window"); raw != "" {
		if sec, err := strconv.Atoi(raw); err == nil && sec > 0 {
			window = time.Duration(sec) * time.Second
		}
	}
	items := m.collector.History(window)
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

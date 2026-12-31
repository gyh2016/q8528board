package api

import (
	"net/http"

	"q8528board/internal/hardware"
)

// HardwareModule exposes cached EC/CPLD firmware versions and VPD hardware metadata.
type HardwareModule struct {
	svc *hardware.Service
}

func NewHardwareModule(svc *hardware.Service) *HardwareModule {
	return &HardwareModule{svc: svc}
}

func (m *HardwareModule) Name() string {
	return "hardware"
}

func (m *HardwareModule) Status() ModuleStatus {
	return ModuleStatus{
		Enabled: true,
		Ready:   true,
	}
}

func (m *HardwareModule) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/hardware", m.handleGet)
	mux.HandleFunc("POST /api/v1/hardware/refresh", m.handleRefresh)
}

func (m *HardwareModule) handleGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, m.svc.Get())
}

func (m *HardwareModule) handleRefresh(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, m.svc.Refresh())
}

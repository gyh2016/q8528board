package api

import (
	"net/http"

	"q8528board/internal/disks"
)

// DisksModule exposes low-frequency SATA/NVMe disk temperature readings.
type DisksModule struct {
	svc *disks.Service
}

func NewDisksModule(svc *disks.Service) *DisksModule {
	return &DisksModule{svc: svc}
}

func (m *DisksModule) Name() string {
	return "disks"
}

func (m *DisksModule) Status() ModuleStatus {
	snap := m.svc.Snapshot()
	return ModuleStatus{
		Enabled: true,
		Ready:   snap.Available,
	}
}

func (m *DisksModule) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/disks", m.handleGet)
	mux.HandleFunc("POST /api/v1/disks/refresh", m.handleRefresh)
}

func (m *DisksModule) handleGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, m.svc.Snapshot())
}

func (m *DisksModule) handleRefresh(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, m.svc.SampleOnce(r.Context()))
}

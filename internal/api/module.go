package api

import "net/http"

// ModuleStatus describes the runtime availability of a backend feature module
// for frontend capability discovery (/api/v1/system/info).
type ModuleStatus struct {
	Enabled       bool `json:"enabled"`
	Ready         bool `json:"ready,omitempty"`
	Writable      bool `json:"writable,omitempty"`
	BackupMounted bool `json:"backup_mounted,omitempty"`
}

// Module defines a pluggable feature domain (telemetry, fan, and future leds/hardware/disks/buttons).
type Module interface {
	Name() string
	Status() ModuleStatus
	RegisterRoutes(mux *http.ServeMux)
}

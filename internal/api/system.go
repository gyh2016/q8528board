package api

import (
	"context"
	"net/http"
	"time"

	"q8528board/internal/hardware"
	"q8528board/internal/logtail"
	"q8528board/internal/platform"
)

type systemInfoResponse struct {
	App              string                  `json:"app"`
	Version          string                  `json:"version"`
	Mode             string                  `json:"mode"`
	Device           hardware.DeviceSummary  `json:"device"`
	PollIntervalMs   int64                   `json:"poll_interval_ms"`
	HistoryWindowSec int64                   `json:"history_window_sec"`
	Modules          map[string]ModuleStatus `json:"modules"`
	Sensors          sensorInfo              `json:"sensors"`
}

type sensorInfo struct {
	platform.SensorCapabilities
	FanLogReadable bool `json:"fan_log_readable"`
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"app":    "Q8528Board",
	})
}

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	// Pre-populate reserved Phase 2+ module slots as disabled so clients see a stable schema.
	modules := map[string]ModuleStatus{
		"telemetry": {Enabled: false},
		"fan":       {Enabled: false},
		"leds":      {Enabled: false},
		"hardware":  {Enabled: false},
		"disks":     {Enabled: false},
		"buttons":   {Enabled: false},
	}
	for _, mod := range s.modules {
		modules[mod.Name()] = mod.Status()
	}

	device := hardware.DeviceSummary{Model: "QNAP"}
	if s.hardware != nil {
		device = s.hardware.DeviceSummary()
	}

	_, logOK := logtail.CurrentOffset(s.fanLogPath)
	resp := systemInfoResponse{
		App:              "Q8528Board",
		Version:          s.version,
		Mode:             s.provider.Mode(),
		Device:           device,
		PollIntervalMs:   s.pollInterval.Milliseconds(),
		HistoryWindowSec: int64(s.historyWindow.Seconds()),
		Modules:          modules,
		Sensors: sensorInfo{
			SensorCapabilities: s.provider.ProbeCapabilities(ctx),
			FanLogReadable:     logOK,
		},
	}
	writeJSON(w, http.StatusOK, resp)
}

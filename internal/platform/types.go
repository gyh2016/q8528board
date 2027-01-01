package platform

import "context"

// TelemetrySnapshot represents a single point-in-time hardware reading.
// Nullable pointer fields distinguish "sensor unavailable" (null) from 0.
type TelemetrySnapshot struct {
	TS           int64           `json:"ts"`
	Temperatures Temperatures    `json:"temperatures"`
	Fan          FanTelemetry    `json:"fan"`
	Fans         []FanChannel    `json:"fans,omitempty"`
	CPU          CPUTelemetry    `json:"cpu"`
	System       SystemTelemetry `json:"system"`
}

// ECTempChannel represents a single dynamically discovered qnap8528 EC temperature sensor.
type ECTempChannel struct {
	ID    string  `json:"id"`
	Label string  `json:"label"`
	TempC float64 `json:"temp_c"`
}

// FanChannel represents a single dynamically discovered qnap8528 fan channel.
type FanChannel struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	RPM         *int     `json:"rpm"`
	PWM         *int     `json:"pwm,omitempty"`
	PWMPercent  *float64 `json:"pwm_percent,omitempty"`
	PWMEnable   *int     `json:"pwm_enable,omitempty"`
	ControlMode string   `json:"control_mode,omitempty"`
	Fault       *bool    `json:"fault,omitempty"`
}

// SystemTelemetry holds host-wide CPU utilization, memory usage, and physical disk I/O throughput.
type SystemTelemetry struct {
	CPUUsagePercent *float64 `json:"cpu_usage_percent"`
	MemUsagePercent *float64 `json:"mem_usage_percent"`
	MemUsedMB       *int64   `json:"mem_used_mb"`
	MemTotalMB      *int64   `json:"mem_total_mb"`
	DiskReadMBs     *float64 `json:"disk_read_mbs"`
	DiskWriteMBs    *float64 `json:"disk_write_mbs"`
}

// Temperatures holds all temperature channels in degrees Celsius.
type Temperatures struct {
	CPUPkg   *float64        `json:"cpu_pkg"`
	CPUCores []float64       `json:"cpu_cores"`
	CPUMax   *float64        `json:"cpu_max"`
	Sys      *float64        `json:"sys"`
	Case     *float64        `json:"case"`
	ECTemps  []ECTempChannel `json:"ec_temps,omitempty"`
	HDDMax   *float64        `json:"hdd_max"`
	NVMeMax  *float64        `json:"nvme_max"`
}

// FanTelemetry holds primary qnap8528 hwmon fan and PWM state (strictly read-only).
type FanTelemetry struct {
	RPM         *int     `json:"rpm"`
	PWM         *int     `json:"pwm"`
	PWMPercent  *float64 `json:"pwm_percent"`
	PWMEnable   *int     `json:"pwm_enable"`
	ControlMode string   `json:"control_mode"`
	Fault       *bool    `json:"fault"`
}

// CPUTelemetry holds CPU thermal throttle counters.
type CPUTelemetry struct {
	PackageThrottleCount *int64 `json:"package_throttle_count"`
}

// SensorCapabilities reports dynamically probed hardware nodes.
type SensorCapabilities struct {
	CoretempDetected       bool   `json:"coretemp_detected"`
	CPUSensorDriver        string `json:"cpu_sensor_driver,omitempty"`
	CPUCoreCount           int    `json:"cpu_core_count,omitempty"`
	Qnap8528HwmonDetected  bool   `json:"qnap8528_hwmon_detected"`
	FanCount               int    `json:"fan_count,omitempty"`
	ECTempCount            int    `json:"ec_temp_count,omitempty"`
	FanFaultSupported      bool   `json:"fan_fault_supported"`
	PWMEnableSupported     bool   `json:"pwm_enable_supported"`
	ThrottleCountSupported bool   `json:"throttle_count_supported"`
}

// HardwareProvider abstracts read-only sensor telemetry collection
// so live sysfs and local mock implementations share one contract.
type HardwareProvider interface {
	Mode() string
	ReadTelemetry(ctx context.Context) (TelemetrySnapshot, error)
	ProbeCapabilities(ctx context.Context) SensorCapabilities
}

// ControlModeFromPWMEnable maps qnap8528 pwm1_enable values to semantic strings.
func ControlModeFromPWMEnable(pwmEnable *int) string {
	if pwmEnable == nil {
		return "unknown"
	}
	switch *pwmEnable {
	case 1:
		return "host_script"
	case 2:
		return "ec_auto"
	default:
		return "unknown"
	}
}

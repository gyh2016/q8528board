package fanconf

const (
	ModeAuto  = "auto"
	ModeFixed = "fixed"
	ModeEC    = "ec"

	MinSafePWM = 40
	MaxSafePWM = 255
)

// CurvePoint represents a single Temperature (°C) -> PWM (40..255) waypoint.
type CurvePoint struct {
	Temp int `json:"temp"`
	PWM  int `json:"pwm"`
}

// Curves holds the 6 host temperature control channels.
type Curves struct {
	CPUPkg  []CurvePoint `json:"cpu_pkg"`
	Sys     []CurvePoint `json:"sys"`
	CPUMax  []CurvePoint `json:"cpu_max"`
	Case    []CurvePoint `json:"case"`
	HDDMax  []CurvePoint `json:"hdd_max"`
	NVMeMax []CurvePoint `json:"nvme_max"`
}

// FanConfig mirrors /usr/local/qnap8528/fan.conf.
type FanConfig struct {
	Mode         string `json:"mode"`
	FixedPWM     int    `json:"fixed_pwm"`
	Interval     int    `json:"interval"`
	DiskInterval int    `json:"disk_interval"`
	MinPWM       int    `json:"min_pwm"`
	MaxPWM       int    `json:"max_pwm"`
	DownStep     int    `json:"down_step"`
	Hysteresis   int    `json:"hysteresis"`
	Curves       Curves `json:"curves"`
}

// Meta reports file state metadata alongside FanConfig.
type Meta struct {
	Mtime         int64 `json:"mtime"`
	Writable      bool  `json:"writable"`
	BackupMounted bool  `json:"backup_mounted"`
	BackupInSync  bool  `json:"backup_in_sync"`
}

// DefaultConfig returns the baseline TS-466C fan.conf configuration.
func DefaultConfig() FanConfig {
	return FanConfig{
		Mode:         ModeAuto,
		FixedPWM:     120,
		Interval:     5,
		DiskInterval: 60,
		MinPWM:       76,
		MaxPWM:       255,
		DownStep:     8,
		Hysteresis:   4,
		Curves: Curves{
			CPUPkg: []CurvePoint{
				{Temp: 60, PWM: 76},
				{Temp: 70, PWM: 116},
				{Temp: 80, PWM: 166},
				{Temp: 90, PWM: 226},
				{Temp: 95, PWM: 255},
			},
			Sys: []CurvePoint{
				{Temp: 48, PWM: 145},
				{Temp: 55, PWM: 210},
			},
			CPUMax:  []CurvePoint{},
			Case:    []CurvePoint{},
			HDDMax:  []CurvePoint{},
			NVMeMax: []CurvePoint{},
		},
	}
}

// Normalize ensures empty slices serialize as [] rather than null.
func (c *FanConfig) Normalize() {
	if c.Curves.CPUPkg == nil {
		c.Curves.CPUPkg = []CurvePoint{}
	}
	if c.Curves.Sys == nil {
		c.Curves.Sys = []CurvePoint{}
	}
	if c.Curves.CPUMax == nil {
		c.Curves.CPUMax = []CurvePoint{}
	}
	if c.Curves.Case == nil {
		c.Curves.Case = []CurvePoint{}
	}
	if c.Curves.HDDMax == nil {
		c.Curves.HDDMax = []CurvePoint{}
	}
	if c.Curves.NVMeMax == nil {
		c.Curves.NVMeMax = []CurvePoint{}
	}
}

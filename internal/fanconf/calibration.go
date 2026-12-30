package fanconf

import "math"

const (
	MinTargetRPM  = 900
	MaxTargetRPM  = 2500
	MinRPMModePWM = 76
	MaxRPMModePWM = 255
)

// CalibrationPoint maps an empirical PWM value (0..255) to measured fan speed (RPM).
type CalibrationPoint struct {
	PWM int `json:"pwm"`
	RPM int `json:"rpm"`
}

// CalibrationInfo exposes the backend conversion curve to clients.
type CalibrationInfo struct {
	MinRPM      int                `json:"min_rpm"`
	MaxRPM      int                `json:"max_rpm"`
	MinPWM      int                `json:"min_pwm"`
	MaxPWM      int                `json:"max_pwm"`
	Points      []CalibrationPoint `json:"points"`
	RawMeasured []CalibrationPoint `json:"raw_measured"`
}

// CurvePointRPM represents a curve node expressed in RPM (for API input/output).
type CurvePointRPM struct {
	Temp int `json:"temp"`
	RPM  int `json:"rpm"`
	PWM  int `json:"pwm,omitempty"`
}

// CurvesRPM holds all 6 temperature control channels expressed in RPM.
type CurvesRPM struct {
	CPUPkg  []CurvePointRPM `json:"cpu_pkg"`
	Sys     []CurvePointRPM `json:"sys"`
	CPUMax  []CurvePointRPM `json:"cpu_max"`
	Case    []CurvePointRPM `json:"case"`
	HDDMax  []CurvePointRPM `json:"hdd_max"`
	NVMeMax []CurvePointRPM `json:"nvme_max"`
}

// FanConfigRPMView provides the backend-computed RPM representation of a FanConfig.
type FanConfigRPMView struct {
	FixedRPM int       `json:"fixed_rpm"`
	MinRPM   int       `json:"min_rpm"`
	MaxRPM   int       `json:"max_rpm"`
	Curves   CurvesRPM `json:"curves"`
}

// ControlCalibration is the strictly monotonic TS-466C PWM<->RPM conversion curve
// covering 76..255 PWM <-> 900..2500 RPM (derived from empirical measurements).
var ControlCalibration = []CalibrationPoint{
	{PWM: 76, RPM: 900},
	{PWM: 100, RPM: 1168},
	{PWM: 130, RPM: 1464},
	{PWM: 160, RPM: 1749},
	{PWM: 200, RPM: 2102},
	{PWM: 230, RPM: 2332},
	{PWM: 255, RPM: 2500},
}

// RawMeasuredCalibration records all 9 empirical TS-466C chassis fan measurements,
// including the non-monotonic low-PWM dip below PWM 76.
var RawMeasuredCalibration = []CalibrationPoint{
	{PWM: 40, RPM: 899},
	{PWM: 60, RPM: 691},
	{PWM: 76, RPM: 877},
	{PWM: 100, RPM: 1168},
	{PWM: 130, RPM: 1464},
	{PWM: 160, RPM: 1749},
	{PWM: 200, RPM: 2102},
	{PWM: 230, RPM: 2332},
	{PWM: 255, RPM: 2506},
}

// GetCalibrationInfo returns a copy of the backend calibration metadata.
func GetCalibrationInfo() CalibrationInfo {
	pts := make([]CalibrationPoint, len(ControlCalibration))
	copy(pts, ControlCalibration)
	raw := make([]CalibrationPoint, len(RawMeasuredCalibration))
	copy(raw, RawMeasuredCalibration)
	return CalibrationInfo{
		MinRPM:      MinTargetRPM,
		MaxRPM:      MaxTargetRPM,
		MinPWM:      MinRPMModePWM,
		MaxPWM:      MaxRPMModePWM,
		Points:      pts,
		RawMeasured: raw,
	}
}

// RPMToPWM converts a target fan speed in [900, 2500] RPM into the corresponding
// hardware PWM value in [76, 255] via piecewise-linear interpolation on ControlCalibration.
func RPMToPWM(rpm int) int {
	if rpm <= ControlCalibration[0].RPM {
		return ControlCalibration[0].PWM
	}
	last := ControlCalibration[len(ControlCalibration)-1]
	if rpm >= last.RPM {
		return last.PWM
	}
	for i := 0; i < len(ControlCalibration)-1; i++ {
		a := ControlCalibration[i]
		b := ControlCalibration[i+1]
		if rpm >= a.RPM && rpm <= b.RPM {
			span := float64(b.RPM - a.RPM)
			if span <= 0 {
				return b.PWM
			}
			ratio := float64(rpm-a.RPM) / span
			return int(math.Round(float64(a.PWM) + ratio*float64(b.PWM-a.PWM)))
		}
	}
	return last.PWM
}

// PWMToRPM converts a PWM value into the calibrated target RPM in [900, 2500]
// using ControlCalibration (used for UI RPM representation and lossless roundtrip).
func PWMToRPM(pwm int) int {
	if pwm <= ControlCalibration[0].PWM {
		return ControlCalibration[0].RPM
	}
	last := ControlCalibration[len(ControlCalibration)-1]
	if pwm >= last.PWM {
		return last.RPM
	}
	for i := 0; i < len(ControlCalibration)-1; i++ {
		a := ControlCalibration[i]
		b := ControlCalibration[i+1]
		if pwm >= a.PWM && pwm <= b.PWM {
			span := float64(b.PWM - a.PWM)
			if span <= 0 {
				return b.RPM
			}
			ratio := float64(pwm-a.PWM) / span
			return int(math.Round(float64(a.RPM) + ratio*float64(b.RPM-a.RPM)))
		}
	}
	return last.RPM
}

// MeasuredRPMForPWM interpolates the full 9-point empirical TS-466C curve (40..255 PWM),
// including the low-PWM region, for realistic hardware simulation.
func MeasuredRPMForPWM(pwm int) int {
	if pwm <= 0 {
		return 0
	}
	if pwm <= RawMeasuredCalibration[0].PWM {
		return RawMeasuredCalibration[0].RPM
	}
	last := RawMeasuredCalibration[len(RawMeasuredCalibration)-1]
	if pwm >= last.PWM {
		return last.RPM
	}
	for i := 0; i < len(RawMeasuredCalibration)-1; i++ {
		a := RawMeasuredCalibration[i]
		b := RawMeasuredCalibration[i+1]
		if pwm >= a.PWM && pwm <= b.PWM {
			span := float64(b.PWM - a.PWM)
			if span <= 0 {
				return b.RPM
			}
			ratio := float64(pwm-a.PWM) / span
			return int(math.Round(float64(a.RPM) + ratio*float64(b.RPM-a.RPM)))
		}
	}
	return last.RPM
}

// ToRPMView builds the RPM projection of a FanConfig.
func ToRPMView(cfg FanConfig) FanConfigRPMView {
	cfg.Normalize()
	return FanConfigRPMView{
		FixedRPM: PWMToRPM(cfg.FixedPWM),
		MinRPM:   PWMToRPM(cfg.MinPWM),
		MaxRPM:   PWMToRPM(cfg.MaxPWM),
		Curves: CurvesRPM{
			CPUPkg:  curveToRPM(cfg.Curves.CPUPkg),
			Sys:     curveToRPM(cfg.Curves.Sys),
			CPUMax:  curveToRPM(cfg.Curves.CPUMax),
			Case:    curveToRPM(cfg.Curves.Case),
			HDDMax:  curveToRPM(cfg.Curves.HDDMax),
			NVMeMax: curveToRPM(cfg.Curves.NVMeMax),
		},
	}
}

func curveToRPM(pts []CurvePoint) []CurvePointRPM {
	out := make([]CurvePointRPM, len(pts))
	for i, p := range pts {
		out[i] = CurvePointRPM{
			Temp: p.Temp,
			RPM:  PWMToRPM(p.PWM),
			PWM:  p.PWM,
		}
	}
	return out
}

// ConvertRPMInput validates RPM fields in [900, 2500] and converts them into PWM fields on cfg.
func ConvertRPMInput(base FanConfig, fixedRPM, minRPM, maxRPM *int, curves *CurvesRPM) (FanConfig, error) {
	cfg := base
	if fixedRPM != nil {
		if *fixedRPM < MinTargetRPM || *fixedRPM > MaxTargetRPM {
			return FanConfig{}, &ValidationError{
				Field:   "fixed_rpm",
				Message: "固定转速必须在 900~2500 RPM 之间",
			}
		}
		cfg.FixedPWM = RPMToPWM(*fixedRPM)
	}
	if minRPM != nil {
		if *minRPM < MinTargetRPM || *minRPM > MaxTargetRPM {
			return FanConfig{}, &ValidationError{
				Field:   "min_rpm",
				Message: "最低转速必须在 900~2500 RPM 之间",
			}
		}
		cfg.MinPWM = RPMToPWM(*minRPM)
	}
	if maxRPM != nil {
		if *maxRPM < MinTargetRPM || *maxRPM > MaxTargetRPM {
			return FanConfig{}, &ValidationError{
				Field:   "max_rpm",
				Message: "最高转速必须在 900~2500 RPM 之间",
			}
		}
		cfg.MaxPWM = RPMToPWM(*maxRPM)
	}
	if minRPM != nil && maxRPM != nil && *minRPM > *maxRPM {
		return FanConfig{}, &ValidationError{
			Field:   "max_rpm",
			Message: "最高转速不能低于最低转速",
		}
	}

	if curves != nil {
		var err error
		if cfg.Curves.CPUPkg, err = convertCurveRPM("curves.cpu_pkg", "CURVE_CPU_PKG", curves.CPUPkg); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.Sys, err = convertCurveRPM("curves.sys", "CURVE_SYS", curves.Sys); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.CPUMax, err = convertCurveRPM("curves.cpu_max", "CURVE_CPU_MAX", curves.CPUMax); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.Case, err = convertCurveRPM("curves.case", "CURVE_CASE", curves.Case); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.HDDMax, err = convertCurveRPM("curves.hdd_max", "CURVE_HDD_MAX", curves.HDDMax); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.NVMeMax, err = convertCurveRPM("curves.nvme_max", "CURVE_NVME_MAX", curves.NVMeMax); err != nil {
			return FanConfig{}, err
		}
	}

	cfg.Normalize()
	return cfg, nil
}

func convertCurveRPM(field, label string, pts []CurvePointRPM) ([]CurvePoint, error) {
	if len(pts) == 0 {
		return []CurvePoint{}, nil
	}
	out := make([]CurvePoint, len(pts))
	for i, pt := range pts {
		if pt.RPM < MinTargetRPM || pt.RPM > MaxTargetRPM {
			return nil, &ValidationError{
				Field:   field,
				Message: label + " 节点转速必须在 900~2500 RPM 之间",
			}
		}
		out[i] = CurvePoint{
			Temp: pt.Temp,
			PWM:  RPMToPWM(pt.RPM),
		}
	}
	return out, nil
}

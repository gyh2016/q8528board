package fanconf

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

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
	Available   bool               `json:"available"`
	Source      string             `json:"source"` // "preset_ts466c" | "custom" | "none"
	ProfileName string             `json:"profile_name,omitempty"`
	MinRPM      int                `json:"min_rpm"`
	MaxRPM      int                `json:"max_rpm"`
	MinPWM      int                `json:"min_pwm"`
	MaxPWM      int                `json:"max_pwm"`
	Points      []CalibrationPoint `json:"points"`
	RawMeasured []CalibrationPoint `json:"raw_measured"`
}

// CalibrationProfile encapsulates a resolved PWM<->RPM conversion curve (or disabled/PWM-only mode).
type CalibrationProfile struct {
	Available   bool
	Source      string
	ProfileName string
	Points      []CalibrationPoint
	RawMeasured []CalibrationPoint
}

// TS466CCalibration returns the empirical 9-point chassis fan calibration for QNAP TS-466C (SAQ94).
func TS466CCalibration() CalibrationProfile {
	pts := make([]CalibrationPoint, len(ControlCalibration))
	copy(pts, ControlCalibration)
	raw := make([]CalibrationPoint, len(RawMeasuredCalibration))
	copy(raw, RawMeasuredCalibration)
	return CalibrationProfile{
		Available:   true,
		Source:      "preset_ts466c",
		ProfileName: "TS-466C 原装风扇实测",
		Points:      pts,
		RawMeasured: raw,
	}
}

// DisabledCalibration returns a PWM-only profile for QNAP models without a fan RPM calibration curve.
func DisabledCalibration() CalibrationProfile {
	return CalibrationProfile{
		Available:   false,
		Source:      "none",
		Points:      []CalibrationPoint{},
		RawMeasured: []CalibrationPoint{},
	}
}

// MatchesTS466C checks whether VPD device metadata identifies a QNAP TS-466C (SAQ94) board.
func MatchesTS466C(model, mainboardModel string) bool {
	combined := strings.ToUpper(model + " " + mainboardModel)
	return strings.Contains(combined, "TS-466C") ||
		strings.Contains(combined, "TS466C") ||
		strings.Contains(combined, "SAQ94")
}

// ResolveCalibration selects the active calibration profile from Q8528_FAN_CALIBRATION, VPD model, or mock mode.
func ResolveCalibration(spec, model, mainboardModel string, isMock bool) (CalibrationProfile, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed != "" && !strings.EqualFold(trimmed, "auto") {
		return ParseCalibrationSpec(trimmed)
	}
	if isMock || MatchesTS466C(model, mainboardModel) {
		return TS466CCalibration(), nil
	}
	return DisabledCalibration(), nil
}

type calibrationFileJSON struct {
	ProfileName string             `json:"profile_name"`
	Points      []CalibrationPoint `json:"points"`
	RawMeasured []CalibrationPoint `json:"raw_measured"`
}

// ParseCalibrationSpec parses a calibration override:
//   - "none" / "off" / "disabled" -> PWM-only mode
//   - "ts-466c" / "ts466c" / "saq94" -> built-in TS-466C empirical curve
//   - "76:900,130:1464,255:2500" -> inline PWM:RPM monotonic pairs
//   - "/path/to/calibration.json" -> JSON array of {pwm,rpm} or object {profile_name,points,raw_measured}
func ParseCalibrationSpec(spec string) (CalibrationProfile, error) {
	s := strings.TrimSpace(spec)
	switch strings.ToLower(s) {
	case "", "none", "off", "disabled":
		return DisabledCalibration(), nil
	case "ts-466c", "ts466c", "saq94":
		return TS466CCalibration(), nil
	}

	if strings.Contains(s, ":") && !strings.HasPrefix(s, "/") && !strings.HasSuffix(strings.ToLower(s), ".json") {
		pts, err := parseInlineCalibration(s)
		if err != nil {
			return CalibrationProfile{}, err
		}
		return CalibrationProfile{
			Available:   true,
			Source:      "custom",
			ProfileName: "自定义校准表",
			Points:      pts,
			RawMeasured: pts,
		}, nil
	}

	raw, err := os.ReadFile(s)
	if err != nil {
		return CalibrationProfile{}, fmt.Errorf("读取校准文件 %s 失败: %w", s, err)
	}
	trimmed := strings.TrimSpace(string(raw))
	var (
		pts         []CalibrationPoint
		rawMeasured []CalibrationPoint
		profileName = "自定义校准表"
	)
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &pts); err != nil {
			return CalibrationProfile{}, fmt.Errorf("解析校准 JSON 数组失败: %w", err)
		}
	} else {
		var obj calibrationFileJSON
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			return CalibrationProfile{}, fmt.Errorf("解析校准 JSON 对象失败: %w", err)
		}
		pts = obj.Points
		rawMeasured = obj.RawMeasured
		if strings.TrimSpace(obj.ProfileName) != "" {
			profileName = strings.TrimSpace(obj.ProfileName)
		}
	}
	if err := validateCalibrationPoints(pts); err != nil {
		return CalibrationProfile{}, err
	}
	if len(rawMeasured) == 0 {
		rawMeasured = pts
	}
	return CalibrationProfile{
		Available:   true,
		Source:      "custom",
		ProfileName: profileName,
		Points:      pts,
		RawMeasured: rawMeasured,
	}, nil
}

func parseInlineCalibration(spec string) ([]CalibrationPoint, error) {
	parts := strings.Split(spec, ",")
	pts := make([]CalibrationPoint, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.Split(part, ":")
		if len(kv) != 2 {
			return nil, fmt.Errorf("校准节点 %q 格式错误，应为 PWM:RPM", part)
		}
		pwm, err1 := strconv.Atoi(strings.TrimSpace(kv[0]))
		rpm, err2 := strconv.Atoi(strings.TrimSpace(kv[1]))
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("校准节点 %q 数值无效", part)
		}
		pts = append(pts, CalibrationPoint{PWM: pwm, RPM: rpm})
	}
	if err := validateCalibrationPoints(pts); err != nil {
		return nil, err
	}
	return pts, nil
}

func validateCalibrationPoints(pts []CalibrationPoint) error {
	if len(pts) < 2 {
		return fmt.Errorf("风扇校准表至少需要 2 个 PWM:RPM 节点")
	}
	for i, pt := range pts {
		if pt.PWM < MinSafePWM || pt.PWM > MaxSafePWM {
			return fmt.Errorf("校准节点 PWM=%d 超出安全范围 [%d, %d]", pt.PWM, MinSafePWM, MaxSafePWM)
		}
		if pt.RPM <= 0 || pt.RPM > 20000 {
			return fmt.Errorf("校准节点 RPM=%d 超出有效范围", pt.RPM)
		}
		if i > 0 {
			if pt.PWM <= pts[i-1].PWM {
				return fmt.Errorf("校准节点 PWM 必须严格递增 (%d <= %d)", pt.PWM, pts[i-1].PWM)
			}
			if pt.RPM <= pts[i-1].RPM {
				return fmt.Errorf("校准节点 RPM 必须严格递增 (%d <= %d)", pt.RPM, pts[i-1].RPM)
			}
		}
	}
	return nil
}

func (p CalibrationProfile) MinRPM() int {
	if !p.Available || len(p.Points) == 0 {
		return 0
	}
	return p.Points[0].RPM
}

func (p CalibrationProfile) MaxRPM() int {
	if !p.Available || len(p.Points) == 0 {
		return 0
	}
	return p.Points[len(p.Points)-1].RPM
}

func (p CalibrationProfile) MinPWM() int {
	if !p.Available || len(p.Points) == 0 {
		return MinSafePWM
	}
	return p.Points[0].PWM
}

func (p CalibrationProfile) MaxPWM() int {
	if !p.Available || len(p.Points) == 0 {
		return MaxSafePWM
	}
	return p.Points[len(p.Points)-1].PWM
}

func (p CalibrationProfile) Info() CalibrationInfo {
	pts := make([]CalibrationPoint, len(p.Points))
	copy(pts, p.Points)
	raw := make([]CalibrationPoint, len(p.RawMeasured))
	copy(raw, p.RawMeasured)
	return CalibrationInfo{
		Available:   p.Available,
		Source:      p.Source,
		ProfileName: p.ProfileName,
		MinRPM:      p.MinRPM(),
		MaxRPM:      p.MaxRPM(),
		MinPWM:      p.MinPWM(),
		MaxPWM:      p.MaxPWM(),
		Points:      pts,
		RawMeasured: raw,
	}
}

func (p CalibrationProfile) RPMToPWM(rpm int) int {
	if !p.Available || len(p.Points) < 2 {
		return MinSafePWM
	}
	if rpm <= p.Points[0].RPM {
		return p.Points[0].PWM
	}
	last := p.Points[len(p.Points)-1]
	if rpm >= last.RPM {
		return last.PWM
	}
	for i := 0; i < len(p.Points)-1; i++ {
		a := p.Points[i]
		b := p.Points[i+1]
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

func (p CalibrationProfile) PWMToRPM(pwm int) int {
	if !p.Available || len(p.Points) < 2 {
		return 0
	}
	if pwm <= p.Points[0].PWM {
		return p.Points[0].RPM
	}
	last := p.Points[len(p.Points)-1]
	if pwm >= last.PWM {
		return last.RPM
	}
	for i := 0; i < len(p.Points)-1; i++ {
		a := p.Points[i]
		b := p.Points[i+1]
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

func (p CalibrationProfile) ToRPMView(cfg FanConfig) FanConfigRPMView {
	cfg.Normalize()
	conv := func(pts []CurvePoint) []CurvePointRPM {
		out := make([]CurvePointRPM, len(pts))
		for i, pt := range pts {
			out[i] = CurvePointRPM{
				Temp: pt.Temp,
				RPM:  p.PWMToRPM(pt.PWM),
				PWM:  pt.PWM,
			}
		}
		return out
	}
	return FanConfigRPMView{
		FixedRPM: p.PWMToRPM(cfg.FixedPWM),
		MinRPM:   p.PWMToRPM(cfg.MinPWM),
		MaxRPM:   p.PWMToRPM(cfg.MaxPWM),
		Curves: CurvesRPM{
			CPUPkg:  conv(cfg.Curves.CPUPkg),
			Sys:     conv(cfg.Curves.Sys),
			CPUMax:  conv(cfg.Curves.CPUMax),
			Case:    conv(cfg.Curves.Case),
			HDDMax:  conv(cfg.Curves.HDDMax),
			NVMeMax: conv(cfg.Curves.NVMeMax),
		},
	}
}

func (p CalibrationProfile) ConvertRPMInput(base FanConfig, fixedRPM, minRPM, maxRPM *int, curves *CurvesRPM) (FanConfig, error) {
	if !p.Available || len(p.Points) < 2 {
		return FanConfig{}, &ValidationError{
			Field:   "input_unit",
			Message: "当前机型未启用风扇转速校准表，请使用 PWM 模式保存或配置 Q8528_FAN_CALIBRATION",
		}
	}
	minR, maxR := p.MinRPM(), p.MaxRPM()
	cfg := base
	if fixedRPM != nil {
		if *fixedRPM < minR || *fixedRPM > maxR {
			return FanConfig{}, &ValidationError{
				Field:   "fixed_rpm",
				Message: fmt.Sprintf("固定转速必须在 %d~%d RPM 之间", minR, maxR),
			}
		}
		cfg.FixedPWM = p.RPMToPWM(*fixedRPM)
	}
	if minRPM != nil {
		if *minRPM < minR || *minRPM > maxR {
			return FanConfig{}, &ValidationError{
				Field:   "min_rpm",
				Message: fmt.Sprintf("最低转速必须在 %d~%d RPM 之间", minR, maxR),
			}
		}
		cfg.MinPWM = p.RPMToPWM(*minRPM)
	}
	if maxRPM != nil {
		if *maxRPM < minR || *maxRPM > maxR {
			return FanConfig{}, &ValidationError{
				Field:   "max_rpm",
				Message: fmt.Sprintf("最高转速必须在 %d~%d RPM 之间", minR, maxR),
			}
		}
		cfg.MaxPWM = p.RPMToPWM(*maxRPM)
	}
	if minRPM != nil && maxRPM != nil && *minRPM > *maxRPM {
		return FanConfig{}, &ValidationError{
			Field:   "max_rpm",
			Message: "最高转速不能低于最低转速",
		}
	}

	convertCurve := func(field, label string, pts []CurvePointRPM) ([]CurvePoint, error) {
		if len(pts) == 0 {
			return []CurvePoint{}, nil
		}
		out := make([]CurvePoint, len(pts))
		for i, pt := range pts {
			if pt.RPM < minR || pt.RPM > maxR {
				return nil, &ValidationError{
					Field:   field,
					Message: fmt.Sprintf("%s 节点转速必须在 %d~%d RPM 之间", label, minR, maxR),
				}
			}
			out[i] = CurvePoint{
				Temp: pt.Temp,
				PWM:  p.RPMToPWM(pt.RPM),
			}
		}
		return out, nil
	}

	if curves != nil {
		var err error
		if cfg.Curves.CPUPkg, err = convertCurve("curves.cpu_pkg", "CURVE_CPU_PKG", curves.CPUPkg); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.Sys, err = convertCurve("curves.sys", "CURVE_SYS", curves.Sys); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.CPUMax, err = convertCurve("curves.cpu_max", "CURVE_CPU_MAX", curves.CPUMax); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.Case, err = convertCurve("curves.case", "CURVE_CASE", curves.Case); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.HDDMax, err = convertCurve("curves.hdd_max", "CURVE_HDD_MAX", curves.HDDMax); err != nil {
			return FanConfig{}, err
		}
		if cfg.Curves.NVMeMax, err = convertCurve("curves.nvme_max", "CURVE_NVME_MAX", curves.NVMeMax); err != nil {
			return FanConfig{}, err
		}
	}

	cfg.Normalize()
	return cfg, nil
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

// GetCalibrationInfo returns a copy of the built-in TS-466C calibration metadata.
func GetCalibrationInfo() CalibrationInfo {
	return TS466CCalibration().Info()
}

// RPMToPWM converts a target fan speed in [900, 2500] RPM into the corresponding
// hardware PWM value in [76, 255] via piecewise-linear interpolation on ControlCalibration.
func RPMToPWM(rpm int) int {
	return TS466CCalibration().RPMToPWM(rpm)
}

// PWMToRPM converts a PWM value into the calibrated target RPM in [900, 2500]
// using ControlCalibration (used for UI RPM representation and lossless roundtrip).
func PWMToRPM(pwm int) int {
	return TS466CCalibration().PWMToRPM(pwm)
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

// ToRPMView builds the RPM projection of a FanConfig using the TS-466C preset.
func ToRPMView(cfg FanConfig) FanConfigRPMView {
	return TS466CCalibration().ToRPMView(cfg)
}

// ConvertRPMInput validates RPM fields in [900, 2500] and converts them into PWM fields on cfg.
func ConvertRPMInput(base FanConfig, fixedRPM, minRPM, maxRPM *int, curves *CurvesRPM) (FanConfig, error) {
	return TS466CCalibration().ConvertRPMInput(base, fixedRPM, minRPM, maxRPM, curves)
}

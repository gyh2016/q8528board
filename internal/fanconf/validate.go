package fanconf

import (
	"fmt"
	"regexp"
)

var curveFormatRE = regexp.MustCompile(`^[0-9]+:[0-9]+(,[0-9]+:[0-9]+)*$`)

// ValidationError identifies a specific invalid field in FanConfig.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

// Validate enforces the exact host fan.conf contract before writing.
func Validate(cfg FanConfig) error {
	switch cfg.Mode {
	case ModeAuto, ModeFixed, ModeEC:
	default:
		return &ValidationError{
			Field:   "mode",
			Message: fmt.Sprintf("无效模式 %q，仅允许 auto / fixed / ec", cfg.Mode),
		}
	}

	if cfg.FixedPWM < MinSafePWM || cfg.FixedPWM > MaxSafePWM {
		return &ValidationError{
			Field:   "fixed_pwm",
			Message: fmt.Sprintf("FIXED_PWM 必须在 %d~%d 之间（严禁为 0 防停转）", MinSafePWM, MaxSafePWM),
		}
	}
	if cfg.Interval < 1 || cfg.Interval > 60 {
		return &ValidationError{
			Field:   "interval",
			Message: "INTERVAL 必须在 1~60 秒之间",
		}
	}
	if cfg.DiskInterval < 10 || cfg.DiskInterval > 600 {
		return &ValidationError{
			Field:   "disk_interval",
			Message: "DISK_INTERVAL 必须在 10~600 秒之间",
		}
	}
	if cfg.MinPWM < MinSafePWM || cfg.MinPWM > MaxSafePWM {
		return &ValidationError{
			Field:   "min_pwm",
			Message: fmt.Sprintf("MIN_PWM 必须在 %d~%d 之间（安全下限防停转）", MinSafePWM, MaxSafePWM),
		}
	}
	if cfg.MaxPWM < MinSafePWM || cfg.MaxPWM > MaxSafePWM {
		return &ValidationError{
			Field:   "max_pwm",
			Message: fmt.Sprintf("MAX_PWM 必须在 %d~%d 之间", MinSafePWM, MaxSafePWM),
		}
	}
	if cfg.MinPWM > cfg.MaxPWM {
		return &ValidationError{
			Field:   "max_pwm",
			Message: "MAX_PWM 不能小于 MIN_PWM",
		}
	}
	if cfg.DownStep < 1 || cfg.DownStep > 255 {
		return &ValidationError{
			Field:   "down_step",
			Message: "DOWN_STEP 必须在 1~255 之间",
		}
	}
	if cfg.Hysteresis < 0 || cfg.Hysteresis > 50 {
		return &ValidationError{
			Field:   "hysteresis",
			Message: "HYSTERESIS 必须在 0~50°C 之间",
		}
	}

	checks := []struct {
		field  string
		label  string
		points []CurvePoint
	}{
		{"curves.cpu_pkg", "CURVE_CPU_PKG", cfg.Curves.CPUPkg},
		{"curves.sys", "CURVE_SYS", cfg.Curves.Sys},
		{"curves.cpu_max", "CURVE_CPU_MAX", cfg.Curves.CPUMax},
		{"curves.case", "CURVE_CASE", cfg.Curves.Case},
		{"curves.hdd_max", "CURVE_HDD_MAX", cfg.Curves.HDDMax},
		{"curves.nvme_max", "CURVE_NVME_MAX", cfg.Curves.NVMeMax},
	}

	for _, ch := range checks {
		if err := validateCurve(ch.field, ch.label, ch.points); err != nil {
			return err
		}
	}

	return nil
}

func validateCurve(field, label string, points []CurvePoint) error {
	if len(points) == 0 {
		return nil
	}
	for i, pt := range points {
		if pt.Temp < 0 || pt.Temp > 150 {
			return &ValidationError{
				Field:   field,
				Message: fmt.Sprintf("%s 第 %d 个节点温度 %d°C 超出合理范围（0~150°C）", label, i+1, pt.Temp),
			}
		}
		if pt.PWM < MinSafePWM || pt.PWM > MaxSafePWM {
			return &ValidationError{
				Field:   field,
				Message: fmt.Sprintf("%s 第 %d 个节点 PWM %d 必须在 %d~%d 之间", label, i+1, pt.PWM, MinSafePWM, MaxSafePWM),
			}
		}
		if i > 0 && pt.Temp <= points[i-1].Temp {
			return &ValidationError{
				Field:   field,
				Message: fmt.Sprintf("%s 温度必须严格升序（第 %d 点 %d°C <= 第 %d 点 %d°C）", label, i+1, pt.Temp, i, points[i-1].Temp),
			}
		}
	}

	encoded := FormatCurve(points)
	if !curveFormatRE.MatchString(encoded) {
		return &ValidationError{
			Field:   field,
			Message: fmt.Sprintf("%s 序列化结果 %q 不符合宿主机曲线格式", label, encoded),
		}
	}
	return nil
}

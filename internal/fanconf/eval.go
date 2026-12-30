package fanconf

import "math"

// ChannelTemps holds current temperatures (°C) for each of the 6 curve channels.
// Nil indicates the sensor is unavailable.
type ChannelTemps struct {
	CPUPkg  *float64
	Sys     *float64
	CPUMax  *float64
	Case    *float64
	HDDMax  *float64
	NVMeMax *float64
}

// EvalResult captures the host-equivalent curve evaluation breakdown.
type EvalResult struct {
	PerChannel      map[string]int
	DominantChannel string
	RawMaxPWM       int
	TargetPWM       int
}

// EvalCurve computes target PWM for a single curve matching host fan_ctrl.sh:
// below first point => 0; linear interpolation between points; above last => last PWM.
func EvalCurve(points []CurvePoint, temp float64) int {
	if len(points) == 0 {
		return 0
	}
	if temp < float64(points[0].Temp) {
		return 0
	}
	last := points[len(points)-1]
	if temp >= float64(last.Temp) {
		return last.PWM
	}
	for i := 0; i < len(points)-1; i++ {
		a := points[i]
		b := points[i+1]
		if temp >= float64(a.Temp) && temp <= float64(b.Temp) {
			span := float64(b.Temp - a.Temp)
			if span <= 0 {
				return b.PWM
			}
			ratio := (temp - float64(a.Temp)) / span
			val := float64(a.PWM) + ratio*float64(b.PWM-a.PWM)
			return int(math.Round(val))
		}
	}
	return last.PWM
}

// EvalAll computes all 6 channels, takes the maximum, and clamps to [MinPWM, MaxPWM].
func EvalAll(cfg FanConfig, temps ChannelTemps) EvalResult {
	per := make(map[string]int, 6)
	channels := []struct {
		key    string
		points []CurvePoint
		temp   *float64
	}{
		{"cpu_pkg", cfg.Curves.CPUPkg, temps.CPUPkg},
		{"sys", cfg.Curves.Sys, temps.Sys},
		{"cpu_max", cfg.Curves.CPUMax, temps.CPUMax},
		{"case", cfg.Curves.Case, temps.Case},
		{"hdd_max", cfg.Curves.HDDMax, temps.HDDMax},
		{"nvme_max", cfg.Curves.NVMeMax, temps.NVMeMax},
	}

	rawMax := 0
	dominant := ""
	for _, ch := range channels {
		if len(ch.points) == 0 || ch.temp == nil {
			per[ch.key] = 0
			continue
		}
		pwm := EvalCurve(ch.points, *ch.temp)
		per[ch.key] = pwm
		if pwm > rawMax {
			rawMax = pwm
			dominant = ch.key
		}
	}

	target := rawMax
	if target < cfg.MinPWM {
		target = cfg.MinPWM
	}
	if target > cfg.MaxPWM {
		target = cfg.MaxPWM
	}
	if target < MinSafePWM {
		target = MinSafePWM
	}

	return EvalResult{
		PerChannel:      per,
		DominantChannel: dominant,
		RawMaxPWM:       rawMax,
		TargetPWM:       target,
	}
}

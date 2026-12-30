package fanconf

import (
	"fmt"
	"strconv"
	"strings"
)

// Parse reads KEY=VALUE lines (with optional # comments) into a FanConfig.
// Missing scalar keys fall back to DefaultConfig values; missing curves default to disabled.
func Parse(data []byte) (FanConfig, error) {
	cfg := DefaultConfig()
	cfg.Curves = Curves{}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")

	for lineNo, rawLine := range lines {
		line := stripComment(rawLine)
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			return FanConfig{}, fmt.Errorf("fan.conf line %d: invalid entry %q", lineNo+1, rawLine)
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		val = trimQuotes(val)

		var err error
		switch key {
		case "MODE":
			cfg.Mode = val
		case "FIXED_PWM":
			cfg.FixedPWM, err = strconv.Atoi(val)
		case "INTERVAL":
			cfg.Interval, err = strconv.Atoi(val)
		case "DISK_INTERVAL":
			cfg.DiskInterval, err = strconv.Atoi(val)
		case "MIN_PWM":
			cfg.MinPWM, err = strconv.Atoi(val)
		case "MAX_PWM":
			cfg.MaxPWM, err = strconv.Atoi(val)
		case "DOWN_STEP":
			cfg.DownStep, err = strconv.Atoi(val)
		case "HYSTERESIS":
			cfg.Hysteresis, err = strconv.Atoi(val)
		case "CURVE_CPU_PKG":
			cfg.Curves.CPUPkg, err = ParseCurve(val)
		case "CURVE_SYS":
			cfg.Curves.Sys, err = ParseCurve(val)
		case "CURVE_CPU_MAX":
			cfg.Curves.CPUMax, err = ParseCurve(val)
		case "CURVE_CASE":
			cfg.Curves.Case, err = ParseCurve(val)
		case "CURVE_HDD_MAX":
			cfg.Curves.HDDMax, err = ParseCurve(val)
		case "CURVE_NVME_MAX":
			cfg.Curves.NVMeMax, err = ParseCurve(val)
		default:
			// Ignore unknown keys to remain forward-compatible with host extensions.
		}
		if err != nil {
			return FanConfig{}, fmt.Errorf("fan.conf line %d (%s): %w", lineNo+1, key, err)
		}
	}

	cfg.Normalize()
	return cfg, nil
}

// ParseCurve parses "60:76,70:116" or "" into CurvePoints.
func ParseCurve(raw string) ([]CurvePoint, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return []CurvePoint{}, nil
	}
	if !curveFormatRE.MatchString(s) {
		return nil, fmt.Errorf("invalid curve format %q", s)
	}
	parts := strings.Split(s, ",")
	pts := make([]CurvePoint, 0, len(parts))
	for _, part := range parts {
		pair := strings.SplitN(part, ":", 2)
		temp, err := strconv.Atoi(pair[0])
		if err != nil {
			return nil, fmt.Errorf("invalid temp in %q: %w", part, err)
		}
		pwm, err := strconv.Atoi(pair[1])
		if err != nil {
			return nil, fmt.Errorf("invalid pwm in %q: %w", part, err)
		}
		pts = append(pts, CurvePoint{Temp: temp, PWM: pwm})
	}
	return pts, nil
}

// FormatCurve encodes points into the host fan.conf format.
func FormatCurve(points []CurvePoint) string {
	if len(points) == 0 {
		return ""
	}
	parts := make([]string, len(points))
	for i, pt := range points {
		parts[i] = fmt.Sprintf("%d:%d", pt.Temp, pt.PWM)
	}
	return strings.Join(parts, ",")
}

// FormatCanonical renders a clean, documented fan.conf file.
func FormatCanonical(cfg FanConfig) []byte {
	cfg.Normalize()
	var b strings.Builder
	fmt.Fprintf(&b, "MODE=%-19s # auto | fixed | ec\n", cfg.Mode)
	fmt.Fprintf(&b, "FIXED_PWM=%-14d # 40~255（仅 MODE=fixed 时生效，严禁为 0）\n", cfg.FixedPWM)
	fmt.Fprintf(&b, "INTERVAL=%-15d # 1~60（宿主机调速轮询秒数）\n", cfg.Interval)
	fmt.Fprintf(&b, "DISK_INTERVAL=%-10d # 10~600（硬盘测温轮询秒数）\n", cfg.DiskInterval)
	fmt.Fprintf(&b, "MIN_PWM=%-16d # 40~255（安全下限，宿主机强制 >=40 防停转）\n", cfg.MinPWM)
	fmt.Fprintf(&b, "MAX_PWM=%-16d # 40~255（需 >= MIN_PWM）\n", cfg.MaxPWM)
	fmt.Fprintf(&b, "DOWN_STEP=%-14d # 1~255（降速平滑步长）\n", cfg.DownStep)
	fmt.Fprintf(&b, "HYSTERESIS=%-13d # 0~50（降速滞回死区）\n", cfg.Hysteresis)
	b.WriteString("\n# 6 路测温曲线：温度:PWM,温度:PWM（按温度升序，留空即禁用）\n")
	fmt.Fprintf(&b, "CURVE_CPU_PKG=%s\n", FormatCurve(cfg.Curves.CPUPkg))
	fmt.Fprintf(&b, "CURVE_SYS=%s\n", FormatCurve(cfg.Curves.Sys))
	fmt.Fprintf(&b, "CURVE_CPU_MAX=%s\n", FormatCurve(cfg.Curves.CPUMax))
	fmt.Fprintf(&b, "CURVE_CASE=%s\n", FormatCurve(cfg.Curves.Case))
	fmt.Fprintf(&b, "CURVE_HDD_MAX=%s\n", FormatCurve(cfg.Curves.HDDMax))
	fmt.Fprintf(&b, "CURVE_NVME_MAX=%s\n", FormatCurve(cfg.Curves.NVMeMax))
	return []byte(b.String())
}

// RenderPreservingComments updates known keys in existing fan.conf content while
// preserving existing comments, formatting, and unknown host keys.
func RenderPreservingComments(existing []byte, cfg FanConfig) []byte {
	trimmed := strings.TrimSpace(string(existing))
	if trimmed == "" {
		return FormatCanonical(cfg)
	}

	values := keyValueMap(cfg)
	orderedKeys := []string{
		"MODE", "FIXED_PWM", "INTERVAL", "DISK_INTERVAL",
		"MIN_PWM", "MAX_PWM", "DOWN_STEP", "HYSTERESIS",
		"CURVE_CPU_PKG", "CURVE_SYS", "CURVE_CPU_MAX",
		"CURVE_CASE", "CURVE_HDD_MAX", "CURVE_NVME_MAX",
	}
	seen := make(map[string]bool, len(orderedKeys))

	rawLines := strings.Split(strings.ReplaceAll(string(existing), "\r\n", "\n"), "\n")
	// Drop single trailing empty split element to avoid doubling trailing newline.
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}

	out := make([]string, 0, len(rawLines)+len(orderedKeys))
	for _, rawLine := range rawLines {
		codePart, commentPart := splitInlineComment(rawLine)
		trimmedCode := strings.TrimSpace(codePart)
		if trimmedCode == "" {
			out = append(out, rawLine)
			continue
		}
		eq := strings.IndexByte(trimmedCode, '=')
		if eq <= 0 {
			out = append(out, rawLine)
			continue
		}
		key := strings.TrimSpace(trimmedCode[:eq])
		newVal, ok := values[key]
		if !ok {
			out = append(out, rawLine)
			continue
		}
		seen[key] = true
		entry := key + "=" + newVal
		if commentPart != "" {
			out = append(out, entry+"  "+commentPart)
		} else {
			out = append(out, entry)
		}
	}

	for _, key := range orderedKeys {
		if !seen[key] {
			out = append(out, key+"="+values[key])
		}
	}

	return []byte(strings.Join(out, "\n") + "\n")
}

func keyValueMap(cfg FanConfig) map[string]string {
	cfg.Normalize()
	return map[string]string{
		"MODE":           cfg.Mode,
		"FIXED_PWM":      strconv.Itoa(cfg.FixedPWM),
		"INTERVAL":       strconv.Itoa(cfg.Interval),
		"DISK_INTERVAL":  strconv.Itoa(cfg.DiskInterval),
		"MIN_PWM":        strconv.Itoa(cfg.MinPWM),
		"MAX_PWM":        strconv.Itoa(cfg.MaxPWM),
		"DOWN_STEP":      strconv.Itoa(cfg.DownStep),
		"HYSTERESIS":     strconv.Itoa(cfg.Hysteresis),
		"CURVE_CPU_PKG":  FormatCurve(cfg.Curves.CPUPkg),
		"CURVE_SYS":      FormatCurve(cfg.Curves.Sys),
		"CURVE_CPU_MAX":  FormatCurve(cfg.Curves.CPUMax),
		"CURVE_CASE":     FormatCurve(cfg.Curves.Case),
		"CURVE_HDD_MAX":  FormatCurve(cfg.Curves.HDDMax),
		"CURVE_NVME_MAX": FormatCurve(cfg.Curves.NVMeMax),
	}
}

func stripComment(line string) string {
	code, _ := splitInlineComment(line)
	return code
}

func splitInlineComment(line string) (code, comment string) {
	idx := strings.IndexByte(line, '#')
	if idx < 0 {
		return line, ""
	}
	return line[:idx], strings.TrimSpace(line[idx:])
}

func trimQuotes(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

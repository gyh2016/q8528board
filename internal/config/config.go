package config

import (
	"flag"
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration for Q8528Board.
type Config struct {
	Addr             string
	SysRoot          string
	ProcRoot         string
	DevRoot          string
	LedsRoot         string
	FanConf          string
	FanLog           string
	FanCalibration   string
	PollInterval     time.Duration
	HistoryWindow    time.Duration
	DiskPollInterval time.Duration
	DiskStateFile    string
	DiskSmartctl     bool
	Mock             bool
	Healthcheck      bool
}

// Load parses configuration from environment variables and CLI flags.
func Load(args []string) (Config, error) {
	cfg := Config{
		Addr:             envStr("Q8528_ADDR", ":8528"),
		SysRoot:          envStr("Q8528_SYS_ROOT", "/host/sys"),
		ProcRoot:         envStr("Q8528_PROC_ROOT", "/proc"),
		DevRoot:          envStr("Q8528_DEV_ROOT", ""),
		LedsRoot:         envStr("Q8528_LEDS_ROOT", "/host/leds"),
		FanConf:          envStr("Q8528_FAN_CONF", "/host/config/fan.conf"),
		FanLog:           envStr("Q8528_FAN_LOG", "/host/tmp/qnap8528_fan.log"),
		FanCalibration:   envStr("Q8528_FAN_CALIBRATION", ""),
		PollInterval:     envDuration("Q8528_POLL_INTERVAL", 2*time.Second),
		HistoryWindow:    envDuration("Q8528_HISTORY_WINDOW", 15*time.Minute),
		DiskPollInterval: envDuration("Q8528_DISK_POLL_INTERVAL", 60*time.Second),
		DiskStateFile:    envStr("Q8528_DISK_STATE_FILE", "/host/tmp/qnap8528_disks.json"),
		DiskSmartctl:     envBool("Q8528_DISK_SMARTCTL", false),
		Mock:             envBool("Q8528_MOCK", false),
	}

	fs := flag.NewFlagSet("q8528board", flag.ContinueOnError)
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address")
	fs.StringVar(&cfg.SysRoot, "sys-root", cfg.SysRoot, "Mounted host /sys root path")
	fs.StringVar(&cfg.ProcRoot, "proc-root", cfg.ProcRoot, "Host /proc root path for CPU/memory/diskstats")
	fs.StringVar(&cfg.DevRoot, "dev-root", cfg.DevRoot, "Host /dev root path for smartctl dynamic disk discovery (auto: /host/dev if present, else /dev)")
	fs.StringVar(&cfg.LedsRoot, "leds-root", cfg.LedsRoot, "Mounted writable qnap8528 LEDs directory")
	fs.StringVar(&cfg.FanConf, "fan-conf", cfg.FanConf, "Path to fan.conf")
	fs.StringVar(&cfg.FanLog, "fan-log", cfg.FanLog, "Path to host fan_ctrl.sh log file")
	fs.StringVar(&cfg.FanCalibration, "fan-calibration", cfg.FanCalibration, "Fan PWM:RPM calibration spec (auto, ts-466c, none, '76:900,...', or JSON file path)")
	fs.DurationVar(&cfg.PollInterval, "poll-interval", cfg.PollInterval, "Telemetry polling interval")
	fs.DurationVar(&cfg.HistoryWindow, "history-window", cfg.HistoryWindow, "In-memory telemetry retention window")
	fs.DurationVar(&cfg.DiskPollInterval, "disk-poll-interval", cfg.DiskPollInterval, "Low-frequency disk temperature polling interval (>=60s)")
	fs.StringVar(&cfg.DiskStateFile, "disk-state-file", cfg.DiskStateFile, "Optional read-only host disk temperature JSON/KV file")
	fs.BoolVar(&cfg.DiskSmartctl, "disk-smartctl", cfg.DiskSmartctl, "Enable optional standby-safe smartctl disk temperature polling")
	fs.BoolVar(&cfg.Mock, "mock", cfg.Mock, "Run with built-in TS-466C mock hardware & fan_ctrl simulator")
	fs.BoolVar(&cfg.Healthcheck, "healthcheck", false, "Probe local /healthz endpoint and exit")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	if cfg.PollInterval < 500*time.Millisecond {
		cfg.PollInterval = 500 * time.Millisecond
	}
	if cfg.HistoryWindow < time.Minute {
		cfg.HistoryWindow = time.Minute
	}
	if cfg.DiskPollInterval < 60*time.Second {
		cfg.DiskPollInterval = 60 * time.Second
	}

	return cfg, nil
}

func envStr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func envBool(key string, fallback bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

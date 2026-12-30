package config

import (
	"flag"
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration for Q8528Board.
type Config struct {
	Addr          string
	SysRoot       string
	FanConf       string
	FanBackupConf string
	FanLog        string
	PollInterval  time.Duration
	HistoryWindow time.Duration
	Mock          bool
	Healthcheck   bool
}

// Load parses configuration from environment variables and CLI flags.
func Load(args []string) (Config, error) {
	cfg := Config{
		Addr:          envStr("Q8528_ADDR", ":8528"),
		SysRoot:       envStr("Q8528_SYS_ROOT", "/host/sys"),
		FanConf:       envStr("Q8528_FAN_CONF", "/host/config/fan.conf"),
		FanBackupConf: envStr("Q8528_FAN_BACKUP_CONF", "/host/config/fan.conf.backup"),
		FanLog:        envStr("Q8528_FAN_LOG", "/host/log/qnap8528_fan.log"),
		PollInterval:  envDuration("Q8528_POLL_INTERVAL", 2*time.Second),
		HistoryWindow: envDuration("Q8528_HISTORY_WINDOW", 15*time.Minute),
		Mock:          envBool("Q8528_MOCK", false),
	}

	fs := flag.NewFlagSet("q8528board", flag.ContinueOnError)
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address")
	fs.StringVar(&cfg.SysRoot, "sys-root", cfg.SysRoot, "Mounted host /sys root path")
	fs.StringVar(&cfg.FanConf, "fan-conf", cfg.FanConf, "Path to fan.conf")
	fs.StringVar(&cfg.FanBackupConf, "fan-backup-conf", cfg.FanBackupConf, "Optional backup fan.conf path")
	fs.StringVar(&cfg.FanLog, "fan-log", cfg.FanLog, "Path to host fan_ctrl.sh log file")
	fs.DurationVar(&cfg.PollInterval, "poll-interval", cfg.PollInterval, "Telemetry polling interval")
	fs.DurationVar(&cfg.HistoryWindow, "history-window", cfg.HistoryWindow, "In-memory telemetry retention window")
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

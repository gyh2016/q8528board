package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"q8528board/internal/api"
	"q8528board/internal/collector"
	"q8528board/internal/config"
	"q8528board/internal/disks"
	"q8528board/internal/fanconf"
	"q8528board/internal/hardware"
	"q8528board/internal/leds"
	"q8528board/internal/platform"
	"q8528board/internal/platform/mock"
	"q8528board/internal/platform/sysfs"
	"q8528board/internal/sse"
	"q8528board/web"
)

var version = "0.1.0-dev"

func main() {
	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	if cfg.Healthcheck {
		if err := runHealthcheck(cfg.Addr); err != nil {
			log.Printf("healthcheck failed: %v", err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var provider platform.HardwareProvider
	var mockProvider *mock.Provider
	var hwReader hardware.Reader
	var ledCtrl leds.Controller

	if cfg.Mock {
		mockDir, err := os.MkdirTemp("", "q8528board-mock-*")
		if err != nil {
			log.Fatalf("create mock temp dir: %v", err)
		}
		defer os.RemoveAll(mockDir)

		// Default to isolated temp files in mock mode unless overridden to an existing local path.
		if cfg.FanConf == "/host/config/fan.conf" {
			cfg.FanConf = filepath.Join(mockDir, "fan.conf")
		}
		if cfg.FanLog == "/host/tmp/qnap8528_fan.log" {
			cfg.FanLog = filepath.Join(mockDir, "qnap8528_fan.log")
		}

		mockProvider, err = mock.NewProvider(cfg.FanConf, cfg.FanLog)
		if err != nil {
			log.Fatalf("init mock provider: %v", err)
		}
		provider = mockProvider
		hwReader = hardware.NewMockReader()
		ledCtrl = leds.NewMockController()
		log.Printf("Q8528Board starting in MOCK mode (fan.conf=%s, log=%s)",
			cfg.FanConf, cfg.FanLog)
	} else {
		provider = sysfs.NewProvider(cfg.SysRoot, cfg.ProcRoot)
		hwReader = hardware.NewSysfsReader(cfg.SysRoot)
		ledCtrl = leds.NewSysfsController(cfg.LedsRoot, cfg.SysRoot)
		log.Printf("Q8528Board starting in LIVE mode (sys=%s, leds=%s, fan.conf=%s, log=%s)",
			cfg.SysRoot, cfg.LedsRoot, cfg.FanConf, cfg.FanLog)
	}

	hub := sse.NewHub()
	fanStore := fanconf.NewStore(cfg.FanConf)
	hwSvc := hardware.NewService(hwReader)
	diskSvc := disks.NewService(disks.Options{
		SysRoot:      cfg.SysRoot,
		DevRoot:      cfg.DevRoot,
		StateFile:    cfg.DiskStateFile,
		Smartctl:     cfg.DiskSmartctl,
		PollInterval: cfg.DiskPollInterval,
		Mock:         cfg.Mock,
	}, hub)
	telemetryCollector := collector.New(provider, hub, cfg.PollInterval, cfg.HistoryWindow, cfg.FanLog)

	if mockProvider != nil {
		go mockProvider.RunSimulator(ctx)
	}
	// Warm up cached EC/VPD metadata asynchronously so /healthz stays instant.
	go hwSvc.Warmup()
	go diskSvc.Run(ctx)

	fanMod := api.NewFanModule(fanStore, cfg.FanLog, hub)
	var customCal *fanconf.CalibrationProfile
	if cfg.FanCalibration != "" && cfg.FanCalibration != "auto" {
		if parsedCal, err := fanconf.ParseCalibrationSpec(cfg.FanCalibration); err != nil {
			log.Printf("warning: invalid Q8528_FAN_CALIBRATION (%q): %v; falling back to auto detection", cfg.FanCalibration, err)
		} else {
			customCal = &parsedCal
			log.Printf("fan calibration override loaded (available=%v, source=%s, profile=%s)",
				parsedCal.Available, parsedCal.Source, parsedCal.ProfileName)
		}
	}
	fanMod.SetCalibrationResolver(func() fanconf.CalibrationProfile {
		if customCal != nil {
			return *customCal
		}
		dev := hwSvc.DeviceSummary()
		cal, _ := fanconf.ResolveCalibration("", dev.Model, dev.MainboardModel, cfg.Mock)
		return cal
	})
	telemetryCollector.RegisterEnricher(diskSvc.EnrichTelemetry)
	telemetryCollector.RegisterEnricher(func(_ context.Context, snap *platform.TelemetrySnapshot) {
		fanMod.ObserveTelemetry(*snap)
	})
	go telemetryCollector.Run(ctx)

	staticFS, err := web.DistFS()
	if err != nil {
		log.Printf("warning: embedded web dist unavailable: %v", err)
	}

	srv := api.NewServer(api.ServerOptions{
		Version:       version,
		Provider:      provider,
		Hardware:      hwSvc,
		PollInterval:  cfg.PollInterval,
		HistoryWindow: cfg.HistoryWindow,
		FanLogPath:    cfg.FanLog,
		StaticFS:      staticFS,
	})
	srv.RegisterModule(api.NewTelemetryModule(telemetryCollector, hub))
	srv.RegisterModule(fanMod)
	srv.RegisterModule(api.NewLEDsModule(ledCtrl, hub))
	srv.RegisterModule(api.NewHardwareModule(hwSvc))
	srv.RegisterModule(api.NewDisksModule(diskSvc))

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		<-ctx.Done()
		fanMod.Shutdown()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	log.Printf("Q8528Board %s listening on %s", version, cfg.Addr)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("http server error: %v", err)
	}
	log.Printf("Q8528Board stopped cleanly")
}

func runHealthcheck(addr string) error {
	target := addr
	if strings.HasPrefix(target, ":") {
		target = "127.0.0.1" + target
	} else if strings.HasPrefix(target, "0.0.0.0:") {
		target = strings.Replace(target, "0.0.0.0:", "127.0.0.1:", 1)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://" + target + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

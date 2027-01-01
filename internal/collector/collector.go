package collector

import (
	"context"
	"sync"
	"time"

	"q8528board/internal/logtail"
	"q8528board/internal/platform"
	"q8528board/internal/sse"
)

// Enricher allows future modules (e.g., Phase 2 low-frequency disk temp polling)
// to attach additional telemetry fields onto each sampled snapshot without modifying the core loop.
type Enricher func(ctx context.Context, snap *platform.TelemetrySnapshot)

// LogAppendEvent is broadcast over SSE when host fan_ctrl.sh writes new log lines.
type LogAppendEvent struct {
	Offset     int64                     `json:"offset"`
	Lines      []string                  `json:"lines"`
	HostBackup *logtail.HostBackupStatus `json:"host_backup,omitempty"`
}

// Collector periodically samples hardware telemetry into an in-memory ring buffer
// and broadcasts updates over the unified SSE Hub.
type Collector struct {
	provider      platform.HardwareProvider
	hub           *sse.Hub
	ring          *RingBuffer
	pollInterval  time.Duration
	historyWindow time.Duration
	fanLogPath    string

	mu        sync.RWMutex
	enrichers []Enricher
	logOffset int64
}

// New constructs a Collector sized to hold historyWindow / pollInterval samples.
func New(provider platform.HardwareProvider, hub *sse.Hub, pollInterval, historyWindow time.Duration, fanLogPath string) *Collector {
	capCount := int(historyWindow/pollInterval) + 2
	if capCount < 32 {
		capCount = 32
	}
	initialOffset, _ := logtail.CurrentOffset(fanLogPath)
	return &Collector{
		provider:      provider,
		hub:           hub,
		ring:          NewRingBuffer(capCount),
		pollInterval:  pollInterval,
		historyWindow: historyWindow,
		fanLogPath:    fanLogPath,
		logOffset:     initialOffset,
	}
}

// RegisterEnricher adds an extension hook called on each telemetry tick.
func (c *Collector) RegisterEnricher(fn Enricher) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.enrichers = append(c.enrichers, fn)
}

// SampleOnce performs one immediate sample, updates the ring buffer, and publishes over SSE.
func (c *Collector) SampleOnce(ctx context.Context) (platform.TelemetrySnapshot, error) {
	snap, err := c.provider.ReadTelemetry(ctx)
	if err != nil {
		return platform.TelemetrySnapshot{}, err
	}

	c.mu.RLock()
	enrichers := append([]Enricher(nil), c.enrichers...)
	c.mu.RUnlock()
	for _, fn := range enrichers {
		fn(ctx, &snap)
	}

	c.ring.Push(snap)
	if c.hub != nil {
		c.hub.Broadcast("telemetry", snap)
	}
	return snap, nil
}

// Run loops until ctx is cancelled, sampling telemetry and watching fan log appends.
func (c *Collector) Run(ctx context.Context) {
	_, _ = c.SampleOnce(ctx)

	ticker := time.NewTicker(c.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = c.SampleOnce(ctx)
			c.checkFanLog()
		}
	}
}

func (c *Collector) checkFanLog() {
	if c.fanLogPath == "" || c.hub == nil {
		return
	}
	c.mu.Lock()
	prev := c.logOffset
	c.mu.Unlock()

	res, err := logtail.ReadAfterOffset(c.fanLogPath, prev, 100)
	if err != nil || !res.Available {
		return
	}

	c.mu.Lock()
	c.logOffset = res.Offset
	c.mu.Unlock()

	if len(res.Lines) > 0 {
		c.hub.Broadcast("fan_log_append", LogAppendEvent{
			Offset:     res.Offset,
			Lines:      res.Lines,
			HostBackup: logtail.ParseHostBackupStatusOptional(res.Lines),
		})
	}
}

// Latest returns the most recent snapshot, falling back to an on-demand read if empty.
func (c *Collector) Latest(ctx context.Context) (platform.TelemetrySnapshot, error) {
	if snap, ok := c.ring.Latest(); ok {
		return snap, nil
	}
	return c.SampleOnce(ctx)
}

// History returns buffered snapshots within the requested window.
func (c *Collector) History(window time.Duration) []platform.TelemetrySnapshot {
	if window <= 0 || window > c.historyWindow {
		window = c.historyWindow
	}
	return c.ring.History(window)
}

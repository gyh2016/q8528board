package collector

import (
	"sync"
	"time"

	"q8528board/internal/platform"
)

// RingBuffer stores recent telemetry snapshots entirely in RAM with zero disk writes.
type RingBuffer struct {
	mu    sync.RWMutex
	items []platform.TelemetrySnapshot
	head  int
	count int
}

// NewRingBuffer allocates a fixed-capacity ring buffer.
func NewRingBuffer(capacity int) *RingBuffer {
	if capacity < 1 {
		capacity = 1
	}
	return &RingBuffer{
		items: make([]platform.TelemetrySnapshot, capacity),
	}
}

// Push appends a snapshot, overwriting the oldest entry once full.
func (r *RingBuffer) Push(snap platform.TelemetrySnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.items[r.head] = snap
	r.head = (r.head + 1) % len(r.items)
	if r.count < len(r.items) {
		r.count++
	}
}

// Latest returns the most recently pushed snapshot.
func (r *RingBuffer) Latest() (platform.TelemetrySnapshot, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.count == 0 {
		return platform.TelemetrySnapshot{}, false
	}
	idx := (r.head - 1 + len(r.items)) % len(r.items)
	return r.items[idx], true
}

// History returns snapshots in chronological order. If window > 0, only snapshots
// within the last window relative to now are included.
func (r *RingBuffer) History(window time.Duration) []platform.TelemetrySnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.count == 0 {
		return []platform.TelemetrySnapshot{}
	}

	var cutoff int64
	if window > 0 {
		cutoff = time.Now().Add(-window).UnixMilli()
	}

	out := make([]platform.TelemetrySnapshot, 0, r.count)
	start := (r.head - r.count + len(r.items)) % len(r.items)
	for i := 0; i < r.count; i++ {
		item := r.items[(start+i)%len(r.items)]
		if cutoff == 0 || item.TS >= cutoff {
			out = append(out, item)
		}
	}
	return out
}

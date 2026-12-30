package collector

import (
	"context"
	"testing"
	"time"

	"q8528board/internal/platform"
)

type stubProvider struct {
	rpm int
}

func (s *stubProvider) Mode() string { return "stub" }
func (s *stubProvider) ProbeCapabilities(_ context.Context) platform.SensorCapabilities {
	return platform.SensorCapabilities{}
}
func (s *stubProvider) ReadTelemetry(_ context.Context) (platform.TelemetrySnapshot, error) {
	s.rpm += 10
	r := s.rpm
	return platform.TelemetrySnapshot{
		TS:  time.Now().UnixMilli(),
		Fan: platform.FanTelemetry{RPM: &r},
	}, nil
}

func TestRingBufferWrapAndEnricher(t *testing.T) {
	rb := NewRingBuffer(3)
	now := time.Now().UnixMilli()
	for i := 1; i <= 5; i++ {
		v := i * 100
		rb.Push(platform.TelemetrySnapshot{
			TS:  now + int64(i*1000),
			Fan: platform.FanTelemetry{RPM: &v},
		})
	}
	hist := rb.History(0)
	if len(hist) != 3 || *hist[0].Fan.RPM != 300 || *hist[2].Fan.RPM != 500 {
		t.Fatalf("expected wrapped ring [300,400,500], got %+v", hist)
	}

	col := New(&stubProvider{}, nil, time.Second, time.Minute, "")
	hddTemp := 37.5
	col.RegisterEnricher(func(_ context.Context, snap *platform.TelemetrySnapshot) {
		snap.Temperatures.HDDMax = &hddTemp
	})

	snap, err := col.SampleOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Temperatures.HDDMax == nil || *snap.Temperatures.HDDMax != 37.5 {
		t.Fatalf("expected enricher to set hdd_max=37.5, got %v", snap.Temperatures.HDDMax)
	}
}

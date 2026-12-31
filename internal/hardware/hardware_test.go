package hardware

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

type countingReader struct {
	calls atomic.Int32
}

func (c *countingReader) Read() Info {
	c.calls.Add(1)
	return Info{Available: true, EC: FirmwareInfo{FWVersion: "Q095"}}
}

func TestServiceCachesUntilExplicitRefresh(t *testing.T) {
	cr := &countingReader{}
	svc := NewService(cr)

	first := svc.Get()
	if first.Cached || cr.calls.Load() != 1 {
		t.Fatalf("expected 1 uncached read, got cached=%v calls=%d", first.Cached, cr.calls.Load())
	}

	second := svc.Get()
	if !second.Cached || cr.calls.Load() != 1 {
		t.Fatalf("expected cached hit without hitting EC again, got cached=%v calls=%d", second.Cached, cr.calls.Load())
	}

	refreshed := svc.Refresh()
	if refreshed.Cached || cr.calls.Load() != 2 {
		t.Fatalf("expected refresh to re-read once, got cached=%v calls=%d", refreshed.Cached, cr.calls.Load())
	}
}

func TestSysfsReaderDynamicVPDAndECDiscovery(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "devices/platform/qnap8528")
	if err := os.MkdirAll(filepath.Join(base, "ec"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "vpd"), 0o755); err != nil {
		t.Fatal(err)
	}

	_ = os.WriteFile(filepath.Join(base, "ec/fw_version"), []byte("Q095AR12\n"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "ec/cpld_version"), []byte("0x02\n"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "vpd/mainboard_model"), []byte("SAQ94\x00\n"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "vpd/backplane_model"), []byte("SBR00\n"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "vpd/enclosure_serial"), []byte("ENC123\n"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "vpd/custom_vpd"), []byte("EXTRA\n"), 0o644)

	info := NewSysfsReader(root).Read()
	if !info.Available {
		t.Fatal("expected available=true")
	}
	if info.EC.FWVersion != "Q095AR12" || info.EC.CPLDVersion != "0x02" {
		t.Fatalf("unexpected EC info: %+v", info.EC)
	}
	if len(info.Mainboard) != 1 || info.Mainboard[0].Value != "SAQ94" {
		t.Fatalf("unexpected mainboard VPD: %+v", info.Mainboard)
	}
	if len(info.Backplane) != 1 || info.Backplane[0].Value != "SBR00" {
		t.Fatalf("unexpected backplane VPD: %+v", info.Backplane)
	}
	if len(info.Enclosure) != 1 || info.Enclosure[0].Value != "ENC123" {
		t.Fatalf("unexpected enclosure VPD: %+v", info.Enclosure)
	}
	if len(info.Other) != 1 || info.Other[0].Key != "custom_vpd" {
		t.Fatalf("expected dynamically discovered unknown VPD key, got: %+v", info.Other)
	}
}

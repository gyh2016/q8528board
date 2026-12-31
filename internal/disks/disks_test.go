package disks

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"q8528board/internal/platform"
)

func TestSysfsHwmonAndStateFileAndEnricher(t *testing.T) {
	root := t.TempDir()

	// Create mock nvme hwmon node
	nvmeDir := filepath.Join(root, "class/hwmon/hwmon3")
	_ = os.MkdirAll(filepath.Join(nvmeDir, "device/nvme0n1"), 0o755)
	_ = os.WriteFile(filepath.Join(nvmeDir, "name"), []byte("nvme\n"), 0o644)
	_ = os.WriteFile(filepath.Join(nvmeDir, "temp1_input"), []byte("45000\n"), 0o644)
	_ = os.WriteFile(filepath.Join(nvmeDir, "device/model"), []byte("Samsung 980 PRO\n"), 0o644)

	// Create mock drivetemp hwmon node
	hddDir := filepath.Join(root, "class/hwmon/hwmon4")
	_ = os.MkdirAll(filepath.Join(hddDir, "device/block/sata1"), 0o755)
	_ = os.WriteFile(filepath.Join(hddDir, "name"), []byte("drivetemp\n"), 0o644)
	_ = os.WriteFile(filepath.Join(hddDir, "temp1_input"), []byte("36500\n"), 0o644)
	_ = os.WriteFile(filepath.Join(hddDir, "device/model"), []byte("WD Red 8TB\n"), 0o644)

	// Optional host state file with a second HDD and a sleeping HDD
	stateFile := filepath.Join(t.TempDir(), "disks.txt")
	_ = os.WriteFile(stateFile, []byte("sata2=38.0\nsata3=standby\n"), 0o644)

	svc := NewService(Options{
		SysRoot:      root,
		StateFile:    stateFile,
		PollInterval: 60 * time.Second,
	}, nil)

	snap := svc.SampleOnce(context.Background())
	if !snap.Available || len(snap.Items) != 4 {
		t.Fatalf("expected 4 disk entries, got: %+v", snap)
	}
	if snap.NVMeMax == nil || *snap.NVMeMax != 45.0 {
		t.Fatalf("expected nvme_max=45.0, got %v", snap.NVMeMax)
	}
	if snap.HDDMax == nil || *snap.HDDMax != 38.0 {
		t.Fatalf("expected hdd_max=38.0, got %v", snap.HDDMax)
	}

	// Verify Collector enricher populates TelemetrySnapshot
	var tele platform.TelemetrySnapshot
	svc.EnrichTelemetry(context.Background(), &tele)
	if tele.Temperatures.HDDMax == nil || *tele.Temperatures.HDDMax != 38.0 || tele.Temperatures.NVMeMax == nil || *tele.Temperatures.NVMeMax != 45.0 {
		t.Fatalf("enricher did not populate disk temps: %+v", tele.Temperatures)
	}
}

func TestParseSmartctlOutput(t *testing.T) {
	sataOut := `Device Model:     WDC WD80EFZZ-68BTXN0
ID# ATTRIBUTE_NAME          FLAG     VALUE WORST THRESH TYPE      UPDATED  WHEN_FAILED RAW_VALUE
194 Temperature_Celsius     0x0002   162   162   000    Old_age   Always       -       37 (Min/Max 21/45)
`
	if temp, ok := parseSmartctlTemp(sataOut, false); !ok || temp != 37.0 {
		t.Fatalf("expected SATA temp 37.0, got %v ok=%v", temp, ok)
	}

	nvmeOut := `Model Number:                       Samsung SSD 980 PRO 1TB
Temperature:                        48 Celsius
`
	if temp, ok := parseSmartctlTemp(nvmeOut, true); !ok || temp != 48.0 {
		t.Fatalf("expected NVMe temp 48.0, got %v ok=%v", temp, ok)
	}
}

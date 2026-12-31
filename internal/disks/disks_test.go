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
	// Text fallback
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

	// JSON SATA with packed raw value
	sataJSON := `{
		"model_name": "WDC WD80EFZZ-68BTXN0",
		"temperature": {"current": 39},
		"ata_smart_attributes": {"table": [{"id": 194, "raw": {"value": 184683593767, "string": "39 (Min/Max 21/45)"}}]}
	}`
	res := parseSmartctlResult(sataJSON, false)
	if res.Standby || res.TempC == nil || *res.TempC != 39.0 || res.Model != "WDC WD80EFZZ-68BTXN0" {
		t.Fatalf("unexpected SATA JSON result: %+v", res)
	}

	// JSON NVMe
	nvmeJSON := `{
		"model_name": "Samsung SSD 980 PRO 1TB",
		"nvme_smart_health_information_log": {"temperature": 46}
	}`
	resNVMe := parseSmartctlResult(nvmeJSON, true)
	if resNVMe.Standby || resNVMe.TempC == nil || *resNVMe.TempC != 46.0 {
		t.Fatalf("unexpected NVMe JSON result: %+v", resNVMe)
	}

	// JSON STANDBY must be detected as standby with no error
	standbyJSON := `{
		"smartctl": {
			"exit_status": 2,
			"messages": [{"string": "Device is in STANDBY mode, exit(2)", "severity": "information"}]
		}
	}`
	resStandby := parseSmartctlResult(standbyJSON, false)
	if !resStandby.Standby || resStandby.ErrMsg != "" {
		t.Fatalf("expected STANDBY without error, got %+v", resStandby)
	}

	// Permission denied (also exit_status 2!) must NOT be misclassified as standby
	permJSON := `{
		"smartctl": {
			"exit_status": 2,
			"messages": [{"string": "Smartctl open device: /dev/sata1 [SAT] failed: Operation not permitted", "severity": "error"}]
		}
	}`
	resPerm := parseSmartctlResult(permJSON, false)
	if resPerm.Standby || resPerm.TempC != nil || resPerm.ErrMsg == "" {
		t.Fatalf("permission error must not be treated as standby: %+v", resPerm)
	}
}

func TestDiscoverSmartctlDevicesAndSynologyArgs(t *testing.T) {
	sysRoot := t.TempDir()
	// Mark sdq as a removable USB stick (e.g. RR boot drive / front USB) so it is skipped.
	_ = os.MkdirAll(filepath.Join(sysRoot, "block/sdq"), 0o755)
	_ = os.WriteFile(filepath.Join(sysRoot, "block/sdq/removable"), []byte("1\n"), 0o644)
	// Mark sda as a fixed non-USB disk so it is kept.
	_ = os.MkdirAll(filepath.Join(sysRoot, "block/sda"), 0o755)
	_ = os.WriteFile(filepath.Join(sysRoot, "block/sda/removable"), []byte("0\n"), 0o644)

	got := discoverSmartctlDevices([]string{
		"/host/dev/sata1", "/host/dev/sata1p1", "/host/dev/sata2", "/host/dev/sata2p3",
		"/host/dev/sda", "/host/dev/sdq",
		"/host/dev/nvme0", "/host/dev/nvme0n1", "/host/dev/nvme0n1p1", "/host/dev/nvme1",
	}, sysRoot)
	want := []string{"/host/dev/nvme0n1", "/host/dev/nvme1", "/host/dev/sata1", "/host/dev/sata2", "/host/dev/sda"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("index %d: got %q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}

	// Synology /host/dev/sata1 MUST include -d sat
	args := smartctlArgsForDevice("/host/dev/sata1", false)
	hasSat := false
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-d" && args[i+1] == "sat" {
			hasSat = true
		}
	}
	if !hasSat {
		t.Fatalf("expected -d sat for /host/dev/sata1, got %v", args)
	}

	// NVMe MUST include -d nvme and omit -n standby
	nvmeArgs := smartctlArgsForDevice("/host/dev/nvme0n1", false)
	hasNVMe := false
	for i := 0; i < len(nvmeArgs)-1; i++ {
		if nvmeArgs[i] == "-d" && nvmeArgs[i+1] == "nvme" {
			hasNVMe = true
		}
		if nvmeArgs[i] == "-n" {
			t.Fatalf("NVMe should not use -n standby, got %v", nvmeArgs)
		}
	}
	if !hasNVMe {
		t.Fatalf("expected -d nvme for /host/dev/nvme0n1, got %v", nvmeArgs)
	}
}

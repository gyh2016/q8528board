package sysfs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func writeSysFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSysfsDynamicHwmonDiscoveryAndFiltering(t *testing.T) {
	root := t.TempDir()

	// Intentionally drift indices: hwmon0=acpitz, hwmon1=qnap8528, hwmon2=coretemp
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/name"), "acpitz")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp1_input"), "27800")

	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/name"), "qnap8528")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/fan1_input"), "1240")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/pwm1"), "96")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/pwm1_enable"), "1")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/fan1_fault"), "0")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/temp1_input"), "42000")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/temp6_input"), "36000")
	// Placeholder unconnected nodes that must NOT interfere
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/temp11_input"), "2000")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/temp12_input"), "2000")

	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon2/name"), "coretemp")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon2/temp1_input"), "65000")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon2/temp2_input"), "62000")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon2/temp3_input"), "65000")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon2/temp4_input"), "64000")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon2/temp5_input"), "61000")

	writeSysFile(t, filepath.Join(root, "devices/system/cpu/cpu0/thermal_throttle/package_throttle_count"), "3")

	p := NewProvider(root, t.TempDir())
	caps := p.ProbeCapabilities(context.Background())
	if !caps.CoretempDetected || !caps.Qnap8528HwmonDetected || !caps.FanFaultSupported || !caps.PWMEnableSupported || !caps.ThrottleCountSupported {
		t.Fatalf("unexpected caps: %+v", caps)
	}

	snap, err := p.ReadTelemetry(context.Background())
	if err != nil {
		t.Fatalf("ReadTelemetry failed: %v", err)
	}
	if snap.Temperatures.CPUPkg == nil || *snap.Temperatures.CPUPkg != 65.0 {
		t.Fatalf("expected cpu_pkg=65.0, got %v", snap.Temperatures.CPUPkg)
	}
	if snap.Temperatures.CPUMax == nil || *snap.Temperatures.CPUMax != 65.0 || len(snap.Temperatures.CPUCores) != 4 {
		t.Fatalf("unexpected cores/max: cores=%v max=%v", snap.Temperatures.CPUCores, snap.Temperatures.CPUMax)
	}
	if snap.Temperatures.Sys == nil || *snap.Temperatures.Sys != 42.0 {
		t.Fatalf("expected sys=42.0, got %v", snap.Temperatures.Sys)
	}
	if snap.Temperatures.Case == nil || *snap.Temperatures.Case != 36.0 {
		t.Fatalf("expected case=36.0, got %v", snap.Temperatures.Case)
	}
	if snap.Fan.RPM == nil || *snap.Fan.RPM != 1240 {
		t.Fatalf("expected rpm=1240, got %v", snap.Fan.RPM)
	}
	if snap.Fan.PWM == nil || *snap.Fan.PWM != 96 || snap.Fan.ControlMode != "host_script" {
		t.Fatalf("unexpected fan pwm/control: %+v", snap.Fan)
	}
	if snap.Fan.Fault == nil || *snap.Fan.Fault {
		t.Fatalf("expected fan fault=false, got %v", snap.Fan.Fault)
	}
	if snap.CPU.PackageThrottleCount == nil || *snap.CPU.PackageThrottleCount != 3 {
		t.Fatalf("expected throttle_count=3, got %v", snap.CPU.PackageThrottleCount)
	}
	if caps.CPUSensorDriver != "coretemp" || caps.CPUCoreCount != 4 || caps.FanCount != 1 || caps.ECTempCount != 2 {
		t.Fatalf("unexpected extended caps: %+v", caps)
	}
	if len(snap.Fans) != 1 || len(snap.Temperatures.ECTemps) != 2 {
		t.Fatalf("expected 1 fan and 2 valid EC temps (ignoring temp11/12), got fans=%+v ec=%+v", snap.Fans, snap.Temperatures.ECTemps)
	}
}

func TestSysfsAMDK10TempMultiFanAndDynamicECTemps(t *testing.T) {
	root := t.TempDir()

	// AMD Ryzen V1500B / TS-673A / TS-873A style layout
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/name"), "k10temp")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp1_label"), "Tctl")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp1_input"), "58500")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp2_label"), "Tdie")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp2_input"), "55000")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp3_label"), "Tccd1")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp3_input"), "56200")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp4_label"), "Tccd2")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp4_input"), "54000")

	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/name"), "qnap8528")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/fan1_input"), "1100")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/fan1_fault"), "0")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/pwm1"), "110")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/pwm1_enable"), "1")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/fan2_input"), "0")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/fan2_fault"), "1")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/pwm2"), "128")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/pwm2_enable"), "1")
	// Non-TS-466C EC temp channels (temp1 + temp2 + temp7, plus 2C stub temp11)
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/temp1_input"), "39000")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/temp2_input"), "34000")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/temp7_input"), "31500")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon1/temp11_input"), "2000")

	p := NewProvider(root, t.TempDir())
	caps := p.ProbeCapabilities(context.Background())
	if !caps.CoretempDetected || caps.CPUSensorDriver != "k10temp" || caps.CPUCoreCount != 2 || caps.FanCount != 2 || caps.ECTempCount != 3 {
		t.Fatalf("unexpected AMD multi-fan caps: %+v", caps)
	}

	snap, err := p.ReadTelemetry(context.Background())
	if err != nil {
		t.Fatalf("ReadTelemetry failed: %v", err)
	}
	if snap.Temperatures.CPUPkg == nil || *snap.Temperatures.CPUPkg != 55.0 {
		t.Fatalf("expected Tdie=55.0 for k10temp pkg, got %v", snap.Temperatures.CPUPkg)
	}
	if snap.Temperatures.CPUMax == nil || *snap.Temperatures.CPUMax != 56.2 || len(snap.Temperatures.CPUCores) != 2 {
		t.Fatalf("unexpected k10temp Tccd cores: %v max=%v", snap.Temperatures.CPUCores, snap.Temperatures.CPUMax)
	}
	if snap.Temperatures.Sys == nil || *snap.Temperatures.Sys != 39.0 || snap.Temperatures.Case == nil || *snap.Temperatures.Case != 34.0 {
		t.Fatalf("expected fallback case=34.0 from temp2, got sys=%v case=%v", snap.Temperatures.Sys, snap.Temperatures.Case)
	}
	if len(snap.Temperatures.ECTemps) != 3 {
		t.Fatalf("expected 3 valid EC temps, got %+v", snap.Temperatures.ECTemps)
	}
	if len(snap.Fans) != 2 || snap.Fans[1].ID != "fan2" || snap.Fans[1].Fault == nil || !*snap.Fans[1].Fault {
		t.Fatalf("expected fan2 fault=true in multi-fan array, got %+v", snap.Fans)
	}
}

func TestSysfsCoretempSixCoreLabeled(t *testing.T) {
	root := t.TempDir()
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/name"), "coretemp")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp1_label"), "Package id 0")
	writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0/temp1_input"), "68000")
	for i := 0; i < 6; i++ {
		idx := i + 2
		writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0", "temp"+string(rune('0'+idx))+"_label"), "Core "+string(rune('0'+i)))
		writeSysFile(t, filepath.Join(root, "class/hwmon/hwmon0", "temp"+string(rune('0'+idx))+"_input"), "62000")
	}
	p := NewProvider(root, t.TempDir())
	snap, err := p.ReadTelemetry(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Temperatures.CPUCores) != 6 {
		t.Fatalf("expected all 6 labeled cores discovered dynamically, got %d (%v)", len(snap.Temperatures.CPUCores), snap.Temperatures.CPUCores)
	}
}

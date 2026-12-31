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
}

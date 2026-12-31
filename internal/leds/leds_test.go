package leds

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupMockSysfsLED(t *testing.T, root, name string, maxB int, withTrigger, withBicolor bool) string {
	t.Helper()
	dir := filepath.Join(root, "qnap8528::"+name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "brightness"), []byte("0\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "max_brightness"), []byte(strings.TrimSpace(string(rune('0'+maxB)))+"\n"), 0o644)
	if maxB == 100 {
		_ = os.WriteFile(filepath.Join(dir, "max_brightness"), []byte("100\n"), 0o644)
	}
	if withTrigger {
		_ = os.WriteFile(filepath.Join(dir, "trigger"), []byte("[none] timer heartbeat syno_led0_ledtrig\n"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "delay_on"), []byte("0\n"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "delay_off"), []byte("0\n"), 0o644)
	}
	if withBicolor {
		_ = os.WriteFile(filepath.Join(dir, "blink_bicolor"), []byte(""), 0o644)
	}
	return dir
}

func TestSysfsLEDsDiscoveryAndHardwareBlinkTimings(t *testing.T) {
	ledsDir := t.TempDir()
	setupMockSysfsLED(t, ledsDir, "panel_brightness", 100, false, false)
	statusDir := setupMockSysfsLED(t, ledsDir, "status", 2, true, true)
	usbDir := setupMockSysfsLED(t, ledsDir, "usb", 1, true, false)
	hddDir := setupMockSysfsLED(t, ledsDir, "hdd1", 2, true, false)
	m2Dir := setupMockSysfsLED(t, ledsDir, "m2ssd1", 2, true, false)

	ctrl := NewSysfsController(ledsDir, t.TempDir())
	snap := ctrl.Snapshot()
	if !snap.Available || !snap.Writable || len(snap.Items) != 5 {
		t.Fatalf("unexpected initial snapshot: %+v", snap)
	}
	if snap.AnySynced {
		t.Fatalf("expected cold-boot unsynced state when all read 0")
	}

	// Panel brightness & night mode remember last non-zero
	snap, err := ctrl.SetPanelBrightness(75)
	if err != nil || snap.PanelBrightness == nil || *snap.PanelBrightness != 75 || snap.NightMode {
		t.Fatalf("SetPanelBrightness(75) failed: %+v err=%v", snap, err)
	}
	// Intermediate drag previews (e.g. dragging 75 -> 4 -> 0) must NOT clobber lastNonZero=75
	snap, err = ctrl.PreviewPanelBrightness(4)
	if err != nil || snap.PanelBrightness == nil || *snap.PanelBrightness != 4 || snap.LastNonZeroBrightness != 75 {
		t.Fatalf("PreviewPanelBrightness(4) clobbered lastNonZero: %+v err=%v", snap, err)
	}
	// Even a subsequent Snapshot() during preview must keep lastNonZero=75
	if polled := ctrl.Snapshot(); polled.LastNonZeroBrightness != 75 {
		t.Fatalf("Snapshot() during preview clobbered lastNonZero: got %d, want 75", polled.LastNonZeroBrightness)
	}
	// Dragging slider to 0 unifies cleanly with NightMode and keeps restore target 75
	snap, err = ctrl.SetPanelBrightness(0)
	if err != nil || !snap.NightMode || *snap.PanelBrightness != 0 || snap.LastNonZeroBrightness != 75 {
		t.Fatalf("SetPanelBrightness(0) after preview failed: %+v err=%v", snap, err)
	}
	snap, err = ctrl.SetNightMode(false)
	if err != nil || snap.NightMode || *snap.PanelBrightness != 75 {
		t.Fatalf("SetNightMode(false) should restore 75, got: %+v err=%v", snap, err)
	}
	snap, err = ctrl.SetNightMode(true)
	if err != nil || !snap.NightMode || *snap.PanelBrightness != 0 || snap.LastNonZeroBrightness != 75 {
		t.Fatalf("SetNightMode(true) failed: %+v err=%v", snap, err)
	}
	snap, err = ctrl.SetNightMode(false)
	if err != nil || snap.NightMode || *snap.PanelBrightness != 75 {
		t.Fatalf("SetNightMode(false) after SetNightMode(true) should restore 75, got: %+v err=%v", snap, err)
	}

	// HDD locate uses brightness=2, trigger=timer, default delay_on/off=110 (EC hardware blink)
	if _, err := ctrl.SetMode("hdd1", "green", 0, 0); err == nil {
		t.Fatalf("TS-466C hdd1 must reject green mode (red error/locate only)")
	}
	if _, err := ctrl.SetMode("hdd1", "locate", 0, 0); err != nil {
		t.Fatalf("hdd1 locate failed: %v", err)
	}
	if b, _ := readFileTrimmed(filepath.Join(hddDir, "brightness")); b != "2" {
		t.Fatalf("expected hdd1 brightness=2, got %q", b)
	}
	if d, _ := readFileTrimmed(filepath.Join(hddDir, "delay_on")); d != "110" {
		t.Fatalf("expected hdd1 delay_on=110, got %q", d)
	}

	// Custom blink speed (500ms) and out-of-range rejection (<50ms)
	if _, err := ctrl.SetMode("hdd1", "locate", 20, 20); err == nil {
		t.Fatalf("expected error for blink delay below 50ms")
	}
	snapCustom, err := ctrl.SetMode("hdd1", "locate", 500, 500)
	if err != nil {
		t.Fatalf("hdd1 custom 500ms locate failed: %v", err)
	}
	if d, _ := readFileTrimmed(filepath.Join(hddDir, "delay_on")); d != "500" {
		t.Fatalf("expected custom delay_on=500, got %q", d)
	}
	for _, it := range snapCustom.Items {
		if it.ID == "hdd1" && (it.DelayOnMs != 500 || it.DefaultBlinkMs != 110) {
			t.Fatalf("unexpected hdd1 delay metadata: %+v", it)
		}
	}

	// M.2 SSD supports green_blink (110ms)
	if _, err := ctrl.SetMode("m2ssd1", "green_blink", 0, 0); err != nil {
		t.Fatalf("m2ssd1 green_blink failed: %v", err)
	}
	if b, _ := readFileTrimmed(filepath.Join(m2Dir, "brightness")); b != "1" {
		t.Fatalf("expected m2ssd1 brightness=1, got %q", b)
	}

	// Status bicolor_blink and green_blink (628ms)
	if _, err := ctrl.SetMode("status", "bicolor_blink", 0, 0); err != nil {
		t.Fatalf("status bicolor_blink failed: %v", err)
	}
	if bc, _ := readFileTrimmed(filepath.Join(statusDir, "blink_bicolor")); bc != "1" {
		t.Fatalf("expected blink_bicolor=1, got %q", bc)
	}
	if _, err := ctrl.SetMode("status", "green_blink", 0, 0); err != nil {
		t.Fatalf("status green_blink failed: %v", err)
	}
	if d, _ := readFileTrimmed(filepath.Join(statusDir, "delay_on")); d != "628" {
		t.Fatalf("expected status delay_on=628, got %q", d)
	}

	// USB blue_blink (376ms)
	if _, err := ctrl.SetMode("usb", "blue_blink", 0, 0); err != nil {
		t.Fatalf("usb blue_blink failed: %v", err)
	}
	if d, _ := readFileTrimmed(filepath.Join(usbDir, "delay_on")); d != "376" {
		t.Fatalf("expected usb delay_on=376, got %q", d)
	}

	// ResetIndicators clears hdd1/m2ssd1/usb back to 0 + trigger=none
	if _, err := ctrl.ResetIndicators(); err != nil {
		t.Fatalf("ResetIndicators failed: %v", err)
	}
	if b, _ := readFileTrimmed(filepath.Join(hddDir, "brightness")); b != "0" {
		t.Fatalf("expected hdd1 reset to 0, got %q", b)
	}
	if tr, _ := readFileTrimmed(filepath.Join(hddDir, "trigger")); tr != "none" {
		t.Fatalf("expected hdd1 trigger=none, got %q", tr)
	}

	// Simulate container restart after InitDefaults: fresh controller must load
	// status=green (synced) AND recognize usb/m2ssd=off as synced since host LEDs are initialized.
	if _, err := ctrl.InitDefaults(); err != nil {
		t.Fatalf("InitDefaults failed: %v", err)
	}
	restarted := NewSysfsController(ledsDir, t.TempDir())
	reSnap := restarted.Snapshot()
	if !reSnap.AnySynced || reSnap.PanelBrightness == nil || *reSnap.PanelBrightness != 75 {
		t.Fatalf("restarted snapshot lost panel brightness: %+v", reSnap)
	}
	byID := make(map[string]LEDState, len(reSnap.Items))
	for _, it := range reSnap.Items {
		byID[it.ID] = it
	}
	if st := byID["status"]; !st.Synced || st.Mode != "green" {
		t.Fatalf("expected restarted status=green synced, got %+v", st)
	}
	if usb := byID["usb"]; !usb.Synced || usb.Mode != "off" {
		t.Fatalf("expected restarted usb=off synced, got %+v", usb)
	}
	if m2 := byID["m2ssd1"]; !m2.Synced || m2.Mode != "off" {
		t.Fatalf("expected restarted m2ssd1=off synced, got %+v", m2)
	}

	// Software timer off-phase (trigger=timer, brightness=0) must preserve known green_blink mode
	if got := inferMode(KindStatus, 0, "timer", "green_blink"); got != "green_blink" {
		t.Fatalf("expected green_blink during sw-timer off-phase, got %q", got)
	}
}

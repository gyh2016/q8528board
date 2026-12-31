package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"q8528board/internal/collector"
	"q8528board/internal/disks"
	"q8528board/internal/fanconf"
	"q8528board/internal/hardware"
	"q8528board/internal/leds"
	"q8528board/internal/platform/mock"
	"q8528board/internal/sse"
)

func setupTestServer(t *testing.T) (*httptest.Server, *collector.Collector, *sse.Hub) {
	t.Helper()
	dir := t.TempDir()
	confPath := filepath.Join(dir, "fan.conf")
	logPath := filepath.Join(dir, "fan.log")

	mp, err := mock.NewProvider(confPath, logPath)
	if err != nil {
		t.Fatal(err)
	}
	hub := sse.NewHub()
	store := fanconf.NewStore(confPath)
	hwSvc := hardware.NewService(hardware.NewMockReader())
	ledCtrl := leds.NewMockController()
	diskSvc := disks.NewService(disks.Options{Mock: true, PollInterval: 60 * time.Second}, hub)
	diskSvc.SampleOnce(context.Background())

	col := collector.New(mp, hub, time.Second, 5*time.Minute, logPath)
	col.RegisterEnricher(diskSvc.EnrichTelemetry)
	if _, err := col.SampleOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	srv := NewServer(ServerOptions{
		Version:       "test",
		Provider:      mp,
		PollInterval:  time.Second,
		HistoryWindow: 5 * time.Minute,
		FanLogPath:    logPath,
	})
	srv.RegisterModule(NewTelemetryModule(col, hub))
	srv.RegisterModule(NewFanModule(store, logPath, hub))
	srv.RegisterModule(NewLEDsModule(ledCtrl, hub))
	srv.RegisterModule(NewHardwareModule(hwSvc))
	srv.RegisterModule(NewDisksModule(diskSvc))

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, col, hub
}

func TestSystemInfoAndTelemetryEndpoints(t *testing.T) {
	ts, _, _ := setupTestServer(t)

	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz failed: err=%v status=%v", err, resp)
	}
	_ = resp.Body.Close()

	resp, err = http.Get(ts.URL + "/api/v1/system/info")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("system/info failed: %v", err)
	}
	defer resp.Body.Close()

	var info systemInfoResponse
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.App != "Q8528Board" || !info.Modules["fan"].Enabled || !info.Modules["telemetry"].Enabled {
		t.Fatalf("unexpected module info: %+v", info.Modules)
	}
	if !info.Modules["leds"].Enabled || !info.Modules["hardware"].Enabled || !info.Modules["disks"].Enabled {
		t.Fatalf("expected Phase 2 modules enabled: %+v", info.Modules)
	}
	if info.Modules["buttons"].Enabled {
		t.Fatalf("reserved buttons module should remain disabled: %+v", info.Modules)
	}

	respCur, err := http.Get(ts.URL + "/api/v1/telemetry/current")
	if err != nil || respCur.StatusCode != http.StatusOK {
		t.Fatalf("telemetry/current failed: %v", err)
	}
	_ = respCur.Body.Close()

	respHist, err := http.Get(ts.URL + "/api/v1/telemetry/history?window=300")
	if err != nil || respHist.StatusCode != http.StatusOK {
		t.Fatalf("telemetry/history failed: %v", err)
	}
	var histPayload struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.NewDecoder(respHist.Body).Decode(&histPayload); err != nil {
		t.Fatal(err)
	}
	_ = respHist.Body.Close()
	if len(histPayload.Items) == 0 {
		t.Fatalf("expected non-empty telemetry history")
	}
}

func TestFanConfigLifecycleAndValidation(t *testing.T) {
	ts, _, _ := setupTestServer(t)

	resp, err := http.Get(ts.URL + "/api/v1/fan/config")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET fan/config failed: %v", err)
	}
	var got fanConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	// Invalid PUT (PWM < 40) -> 400 VALIDATION_ERROR with field
	bad := putFanConfigRequest{FanConfig: got.FanConfig}
	bad.FixedPWM = 10
	body, _ := json.Marshal(bad)
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/fan/config", bytes.NewReader(body))
	respBad, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", respBad.StatusCode)
	}
	var errEnv errorEnvelope
	_ = json.NewDecoder(respBad.Body).Decode(&errEnv)
	_ = respBad.Body.Close()
	if errEnv.Error.Code != "VALIDATION_ERROR" || errEnv.Error.Field != "fixed_pwm" {
		t.Fatalf("unexpected error envelope: %+v", errEnv)
	}

	// Valid PUT
	good := putFanConfigRequest{
		FanConfig:     got.FanConfig,
		ExpectedMtime: &got.Meta.Mtime,
	}
	good.Mode = fanconf.ModeFixed
	good.FixedPWM = 135
	body, _ = json.Marshal(good)
	req, _ = http.NewRequest(http.MethodPut, ts.URL+"/api/v1/fan/config", bytes.NewReader(body))
	respOK, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", respOK.StatusCode)
	}
	var saveResp putFanConfigResponse
	_ = json.NewDecoder(respOK.Body).Decode(&saveResp)
	_ = respOK.Body.Close()
	if !saveResp.Saved || saveResp.ExpectedReloadSec != got.Interval {
		t.Fatalf("unexpected save response: %+v", saveResp)
	}

	// Check logs endpoint
	respLogs, err := http.Get(ts.URL + "/api/v1/fan/logs?lines=20")
	if err != nil || respLogs.StatusCode != http.StatusOK {
		t.Fatalf("GET fan/logs failed: %v", err)
	}
	_ = respLogs.Body.Close()
}

func TestFanRPMSaveAndTemporaryAcousticTestAPI(t *testing.T) {
	ts, _, _ := setupTestServer(t)

	// Start temporary acoustic test via RPM (1749 RPM -> PWM 160)
	testBody := bytes.NewBufferString(`{"rpm":1749,"duration_sec":20,"label":"CPU 80C 节点"}`)
	respStart, err := http.Post(ts.URL+"/api/v1/fan/test", "application/json", testBody)
	if err != nil || respStart.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/fan/test failed: err=%v resp=%v", err, respStart)
	}
	var st fanconf.TestStatus
	if err := json.NewDecoder(respStart.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	_ = respStart.Body.Close()
	if !st.Active || st.TargetPWM != 160 || st.TargetRPM != 1749 {
		t.Fatalf("unexpected test status: %+v", st)
	}

	// GET /api/v1/fan/config during active test must STILL return original pre-test mode ("auto")
	respCfg, err := http.Get(ts.URL + "/api/v1/fan/config")
	if err != nil || respCfg.StatusCode != http.StatusOK {
		t.Fatalf("GET fan/config during test failed: %v", err)
	}
	var cfgResp fanConfigResponse
	_ = json.NewDecoder(respCfg.Body).Decode(&cfgResp)
	_ = respCfg.Body.Close()
	if cfgResp.Mode != fanconf.ModeAuto || !cfgResp.Test.Active || cfgResp.Calibration.MinRPM != 900 || cfgResp.Calibration.MaxRPM != 2500 {
		t.Fatalf("expected original auto mode + active test metadata, got mode=%s test=%+v cal=%+v", cfgResp.Mode, cfgResp.Test, cfgResp.Calibration)
	}

	// Save config using input_unit="rpm" while test is running -> backend converts RPM to PWM & cancels test
	putPayload := `{
		"mode": "auto",
		"interval": 5,
		"disk_interval": 60,
		"down_step": 8,
		"hysteresis": 4,
		"input_unit": "rpm",
		"fixed_rpm": 1464,
		"min_rpm": 900,
		"max_rpm": 2500,
		"curves_rpm": {
			"cpu_pkg": [{"temp": 60, "rpm": 900}, {"temp": 75, "rpm": 1749}, {"temp": 95, "rpm": 2500}],
			"sys": [{"temp": 50, "rpm": 1464}],
			"cpu_max": [], "case": [], "hdd_max": [], "nvme_max": []
		}
	}`
	reqPut, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/fan/config", bytes.NewBufferString(putPayload))
	respPut, err := http.DefaultClient.Do(reqPut)
	if err != nil || respPut.StatusCode != http.StatusOK {
		t.Fatalf("PUT fan/config (rpm) failed: err=%v resp=%v", err, respPut)
	}
	var saveResp putFanConfigResponse
	_ = json.NewDecoder(respPut.Body).Decode(&saveResp)
	_ = respPut.Body.Close()
	if saveResp.AppliedConfig.FixedPWM != 130 || saveResp.AppliedConfig.MinPWM != 76 || saveResp.AppliedConfig.Curves.CPUPkg[1].PWM != 160 {
		t.Fatalf("unexpected backend RPM->PWM conversion: %+v", saveResp.AppliedConfig)
	}

	// Confirm test was automatically cancelled by explicit save
	respTest, _ := http.Get(ts.URL + "/api/v1/fan/test")
	var stAfter fanconf.TestStatus
	_ = json.NewDecoder(respTest.Body).Decode(&stAfter)
	_ = respTest.Body.Close()
	if stAfter.Active {
		t.Fatalf("expected active test to be cancelled after config save")
	}

	// Test DELETE /api/v1/fan/test when idle is a clean no-op
	reqDel, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/fan/test", nil)
	respDel, err := http.DefaultClient.Do(reqDel)
	if err != nil || respDel.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/v1/fan/test failed: %v", err)
	}
	_ = respDel.Body.Close()

	// Regression: saving with pre-test expected_mtime after a test starts and stops
	// must NOT produce a false 409 CONFLICT_MTIME even when Stop() updates mtime.
	respBefore, _ := http.Get(ts.URL + "/api/v1/fan/config")
	var beforeCfg fanConfigResponse
	_ = json.NewDecoder(respBefore.Body).Decode(&beforeCfg)
	_ = respBefore.Body.Close()

	respT2, _ := http.Post(ts.URL+"/api/v1/fan/test", "application/json", bytes.NewBufferString(`{"rpm":1500,"duration_sec":20}`))
	_ = respT2.Body.Close()
	time.Sleep(1100 * time.Millisecond) // ensure second-level mtime advances on restore
	reqStop2, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/fan/test", nil)
	respStop2, _ := http.DefaultClient.Do(reqStop2)
	_ = respStop2.Body.Close()

	saveAfterTest := putFanConfigRequest{
		FanConfig:     beforeCfg.FanConfig,
		ExpectedMtime: &beforeCfg.Meta.Mtime,
	}
	saveAfterTest.Mode = fanconf.ModeFixed
	b2, _ := json.Marshal(saveAfterTest)
	reqSave2, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/fan/config", bytes.NewReader(b2))
	respSave2, err := http.DefaultClient.Do(reqSave2)
	if err != nil || respSave2.StatusCode != http.StatusOK {
		t.Fatalf("expected save after test restore to succeed without false 409, got err=%v status=%v", err, respSave2)
	}
	_ = respSave2.Body.Close()
}

func TestSSEStreamHeadersAndBroadcast(t *testing.T) {
	ts, _, hub := setupTestServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("expected X-Accel-Buffering: no, got %q", resp.Header.Get("X-Accel-Buffering"))
	}

	// Wait until client registers then broadcast an event.
	reader := bufio.NewReader(resp.Body)
	for i := 0; i < 3; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("initial SSE read failed: %v", err)
		}
		if strings.HasPrefix(line, ": connected") {
			break
		}
	}

	hub.Broadcast("telemetry", map[string]int{"rpm": 1240})

	found := false
	for i := 0; i < 6; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("SSE event read failed: %v", err)
		}
		if strings.Contains(line, `"rpm":1240`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("did not receive broadcast telemetry frame over SSE")
	}
}

func TestPhase2HardwareLEDsAndDisksEndpoints(t *testing.T) {
	ts, _, _ := setupTestServer(t)

	// 1. Hardware VPD & EC
	respHW, err := http.Get(ts.URL + "/api/v1/hardware")
	if err != nil || respHW.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/hardware failed: err=%v resp=%v", err, respHW)
	}
	var hwInfo hardware.Info
	_ = json.NewDecoder(respHW.Body).Decode(&hwInfo)
	_ = respHW.Body.Close()
	if !hwInfo.Available || hwInfo.EC.FWVersion == "" || len(hwInfo.Mainboard) == 0 {
		t.Fatalf("unexpected hardware info: %+v", hwInfo)
	}

	// 2. LEDs control + night mode + locate + init defaults
	respLED, err := http.Get(ts.URL + "/api/v1/leds")
	if err != nil || respLED.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/leds failed: err=%v resp=%v", err, respLED)
	}
	var ledSnap leds.Snapshot
	_ = json.NewDecoder(respLED.Body).Decode(&ledSnap)
	_ = respLED.Body.Close()
	if !ledSnap.Available || !ledSnap.Writable || len(ledSnap.Items) != 9 {
		t.Fatalf("expected 9 TS-466C mock LEDs, got: %+v", ledSnap)
	}

	reqPB, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/leds/panel-brightness", bytes.NewBufferString(`{"brightness":65}`))
	respPB, err := http.DefaultClient.Do(reqPB)
	if err != nil || respPB.StatusCode != http.StatusOK {
		t.Fatalf("PUT panel-brightness failed: err=%v resp=%v", err, respPB)
	}
	_ = respPB.Body.Close()

	reqLoc, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/leds/hdd1", bytes.NewBufferString(`{"mode":"locate"}`))
	respLoc, err := http.DefaultClient.Do(reqLoc)
	if err != nil || respLoc.StatusCode != http.StatusOK {
		t.Fatalf("PUT hdd1 locate failed: err=%v resp=%v", err, respLoc)
	}
	_ = respLoc.Body.Close()

	// Invalid mode on hdd1 (green not supported on TS-466C SATA slots) -> 400
	reqBadLED, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/leds/hdd1", bytes.NewBufferString(`{"mode":"green"}`))
	respBadLED, _ := http.DefaultClient.Do(reqBadLED)
	if respBadLED.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for hdd1 green, got %d", respBadLED.StatusCode)
	}
	_ = respBadLED.Body.Close()

	// 3. Disks endpoint
	respDisk, err := http.Get(ts.URL + "/api/v1/disks")
	if err != nil || respDisk.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/disks failed: err=%v resp=%v", err, respDisk)
	}
	var diskSnap disks.Snapshot
	_ = json.NewDecoder(respDisk.Body).Decode(&diskSnap)
	_ = respDisk.Body.Close()
	if !diskSnap.Available || diskSnap.HDDMax == nil || diskSnap.NVMeMax == nil || len(diskSnap.Items) != 6 {
		t.Fatalf("unexpected disks snapshot: %+v", diskSnap)
	}
}

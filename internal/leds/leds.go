package leds

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound = errors.New("led node not found")
	ErrReadOnly = errors.New("led directory is read-only or not mounted writable")
	ErrInvalid  = errors.New("invalid led operation")
)

const (
	KindPanelBrightness = "panel_brightness"
	KindStatus          = "status"
	KindUSB             = "usb"
	KindHDD             = "hdd"
	KindM2SSD           = "m2ssd"
	KindOther           = "other"

	DefaultPanelBrightness = 80
	MinBlinkDelayMs        = 50
	MaxBlinkDelayMs        = 5000
)

// LEDState describes a single dynamically discovered qnap8528 LED node.
type LEDState struct {
	ID             string   `json:"id"`
	NodeName       string   `json:"node_name"`
	Label          string   `json:"label"`
	Kind           string   `json:"kind"`
	Brightness     int      `json:"brightness"`
	MaxBrightness  int      `json:"max_brightness"`
	Trigger        string   `json:"trigger"`
	Mode           string   `json:"mode"`
	SupportedModes []string `json:"supported_modes"`
	HasBicolor     bool     `json:"has_bicolor"`
	HasTimer       bool     `json:"has_timer"`
	DelayOnMs      int      `json:"delay_on_ms"`
	DelayOffMs     int      `json:"delay_off_ms"`
	DefaultBlinkMs int      `json:"default_blink_ms"`
	Synced         bool     `json:"synced"`
}

// Snapshot aggregates all discovered LED states and global panel brightness info.
type Snapshot struct {
	Available             bool       `json:"available"`
	Writable              bool       `json:"writable"`
	AnySynced             bool       `json:"any_synced"`
	PanelBrightness       *int       `json:"panel_brightness"`
	PanelMax              int        `json:"panel_max"`
	LastNonZeroBrightness int        `json:"last_non_zero_brightness"`
	NightMode             bool       `json:"night_mode"`
	Items                 []LEDState `json:"items"`
}

// Controller abstracts live sysfs LED control vs local mock LED control.
type Controller interface {
	Snapshot() Snapshot
	Status() (available bool, writable bool)
	SetPanelBrightness(brightness int) (Snapshot, error)
	PreviewPanelBrightness(brightness int) (Snapshot, error)
	SetNightMode(enabled bool) (Snapshot, error)
	SetMode(id, mode string, delayOnMs, delayOffMs int) (Snapshot, error)
	ResetIndicators() (Snapshot, error)
	InitDefaults() (Snapshot, error)
}

// SysfsController reads and writes /sys/devices/platform/qnap8528/leds safely.
// All multi-step EC LED transitions are serialized behind mu.
type SysfsController struct {
	primaryDir  string // e.g. /host/leds (mounted :rw)
	fallbackDir string // e.g. /host/sys/devices/platform/qnap8528/leds (read-only fallback)

	mu               sync.Mutex
	knownModes       map[string]string
	knownDelayOn     map[string]int
	knownDelayOff    map[string]int
	synced           map[string]bool
	hasTimerSeen     map[string]bool
	lastNonZero      int
	panelSyncedTo    bool
	panelLastWritten int
}

// NewSysfsController creates a live LED controller.
func NewSysfsController(ledsRoot, sysRoot string) *SysfsController {
	return &SysfsController{
		primaryDir:    ledsRoot,
		fallbackDir:   filepath.Join(sysRoot, "devices", "platform", "qnap8528", "leds"),
		knownModes:    make(map[string]string),
		knownDelayOn:  make(map[string]int),
		knownDelayOff: make(map[string]int),
		synced:        make(map[string]bool),
		hasTimerSeen:  make(map[string]bool),
		lastNonZero:   DefaultPanelBrightness,
	}
}

func (c *SysfsController) activeDir() (dir string, writable bool) {
	if dirHasLEDs(c.primaryDir) {
		return c.primaryDir, isDirLEDWritable(c.primaryDir)
	}
	if dirHasLEDs(c.fallbackDir) {
		return c.fallbackDir, isDirLEDWritable(c.fallbackDir)
	}
	return "", false
}

func (c *SysfsController) Status() (bool, bool) {
	dir, writable := c.activeDir()
	return dir != "", writable
}

func (c *SysfsController) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

func (c *SysfsController) snapshotLocked() Snapshot {
	dir, writable := c.activeDir()
	snap := Snapshot{
		Available:             dir != "",
		Writable:              writable,
		PanelMax:              100,
		LastNonZeroBrightness: c.lastNonZero,
		Items:                 []LEDState{},
	}
	if dir == "" {
		return snap
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return snap
	}

	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "qnap8528::") {
			continue
		}
		nodePath := filepath.Join(dir, name)
		id := strings.TrimPrefix(name, "qnap8528::")
		state := c.readNodeLocked(nodePath, name, id)
		if state.Synced {
			snap.AnySynced = true
		}
		if state.Kind == KindPanelBrightness {
			v := state.Brightness
			snap.PanelBrightness = &v
			if state.MaxBrightness > 0 {
				snap.PanelMax = state.MaxBrightness
			}
			// Only learn lastNonZero from sysfs when an external actor changed brightness,
			// so intermediate drag previews never clobber the saved restore brightness.
			if v > 0 && (!c.panelSyncedTo || v != c.panelLastWritten) {
				c.lastNonZero = v
				c.panelLastWritten = v
				c.panelSyncedTo = true
			}
			snap.LastNonZeroBrightness = c.lastNonZero
			snap.NightMode = v == 0 && state.Synced
		}
		snap.Items = append(snap.Items, state)
	}

	sortLEDs(snap.Items)
	markDefaultOffSynced(&snap)
	return snap
}

// markDefaultOffSynced ensures LEDs whose normal steady state is off (0) — USB and M.2 slots —
// show as synced "off" across container restarts once host LEDs have been initialized in this boot.
func markDefaultOffSynced(snap *Snapshot) {
	if !snap.AnySynced {
		return
	}
	for i := range snap.Items {
		it := &snap.Items[i]
		if !it.Synced && (it.Kind == KindUSB || it.Kind == KindM2SSD) {
			it.Synced = true
		}
	}
}

func (c *SysfsController) readNodeLocked(nodePath, nodeName, id string) LEDState {
	kind := classifyID(id)
	brightness := readIntDefault(filepath.Join(nodePath, "brightness"), 0)
	maxB := readIntDefault(filepath.Join(nodePath, "max_brightness"), defaultMaxBrightness(kind))
	triggerRaw, hasTrigger := readFileTrimmed(filepath.Join(nodePath, "trigger"))
	activeTrigger, hasTimer := parseTrigger(triggerRaw)
	if hasTimer {
		c.hasTimerSeen[id] = true
	} else if c.hasTimerSeen[id] {
		hasTimer = true
	}
	hasBicolor := fileExists(filepath.Join(nodePath, "blink_bicolor"))

	synced := c.synced[id] || brightness > 0 || (hasTrigger && activeTrigger != "" && activeTrigger != "none")
	if synced {
		c.synced[id] = true
	}

	mode := inferMode(kind, brightness, activeTrigger, c.knownModes[id])
	defBlink := hwBlinkDelayMs(kind)
	delayOn := c.knownDelayOn[id]
	delayOff := c.knownDelayOff[id]
	if activeTrigger == "timer" {
		if v := readIntDefault(filepath.Join(nodePath, "delay_on"), 0); v > 0 {
			delayOn = v
		}
		if v := readIntDefault(filepath.Join(nodePath, "delay_off"), 0); v > 0 {
			delayOff = v
		}
	}
	if delayOn <= 0 {
		delayOn = defBlink
	}
	if delayOff <= 0 {
		delayOff = defBlink
	}

	return LEDState{
		ID:             id,
		NodeName:       nodeName,
		Label:          labelForID(id, kind),
		Kind:           kind,
		Brightness:     brightness,
		MaxBrightness:  maxB,
		Trigger:        activeTrigger,
		Mode:           mode,
		SupportedModes: supportedModes(kind, hasTimer, hasBicolor),
		HasBicolor:     hasBicolor,
		HasTimer:       hasTimer,
		DelayOnMs:      delayOn,
		DelayOffMs:     delayOff,
		DefaultBlinkMs: defBlink,
		Synced:         synced,
	}
}

func (c *SysfsController) SetPanelBrightness(brightness int) (Snapshot, error) {
	return c.setPanelBrightness(brightness, true)
}

func (c *SysfsController) PreviewPanelBrightness(brightness int) (Snapshot, error) {
	return c.setPanelBrightness(brightness, false)
}

func (c *SysfsController) setPanelBrightness(brightness int, remember bool) (Snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	dir, writable := c.activeDir()
	if dir == "" {
		return Snapshot{}, ErrNotFound
	}
	if !writable {
		return Snapshot{}, ErrReadOnly
	}

	nodePath := filepath.Join(dir, "qnap8528::panel_brightness")
	if !fileExists(filepath.Join(nodePath, "brightness")) {
		return Snapshot{}, ErrNotFound
	}
	maxB := readIntDefault(filepath.Join(nodePath, "max_brightness"), 100)
	if brightness < 0 || brightness > maxB {
		return Snapshot{}, fmt.Errorf("%w: 面板亮度必须在 0~%d 之间", ErrInvalid, maxB)
	}

	if err := writeSysfs(filepath.Join(nodePath, "brightness"), strconv.Itoa(brightness)); err != nil {
		return Snapshot{}, classifyWriteErr(err)
	}
	c.synced["panel_brightness"] = true
	c.panelSyncedTo = true
	c.panelLastWritten = brightness
	if remember && brightness > 0 {
		c.lastNonZero = brightness
	}
	return c.snapshotLocked(), nil
}

func (c *SysfsController) SetNightMode(enabled bool) (Snapshot, error) {
	c.mu.Lock()
	target := 0
	if !enabled {
		target = c.lastNonZero
		if target <= 0 {
			target = DefaultPanelBrightness
		}
	}
	c.mu.Unlock()
	return c.SetPanelBrightness(target)
}

func (c *SysfsController) SetMode(id, mode string, delayOnMs, delayOffMs int) (Snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	dir, writable := c.activeDir()
	if dir == "" {
		return Snapshot{}, ErrNotFound
	}
	if !writable {
		return Snapshot{}, ErrReadOnly
	}

	if id == "" || strings.ContainsAny(id, "/\\.") {
		return Snapshot{}, fmt.Errorf("%w: 无效 LED 标识", ErrInvalid)
	}

	nodeName := "qnap8528::" + id
	nodePath := filepath.Join(dir, nodeName)
	if !fileExists(filepath.Join(nodePath, "brightness")) {
		return Snapshot{}, ErrNotFound
	}

	state := c.readNodeLocked(nodePath, nodeName, id)
	if state.Kind == KindPanelBrightness {
		return Snapshot{}, fmt.Errorf("%w: 请使用 panel-brightness 接口调节面板亮度", ErrInvalid)
	}
	if !contains(state.SupportedModes, mode) {
		return Snapshot{}, fmt.Errorf("%w: %s 不支持模式 %q", ErrInvalid, id, mode)
	}

	onMs, offMs, err := resolveBlinkDelays(state.Kind, mode, delayOnMs, delayOffMs)
	if err != nil {
		return Snapshot{}, err
	}

	if err := applyModeSysfs(nodePath, state.Kind, mode, onMs, offMs); err != nil {
		return Snapshot{}, classifyWriteErr(err)
	}

	c.knownModes[id] = mode
	if isTimerBlinkMode(mode) {
		c.knownDelayOn[id] = onMs
		c.knownDelayOff[id] = offMs
	}
	c.synced[id] = true
	return c.snapshotLocked(), nil
}

func (c *SysfsController) ResetIndicators() (Snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	dir, writable := c.activeDir()
	if dir == "" {
		return Snapshot{}, ErrNotFound
	}
	if !writable {
		return Snapshot{}, ErrReadOnly
	}

	snap := c.snapshotLocked()
	for _, item := range snap.Items {
		if item.Kind == KindHDD || item.Kind == KindM2SSD || item.Kind == KindUSB {
			nodePath := filepath.Join(dir, item.NodeName)
			if err := applyModeSysfs(nodePath, item.Kind, "off", 0, 0); err != nil {
				return Snapshot{}, classifyWriteErr(err)
			}
			c.knownModes[item.ID] = "off"
			c.synced[item.ID] = true
		}
	}
	return c.snapshotLocked(), nil
}

func (c *SysfsController) InitDefaults() (Snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	dir, writable := c.activeDir()
	if dir == "" {
		return Snapshot{}, ErrNotFound
	}
	if !writable {
		return Snapshot{}, ErrReadOnly
	}

	snap := c.snapshotLocked()
	for _, item := range snap.Items {
		nodePath := filepath.Join(dir, item.NodeName)
		switch item.Kind {
		case KindPanelBrightness:
			target := c.lastNonZero
			if target <= 0 {
				target = DefaultPanelBrightness
			}
			if err := writeSysfs(filepath.Join(nodePath, "brightness"), strconv.Itoa(target)); err != nil {
				return Snapshot{}, classifyWriteErr(err)
			}
			c.synced[item.ID] = true
			c.panelSyncedTo = true
			c.panelLastWritten = target
		case KindStatus:
			if err := applyModeSysfs(nodePath, item.Kind, "green", 0, 0); err != nil {
				return Snapshot{}, classifyWriteErr(err)
			}
			c.knownModes[item.ID] = "green"
			c.synced[item.ID] = true
		case KindHDD, KindM2SSD, KindUSB:
			if err := applyModeSysfs(nodePath, item.Kind, "off", 0, 0); err != nil {
				return Snapshot{}, classifyWriteErr(err)
			}
			c.knownModes[item.ID] = "off"
			c.synced[item.ID] = true
		}
	}
	return c.snapshotLocked(), nil
}

func isTimerBlinkMode(mode string) bool {
	return mode == "green_blink" || mode == "red_blink" || mode == "blue_blink" || mode == "locate"
}

func resolveBlinkDelays(kind, mode string, delayOnMs, delayOffMs int) (int, int, error) {
	if !isTimerBlinkMode(mode) {
		return 0, 0, nil
	}
	def := hwBlinkDelayMs(kind)
	if delayOnMs == 0 && delayOffMs == 0 {
		return def, def, nil
	}
	if delayOnMs > 0 && delayOffMs == 0 {
		delayOffMs = delayOnMs
	}
	if delayOffMs > 0 && delayOnMs == 0 {
		delayOnMs = delayOffMs
	}
	if delayOnMs < MinBlinkDelayMs || delayOnMs > MaxBlinkDelayMs || delayOffMs < MinBlinkDelayMs || delayOffMs > MaxBlinkDelayMs {
		return 0, 0, fmt.Errorf("%w: 闪烁间隔必须在 %d~%d ms 之间", ErrInvalid, MinBlinkDelayMs, MaxBlinkDelayMs)
	}
	return delayOnMs, delayOffMs, nil
}

// applyModeSysfs executes the exact qnap8528 driver state-machine sequence:
// 1) trigger=none -> 2) brightness=0 (resets driver is_hw_blink=false!) -> 3) target state.
func applyModeSysfs(nodePath, kind, mode string, delayOnMs, delayOffMs int) error {
	triggerPath := filepath.Join(nodePath, "trigger")
	brightnessPath := filepath.Join(nodePath, "brightness")
	bicolorPath := filepath.Join(nodePath, "blink_bicolor")

	hasTrigger := fileExists(triggerPath)
	if hasTrigger {
		if err := writeSysfs(triggerPath, "none"); err != nil {
			return err
		}
	}
	// Always write 0 first to clear kernel sled->is_hw_blink before applying solid or new blink modes.
	if err := writeSysfs(brightnessPath, "0"); err != nil {
		return err
	}

	switch mode {
	case "off":
		return nil
	case "bicolor_blink":
		return writeSysfs(bicolorPath, "1")
	case "green", "blue":
		return writeSysfs(brightnessPath, "1")
	case "red":
		return writeSysfs(brightnessPath, "2")
	case "green_blink", "blue_blink", "red_blink", "locate":
		targetB := "2"
		if mode == "green_blink" || mode == "blue_blink" {
			targetB = "1"
		}
		if err := writeSysfs(brightnessPath, targetB); err != nil {
			return err
		}
		if err := writeSysfs(triggerPath, "timer"); err != nil {
			return err
		}
		if delayOnMs <= 0 {
			delayOnMs = hwBlinkDelayMs(kind)
		}
		if delayOffMs <= 0 {
			delayOffMs = delayOnMs
		}
		// Linux LED subsystem creates delay_on/delay_off dynamically on trigger=timer.
		if err := writeSysfsWithRetry(filepath.Join(nodePath, "delay_on"), strconv.Itoa(delayOnMs)); err != nil {
			return err
		}
		return writeSysfsWithRetry(filepath.Join(nodePath, "delay_off"), strconv.Itoa(delayOffMs))
	default:
		return fmt.Errorf("%w: unsupported mode %q", ErrInvalid, mode)
	}
}

// hwBlinkDelayMs returns the nominal EC hardware-blink rate accepted by qnap8528.c
// so blinking runs in EC hardware with zero kernel timer / EC bus overhead.
func hwBlinkDelayMs(kind string) int {
	switch kind {
	case KindStatus:
		return 628 // acceptable driver window: 470..790 ms
	case KindUSB:
		return 376 // acceptable driver window: 280..470 ms
	default:
		return 110 // slot LEDs (hdd/m2ssd) acceptable window: 80..140 ms
	}
}

func classifyID(id string) string {
	switch {
	case id == "panel_brightness":
		return KindPanelBrightness
	case id == "status":
		return KindStatus
	case id == "usb":
		return KindUSB
	case strings.HasPrefix(id, "hdd"):
		return KindHDD
	case strings.HasPrefix(id, "m2ssd"):
		return KindM2SSD
	default:
		return KindOther
	}
}

func labelForID(id, kind string) string {
	switch kind {
	case KindPanelBrightness:
		return "前面板总亮度"
	case KindStatus:
		return "系统状态灯"
	case KindUSB:
		return "前置 USB 指示灯"
	case KindHDD:
		return "机械盘位 " + strings.TrimPrefix(id, "hdd")
	case KindM2SSD:
		return "M.2 SSD 槽位 " + strings.TrimPrefix(id, "m2ssd")
	default:
		return id
	}
}

func defaultMaxBrightness(kind string) int {
	switch kind {
	case KindPanelBrightness:
		return 100
	case KindUSB:
		return 1
	default:
		return 2
	}
}

func supportedModes(kind string, hasTimer, hasBicolor bool) []string {
	switch kind {
	case KindPanelBrightness:
		return []string{"brightness"}
	case KindStatus:
		modes := []string{"off", "green"}
		if hasTimer {
			modes = append(modes, "green_blink")
		}
		modes = append(modes, "red")
		if hasTimer {
			modes = append(modes, "red_blink")
		}
		if hasBicolor {
			modes = append(modes, "bicolor_blink")
		}
		return modes
	case KindUSB:
		if hasTimer {
			return []string{"off", "blue", "blue_blink"}
		}
		return []string{"off", "blue"}
	case KindHDD:
		// TS-466C SBR00 backplane: HDD slots expose red error/locate LED only (1 and 2 both light red).
		if hasTimer {
			return []string{"off", "red", "locate"}
		}
		return []string{"off", "red"}
	case KindM2SSD:
		// TS-466C M.2 slots expose both green present/active and red error/locate LEDs.
		if hasTimer {
			return []string{"off", "green", "green_blink", "red", "locate"}
		}
		return []string{"off", "green", "red"}
	default:
		return []string{"off", "on"}
	}
}

func inferMode(kind string, brightness int, activeTrigger, knownMode string) string {
	if kind == KindPanelBrightness {
		return "brightness"
	}
	if knownMode == "bicolor_blink" && activeTrigger == "none" && brightness == 0 {
		return "bicolor_blink"
	}
	if brightness == 0 && activeTrigger != "timer" {
		return "off"
	}
	isTimer := activeTrigger == "timer"
	// Software timer triggers alternate cdev->brightness between 0 and target color;
	// preserve the last known timer mode if sampled during the off half-cycle.
	if isTimer && brightness == 0 && isTimerBlinkMode(knownMode) {
		return knownMode
	}
	switch kind {
	case KindStatus:
		if brightness == 1 {
			if isTimer {
				return "green_blink"
			}
			return "green"
		}
		if isTimer {
			return "red_blink"
		}
		return "red"
	case KindUSB:
		if isTimer {
			return "blue_blink"
		}
		return "blue"
	case KindHDD:
		if isTimer {
			return "locate"
		}
		return "red"
	case KindM2SSD:
		if brightness == 1 {
			if isTimer {
				return "green_blink"
			}
			return "green"
		}
		if isTimer {
			return "locate"
		}
		return "red"
	default:
		if brightness > 0 {
			return "on"
		}
		return "off"
	}
}

func parseTrigger(raw string) (active string, hasTimer bool) {
	fields := strings.Fields(raw)
	for _, f := range fields {
		clean := f
		if strings.HasPrefix(f, "[") && strings.HasSuffix(f, "]") && len(f) >= 2 {
			clean = f[1 : len(f)-1]
			active = clean
		}
		if clean == "timer" {
			hasTimer = true
		}
	}
	if active == "" {
		active = "none"
	}
	return active, hasTimer
}

func sortLEDs(items []LEDState) {
	rank := func(kind string) int {
		switch kind {
		case KindPanelBrightness:
			return 0
		case KindStatus:
			return 1
		case KindUSB:
			return 2
		case KindHDD:
			return 3
		case KindM2SSD:
			return 4
		default:
			return 5
		}
	}
	sort.Slice(items, func(i, j int) bool {
		ri, rj := rank(items[i].Kind), rank(items[j].Kind)
		if ri != rj {
			return ri < rj
		}
		return items[i].ID < items[j].ID
	})
}

func dirHasLEDs(dir string) bool {
	if dir == "" {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "qnap8528::") {
			return true
		}
	}
	return false
}

func isDirLEDWritable(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "qnap8528::") {
			continue
		}
		bPath := filepath.Join(dir, e.Name(), "brightness")
		f, err := os.OpenFile(bPath, os.O_WRONLY, 0)
		if err == nil {
			_ = f.Close()
			return true
		}
	}
	return false
}

func writeSysfs(path, value string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(value + "\n")
	return err
}

func writeSysfsWithRetry(path, value string) error {
	var lastErr error
	for i := 0; i < 4; i++ {
		if err := writeSysfs(path, value); err == nil {
			return nil
		} else {
			lastErr = err
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	return lastErr
}

func classifyWriteErr(err error) error {
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("%w: %v", ErrReadOnly, err)
	}
	var pe *os.PathError
	if errors.As(err, &pe) && pe.Err.Error() == "read-only file system" {
		return fmt.Errorf("%w: %v", ErrReadOnly, err)
	}
	return err
}

func readFileTrimmed(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

func readIntDefault(path string, def int) int {
	s, ok := readFileTrimmed(path)
	if !ok {
		return def
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return v
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func contains(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

// MockController simulates all 9 TS-466C LED nodes for local development.
type MockController struct {
	mu          sync.Mutex
	items       map[string]*LEDState
	lastNonZero int
}

func NewMockController() *MockController {
	mk := func(id, kind string, maxB int, hasBicolor bool) *LEDState {
		defBlink := hwBlinkDelayMs(kind)
		return &LEDState{
			ID:             id,
			NodeName:       "qnap8528::" + id,
			Label:          labelForID(id, kind),
			Kind:           kind,
			Brightness:     0, // Mirrors real cold-boot driver behavior (reads 0 until first write)
			MaxBrightness:  maxB,
			Trigger:        "none",
			Mode:           inferMode(kind, 0, "none", ""),
			SupportedModes: supportedModes(kind, kind != KindPanelBrightness, hasBicolor),
			HasBicolor:     hasBicolor,
			HasTimer:       kind != KindPanelBrightness,
			DelayOnMs:      defBlink,
			DelayOffMs:     defBlink,
			DefaultBlinkMs: defBlink,
			Synced:         false,
		}
	}
	return &MockController{
		lastNonZero: DefaultPanelBrightness,
		items: map[string]*LEDState{
			"panel_brightness": mk("panel_brightness", KindPanelBrightness, 100, false),
			"status":           mk("status", KindStatus, 2, true),
			"usb":              mk("usb", KindUSB, 1, false),
			"hdd1":             mk("hdd1", KindHDD, 2, false),
			"hdd2":             mk("hdd2", KindHDD, 2, false),
			"hdd3":             mk("hdd3", KindHDD, 2, false),
			"hdd4":             mk("hdd4", KindHDD, 2, false),
			"m2ssd1":           mk("m2ssd1", KindM2SSD, 2, false),
			"m2ssd2":           mk("m2ssd2", KindM2SSD, 2, false),
		},
	}
}

func (m *MockController) Status() (bool, bool) {
	return true, true
}

func (m *MockController) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (m *MockController) snapshotLocked() Snapshot {
	snap := Snapshot{
		Available:             true,
		Writable:              true,
		PanelMax:              100,
		LastNonZeroBrightness: m.lastNonZero,
		Items:                 make([]LEDState, 0, len(m.items)),
	}
	for _, st := range m.items {
		cp := *st
		if cp.Synced {
			snap.AnySynced = true
		}
		if cp.Kind == KindPanelBrightness {
			v := cp.Brightness
			snap.PanelBrightness = &v
			snap.NightMode = v == 0 && cp.Synced
		}
		snap.Items = append(snap.Items, cp)
	}
	sortLEDs(snap.Items)
	markDefaultOffSynced(&snap)
	return snap
}

func (m *MockController) SetPanelBrightness(brightness int) (Snapshot, error) {
	return m.setPanelBrightness(brightness, true)
}

func (m *MockController) PreviewPanelBrightness(brightness int) (Snapshot, error) {
	return m.setPanelBrightness(brightness, false)
}

func (m *MockController) setPanelBrightness(brightness int, remember bool) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if brightness < 0 || brightness > 100 {
		return Snapshot{}, fmt.Errorf("%w: 面板亮度必须在 0~100 之间", ErrInvalid)
	}
	pb := m.items["panel_brightness"]
	pb.Brightness = brightness
	pb.Synced = true
	if remember && brightness > 0 {
		m.lastNonZero = brightness
	}
	return m.snapshotLocked(), nil
}

func (m *MockController) SetNightMode(enabled bool) (Snapshot, error) {
	m.mu.Lock()
	target := 0
	if !enabled {
		target = m.lastNonZero
		if target <= 0 {
			target = DefaultPanelBrightness
		}
	}
	m.mu.Unlock()
	return m.SetPanelBrightness(target)
}

func (m *MockController) SetMode(id, mode string, delayOnMs, delayOffMs int) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.items[id]
	if !ok {
		return Snapshot{}, ErrNotFound
	}
	if !contains(st.SupportedModes, mode) {
		return Snapshot{}, fmt.Errorf("%w: %s 不支持模式 %q", ErrInvalid, id, mode)
	}
	onMs, offMs, err := resolveBlinkDelays(st.Kind, mode, delayOnMs, delayOffMs)
	if err != nil {
		return Snapshot{}, err
	}
	m.applyMockModeLocked(st, mode, onMs, offMs)
	return m.snapshotLocked(), nil
}

func (m *MockController) applyMockModeLocked(st *LEDState, mode string, onMs, offMs int) {
	st.Mode = mode
	st.Synced = true
	switch mode {
	case "off":
		st.Brightness = 0
		st.Trigger = "none"
	case "bicolor_blink":
		st.Brightness = 0
		st.Trigger = "none"
	case "green", "blue":
		st.Brightness = 1
		st.Trigger = "none"
	case "red":
		st.Brightness = 2
		st.Trigger = "none"
	case "green_blink", "blue_blink":
		st.Brightness = 1
		st.Trigger = "timer"
		if onMs > 0 {
			st.DelayOnMs = onMs
		}
		if offMs > 0 {
			st.DelayOffMs = offMs
		}
	case "red_blink", "locate":
		st.Brightness = 2
		st.Trigger = "timer"
		if onMs > 0 {
			st.DelayOnMs = onMs
		}
		if offMs > 0 {
			st.DelayOffMs = offMs
		}
	}
}

func (m *MockController) ResetIndicators() (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, st := range m.items {
		if st.Kind == KindHDD || st.Kind == KindM2SSD || st.Kind == KindUSB {
			m.applyMockModeLocked(st, "off", 0, 0)
		}
	}
	return m.snapshotLocked(), nil
}

func (m *MockController) InitDefaults() (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pb := m.items["panel_brightness"]
	pb.Brightness = m.lastNonZero
	pb.Synced = true
	m.applyMockModeLocked(m.items["status"], "green", 0, 0)
	for _, st := range m.items {
		if st.Kind == KindHDD || st.Kind == KindM2SSD || st.Kind == KindUSB {
			m.applyMockModeLocked(st, "off", 0, 0)
		}
	}
	return m.snapshotLocked(), nil
}

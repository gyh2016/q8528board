package hardware

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// VPDField represents a single dynamically discovered VPD attribute.
type VPDField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// FirmwareInfo holds read-only EC and CPLD version strings.
type FirmwareInfo struct {
	FWVersion   string `json:"fw_version"`
	CPLDVersion string `json:"cpld_version"`
}

// Info aggregates cached EC/CPLD firmware versions and grouped VPD entries.
type Info struct {
	Available bool         `json:"available"`
	EC        FirmwareInfo `json:"ec"`
	Mainboard []VPDField   `json:"mainboard"`
	Backplane []VPDField   `json:"backplane"`
	Enclosure []VPDField   `json:"enclosure"`
	Other     []VPDField   `json:"other,omitempty"`
	LoadedAt  int64        `json:"loaded_at"`
	Cached    bool         `json:"cached"`
}

// Reader abstracts live sysfs reading vs local mock reading.
type Reader interface {
	Read() Info
}

// Service caches VPD/EC info in memory so normal page visits never lock the slow EC VPD bus (~2s).
type Service struct {
	reader Reader

	mu     sync.Mutex
	loaded bool
	cached Info
}

// NewService constructs a cached Hardware Service.
func NewService(reader Reader) *Service {
	return &Service{reader: reader}
}

// Warmup populates the cache once in the background without blocking HTTP startup.
func (s *Service) Warmup() {
	_ = s.Get()
}

// Get returns cached hardware info, reading from sysfs once on first access.
func (s *Service) Get() Info {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.loaded {
		out := s.cached
		out.Cached = true
		return out
	}

	info := s.reader.Read()
	info.Cached = false
	s.cached = info
	s.loaded = true
	return info
}

// DeviceSummary holds concise VPD identity fields exposed on /api/v1/system/info.
type DeviceSummary struct {
	Model          string `json:"model"`
	MainboardModel string `json:"mainboard_model,omitempty"`
	BackplaneModel string `json:"backplane_model,omitempty"`
}

// DeviceSummary extracts model, mainboard model, and backplane model from cached VPD info.
func (s *Service) DeviceSummary() DeviceSummary {
	info := s.Get()
	summary := DeviceSummary{Model: "QNAP"}

	find := func(fields []VPDField, key string) string {
		for _, f := range fields {
			if f.Key == key {
				return strings.TrimSpace(f.Value)
			}
		}
		return ""
	}

	mbModel := find(info.Mainboard, "mainboard_model")
	mbName := find(info.Mainboard, "mainboard_name")
	bpModel := find(info.Backplane, "backplane_model")
	encNick := find(info.Enclosure, "enclosure_nickname")

	summary.MainboardModel = mbModel
	summary.BackplaneModel = bpModel
	switch {
	case encNick != "":
		summary.Model = encNick
	case mbName != "":
		summary.Model = mbName
	case mbModel != "":
		summary.Model = mbModel
	}
	return summary
}

// Refresh forces a serialized re-read from the underlying hardware reader and updates the cache.
func (s *Service) Refresh() Info {
	s.mu.Lock()
	defer s.mu.Unlock()

	info := s.reader.Read()
	info.Cached = false
	s.cached = info
	s.loaded = true
	return info
}

// SysfsReader dynamically enumerates /sys/devices/platform/qnap8528/{ec,vpd}.
type SysfsReader struct {
	sysRoot string
}

// NewSysfsReader creates a read-only sysfs VPD/EC reader rooted at sysRoot (e.g. /host/sys).
func NewSysfsReader(sysRoot string) *SysfsReader {
	return &SysfsReader{sysRoot: sysRoot}
}

var fieldLabels = map[string]string{
	"mainboard_vendor":       "主板供应商",
	"mainboard_manufacturer": "主板制造商",
	"mainboard_model":        "主板型号",
	"mainboard_name":         "主板名称",
	"mainboard_serial":       "主板序列号",
	"mainboard_date":         "主板生产日期",
	"backplane_vendor":       "背板供应商",
	"backplane_manufacturer": "背板制造商",
	"backplane_model":        "背板型号",
	"backplane_name":         "背板名称",
	"backplane_serial":       "背板序列号",
	"backplane_date":         "背板生产日期",
	"enclosure_serial":       "机箱序列号",
	"enclosure_nickname":     "机箱代号",
}

var preferredOrder = map[string]int{
	"mainboard_model":        1,
	"mainboard_name":         2,
	"mainboard_vendor":       3,
	"mainboard_manufacturer": 4,
	"mainboard_serial":       5,
	"mainboard_date":         6,
	"backplane_model":        1,
	"backplane_name":         2,
	"backplane_vendor":       3,
	"backplane_manufacturer": 4,
	"backplane_serial":       5,
	"backplane_date":         6,
	"enclosure_nickname":     1,
	"enclosure_serial":       2,
}

func (r *SysfsReader) Read() Info {
	base := filepath.Join(r.sysRoot, "devices", "platform", "qnap8528")
	ecDir := filepath.Join(base, "ec")
	vpdDir := filepath.Join(base, "vpd")

	info := Info{
		Mainboard: []VPDField{},
		Backplane: []VPDField{},
		Enclosure: []VPDField{},
		LoadedAt:  time.Now().UnixMilli(),
	}

	if v, ok := readClean(filepath.Join(ecDir, "fw_version")); ok {
		info.EC.FWVersion = v
		info.Available = true
	}
	if v, ok := readClean(filepath.Join(ecDir, "cpld_version")); ok {
		info.EC.CPLDVersion = v
		info.Available = true
	}

	entries, err := os.ReadDir(vpdDir)
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			key := entry.Name()
			val, ok := readClean(filepath.Join(vpdDir, key))
			if !ok {
				continue
			}
			info.Available = true
			label := fieldLabels[key]
			if label == "" {
				label = key
			}
			field := VPDField{Key: key, Label: label, Value: val}
			switch {
			case strings.HasPrefix(key, "mainboard_"):
				info.Mainboard = append(info.Mainboard, field)
			case strings.HasPrefix(key, "backplane_"):
				info.Backplane = append(info.Backplane, field)
			case strings.HasPrefix(key, "enclosure_"):
				info.Enclosure = append(info.Enclosure, field)
			default:
				info.Other = append(info.Other, field)
			}
		}
	}

	sortFields(info.Mainboard)
	sortFields(info.Backplane)
	sortFields(info.Enclosure)
	sortFields(info.Other)

	return info
}

func sortFields(fields []VPDField) {
	sort.Slice(fields, func(i, j int) bool {
		oi, oki := preferredOrder[fields[i].Key]
		oj, okj := preferredOrder[fields[j].Key]
		if oki && okj && oi != oj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return fields[i].Key < fields[j].Key
	})
}

func readClean(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	// Strip surrounding whitespace and NUL padding from EC VPD strings.
	s := strings.Trim(string(b), " \t\r\n\x00")
	return s, true
}

// MockReader returns representative generic TS-466C (SAQ94 / SBR00) hardware metadata.
type MockReader struct{}

func NewMockReader() *MockReader {
	return &MockReader{}
}

func (m *MockReader) Read() Info {
	return Info{
		Available: true,
		EC: FirmwareInfo{
			FWVersion:   "Q095AR12",
			CPLDVersion: "0x02",
		},
		Mainboard: []VPDField{
			{Key: "mainboard_model", Label: "主板型号", Value: "SAQ94"},
			{Key: "mainboard_name", Label: "主板名称", Value: "TS-466C"},
			{Key: "mainboard_vendor", Label: "主板供应商", Value: "QNAP"},
			{Key: "mainboard_manufacturer", Label: "主板制造商", Value: "QNAP Systems"},
			{Key: "mainboard_serial", Label: "主板序列号", Value: "MOCK-MB-0001"},
			{Key: "mainboard_date", Label: "主板生产日期", Value: "2023-08-15 00:00:00"},
		},
		Backplane: []VPDField{
			{Key: "backplane_model", Label: "背板型号", Value: "SBR00"},
			{Key: "backplane_name", Label: "背板名称", Value: "4-Bay SATA Backplane"},
			{Key: "backplane_vendor", Label: "背板供应商", Value: "QNAP"},
			{Key: "backplane_manufacturer", Label: "背板制造商", Value: "QNAP Systems"},
			{Key: "backplane_serial", Label: "背板序列号", Value: "MOCK-BP-0001"},
			{Key: "backplane_date", Label: "背板生产日期", Value: "2023-08-10 00:00:00"},
		},
		Enclosure: []VPDField{
			{Key: "enclosure_nickname", Label: "机箱代号", Value: "TS-466C"},
			{Key: "enclosure_serial", Label: "机箱序列号", Value: "MOCK-ENC-0001"},
		},
		LoadedAt: time.Now().UnixMilli(),
	}
}

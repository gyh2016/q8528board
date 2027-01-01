package logtail

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	BackupStatusUnknown          = "unknown"
	BackupStatusSynced           = "synced"
	BackupStatusSkippedIdentical = "skipped_identical"
	BackupStatusWarnDirMissing   = "warn_dir_missing"
	BackupStatusWarnSyncFailed   = "warn_sync_failed"
)

var (
	syncedToRE   = regexp.MustCompile(`Synced fan\.conf to\s+(\S+)`)
	missingDirRE = regexp.MustCompile(`Backup dir\s+(\S+)\s+missing`)
	failedToRE   = regexp.MustCompile(`Failed to sync fan\.conf(?: to\s+(\S+))?`)
)

// HostBackupStatus represents the latest read-only backup sync outcome reported
// by host fan_ctrl.sh in its log file.
type HostBackupStatus struct {
	Status  string `json:"status"` // unknown | synced | skipped_identical | warn_dir_missing | warn_sync_failed
	OK      bool   `json:"ok"`
	Target  string `json:"target,omitempty"`
	Message string `json:"message"`
	Line    string `json:"line,omitempty"`
}

// ParseHostBackupStatus scans log lines from newest to oldest and returns the
// most recent host backup sync result, dynamically extracting the backup target path.
func ParseHostBackupStatus(lines []string) HostBackupStatus {
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		switch {
		case strings.Contains(line, "Synced fan.conf to"):
			target := ""
			if m := syncedToRE.FindStringSubmatch(line); len(m) > 1 {
				target = strings.TrimRight(m[1], ",;.")
			}
			msg := "宿主机已自动同步备份"
			if target != "" {
				msg = fmt.Sprintf("宿主机已自动同步备份至 %s", target)
			}
			return HostBackupStatus{
				Status:  BackupStatusSynced,
				OK:      true,
				Target:  target,
				Message: msg,
				Line:    line,
			}
		case strings.Contains(line, "Backup fan.conf already identical, skipped copy"):
			return HostBackupStatus{
				Status:  BackupStatusSkippedIdentical,
				OK:      true,
				Message: "宿主机备份内容已一致，跳过重复复制",
				Line:    line,
			}
		case strings.Contains(line, "missing, skipped sync"):
			target := ""
			if m := missingDirRE.FindStringSubmatch(line); len(m) > 1 {
				target = strings.TrimRight(m[1], ",;.")
			}
			msg := "宿主机告警：备份目录不存在，已跳过同步"
			if target != "" {
				msg = fmt.Sprintf("宿主机告警：备份目录 %s 不存在，已跳过同步", target)
			}
			return HostBackupStatus{
				Status:  BackupStatusWarnDirMissing,
				OK:      false,
				Target:  target,
				Message: msg,
				Line:    line,
			}
		case strings.Contains(line, "Failed to sync fan.conf"):
			target := ""
			if m := failedToRE.FindStringSubmatch(line); len(m) > 1 {
				target = strings.TrimRight(m[1], ",;.")
			}
			msg := "宿主机告警：同步配置备份失败"
			if target != "" {
				msg = fmt.Sprintf("宿主机告警：同步备份至 %s 失败", target)
			}
			return HostBackupStatus{
				Status:  BackupStatusWarnSyncFailed,
				OK:      false,
				Target:  target,
				Message: msg,
				Line:    line,
			}
		}
	}

	return HostBackupStatus{
		Status:  BackupStatusUnknown,
		OK:      true,
		Message: "",
	}
}

// ParseHostBackupStatusOptional returns a pointer only when a concrete backup log entry is matched.
func ParseHostBackupStatusOptional(lines []string) *HostBackupStatus {
	st := ParseHostBackupStatus(lines)
	if st.Status == BackupStatusUnknown {
		return nil
	}
	return &st
}

// ReadLatestHostBackupStatus reads the tail of logPath (read-only) and extracts
// the latest host backup sync status.
func ReadLatestHostBackupStatus(logPath string) HostBackupStatus {
	res, err := ReadTail(logPath, 200)
	if err != nil || !res.Available {
		return HostBackupStatus{
			Status:  BackupStatusUnknown,
			OK:      true,
			Message: "",
		}
	}
	return ParseHostBackupStatus(res.Lines)
}

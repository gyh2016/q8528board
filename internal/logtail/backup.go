package logtail

import "strings"

const (
	BackupStatusUnknown          = "unknown"
	BackupStatusSynced           = "synced"
	BackupStatusSkippedIdentical = "skipped_identical"
	BackupStatusWarnDirMissing   = "warn_dir_missing"
	BackupStatusWarnSyncFailed   = "warn_sync_failed"
)

// HostBackupStatus represents the latest read-only backup sync outcome reported
// by host fan_ctrl.sh in /tmp/qnap8528_fan.log.
type HostBackupStatus struct {
	Status  string `json:"status"` // unknown | synced | skipped_identical | warn_dir_missing | warn_sync_failed
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Line    string `json:"line,omitempty"`
}

// ParseHostBackupStatus scans log lines from newest to oldest and returns the
// most recent host backup sync result, if any.
func ParseHostBackupStatus(lines []string) HostBackupStatus {
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		switch {
		case strings.Contains(line, "Synced fan.conf to"):
			return HostBackupStatus{
				Status:  BackupStatusSynced,
				OK:      true,
				Message: "宿主机已自动同步备份至 /volume1/Backup/qnap8528/fan.conf",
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
			return HostBackupStatus{
				Status:  BackupStatusWarnDirMissing,
				OK:      false,
				Message: "宿主机告警：备份目录 /volume1/Backup/qnap8528 不存在，已跳过同步",
				Line:    line,
			}
		case strings.Contains(line, "Failed to sync fan.conf"):
			return HostBackupStatus{
				Status:  BackupStatusWarnSyncFailed,
				OK:      false,
				Message: "宿主机告警：同步备份至 /volume1/Backup/qnap8528/fan.conf 失败",
				Line:    line,
			}
		}
	}

	return HostBackupStatus{
		Status:  BackupStatusUnknown,
		OK:      true,
		Message: "由宿主机热加载后自动同步至 /volume1/Backup/qnap8528/fan.conf",
	}
}

// ReadLatestHostBackupStatus reads the tail of logPath (read-only) and extracts
// the latest host backup sync status.
func ReadLatestHostBackupStatus(logPath string) HostBackupStatus {
	res, err := ReadTail(logPath, 200)
	if err != nil || !res.Available {
		return HostBackupStatus{
			Status:  BackupStatusUnknown,
			OK:      true,
			Message: "由宿主机热加载后自动同步至 /volume1/Backup/qnap8528/fan.conf",
		}
	}
	return ParseHostBackupStatus(res.Lines)
}

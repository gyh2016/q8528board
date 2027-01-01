package logtail

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadTailAndIncrementalAfterOffset(t *testing.T) {
	p := filepath.Join(t.TempDir(), "fan.log")
	if err := os.WriteFile(p, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tail, err := ReadTail(p, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !tail.Available || len(tail.Lines) != 2 || tail.Lines[0] != "line2" || tail.Lines[1] != "line3" {
		t.Fatalf("unexpected tail: %+v", tail)
	}

	// Append new line
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("line4\n")
	_ = f.Close()

	inc, err := ReadAfterOffset(p, tail.Offset, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(inc.Lines) != 1 || inc.Lines[0] != "line4" {
		t.Fatalf("unexpected incremental read: %+v", inc)
	}

	// Simulate log rotation/truncation (file smaller than previous offset)
	if err := os.WriteFile(p, []byte("fresh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rotated, err := ReadAfterOffset(p, inc.Offset, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(rotated.Lines) != 1 || rotated.Lines[0] != "fresh" {
		t.Fatalf("expected reset after truncation, got: %+v", rotated)
	}
}

func TestParseHostBackupStatus(t *testing.T) {
	cases := []struct {
		name       string
		lines      []string
		wantStatus string
		wantOK     bool
		wantTarget string
	}{
		{
			name:       "synced custom volume path",
			lines:      []string{"2026-12-31 00:10:00 Loaded fan.conf", "2026-12-31 00:10:00 Synced fan.conf to /volume2/custom/qnap8528/fan.conf"},
			wantStatus: BackupStatusSynced,
			wantOK:     true,
			wantTarget: "/volume2/custom/qnap8528/fan.conf",
		},
		{
			name:       "skipped identical is normal OK",
			lines:      []string{"2026-12-31 00:11:00 Backup fan.conf already identical, skipped copy"},
			wantStatus: BackupStatusSkippedIdentical,
			wantOK:     true,
		},
		{
			name:       "missing backup dir warning extracts custom dir",
			lines:      []string{"2026-12-31 00:12:00 WARN: Backup dir /volume3/bak missing, skipped sync"},
			wantStatus: BackupStatusWarnDirMissing,
			wantOK:     false,
			wantTarget: "/volume3/bak",
		},
		{
			name:       "copy failed warning extracts path",
			lines:      []string{"2026-12-31 00:13:00 WARN: Failed to sync fan.conf to /volume2/bak/fan.conf"},
			wantStatus: BackupStatusWarnSyncFailed,
			wantOK:     false,
			wantTarget: "/volume2/bak/fan.conf",
		},
		{
			name:       "uses newest matching line",
			lines:      []string{"WARN: Failed to sync fan.conf to /volume1/Backup/qnap8528/fan.conf", "Synced fan.conf to /volume1/Backup/qnap8528/fan.conf"},
			wantStatus: BackupStatusSynced,
			wantOK:     true,
			wantTarget: "/volume1/Backup/qnap8528/fan.conf",
		},
		{
			name:       "no matching lines returns empty unknown",
			lines:      []string{"Loaded fan.conf"},
			wantStatus: BackupStatusUnknown,
			wantOK:     true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseHostBackupStatus(tc.lines)
			if got.Status != tc.wantStatus || got.OK != tc.wantOK || got.Target != tc.wantTarget {
				t.Fatalf("got %+v, want status=%s ok=%v target=%q", got, tc.wantStatus, tc.wantOK, tc.wantTarget)
			}
			if tc.wantStatus == BackupStatusUnknown && got.Message != "" {
				t.Fatalf("expected empty message for unknown backup status, got %q", got.Message)
			}
		})
	}
}

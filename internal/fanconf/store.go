package fanconf

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var (
	ErrMtimeConflict = errors.New("fan.conf was modified externally since last read")
	ErrReadOnly      = errors.New("fan.conf is not writable")
	ErrNotFound      = errors.New("fan.conf not found")
)

// SaveResult summarizes a fan.conf write and optional backup sync.
type SaveResult struct {
	Mtime             int64  `json:"mtime"`
	BackupSynced      bool   `json:"backup_synced"`
	BackupError       string `json:"backup_error,omitempty"`
	ExpectedReloadSec int    `json:"expected_reload_sec"`
}

// Store manages safe, inode-preserving reads/writes of fan.conf and its backup.
type Store struct {
	mu         sync.Mutex
	path       string
	backupPath string
}

// NewStore creates a Store for the primary fan.conf and optional backup path.
func NewStore(path, backupPath string) *Store {
	return &Store{
		path:       path,
		backupPath: backupPath,
	}
}

// Path returns the primary fan.conf path.
func (s *Store) Path() string {
	return s.path
}

// BackupPath returns the configured backup path.
func (s *Store) BackupPath() string {
	return s.backupPath
}

// Load reads and parses fan.conf along with file metadata.
func (s *Store) Load() (FanConfig, Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	info, err := os.Stat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FanConfig{}, Meta{}, ErrNotFound
		}
		return FanConfig{}, Meta{}, err
	}

	raw, err := os.ReadFile(s.path)
	if err != nil {
		return FanConfig{}, Meta{}, err
	}

	cfg, err := Parse(raw)
	if err != nil {
		return FanConfig{}, Meta{}, err
	}

	meta := Meta{
		Mtime:    info.ModTime().Unix(),
		Writable: isWritable(s.path),
	}

	if s.backupPath != "" {
		if backupRaw, err := os.ReadFile(s.backupPath); err == nil {
			meta.BackupMounted = true
			meta.BackupInSync = bytes.Equal(bytes.TrimSpace(raw), bytes.TrimSpace(backupRaw))
		} else if !errors.Is(err, os.ErrNotExist) {
			meta.BackupMounted = false
		}
	}

	return cfg, meta, nil
}

// ReadRaw returns the current primary fan.conf raw bytes and mtime.
func (s *Store) ReadRaw() ([]byte, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	info, err := os.Stat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, ErrNotFound
		}
		return nil, 0, err
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return nil, 0, err
	}
	return raw, info.ModTime().Unix(), nil
}

// WriteRawPrimaryOnly performs an in-place overwrite of primary fan.conf ONLY
// (without touching the backup path), used by temporary acoustic speed tests.
func (s *Store) WriteRawPrimaryOnly(data []byte) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := writeInPlace(s.path, data); err != nil {
		if errors.Is(err, os.ErrPermission) || isReadOnlyFS(err) {
			return 0, fmt.Errorf("%w: %v", ErrReadOnly, err)
		}
		return 0, err
	}
	info, err := os.Stat(s.path)
	if err != nil {
		return 0, err
	}
	return info.ModTime().Unix(), nil
}

// Status probes whether the primary and backup fan.conf files are accessible.
func (s *Store) Status() (writable bool, backupMounted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writable = isWritable(s.path)
	if s.backupPath != "" {
		if _, err := os.Stat(s.backupPath); err == nil {
			backupMounted = true
		}
	}
	return writable, backupMounted
}

// Save validates cfg and performs an in-place overwrite (preserving bind-mount inode),
// then mirrors to backupPath if mounted.
func (s *Store) Save(cfg FanConfig, expectedMtime *int64) (SaveResult, error) {
	cfg.Normalize()
	if err := Validate(cfg); err != nil {
		return SaveResult{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var existing []byte
	if info, err := os.Stat(s.path); err == nil {
		if expectedMtime != nil && *expectedMtime > 0 && info.ModTime().Unix() != *expectedMtime {
			return SaveResult{}, ErrMtimeConflict
		}
		existing, _ = os.ReadFile(s.path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return SaveResult{}, err
	}

	rendered := RenderPreservingComments(existing, cfg)

	if err := writeInPlace(s.path, rendered); err != nil {
		if errors.Is(err, os.ErrPermission) || isReadOnlyFS(err) {
			return SaveResult{}, fmt.Errorf("%w: %v", ErrReadOnly, err)
		}
		return SaveResult{}, err
	}

	info, err := os.Stat(s.path)
	if err != nil {
		return SaveResult{}, err
	}

	res := SaveResult{
		Mtime:             info.ModTime().Unix(),
		ExpectedReloadSec: cfg.Interval,
	}

	if s.backupPath != "" {
		if _, statErr := os.Stat(s.backupPath); statErr == nil {
			if err := writeInPlace(s.backupPath, rendered); err != nil {
				res.BackupError = err.Error()
			} else {
				res.BackupSynced = true
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			res.BackupError = statErr.Error()
		}
	}

	return res, nil
}

// writeInPlace overwrites an existing file without renaming so Docker single-file
// bind mounts retain their inode and host mtime watchers keep firing.
func writeInPlace(path string, data []byte) error {
	_, statErr := os.Stat(path)
	if statErr == nil {
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		defer f.Close()

		if _, err := f.Write(data); err != nil {
			return err
		}
		if err := f.Truncate(int64(len(data))); err != nil {
			return err
		}
		return f.Sync()
	}

	if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}

func isWritable(path string) bool {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func isReadOnlyFS(err error) bool {
	if err == nil {
		return false
	}
	// Avoid platform-specific syscall constants while catching EROFS cleanly.
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		msg := pathErr.Err.Error()
		return msg == "read-only file system"
	}
	return false
}

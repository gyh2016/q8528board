package logtail

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
)

const (
	defaultLines = 100
	maxLinesCap  = 1000
	maxReadBytes = 512 * 1024 // 512 KB cap to protect low-memory NAS
)

// Result holds log lines plus the file byte offset for incremental polling.
type Result struct {
	Available bool     `json:"available"`
	Offset    int64    `json:"offset"`
	Lines     []string `json:"lines"`
}

// CurrentOffset returns the current size in bytes of the log file (0 if absent).
func CurrentOffset(path string) (int64, bool) {
	if path == "" {
		return 0, false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return 0, false
	}
	return info.Size(), true
}

// ReadTail returns the last n lines from path (bounded by maxReadBytes).
func ReadTail(path string, n int) (Result, error) {
	if n <= 0 {
		n = defaultLines
	}
	if n > maxLinesCap {
		n = maxLinesCap
	}
	if path == "" {
		return Result{Available: false, Lines: []string{}}, nil
	}

	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Result{Available: false, Lines: []string{}}, nil
		}
		return Result{Available: false, Lines: []string{}}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return Result{Available: false, Lines: []string{}}, err
	}
	size := info.Size()
	start := int64(0)
	if size > maxReadBytes {
		start = size - maxReadBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return Result{}, err
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return Result{}, err
	}

	// If we started mid-line, drop the partial first line.
	if start > 0 {
		if idx := bytes.IndexByte(buf, '\n'); idx >= 0 {
			buf = buf[idx+1:]
		}
	}

	lines := splitLines(buf)
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return Result{
		Available: true,
		Offset:    size,
		Lines:     lines,
	}, nil
}

// ReadAfterOffset reads only lines appended after byte offset.
// If the file was truncated/rotated (size < offset), it automatically resets to 0.
func ReadAfterOffset(path string, offset int64, maxLines int) (Result, error) {
	if maxLines <= 0 {
		maxLines = defaultLines
	}
	if maxLines > maxLinesCap {
		maxLines = maxLinesCap
	}
	if path == "" {
		return Result{Available: false, Lines: []string{}}, nil
	}

	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Result{Available: false, Lines: []string{}}, nil
		}
		return Result{Available: false, Lines: []string{}}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return Result{}, err
	}
	size := info.Size()
	if offset < 0 || offset > size {
		offset = 0
	}
	if size-offset > maxReadBytes {
		offset = size - maxReadBytes
	}
	if offset == size {
		return Result{Available: true, Offset: size, Lines: []string{}}, nil
	}

	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return Result{}, err
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return Result{}, err
	}

	lines := splitLines(buf)
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return Result{
		Available: true,
		Offset:    size,
		Lines:     lines,
	}, nil
}

func splitLines(buf []byte) []string {
	text := strings.ReplaceAll(string(buf), "\r\n", "\n")
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return []string{}
	}
	return strings.Split(text, "\n")
}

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

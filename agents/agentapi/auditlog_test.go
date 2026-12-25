//go:build agentapi

package agentapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditLogRotation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".engine", "audit")
	l, err := openAuditLog(dir, 30, 3)
	if err != nil {
		t.Fatal(err)
	}
	line := func(i int) []byte { return []byte(strings.Repeat(string(rune('a'+i)), 9) + "\n") } // 10 bytes
	for i := range 10 {
		if n, err := l.Write(line(i)); err != nil || n != 10 {
			t.Fatal(n, err)
		}
	}
	// 10 lines of 10 bytes, three per segment: the last three segments
	// hold lines 9; 6-8; 3-5. Lines 0-2 were dropped.
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read("audit.log"); got != string(line(9)) {
		t.Errorf("audit.log %q", got)
	}
	if got := read("audit.1.log"); got != string(line(6))+string(line(7))+string(line(8)) {
		t.Errorf("audit.1.log %q", got)
	}
	if got := read("audit.2.log"); got != string(line(3))+string(line(4))+string(line(5)) {
		t.Errorf("audit.2.log %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "audit.3.log")); err == nil {
		t.Error("kept more than three segments")
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("audit dir mode %v %v", info.Mode(), err)
	}
	if info, err := os.Stat(filepath.Join(dir, "audit.log")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("audit.log mode %v %v", info.Mode(), err)
	}
	// A line longer than a segment gets one alone.
	if _, err := l.Write([]byte(strings.Repeat("x", 40) + "\n")); err != nil {
		t.Fatal(err)
	}
	if got := read("audit.log"); len(got) != 41 {
		t.Errorf("long line segment %d bytes", len(got))
	}
	if err := l.Close(); err != nil || l.Close() != nil {
		t.Fatal(err)
	}
	if _, err := l.Write(line(0)); err == nil {
		t.Fatal("wrote after close")
	}

	// Reopening appends to the current segment and keeps counting its size.
	l, err = openAuditLog(dir, 50, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Write(line(1)); err != nil {
		t.Fatal(err)
	}
	if got := read("audit.log"); len(got) != 10 {
		t.Errorf("one kept segment, after rotation %q", got)
	}
	l.Close()
}

func TestAuditLogOpenErrors(t *testing.T) {
	if _, err := openAuditLog(t.TempDir(), 0, 5); err == nil {
		t.Fatal("zero segment accepted")
	}
	if _, err := openAuditLog(t.TempDir(), 10, 0); err == nil {
		t.Fatal("zero segments accepted")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenAuditLog(filepath.Join(file, "audit")); err == nil {
		t.Fatal("opened under a file")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "audit.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenAuditLog(dir); err == nil {
		t.Fatal("opened a directory as the segment")
	}
	l, err := OpenAuditLog(t.TempDir())
	if err != nil || l.segment != DefaultAuditSegment || l.keep != DefaultAuditKeep {
		t.Fatal(l, err)
	}
	l.Close()
}

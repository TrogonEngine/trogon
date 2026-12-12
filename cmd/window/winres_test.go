package main

import (
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestWindowsBuild: the Windows window binary, linked as a GUI program
// (-H windowsgui, no console), carries the application manifest
// (per-monitor DPI v2, long paths, UTF-8) (§15.11). gogpu applies the
// rectangle Windows suggests on a DPI change itself (WM_DPICHANGED).
func TestWindowsBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("cross-builds cmd/window")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "window.exe")
	build := exec.Command("go", "build", "-ldflags=-H=windowsgui", "-o", exe, ".")
	build.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	f, err := pe.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	oh, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		t.Fatalf("optional header %T, want PE32+", f.OptionalHeader)
	}
	if oh.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI {
		t.Errorf("subsystem %d, want %d (windows GUI)", oh.Subsystem, pe.IMAGE_SUBSYSTEM_WINDOWS_GUI)
	}
	check := exec.Command("go", "run", "../../tools/winmanifest", "-check", exe)
	if out, err := check.CombinedOutput(); err != nil {
		t.Fatalf("manifest check: %v\n%s", err, out)
	}
}

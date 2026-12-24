package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBundle(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "game")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho hello\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	icon := filepath.Join(dir, "game.icns")
	if err := os.WriteFile(icon, []byte("icns"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "dist")
	if err := run([]string{"-bin", bin, "-id", "com.example.game", "-name", "Game & Co", "-icon", icon, "-o", out}); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(out, "Game & Co.app", "Contents")
	fi, err := os.Stat(filepath.Join(app, "MacOS", "game"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode()&0o111 == 0 {
		t.Errorf("executable mode %v", fi.Mode())
	}
	if _, err := os.Stat(filepath.Join(app, "Resources", "game.icns")); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(filepath.Join(app, "PkgInfo")); string(b) != "APPL????" {
		t.Errorf("PkgInfo = %q", b)
	}

	plist, err := os.ReadFile(filepath.Join(app, "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodePlist(plist)
	if err != nil {
		t.Fatalf("Info.plist does not parse: %v\n%s", err, plist)
	}
	want := map[string]any{
		"CFBundleExecutable":         "game",
		"CFBundleIdentifier":         "com.example.game",
		"CFBundleName":               "Game & Co",
		"CFBundlePackageType":        "APPL",
		"CFBundleShortVersionString": "0.1.0",
		"CFBundleVersion":            "1",
		"CFBundleIconFile":           "game.icns",
		"LSMinimumSystemVersion":     "11.0",
		"NSHighResolutionCapable":    true,
		"NSPrincipalClass":           "NSApplication",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if len(got) != len(infoPlist(bundleConfig{Icon: icon})) {
		t.Errorf("Info.plist has %d keys: %v", len(got), got)
	}

	// On macOS, Apple's own parser must accept the file too.
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("plutil", "-lint", filepath.Join(app, "Info.plist")).CombinedOutput(); err != nil {
			t.Errorf("plutil -lint: %v\n%s", err, out)
		}
	}

	// Running again replaces the bundle.
	if err := run([]string{"-bin", bin, "-id", "com.example.game", "-name", "Game & Co", "-o", out}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(app, "Resources", "game.icns")); !os.IsNotExist(err) {
		t.Errorf("old icon survived a rebuild: %v", err)
	}
}

// A bundle that cannot be built leaves the one before it alone.
func TestFailureKeepsBundle(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "game")
	if err := os.WriteFile(bin, []byte("first"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "dist")
	args := []string{"-id", "com.example.game", "-name", "Game", "-o", out}
	if err := run(append(args, "-bin", bin)); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")
	for _, bad := range [][]string{{"-bin", missing}, {"-bin", dir}, {"-bin", bin, "-icon", missing}} {
		if err := run(append(args, bad...)); err == nil {
			t.Errorf("run(%q) succeeded", bad)
		}
		if b, err := os.ReadFile(filepath.Join(out, "Game.app", "Contents", "MacOS", "game")); err != nil || string(b) != "first" {
			t.Fatalf("after run(%q) the old bundle holds %q, %v", bad, b, err)
		}
	}
	if files, err := os.ReadDir(out); err != nil || len(files) != 1 {
		t.Errorf("the output directory holds %v, %v", files, err)
	}
}

func TestBundleRejectsBadInput(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "game")
	os.WriteFile(bin, nil, 0o755)
	for _, args := range [][]string{
		{"-id", "com.example.game"},
		{"-bin", bin, "-id", "game"},
		{"-bin", bin, "-id", "com.example.game", "-min-macos", "eleven"},
		{"-bin", bin, "-id", "com.example.game", "-name", "a/b"},
	} {
		if err := run(append(args, "-o", t.TempDir())); err == nil {
			t.Errorf("run(%q) succeeded", args)
		}
	}
}

func TestDecodePlistIsStrict(t *testing.T) {
	for _, bad := range []string{
		`<plist><dict><key>a</key></dict></plist>`,
		`<plist><dict><string>x</string></dict></plist>`,
		`<plist><dict><key>a</key><integer>1</integer></dict></plist>`,
		`<plist><dict><key>a</key><string>x</string><key>a</key><string>y</string></dict></plist>`,
		`<plist><dict><key>a</key><string>x</dict></plist>`,
	} {
		if _, err := decodePlist([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

package core_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestPathsTable(t *testing.T) {
	env := map[string]string{"XDG_DATA_HOME": "rel", "XDG_CONFIG_HOME": "/cfg", "XDG_STATE_HOME": "/state", "XDG_CACHE_HOME": "./cache", "XDG_RUNTIME_DIR": "relative", "LOCALAPPDATA": `C:\Local`}
	for _, tc := range []struct {
		system, home string
		want         core.UserPaths
	}{
		{"linux", "/me", core.UserPaths{Saves: "/me/.local/share/w/saves", Settings: "/cfg/w", State: "/state/w", Cache: "/me/.cache/w", Lock: "/state/w/w.lock"}},
		{"darwin", "/me", core.UserPaths{Saves: "/me/Library/Application Support/w/Saves", Settings: "/me/Library/Application Support/w/Settings", State: "/me/Library/Logs/w", Cache: "/me/Library/Caches/w", Lock: "/me/Library/Application Support/w/w.lock"}},
		{"windows", `C:\Me`, core.UserPaths{Saves: `C:\Me\Saved Games\w`, Settings: `C:\Local\w\Settings`, State: `C:\Local\w\Logs`, Cache: `C:\Local\w\Cache`, Lock: `C:\Local\w\w.lock`}},
	} {
		got, err := core.ResolvePaths(tc.system, "w", tc.home, func(k string) string { return env[k] })
		if err != nil || got != tc.want {
			t.Fatalf("%s: %+v %v", tc.system, got, err)
		}
	}
	if runtime.GOOS != "linux" {
		return
	}
	root := t.TempDir()
	bad := filepath.Join(root, "file")
	if err := os.WriteFile(bad, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	for _, k := range []string{"XDG_STATE_HOME", "XDG_RUNTIME_DIR", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME"} {
		t.Setenv(k, bad)
	}
	got, err := core.PreparePaths("w", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Lock != filepath.Join(root, ".local/state/w/w.lock") || got.Settings != filepath.Join(root, ".config/w") {
		t.Fatal(got)
	}
	for _, dir := range []string{got.State, got.Settings, got.Cache, got.Saves} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("%s: %v %v", dir, entries, err)
		}
	}
}

func TestAtomicFilePublishFailure(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "exists")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileAtomic(target, []byte("fail")); err == nil {
		t.Fatal("replaced a directory")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || !files[0].IsDir() {
		t.Fatal(files, err)
	}
}

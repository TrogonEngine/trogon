package assets

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/content/mods/manager"
	modruntime "github.com/trogonengine/trogon/content/mods/runtime"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func modEntry(id byte, value string) pak.Entry {
	g := assets.GUID{id}
	return pak.Entry{GUID: g, Data: assets.EncodeBlob(g, []byte(value))}
}

func writeMod(t *testing.T, path string, entries ...pak.Entry) {
	t.Helper()
	var b bytes.Buffer
	if err := pak.Write(&b, entries); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func startModGame(t *testing.T, cfg Config) *Registry {
	t.Helper()
	base := NewMemSource()
	for _, e := range []pak.Entry{modEntry(1, "original"), modEntry(2, "base")} {
		if err := base.Put(e.Data); err != nil {
			t.Fatal(err)
		}
	}
	cfg.Source = base
	p := NewPlugin(cfg)
	app := core.NewApp(p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return p.Registry()
}

func checkMod(t *testing.T, r *Registry, id byte, want string) {
	t.Helper()
	a, err := r.Load(t.Context(), assets.GUID{id})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(a.(*assets.Blob).Data); got != want {
		t.Fatalf("asset %d: got %q, want %q", id, got, want)
	}
}

func TestModPriority(t *testing.T) {
	dir := t.TempDir()
	writeMod(t, filepath.Join(dir, "20.pak"), modEntry(1, "last"))
	writeMod(t, filepath.Join(dir, "10.pak"), modEntry(1, "first"), modEntry(3, "added"))
	writeMod(t, filepath.Join(dir, "30.pak.disabled"), modEntry(1, "ignored"))
	if err := os.WriteFile(filepath.Join(dir, "invalid.pak"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	r := startModGame(t, Config{ModsDir: dir})
	checkMod(t, r, 1, "last")
	checkMod(t, r, 2, "base")
	checkMod(t, r, 3, "added")
	if _, err := r.Load(t.Context(), assets.GUID{4}); !errors.Is(err, assets.ErrNotFound) {
		t.Fatalf("missing asset: %v", err)
	}
	checkMod(t, startModGame(t, Config{ModsDir: dir, DisableMods: true}), 1, "original")
	checkMod(t, startModGame(t, Config{ModsDir: filepath.Join(dir, "absent")}), 1, "original")
}

func TestModsBesideExecutable(t *testing.T) {
	if os.Getenv("TROGON_MOD_TEST_CHILD") == "1" {
		checkMod(t, startModGame(t, Config{}), 1, "mod")
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	mods := filepath.Join(dir, "mods")
	if err := os.Mkdir(mods, 0700); err != nil {
		t.Fatal(err)
	}
	writeMod(t, filepath.Join(mods, "replacement.pak"), modEntry(1, "mod"))
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(dir, "game.exe")
	if err := os.WriteFile(game, data, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), game, "-test.run=^TestModsBesideExecutable$")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "TROGON_MOD_TEST_CHILD=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestModPluginSharesManager(t *testing.T) {
	dir := t.TempDir()
	writeMod(t, filepath.Join(dir, "shared.pak"), modEntry(1, "shared"))
	auto := t.TempDir()
	writeMod(t, filepath.Join(auto, "auto.pak"), modEntry(1, "auto"))
	p := NewPlugin(Config{Source: NewMemSource(), ModsDir: auto})
	standalone := modruntime.NewPlugin(manager.Options{Dir: dir})
	app := core.NewApp(p, standalone)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	checkMod(t, p.Registry(), 1, "shared")
	active := app.MustResource[*manager.Manager]()
	if p.autoMods != nil || len(active.List()) != 1 {
		t.Fatal("expected one manager")
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if app.HasResource[*manager.Manager]() {
		t.Fatal("manager still registered")
	}
	if _, found, err := active.Read(assets.GUID{1}); !found || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("pack left open: %v", err)
	}
}

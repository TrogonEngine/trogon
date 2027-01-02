package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

func TestProjectRoot(t *testing.T) {
	for _, layout := range []struct{ executable, assets string }{
		{"screen-play", "assets"},
		{"Demo.app/Contents/MacOS/screen-play", "Demo.app/Contents/Resources/assets"},
	} {
		t.Run(layout.executable, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, layout.executable)
			assets := filepath.Join(dir, layout.assets)
			if got, err := projectRoot(exe, "", true); err != nil || got != "examples/minimal" {
				t.Fatal(got, err)
			}
			for _, name := range []string{"screens", "locale"} {
				if err := os.CopyFS(filepath.Join(assets, name), os.DirFS("../minimal/"+name)); err != nil {
					t.Fatal(err)
				}
			}
			got, err := projectRoot(exe, "", false)
			if err != nil || got != assets {
				t.Fatal(got, err)
			}
			if err := run(got, newPlayer()); err != nil {
				t.Fatal(err)
			}
			for _, project := range []string{"", assets} {
				if _, err := projectRoot(exe, project, true); err == nil || !strings.Contains(err.Error(), "-project") {
					t.Fatal("expected a request for a writable copy", err)
				}
			}
			for _, edit := range []bool{true, false} {
				if got, err := projectRoot(exe, "../minimal", edit); err != nil || got != "../minimal" {
					t.Fatal(got, err)
				}
			}
		})
	}
}

func TestGameAndStudioActions(t *testing.T) {
	p := newPlayer()
	if err := run("../minimal", p); err != nil {
		t.Fatal(err)
	}
	if p.hp != 80 || p.herbs != 1 {
		t.Fatal(p.hp, p.herbs)
	}
	if fallback, err := play("screens/other.screen"); fallback != nil || err != nil {
		t.Fatal(fallback, err)
	}
	for range 2 {
		session, err := play(hudPath)
		if err != nil || session == nil {
			t.Fatal(err)
		}
		d := session.Data
		hp := d.Values["player.health"].(state.ReadonlySignal[float64])
		if hp.Get() != .5 {
			t.Fatal(hp.Get())
		}
		d.Actions["inventory.use"]()
		if hp.Get() != p.health.Get() {
			t.Fatal("health mismatch", hp.Get())
		}
		item := d.Values["player.items"].(screen.Items)[0]
		count := item["count"].(state.ReadonlySignal[int])
		if count.Get() != p.herbs {
			t.Fatal(count.Get())
		}
		item["use"].(func())()
		d.Actions["inventory.use"]()
		if hp.Get() != 1 || count.Get() != 0 {
			t.Fatal(hp.Get(), count.Get())
		}
	}
}

package workshop

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/mods/manager"
	"github.com/trogonengine/trogon/mods/scripting"
	"github.com/trogonengine/trogon/steam"
)

type fake struct {
	items []steam.Item
	err   error
}

func (f *fake) Items() ([]steam.Item, error) { return f.items, f.err }

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func TestSync(t *testing.T) {
	content, o := t.TempDir(), manager.Options{Dir: filepath.Join(t.TempDir(), "mods"), API: scripting.API{"tick": nil}}
	item := func(id, version, manifest string, at int64) steam.Item {
		write(t, filepath.Join(content, id, "mod.json"), manifest)
		write(t, filepath.Join(content, id, "game.tmod"), "func tick(){}")
		n, err := steam.ParseID(id)
		if err != nil {
			t.Fatal(err)
		}
		return steam.Item{ID: steam.ItemID(n), Installed: true, Folder: filepath.Join(content, id), Updated: time.Unix(at, 0)}
	}
	// installed returns the versions by the ID of the mod.
	installed := func() map[string]string {
		t.Helper()
		m, err := manager.Open(o)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		list := map[string]string{}
		for _, mod := range m.List() {
			list[mod.ID] = mod.Version
		}
		return list
	}
	client := &fake{}
	sync := func(fails bool, want map[string]string) {
		t.Helper()
		if err := Sync(client, o); (err != nil) != fails {
			t.Errorf("Sync: %v", err)
		}
		if got := installed(); !maps.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	write(t, filepath.Join(o.Dir, "mine", "mod.json"), `{"id":"mine","version":"9"}`)

	snow := item("1001", "1", `{"id":"snow","version":"1"}`, 100)
	rain := item("1002", "1", `{"id":"rain","version":"1"}`, 100)
	client.items = []steam.Item{snow, rain, {ID: 1003}}
	sync(false, map[string]string{"mine": "9", "snow": "1", "rain": "1"})

	// A new version of one, and one that is not subscribed any more.
	snow = item("1001", "2", `{"id":"snow","version":"2"}`, 200)
	client.items = []steam.Item{snow}
	sync(false, map[string]string{"mine": "9", "snow": "2"})
	sync(false, map[string]string{"mine": "9", "snow": "2"})

	// A broken version leaves the old one, and does not stop others.
	client.items = []steam.Item{item("1001", "3", `{"id":""}`, 300), rain}
	sync(true, map[string]string{"mine": "9", "snow": "2", "rain": "1"})

	// Without Steam all stay.
	client.err = steam.ErrUnavailable
	sync(true, map[string]string{"mine": "9", "snow": "2", "rain": "1"})
	client.err = nil

	// The game ended in the middle of an installation.
	write(t, filepath.Join(o.Dir, recordName), `{"1001": 0, "1002": 100}`)
	if err := os.Remove(filepath.Join(o.Dir, "1001", "mod.json")); err != nil {
		t.Fatal(err)
	}
	client.items = []steam.Item{item("1001", "4", `{"id":"snow","version":"4"}`, 400), rain}
	sync(false, map[string]string{"mine": "9", "snow": "4", "rain": "1"})

	// Switched off in Steam.
	client.items[1].Off = true
	sync(false, map[string]string{"mine": "9", "snow": "4"})

	// A folder of the player with the same name is not touched.
	write(t, filepath.Join(o.Dir, "1005", "mod.json"), `{"id":"hand-made","version":"1"}`)
	client.items = []steam.Item{item("1005", "1", `{"id":"other","version":"1"}`, 100)}
	sync(true, map[string]string{"mine": "9", "hand-made": "1"})
	client.items = nil
	sync(false, map[string]string{"mine": "9", "hand-made": "1"})

	entries, err := os.ReadDir(o.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"1005", "mine", recordName}; !slices.Equal(names, want) {
		t.Errorf("left %v, want %v", names, want)
	}
}

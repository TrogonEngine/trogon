package workshop

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/network/steam"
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

// player is a player with an empty folder of mods.
type player struct {
	*testing.T
	fake
	content string
	options manager.Options
}

func newPlayer(t *testing.T) *player {
	return &player{T: t, content: t.TempDir(), options: manager.Options{Dir: filepath.Join(t.TempDir(), "mods"), API: scripting.API{"tick": nil}}}
}

// item makes the files of an item, as Steam has downloaded them.
func (p *player) item(id, manifest string, at int64) steam.Item {
	p.Helper()
	write(p.T, filepath.Join(p.content, id, "mod.json"), manifest)
	write(p.T, filepath.Join(p.content, id, "game.tmod"), "func tick(){}")
	n, err := steam.ParseID(id)
	if err != nil {
		p.Fatal(err)
	}
	return steam.Item{ID: steam.ItemID(n), Installed: true, Folder: filepath.Join(p.content, id), Updated: time.Unix(at, 0)}
}

// sync syncs and compares the installed versions by the ID of the mod.
func (p *player) sync(fails bool, want map[string]string) {
	p.Helper()
	if err := Sync(p, p.options); (err != nil) != fails {
		p.Errorf("Sync: %v", err)
	}
	m, err := manager.Open(p.options)
	if err != nil {
		p.Fatal(err)
	}
	defer m.Close()
	got := map[string]string{}
	for _, mod := range m.List() {
		got[mod.ID] = mod.Version
	}
	if !maps.Equal(got, want) {
		p.Errorf("got %v, want %v", got, want)
	}
}

// files compares what is in the folder of the mods.
func (p *player) files(want ...string) {
	p.Helper()
	entries, err := os.ReadDir(p.options.Dir)
	if err != nil {
		p.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, want) {
		p.Errorf("left %v, want %v", names, want)
	}
}

func TestSync(t *testing.T) {
	p := newPlayer(t)
	o, item, sync := p.options, p.item, p.sync
	write(t, filepath.Join(o.Dir, "mine", "mod.json"), `{"id":"mine","version":"9"}`)

	snow := item("1001", `{"id":"snow","version":"1"}`, 100)
	rain := item("1002", `{"id":"rain","version":"1"}`, 100)
	p.items = []steam.Item{snow, rain, {ID: 1003}}
	sync(false, map[string]string{"mine": "9", "snow": "1", "rain": "1"})

	// A new version of one, and one that is not subscribed any more.
	snow = item("1001", `{"id":"snow","version":"2"}`, 200)
	p.items = []steam.Item{snow}
	sync(false, map[string]string{"mine": "9", "snow": "2"})
	sync(false, map[string]string{"mine": "9", "snow": "2"})

	// A broken version leaves the old one, and does not stop others.
	p.items = []steam.Item{item("1001", `{"id":""}`, 300), rain}
	sync(true, map[string]string{"mine": "9", "snow": "2", "rain": "1"})

	// Without Steam all stay.
	p.err = steam.ErrUnavailable
	sync(true, map[string]string{"mine": "9", "snow": "2", "rain": "1"})
	p.err = nil

	// The game ended in the middle of an installation.
	write(t, filepath.Join(o.Dir, recordName), `{"1001": 0, "1002": 100}`)
	if err := os.Remove(filepath.Join(o.Dir, "1001", "mod.json")); err != nil {
		t.Fatal(err)
	}
	p.items = []steam.Item{item("1001", `{"id":"snow","version":"4"}`, 400), rain}
	sync(false, map[string]string{"mine": "9", "snow": "4", "rain": "1"})

	// Switched off in Steam.
	p.items[1].Off = true
	sync(false, map[string]string{"mine": "9", "snow": "4"})

	// A folder of the player with the same name is not touched.
	write(t, filepath.Join(o.Dir, "1005", "mod.json"), `{"id":"hand-made","version":"1"}`)
	p.items = []steam.Item{item("1005", `{"id":"other","version":"1"}`, 100)}
	sync(true, map[string]string{"mine": "9", "hand-made": "1"})
	p.items = nil
	sync(false, map[string]string{"mine": "9", "hand-made": "1"})

	p.files("1005", "mine", recordName)
}

// TestSameMod: the player goes from one item to another that holds the same
// mod.
func TestSameMod(t *testing.T) {
	p := newPlayer(t)
	first, second := p.item("1001", `{"id":"snow","version":"1"}`, 100), p.item("2001", `{"id":"snow","version":"2"}`, 100)
	p.items = []steam.Item{first}
	p.sync(false, map[string]string{"snow": "1"})
	p.items = []steam.Item{second}
	p.sync(false, map[string]string{"snow": "2"})
	second.Off = true
	p.items = []steam.Item{first, second}
	p.sync(false, map[string]string{"snow": "1"})
	p.files("1001", recordName)
}

// TestDisabledByHand: the player has renamed the folder of an item, as the
// guide for mods says.
func TestDisabledByHand(t *testing.T) {
	p := newPlayer(t)
	on, off := filepath.Join(p.options.Dir, "1001"), filepath.Join(p.options.Dir, "1001.disabled")
	rename := func(from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	p.items = []steam.Item{p.item("1001", `{"id":"snow","version":"1"}`, 100)}
	p.sync(false, map[string]string{"snow": "1"})
	rename(on, off)
	p.sync(false, nil)
	p.items = []steam.Item{p.item("1001", `{"id":"snow","version":"2"}`, 200)}
	p.sync(false, nil)
	p.files("1001.disabled", recordName)

	// The update comes once it is on again.
	rename(off, on)
	p.sync(false, map[string]string{"snow": "2"})
	p.files("1001", recordName)

	// It goes with the subscription.
	rename(on, off)
	p.items = nil
	p.sync(false, nil)
	p.files(recordName)
}

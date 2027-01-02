package manager_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/content/mods/gameplay/encounters"
	"github.com/trogonengine/trogon/content/mods/gameplay/loot"
	"github.com/trogonengine/trogon/content/mods/gameplay/quests"
	"github.com/trogonengine/trogon/content/mods/gameplay/rigs"
	"github.com/trogonengine/trogon/content/mods/gameplay/timers"
	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/content/mods/records"
)

// writeItemMods installs so many mods with 20 items each.
func writeItemMods(tb testing.TB, dir string, mods int) {
	tb.Helper()
	for i := range mods {
		id := fmt.Sprintf("mod%03d", i)
		var list []records.Record
		for j := range 20 {
			list = append(list, item(fmt.Sprintf("%s:item%d", id, j)))
		}
		data, err := json.Marshal(map[string]any{"records": list})
		if err != nil {
			tb.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, id), 0o755); err != nil {
			tb.Fatal(err)
		}
		for name, b := range map[string][]byte{"mod.json": fmt.Appendf(nil, `{"id":%q}`, id), "records.json": data} {
			if err := os.WriteFile(filepath.Join(dir, id, name), b, 0o600); err != nil {
				tb.Fatal(err)
			}
		}
	}
}

func item(id string) records.Record {
	return records.Record{ID: id, Kind: "item", Fields: map[string]any{"name": "An item", "value": 3.0, "heal": 2.0}}
}

// largeGame is a game with 2000 items and the engine's validators.
func largeGame(dir string) manager.Options {
	schema := records.Schema{}
	for _, s := range []records.Schema{quests.Schema(), quests.MarketSchema(), quests.ContainerSchema(), loot.Schema(), encounters.Schema(), timers.Schema(), rigs.Schema()} {
		maps.Copy(schema, s)
	}
	maps.Copy(schema["npc"], encounters.Fields())
	var base []records.Record
	for i := range 2000 {
		base = append(base, item(fmt.Sprintf("@game:item%d", i)))
	}
	return manager.Options{Dir: dir, Content: &records.Definition{Schema: schema, Base: base}, ValidateContent: func(c *records.Catalog) error {
		for _, check := range []func(*records.Catalog) error{
			quests.Validate, quests.ValidateMarket, quests.ValidateContainers, encounters.Validate, timers.Validate, rigs.Validate,
		} {
			if err := check(c); err != nil {
				return err
			}
		}
		return nil
	}}
}

// BenchmarkOpen opens many small mods over a large game.
func BenchmarkOpen(b *testing.B) {
	for _, mods := range []int{25, 50, 200} {
		b.Run(fmt.Sprint(mods), func(b *testing.B) {
			o := largeGame(b.TempDir())
			writeItemMods(b, o.Dir, mods)
			b.ReportAllocs()
			for b.Loop() {
				m, err := manager.Open(o)
				if err != nil {
					b.Fatal(err)
				}
				for _, c := range m.List() {
					if c.Problem != "" {
						b.Fatal(c.Problem)
					}
				}
				if err := m.Close(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// A switch or a new order is written without a look at what the mods hold.
func TestChangeDoesNotResolve(t *testing.T) {
	o := largeGame(t.TempDir())
	writeItemMods(t, o.Dir, 3)
	checks, validate := 0, o.ValidateContent
	o.ValidateContent = func(c *records.Catalog) error { checks++; return validate(c) }
	if err := o.SetEnabled("mod001", false); err != nil {
		t.Fatal(err)
	}
	if err := o.SetOrder([]string{"mod002", "mod000"}); err != nil {
		t.Fatal(err)
	}
	if err := o.SetEnabled("nothing", false); err == nil {
		t.Error("switched off a mod that is not there")
	}
	if checks != 0 {
		t.Errorf("the records were checked %d times", checks)
	}
	m, err := manager.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	order := map[string]int{}
	for _, c := range m.List() {
		order[c.ID] = c.Order
	}
	if want := map[string]int{"mod000": 2, "mod001": 0, "mod002": 1}; !maps.Equal(order, want) {
		t.Errorf("the order is %v, want %v", order, want)
	}
}

package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/editor/project"
	"github.com/trogonengine/village/campaign"
	"github.com/trogonengine/worlds/life"
)

func TestCampaignSwitches(t *testing.T) {
	for mask := range 16 {
		t.Run(fmt.Sprintf("%04b", mask), func(t *testing.T) {
			dir := t.TempDir()
			f, err := project.ReadSettings(dir)
			if err != nil {
				t.Fatal(err)
			}
			page := campaign.Page()
			if err = page.Check(); err != nil {
				t.Fatal(err)
			}
			for i, field := range page.Fields {
				if err = page.Set(&f.Values.Modules, field.ID, mask&(1<<i) != 0); err != nil {
					t.Fatal(err)
				}
			}
			if err = f.Save(f.Values); err != nil {
				t.Fatal(err)
			}
			want := life.Options{Routines: mask&1 != 0, Roaming: mask&2 != 0, Errands: mask&4 != 0, PersistentDrops: mask&8 != 0}
			opts, err := resolveOptions(flag.NewFlagSet("", flag.ContinueOnError), dir, "", false, life.Options{})
			if err != nil || opts != want {
				t.Fatalf("settings %+v, want %+v (%v)", opts, want, err)
			}
			g := start(t, opts)
			if mask == 0 && !bytes.Equal(encoded(t, g), encoded(t, start(t, life.Options{}))) {
				t.Fatal("default state changed")
			}
			if mask == 8 {
				before := g.town.Time()
				g.wait()
				for range 120 {
					g.tick(0, 0)
				}
				if _, ok := g.town.Lookup("NIA"); ok || g.town.Time() != before {
					t.Fatal("items started a resident clock")
				}
			}
			path := filepath.Join(dir, "campaign.save")
			if err := g.save(path); err != nil {
				t.Fatal(err)
			}
			again := start(t, opts)
			if err := again.load(path); err != nil || !bytes.Equal(encoded(t, g), encoded(t, again)) {
				t.Fatal("slot changed", err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			opts.PersistentDrops = !opts.PersistentDrops
			other := start(t, opts)
			if other.load(path) == nil || other.save(path) == nil {
				t.Fatal("accepted incompatible slot")
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(data, after) {
				t.Fatal("damaged incompatible slot", err)
			}
		})
	}
}

func TestCampaignOverrides(t *testing.T) {
	dir := t.TempDir()
	file, err := project.ReadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = campaign.Page().Set(&file.Values.Modules, "roam", true); err != nil {
		t.Fatal(err)
	}
	file.Values.Profiles = map[string]project.Profile{"Explorers": file.Values.Snapshot()}
	file.Values.Modules = nil
	if err = file.Save(file.Values); err != nil {
		t.Fatal(err)
	}
	if got, err := campaign.Read(dir, "Explorers"); err != nil || got != (life.Options{Roaming: true}) {
		t.Fatal(got, err)
	}
	if got, err := campaign.Read(dir, ""); err != nil || got != (life.Options{}) {
		t.Fatal(got, err)
	}
	flags := flag.NewFlagSet("", flag.ContinueOnError)
	var opts life.Options
	flags.BoolVar(&opts.Roaming, "roam", false, "")
	if err := flags.Parse([]string{"-roam=false"}); err != nil {
		t.Fatal(err)
	}
	got, err := resolveOptions(flags, dir, "Explorers", true, opts)
	if err != nil || got != (life.Options{Routines: true, Errands: true, PersistentDrops: true}) {
		t.Fatal(got, err)
	}
	if _, err = resolveOptions(flags, dir, "missing", true, opts); err == nil {
		t.Fatal("accepted missing profile")
	}
}

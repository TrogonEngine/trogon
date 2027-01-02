package trail

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/simulation/navigation"
)

func encode(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestForest(t *testing.T) {
	for seed := range uint64(32) {
		r := Request{Width: 25, Height: 15, Seed: seed, Start: nav.Cell{X: 1, Z: 7}, Goal: nav.Cell{X: 23, Z: 7}}
		if seed == 0 {
			r.Width, r.Height = 96, 96
		}
		if seed == 1 {
			r.Start = r.Goal
		}
		for _, density := range []int64{0, 225, 1000} {
			makeMap := Generator(density)
			data := encode(t, r)
			tiles, err := makeMap(Generate, data)
			if err != nil {
				t.Fatal(seed, err)
			}
			again, err := makeMap(Generate, data)
			if err != nil || !bytes.Equal(tiles, again) {
				t.Fatal("unstable forest", seed, err)
			}
			b := Board{r, tiles}
			route, err := Navigator(12)(Route, encode(t, b))
			if err != nil {
				t.Fatal(seed, density, err)
			}
			if _, err = b.CheckRoute(route); err != nil {
				t.Fatal(seed, err)
			}
		}
	}
}

func TestCrossing(t *testing.T) {
	r := Request{Width: 25, Height: 15, Seed: 2, Start: nav.Cell{X: 1, Z: 7}, Goal: nav.Cell{X: 23, Z: 7}}
	tiles, err := Generator(0)(Generate, encode(t, r))
	if err != nil {
		t.Fatal(err)
	}
	b := Board{r, tiles}
	plan := func(cost float64) []nav.Cell {
		data, err := Navigator(cost)(Route, encode(t, b))
		if err != nil {
			t.Fatal(err)
		}
		path, err := b.CheckRoute(data)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	if direct, dry := plan(1), plan(12); len(direct) != 2 || len(dry) <= 2 || slices.Equal(direct, dry) {
		t.Fatalf("wade %v bridge %v", direct, dry)
	}
}

func TestRejectedTrail(t *testing.T) {
	r := Request{Width: 8, Height: 8, Start: nav.Cell{}, Goal: nav.Cell{X: 7, Z: 7}}
	b := Board{r, make([]byte, 64)}
	for i := range 8 {
		b.Tiles[8*i+3] = Pine
	}
	if _, err := Navigator(1)(Route, encode(t, b)); err == nil {
		t.Fatal("partial route")
	}
	for _, path := range [][]nav.Cell{nil, {r.Start}, {r.Start, r.Goal}, {r.Start, {X: 8}, r.Goal}, {r.Goal, r.Start}} {
		if _, err := b.CheckRoute(encode(t, path)); err == nil {
			t.Fatal(path)
		}
	}
	for _, tiles := range [][]byte{nil, make([]byte, 63), bytes.Repeat([]byte{8}, 64), bytes.Repeat([]byte{Pine}, 64)} {
		if _, err := (Board{r, tiles}).Grid(); err == nil {
			t.Fatal("invalid tiles")
		}
	}
	r.Width = 97
	if _, err := Generator(100)(Generate, encode(t, r)); err == nil {
		t.Fatal("oversized forest")
	}
}

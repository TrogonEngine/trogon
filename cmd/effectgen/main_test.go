package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/graphics/effects"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	wgsl, file := filepath.Join(dir, "glass.wgsl"), filepath.Join(dir, "fx.json")
	if err := os.WriteFile(wgsl, []byte("fn surface(p: Particle) -> Surface { return painted(p.color); }"), 0o644); err != nil {
		t.Fatal(err)
	}
	ok := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(args, &out); err != nil {
			t.Fatal(args, err)
		}
		return out.String()
	}
	ok("-kind", "explosion", "-2d", "-seed", "3", "-size", "2", "-colors", "0.2,0.4,1", "-shader", wgsl,
		"-set", "sources.sparks.speed=12", "-set", "name=boom", "-o", file)
	load := func() effects.Effect {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		e, err := effects.Load(data)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	if e := load(); e.Name != "boom" || !e.Flat || e.Sources[2].Speed != 12 || e.Sources[0].Look.Shader != "glass" || len(e.Shaders) != 1 {
		t.Errorf("%+v", e)
	}
	ok("-in", file, "-set", "glows.flash.intensity=1", "-o", file)
	if e := load(); e.Glows[0].Intensity != 1 || e.Name != "boom" {
		t.Errorf("%+v", e)
	}
	if s := ok("-list"); !strings.Contains(s, "portal") || !strings.Contains(s, "trogon.bolt") {
		t.Error(s)
	}
	if s := ok("-kind", "fire", "-fields"); !strings.Contains(s, "sources.flame.speed") {
		t.Error(s)
	}
	for _, args := range [][]string{
		{"-kind", "lava"}, {"-colors", "1,2"}, {"-set", "x"}, {"-set", "x=1"}, {"-in", "missing.json"}, {"-size", "big"}, {"stray"}, {"-shader", "missing.wgsl"},
	} {
		if err := run(args, new(bytes.Buffer)); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}

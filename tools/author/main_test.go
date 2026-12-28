package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/tools/author/script"
)

func TestFormats(t *testing.T) {
	var out bytes.Buffer
	err := model(strings.NewReader("v 0 0 0\nv 1 0 0\nv 0 1 0\nf -3 -2 -1"), ".obj", &out)
	if err != nil {
		t.Fatal(err)
	}
	var doc gltf.Document
	if err = gltf.NewDecoder(&out).Decode(&doc); err != nil || len(doc.Meshes) != 1 {
		t.Fatal(err)
	}
	out.Reset()
	err = svg(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><rect width="4" height="4"/></svg>`), &out)
	if err != nil || !bytes.HasPrefix(out.Bytes(), []byte("\x89PNG")) {
		t.Fatal(err)
	}
	if _, err := fbx([]byte("invalid")); err == nil {
		t.Fatal("bad FBX accepted")
	}
}

func TestScript(t *testing.T) {
	name := filepath.Join(t.TempDir(), "move.lua")
	if err := os.WriteFile(name, []byte("function move(x,y,z,i) return x,y+i,z end"), 0600); err != nil {
		t.Fatal(err)
	}
	p, e := script.Load(t.Context(), name)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	v, e := p.Call(t.Context(), "move", [3]float64{1, 2, 3}, 4)
	if e != nil || v[1] != 6 {
		t.Fatal(v, e)
	}
}

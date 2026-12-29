package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/qmuntal/gltf"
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

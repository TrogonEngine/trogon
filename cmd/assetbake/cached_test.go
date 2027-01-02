package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
)

func TestPakCachedWarning(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	writePakTree(t, root)
	dst := filepath.Join(out, "game.pak")
	args := []string{"pak", "-root", root, "-cache", filepath.Join(out, "cache"), "-out", dst}
	if err := run(args, io.Discard); err != nil {
		t.Fatal(err)
	}
	published, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	cube := glbtest.Cube()
	end := 20 + int(binary.LittleEndian.Uint32(cube[12:16]))
	for _, key := range []string{"extensionsUsed", "extensionsRequired"} {
		ext := `"extensionsUsed":["EXT_fixture"],`
		if key == "extensionsRequired" {
			ext += `"extensionsRequired":["EXT_fixture"],`
		}
		doc := bytes.Replace(cube[20:end], []byte("{"), []byte("{"+ext), 1)
		if err := os.WriteFile(filepath.Join(root, "cube.glb"), glbtest.GLB(doc, cube[end+8:]), 0600); err != nil {
			t.Fatal(err)
		}
		var first string
		for _, phase := range []string{"cold", "warm"} {
			err := run(args, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "cube.glb") || !strings.Contains(err.Error(), "EXT_fixture") {
				t.Fatalf("%s %s: %v", key, phase, err)
			}
			got, readErr := os.ReadFile(dst)
			if readErr != nil || !bytes.Equal(got, published) {
				t.Fatal("previous pak changed", readErr)
			}
			if phase == "warm" && err.Error() != first {
				t.Fatalf("cached diagnostic changed: %s vs %s", first, err)
			}
			first = err.Error()
			t.Log(key, phase, err)
		}
	}
}

package bake_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// The glTF decoder panics on these.
func TestImportDamagedBuffers(t *testing.T) {
	for _, buffer := range []string{`null`, `{"uri":"a.bin","byteLength":-1}`} {
		src := []byte(`{"asset":{"version":"2.0"},"buffers":[` + buffer + `]}`)
		if _, err := importBytes(t, "m.gltf", src, map[string][]byte{"a.bin": {1, 2}}); !errors.Is(err, assets.ErrCorrupt) {
			t.Errorf("buffer %s: %v", buffer, err)
		}
	}
}

// Some programs align the JSON of a GLB to more than four bytes, end it with a
// new line or leave room after it.
func TestImportPaddedGLB(t *testing.T) {
	doc, bin := splitGLB(t, glbtest.Cube())
	for _, pad := range []string{"", " ", "\r\n", strings.Repeat(" ", 60), "\n" + strings.Repeat(" ", 508), strings.Repeat(" ", 8192)} {
		// The decoder reads in blocks, so the length of the JSON counts too.
		for k := range 64 {
			at(doc, "meshes", 0)["name"] = strings.Repeat("a", 8*k)
			js := append(mustJSON(t, doc), pad...)
			for len(js)%4 != 0 {
				js = append(js, ' ')
			}
			if _, err := importBytes(t, "m.glb", glbtest.GLB(js, bin), nil); err != nil {
				t.Fatalf("%d bytes after %d of JSON: %v", len(pad), len(js)-len(pad), err)
			}
		}
	}
}

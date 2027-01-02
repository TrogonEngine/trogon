package bake_test

import (
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// The URIs of images are percent-encoded, as those of buffers are.
func TestImportEncodedNames(t *testing.T) {
	doc, bin := splitGLB(t, glbtest.Cube())
	png := encodePNG(t, make([]byte, 4*4*4), 4, 4)
	for uri, file := range map[string]string{
		"tex/old%20wood.png":   "tex/old wood.png",
		"tex/old wood.png":     "tex/old wood.png",
		"t%C3%A1bua.png":       "tábua.png",
		"tábua.png":            "tábua.png",
		"100%25.png":           "100%.png",
		"100%.png":             "100%.png", // not a valid URI
		"tex%2Fred%2Bblue.png": "tex/red+blue.png",
	} {
		doc["buffers"] = []any{map[string]any{"uri": "my%20cube.bin", "byteLength": len(bin)}}
		doc["images"] = []any{map[string]any{"uri": uri}}
		in, err := importBytes(t, "models/cube.gltf", mustJSON(t, doc), map[string][]byte{"models/my cube.bin": bin, "models/" + file: png})
		if err != nil {
			t.Errorf("%s: %v", uri, err)
			continue
		}
		if _, ok := decoded(t, in)["image/0/srgb"].(*assets.Texture); !ok {
			t.Errorf("%s: no texture", uri)
		}
	}
	doc["images"] = []any{map[string]any{"uri": "%2E%2E/%2E%2E/secret.png"}}
	if _, err := importBytes(t, "models/cube.gltf", mustJSON(t, doc), map[string][]byte{"models/my cube.bin": bin, "secret.png": png}); err == nil {
		t.Error("an encoded path left the asset root")
	}
}

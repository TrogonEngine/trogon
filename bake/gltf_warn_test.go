package bake_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/trogonengine/assets/bake/glbtest"
	"github.com/trogonengine/core/contracts/assets"
)

// cubeWith returns the glbtest cube with its glTF JSON edited.
func cubeWith(t *testing.T, edit func(doc map[string]any)) []byte {
	t.Helper()
	doc, bin := splitGLB(t, glbtest.Cube())
	edit(doc)
	return glbtest.GLB(mustJSON(t, doc), bin)
}

// at returns doc[key][i] as a JSON object.
func at(doc map[string]any, key string, i int) map[string]any {
	return doc[key].([]any)[i].(map[string]any)
}

// cubePrimitive returns the cube's one primitive.
func cubePrimitive(doc map[string]any) map[string]any {
	return at(doc, "meshes", 0)["primitives"].([]any)[0].(map[string]any)
}

// TestGLTFSupportMatrix checks every row of the support matrix (package
// documentation, "glTF support matrix", and GUIDE.md) that says a feature is dropped, converted
// or ignored with a warning: the bake succeeds and records that warning.
// The rows that fail are checked too. A failure here means the matrix and
// the importer disagree: fix whichever is wrong, in the same change.
func TestGLTFSupportMatrix(t *testing.T) {
	// Accessors of the cube: 0 POSITION (VEC3), 1 NORMAL (VEC3),
	// 2 TEXCOORD_0 (VEC2), 3 indices (SCALAR). Attributes the importer
	// drops are never read, so they may reuse any accessor.
	warns := []struct {
		row  string
		glb  []byte
		want string
	}{
		{"Texture on TEXCOORD_2", cubeWith(t, func(d map[string]any) {
			at(d, "materials", 0)["pbrMetallicRoughness"].(map[string]any)["baseColorTexture"].(map[string]any)["texCoord"] = 2
		}), "uses TEXCOORD_2; baked meshes carry TEXCOORD_0 and TEXCOORD_1 only"},
		{"Morph targets", cubeWith(t, func(d map[string]any) {
			cubePrimitive(d)["targets"] = []any{map[string]any{"POSITION": 1}}
		}), `mesh "Cube": extras.targetNames names 0 of 1 morph targets; the others are target/<i>`},
		{"Cameras", cubeWith(t, func(d map[string]any) {
			d["cameras"] = []any{map[string]any{"type": "perspective", "perspective": map[string]any{"yfov": 1, "znear": 0.1}}}
		}), "1 cameras not baked"},
		{"Multiple scenes", cubeWith(t, func(d map[string]any) {
			d["scenes"] = append(d["scenes"].([]any), map[string]any{"name": "Other", "nodes": []int{1}})
		}), "2 scenes; only scene 0 baked"},
		{"Node matrix with shear", cubeWith(t, func(d map[string]any) {
			n := at(d, "nodes", 1)
			delete(n, "rotation")
			n["matrix"] = []float64{1, 0, 0, 0, 0.5, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
		}), "node 1: matrix has shear or projection"},
		{"No POSITION", cubeWith(t, func(d map[string]any) {
			delete(cubePrimitive(d)["attributes"].(map[string]any), "POSITION")
		}), `mesh "Cube" primitive 0 has no POSITION; skipped`},
		{"Lines", quad(t, 1, nil), "LINES primitives not baked"},
		{"Line strips", quad(t, 3, nil), "LINE_STRIP primitives not baked"},
		{"Points", quad(t, 0, nil), "POINTS primitives not baked"},
		{"Material extension", cubeWith(t, func(d map[string]any) {
			at(d, "materials", 0)["extensions"] = map[string]any{"KHR_materials_sheen": map[string]any{"sheenColorFactor": []float64{1, 1, 1}}}
		}), `material "Checker": extension KHR_materials_sheen ignored`},
		{"Clearcoat roughness", cubeWith(t, func(d map[string]any) {
			at(d, "materials", 0)["extensions"] = map[string]any{"KHR_materials_clearcoat": map[string]any{"clearcoatFactor": 1, "clearcoatRoughnessFactor": 0.5}}
		}), `material "Checker": KHR_materials_clearcoat baked as a smooth coat of strength 1; its roughness and textures are ignored`},
		{"Partial transmission", cubeWith(t, func(d map[string]any) {
			at(d, "materials", 0)["extensions"] = map[string]any{"KHR_materials_transmission": map[string]any{"transmissionFactor": 0.5}}
		}), `material "Checker": KHR_materials_transmission factor 0.5 baked as full transmission`},
		{"Specular IOR", cubeWith(t, func(d map[string]any) {
			at(d, "materials", 0)["extensions"] = map[string]any{"KHR_materials_ior": map[string]any{"ior": 1.4}}
		}), `material "Checker": extension KHR_materials_ior ignored`},
		{"Texture extension", cubeWith(t, func(d map[string]any) {
			at(d, "materials", 0)["pbrMetallicRoughness"].(map[string]any)["baseColorTexture"].(map[string]any)["extensions"] =
				map[string]any{"EXT_texture_webp": map[string]any{"source": 0}}
		}), `material "Checker" base_color: extension EXT_texture_webp ignored`},
		{"Conflicting texture transforms", cubeWith(t, func(d map[string]any) {
			m := at(d, "materials", 0)
			m["pbrMetallicRoughness"].(map[string]any)["baseColorTexture"].(map[string]any)["extensions"] =
				map[string]any{"KHR_texture_transform": map[string]any{"scale": []float64{2, 2}}}
			m["emissiveTexture"] = map[string]any{"index": 0}
		}), `material "Checker" emissive: its KHR_texture_transform differs from that of base_color on TEXCOORD_0; the UVs take the base_color one`},
		{"Lights", cubeWith(t, func(d map[string]any) {
			d["extensionsUsed"] = []string{"KHR_lights_punctual"}
			d["extensions"] = map[string]any{"KHR_lights_punctual": map[string]any{"lights": []any{map[string]any{"type": "point"}}}}
		}), "extension KHR_lights_punctual is not supported; ignored"},
	}
	// Optional extensions the importer does not support are ignored with
	// a warning.
	for _, ext := range []string{"KHR_draco_mesh_compression", "KHR_texture_basisu", "EXT_texture_webp", "EXT_meshopt_compression"} {
		warns = append(warns, struct {
			row  string
			glb  []byte
			want string
		}{"optional " + ext, cubeWith(t, func(d map[string]any) { d["extensionsUsed"] = []string{ext} }), "extension " + ext + " is not supported; ignored"})
	}
	for _, tc := range warns {
		t.Run(tc.row, func(t *testing.T) {
			in, err := importBytes(t, "m.glb", tc.glb, nil)
			if err != nil {
				t.Fatalf("the bake failed: %v", err)
			}
			w := strings.Join(in.Warnings(), "\n")
			if !strings.Contains(w, tc.want) {
				t.Errorf("warnings lack %q:\n%s", tc.want, w)
			}
		})
	}

	// These deliberately invalid attributes used to be ignored. Now that
	// their paths are supported the importer must reject malformed data.
	for _, tc := range []struct {
		row  string
		glb  []byte
		want string
	}{
		{"Animations", cubeWith(t, func(d map[string]any) {
			d["animations"] = []any{map[string]any{
				"channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 1, "path": "translation"}}},
				"samplers": []any{map[string]any{"input": 3, "output": 0}},
			}}
		}), "float animation times"},
		{"Skins", cubeWith(t, func(d map[string]any) {
			d["skins"] = []any{map[string]any{"joints": []int{0}}}
			at(d, "nodes", 1)["skin"] = 0
		}), "missing skin attributes"},
		{"JOINTS_0", cubeWith(t, func(d map[string]any) {
			cubePrimitive(d)["attributes"].(map[string]any)["JOINTS_0"] = 1
		}), `must be paired`},
		{"WEIGHTS_0", cubeWith(t, func(d map[string]any) {
			cubePrimitive(d)["attributes"].(map[string]any)["WEIGHTS_0"] = 1
		}), `must be paired`},
	} {
		t.Run(tc.row, func(t *testing.T) {
			_, err := importBytes(t, "m.glb", tc.glb, nil)
			if !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected corruption mentioning %s, got %v", tc.want, err)
			}
		})
	}
	// Required extensions it does not support fail the bake.
	for _, ext := range []string{"KHR_draco_mesh_compression", "EXT_meshopt_compression", "KHR_texture_basisu", "EXT_texture_webp"} {
		t.Run("required "+ext, func(t *testing.T) {
			glb := cubeWith(t, func(d map[string]any) {
				d["extensionsUsed"] = []string{ext}
				d["extensionsRequired"] = []string{ext}
			})
			if _, err := importBytes(t, "m.glb", glb, nil); !errors.Is(err, assets.ErrUnsupported) || !strings.Contains(err.Error(), ext) {
				t.Errorf("err = %v, want ErrUnsupported naming %s", err, ext)
			}
		})
	}
	// Compressed data names what to export instead.
	for ext, want := range map[string]string{"KHR_draco_mesh_compression": "no Draco decoder", "EXT_meshopt_compression": "no meshopt decoder", "KHR_texture_basisu": "no Basis Universal decoder"} {
		glb := cubeWith(t, func(d map[string]any) { d["extensionsUsed"], d["extensionsRequired"] = []string{ext}, []string{ext} })
		if _, err := importBytes(t, "m.glb", glb, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("required %s: err = %v, want %q", ext, err, want)
		}
	}
	// Required extensions it supports bake without a warning.
	for ext, material := range map[string]map[string]any{
		"KHR_materials_emissive_strength": {"emissiveStrength": 4},
		"KHR_materials_clearcoat":         {"clearcoatFactor": 0.5},
		"KHR_materials_transmission":      {"transmissionFactor": 1},
		"KHR_mesh_quantization":           nil,
		"KHR_texture_transform":           nil,
	} {
		t.Run("required "+ext, func(t *testing.T) {
			glb := cubeWith(t, func(d map[string]any) {
				d["extensionsUsed"] = []string{ext}
				d["extensionsRequired"] = []string{ext}
				if material != nil {
					at(d, "materials", 0)["extensions"] = map[string]any{ext: material}
				}
			})
			in, err := importBytes(t, "m.glb", glb, nil)
			if err != nil || len(in.Warnings()) != 0 {
				t.Errorf("err %v, warnings %q", err, in.Warnings())
			}
		})
	}
	// An image whose edges are not multiples of four is stored
	// uncompressed, and warns; an image that is not PNG or JPEG fails.
	dataImage := func(png []byte) []byte {
		return cubeWith(t, func(d map[string]any) {
			img := at(d, "images", 0)
			delete(img, "bufferView")
			delete(img, "mimeType")
			img["uri"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		})
	}
	t.Run("Image of 6x6", func(t *testing.T) {
		in, err := importBytes(t, "m.glb", dataImage(encodePNG(t, make([]byte, 6*6*4), 6, 6)), nil)
		if err != nil {
			t.Fatal(err)
		}
		if w := strings.Join(in.Warnings(), "\n"); !strings.Contains(w, "image 0: 6x6 is not a multiple of 4; stored uncompressed") {
			t.Errorf("warnings: %s", w)
		}
	})
	t.Run("WebP image", func(t *testing.T) {
		webp := append([]byte("RIFF\x1a\x00\x00\x00WEBPVP8L"), make([]byte, 14)...)
		if _, err := importBytes(t, "m.glb", dataImage(webp), nil); err == nil || !strings.Contains(err.Error(), "image 0") {
			t.Errorf("err = %v, want a failure on image 0", err)
		}
	})
	t.Run("http URI", func(t *testing.T) {
		glb := cubeWith(t, func(d map[string]any) {
			at(d, "images", 0)["uri"] = "https://example.com/checker.png"
			delete(at(d, "images", 0), "bufferView")
			delete(at(d, "images", 0), "mimeType")
		})
		if _, err := importBytes(t, "m.glb", glb, nil); !errors.Is(err, assets.ErrUnsupported) || !strings.Contains(err.Error(), "external URI") {
			t.Errorf("err = %v, want ErrUnsupported for the external URI", err)
		}
	})
}

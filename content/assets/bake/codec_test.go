//go:build unix

package bake

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// fakeNode puts a "node" that runs script before anything else on the PATH.
func fakeNode(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "node"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// packedModel holds n primitives of Draco, n meshopt views and n Basis
// images.
func packedModel(t *testing.T, n int) []byte {
	t.Helper()
	draco, packed, tile := fixture(t, "triangle.drc"), fixture(t, "triangle.meshopt"), fixture(t, "tile.ktx2")
	uri := func(b []byte) string {
		return "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(b)
	}
	var views, accessors, prims, images, textures, materials []string
	for i := range n {
		views = append(views,
			fmt.Sprintf(`{"buffer":0,"byteLength":%d}`, len(draco)),
			fmt.Sprintf(`{"buffer":2,"byteOffset":%d,"byteLength":36,"byteStride":12,"extensions":{"EXT_meshopt_compression":{"buffer":1,"byteLength":%d,"byteStride":12,"count":3,"mode":"ATTRIBUTES"}}}`, 36*i, len(packed)))
		accessors = append(accessors, `{"componentType":5126,"count":3,"type":"VEC3"}`, `{"componentType":5123,"count":3,"type":"SCALAR"}`,
			fmt.Sprintf(`{"bufferView":%d,"componentType":5126,"count":3,"type":"VEC3"}`, 2*i+1))
		prims = append(prims,
			fmt.Sprintf(`{"attributes":{"POSITION":%d},"indices":%d,"extensions":{"KHR_draco_mesh_compression":{"bufferView":%d,"attributes":{"POSITION":0}}}}`, 3*i, 3*i+1, 2*i),
			fmt.Sprintf(`{"attributes":{"POSITION":%d}}`, 3*i+2))
		images = append(images, fmt.Sprintf(`{"uri":%q}`, uri(tile)))
		textures = append(textures, fmt.Sprintf(`{"extensions":{"KHR_texture_basisu":{"source":%d}}}`, i))
		materials = append(materials, fmt.Sprintf(`{"pbrMetallicRoughness":{"baseColorTexture":{"index":%d}}}`, i))
	}
	list := func(s []string) string { return "[" + strings.Join(s, ",") + "]" }
	const ext = `["KHR_draco_mesh_compression","EXT_meshopt_compression","KHR_texture_basisu"]`
	return fmt.Appendf(nil, `{"asset":{"version":"2.0"},"extensionsUsed":%s,"extensionsRequired":%s,"nodes":[{"mesh":0}],
		"buffers":[{"uri":%q,"byteLength":%d},{"uri":%q,"byteLength":%d},{"byteLength":%d,"extensions":{"EXT_meshopt_compression":{"fallback":true}}}],
		"bufferViews":%s,"accessors":%s,"meshes":[{"primitives":%s}],"images":%s,"textures":%s,"materials":%s}`,
		ext, ext, uri(draco), len(draco), uri(packed), len(packed), 36*n, list(views), list(accessors), list(prims), list(images), list(textures), list(materials))
}

// Starting Node.js costs more than decoding most views, so one process
// serves a whole import.
func TestCompressedModelStartsOneProcess(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	starts := filepath.Join(t.TempDir(), "starts")
	fakeNode(t, fmt.Sprintf("echo start >> '%s'\nexec '%s' \"$@\"", starts, node))
	const n = 3
	in := NewImportContext("packed.gltf", assets.GUID{1}, packedModel(t, n), nil, assets.Limits{}, nil)
	if err := (GLTFImporter{}).Import(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	CheckListing(t, GLTFImporter{}, in)
	b, err := os.ReadFile(starts)
	if err != nil || bytes.Count(b, []byte("start")) != 1 {
		t.Errorf("%d processes for %d compressed parts, want 1 (%v)", bytes.Count(b, []byte("start")), 3*n, err)
	}
	images := 0
	for _, o := range in.Outputs() {
		_, a, err := assets.Decode(o.Data, assets.DefaultLimits())
		if err != nil {
			t.Fatal(o.Name, err)
		}
		switch a := a.(type) {
		case *assets.Mesh:
			if a.VertexCount != 6*n || len(a.Submeshes) != 2*n || a.Bounds != (assets.AABB{Max: [3]float32{1, 1, 0}}) {
				t.Errorf("mesh of %d vertices in %d parts, %v", a.VertexCount, len(a.Submeshes), a.Bounds)
			}
		case *assets.Texture:
			images++
		}
	}
	if images != n {
		t.Errorf("%d images, want %d", images, n)
	}
}

// A decoder that fails says why, and the same process still decodes what
// comes next.
func TestCodecsAfterAnError(t *testing.T) {
	var c codecs
	defer c.close()
	tile, bad := fixture(t, "tile.ktx2"), fixture(t, "tile.ktx2")
	clear(bad[80:])
	for i, src := range [][]byte{tile, bad, tile, fixture(t, "tile-uastc.ktx2")} {
		rgba, _, _, err := decodeBasis(t.Context(), &c, src, assets.DefaultLimits())
		if i == 1 {
			if !errors.Is(err, assets.ErrCorrupt) {
				t.Fatalf("damaged tile: %v", err)
			}
			continue
		}
		if err != nil || len(rgba) != 256 || rgba[0] < 180 {
			t.Fatalf("tile %d: %v", i, err)
		}
	}
}

func TestCodecsStoppedProcess(t *testing.T) {
	tile := fixture(t, "tile.ktx2")
	var c codecs
	defer c.close()
	fakeNode(t, "echo broken install >&2; exit 3")
	if _, _, _, err := decodeBasis(t.Context(), &c, tile, assets.DefaultLimits()); !errors.Is(err, assets.ErrCorrupt) || !strings.Contains(err.Error(), "broken install") {
		t.Errorf("a process that ends early: %v", err)
	}
	fakeNode(t, "exec sleep 60")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, _, _, err := decodeBasis(ctx, &c, tile, assets.DefaultLimits()); !errors.Is(err, context.DeadlineExceeded) || c.cmd != nil {
		t.Errorf("a process that hangs: %v", err)
	}
}

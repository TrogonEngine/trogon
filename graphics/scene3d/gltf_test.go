package scene3d

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/qmuntal/gltf"
)

func splitGLTF(t *testing.T) ([]byte, map[string][]byte) {
	t.Helper()
	geometry := Box(1, 2, 3)
	paint := Paint(0xffffff)
	paint.BaseMap = image.NewNRGBA(image.Rect(0, 0, 8, 4))
	paint.BaseMap.Pix[0] = 92
	var b bytes.Buffer
	if err := Mesh(geometry, paint).WriteSceneGLTF(&b); err != nil {
		t.Fatal(err)
	}
	doc := new(gltf.Document)
	if err := json.Unmarshal(b.Bytes(), doc); err != nil {
		t.Fatal(err)
	}
	_, raw, ok := strings.Cut(doc.Buffers[0].URI, ";base64,")
	if !ok {
		t.Fatal("missing base64 buffer")
	}
	bin, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		t.Fatal(err)
	}
	b.Reset()
	if err = png.Encode(&b, paint.BaseMap); err != nil {
		t.Fatal(err)
	}
	doc.Buffers[0].URI = "./cube.bin"
	doc.Images[0] = &gltf.Image{URI: "maps/a%20b.png"}
	// Have a second buffer share the same resource and supply one view.
	doc.Buffers = append(doc.Buffers, &gltf.Buffer{URI: "cube.bin", ByteLength: len(bin)})
	doc.BufferViews[0].Buffer = 1
	header, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return header, map[string][]byte{"cube.bin": bin, "maps/a b.png": b.Bytes()}
}

func TestGLTFResources(t *testing.T) {
	header, files := splitGLTF(t)
	ctx := context.Background()
	reads := 0
	resolve := func(ctx context.Context, name string) ([]byte, error) {
		reads++
		return files[name], nil
	}
	root, err := DecodeGLTF(ctx, header, resolve)
	if err != nil {
		t.Fatal(err)
	}
	mapped := false
	root.Visit(func(n *Object) {
		if n.Material != nil && n.Material.BaseMap != nil && n.Material.BaseMap.Pix[0] == 92 {
			mapped = true
		}
	})
	if !mapped || reads != 2 {
		t.Fatalf("texture found %v, %d reads", mapped, reads)
	}
	if _, err = DecodeGLTF(ctx, header, nil); err == nil {
		t.Fatal("resolved external files without resolver")
	}
	encoded := "data:image/png;base64," + base64.StdEncoding.EncodeToString(files["maps/a b.png"])
	inline := bytes.Replace(header, []byte("maps/a%20b.png"), []byte(encoded), 1)
	reads = 0
	if _, err = DecodeGLTF(ctx, inline, resolve); err != nil || reads != 1 {
		t.Fatalf("inline texture, %d requests: %v", reads, err)
	}
	files["cube.bin"] = []byte{1}
	if _, err = DecodeGLTF(ctx, header, resolve); err == nil {
		t.Fatal("accepted truncated buffer")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = DecodeGLTF(canceled, header, resolve); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGLTFPaths(t *testing.T) {
	ctx := context.Background()
	r := modelResources{remaining: 4096, resolve: func(context.Context, string) ([]byte, error) {
		t.Fatal("unexpected resource read")
		return nil, nil
	}}
	for _, uri := range []string{"../outside", "textures/%2e%2e/a", "/other", "https://other/s", "a\\b", "//other/b", "bad%zz", "bad%00name", "data:application/octet-stream;base64,!!!", "data:image/png;base64,AQ=="} {
		if _, err := r.read(ctx, uri, false); err == nil {
			t.Fatalf("invalid path accepted %q", uri)
		}
	}
	for base, want := range map[string]string{
		"https://host.example/models/cube.gltf?x=1#name": "https://host.example/models/a%20b/tex%23.png",
		"models/cube.gltf": "models/a%20b/tex%23.png",
		"model.gltf":       "a%20b/tex%23.png",
	} {
		if got, err := relativeURL(base, "a b/tex#.png"); err != nil || got != want {
			t.Fatalf("%s: got %s, %v", base, got, err)
		}
	}
}

func TestGLTFAnimationRoundTrip(t *testing.T) {
	ctx := context.Background()
	root, err := DecodeGLTF(ctx, sample(t, animatedSample), nil)
	if err != nil {
		t.Fatal(err)
	}
	var l Loader
	var buf bytes.Buffer
	if err = l.Export(root, ".GLTF", &buf); err != nil {
		t.Fatal(err)
	}
	clone, err := DecodeGLTF(ctx, buf.Bytes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if clone.Mixer == nil || len(clone.Mixer.Clips()) != 3 {
		t.Fatal("animation lost")
	}
}

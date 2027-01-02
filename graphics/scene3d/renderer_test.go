//go:build !js

package scene3d

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestCompressedScene(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node is required by the native asset codecs")
	}
	o, err := New().Scene().LoadGLB("testdata/packed.glb")
	if err != nil {
		t.Fatal(err)
	}
	var triangles, mapped int
	o.Visit(func(n *Object) {
		if n.Geometry != nil {
			triangles += n.Geometry.Triangles()
			if n.Material.BaseMap != nil {
				mapped++
			}
		}
	})
	if triangles != 2 || mapped != 1 {
		t.Fatalf("%d triangles, %d textured", triangles, mapped)
	}
	// The two Meshopt declarations can decode this same attribute stream.
	// The URI-less placeholder needs no fallback marker when required.
	data, err := os.ReadFile("testdata/packed.glb")
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte(meshoptExt), []byte(meshoptKHR))
	old := []byte(`"extensions":{"KHR_meshopt_compression":{"fallback":true}}`)
	if !bytes.Contains(data, old) {
		t.Fatal("missing fallback marker")
	}
	prop := []byte(`"extras":{}`)
	data = bytes.Replace(data, old, append(prop, bytes.Repeat([]byte(" "), len(old)-len(prop))...), 1)
	other, err := DecodeGLB(data)
	if err != nil {
		t.Fatal(err)
	}
	lo, hi, _ := o.Bounds()
	a, b, _ := other.Bounds()
	if a != lo || b != hi {
		t.Fatal("Meshopt bounds changed")
	}
}

func TestPluginsAndStreaming(t *testing.T) {
	dir := t.TempDir()
	path := func(name string, n int) string {
		t.Helper()
		p := filepath.Join(dir, name)
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, n, n))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	preview, full := path("small.png", 4), path("full.png", 16)
	ctx := context.Background()
	var loader Loader
	defer loader.Close()
	levels := loader.StreamTexture(ctx, preview, full)
	for _, n := range []int{4, 16} {
		level, ok := <-levels
		if !ok || level.Err != nil || level.Image.Rect.Dx() != n {
			t.Fatal("stream", level.Err)
		}
	}
	if _, ok := <-levels; ok {
		t.Fatal("stream still open")
	}
	codec := Codec{Decode: func(ctx context.Context, data []byte) (*Object, error) { return Group("extension"), nil },
		Encode: func(o *Object, w io.Writer) error { _, e := io.WriteString(w, o.Name); return e }}
	if err := loader.Register(".test", codec); err != nil {
		t.Fatal(err)
	}
	result := <-loader.Load(ctx, preview, "TEST")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	var b bytes.Buffer
	if err := loader.Export(result.Model, "test", &b); err != nil || b.String() != "extension" {
		t.Fatalf("plugin: %v %q", err, b.String())
	}
	blocked := loader.StreamTexture(ctx, preview, full, full)
	if err := loader.Close(); err != nil {
		t.Fatal(err)
	}
	for range blocked {
	}
	if r := <-loader.LoadGLB(ctx, preview); r.Err == nil {
		t.Fatal("closed loader accepted a request")
	}
}

func TestLoadLocal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "triangle.glb")
	if err := os.WriteFile(path, sample(t, func(*gltf.Document) {}), 0600); err != nil {
		t.Fatal(err)
	}
	s := New().Scene()
	var loader Loader
	defer loader.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	first := loader.LoadGLB(context.Background(), path)
	second := loader.LoadGLB(ctx, path)
	if r := <-first; r.Model == nil || r.Model.parent != nil || r.Err != nil {
		t.Fatalf("load %v", r.Err)
	}
	if r := <-second; r.Model != nil || !errors.Is(r.Err, context.Canceled) {
		t.Fatalf("cancel %v", r.Err)
	}
	if p := loader.Progress(); p.Finished != 2 || p.Failed != 1 || p.Started != 2 || p.Bytes != p.TotalBytes || p.Unknown != 0 || p.Bytes == 0 {
		t.Fatalf("%+v", p)
	}
	if _, err := s.LoadGLB(path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadGLB(path + ".absent"); err == nil {
		t.Fatal("missing model accepted")
	}
	if err := s.Environment(path); err == nil {
		t.Fatal("accepted GLB as HDR")
	}
}

func TestGLTFLocalFiles(t *testing.T) {
	header, files := splitGLTF(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "scene.gltf")
	if err := os.WriteFile(path, header, 0600); err != nil {
		t.Fatal(err)
	}
	s := New().Scene()
	if _, err := s.LoadGLTF(path); err == nil || len(s.children) != 0 {
		t.Fatal("incomplete model attached")
	}
	size := int64(len(header))
	paths := map[string]string{}
	for name, data := range files {
		target := filepath.Join(dir, filepath.FromSlash(name))
		paths[name] = target
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0600); err != nil {
			t.Fatal(err)
		}
		size += int64(len(data))
	}
	if _, err := s.LoadGLTF(path); err != nil || len(s.children) != 1 {
		t.Fatal(err)
	}
	ctx := context.Background()
	var l Loader
	defer l.Close()
	if r := <-l.LoadGLTF(ctx, path); r.Err != nil || r.Model == nil {
		t.Fatal(r.Err)
	}
	if p := l.Progress(); p.Finished != 1 || p.Unknown != 0 || p.TotalBytes != size || p.Bytes != size {
		t.Fatalf("bad byte count %+v", p)
	}
	if r := <-l.LoadBundle(ctx, path, "", paths); r.Err != nil || r.Model == nil {
		t.Fatal(r.Err)
	}
	if r := <-l.LoadBundle(ctx, path, "", nil); r.Err == nil || r.Model != nil {
		t.Fatal("selected file set escaped")
	}
}

func TestSharedPrimitiveSkin(t *testing.T) {
	dev := null.New(null.Config{})
	defer dev.Close()
	r, err := render.New(dev, render.Config{DisableRayTracing: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	adapter := NewRenderer(r)
	defer adapter.Close()
	s := New().Scene()
	lines := riggedPrimitive(t, LineLoop, nil)
	points := riggedPrimitive(t, PointList, nil)
	points.skin = lines.skin
	rigid := Mesh(lines.Geometry, lines.Material)
	rigid.Weights = []float32{.6}
	s.Add(lines)
	s.Add(points)
	s.Add(rigid)
	var packet gfx.FramePacket
	var meshes [3]gfx.MeshID
	for frame := range 3 {
		packet.Reset()
		lines.skin.joints[0].Position[0] = float32(frame) * .3
		points.Weights[0] = float32(frame) * .5
		if err := adapter.Append(s, &packet, 128, 128, gfx.TargetOffscreen); err != nil {
			t.Fatal(err)
		}
		if err := r.Render(&packet); err != nil {
			t.Fatal(err)
		}
		if len(packet.Palettes) != 1 || len(packet.Joints) != 2 || len(packet.Instances) != 3 || len(adapter.meshes) != 3 || len(s.poses) != 0 {
			t.Fatal("unexpected resource counts", len(packet.Palettes), len(packet.Joints), len(packet.Instances), len(adapter.meshes), len(s.poses))
		}
		var skinned int
		for i, v := range packet.Instances {
			if frame > 0 && meshes[i] != v.Mesh {
				t.Fatal("reuploaded animated geometry", i)
			}
			meshes[i] = v.Mesh
			if v.Palette != 0 {
				skinned++
				if v.Palette != 1 {
					t.Fatal("palette not shared")
				}
			}
		}
		if skinned != 2 || rigid.Geometry != lines.Geometry || len(lines.Geometry.influences) != 3 {
			t.Fatal("mixed rigid and skinned layout")
		}
	}
}

func TestDrawAndRelease(t *testing.T) {
	dev := null.New(null.Config{})
	defer func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	}()
	r, err := render.New(dev, render.Config{DisableRayTracing: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}()
	adapter := NewRenderer(r)
	s := New().Scene()
	g := Box(1, 1, 1)
	m := Paint(0xe13551)
	m.BaseMap = image.NewNRGBA(image.Rect(0, 0, 2, 2))
	group := Group("pair")
	s.Add(group)
	s.PointLight(Vec3{1, 1, 1}, 0xff5533, 2, 5)
	s.SpotLight(Vec3{1, 1, 0}, Vec3{0, -1, 0}, 0xffffff, 1, 5, .25, .5)
	s.AreaLight(Vec3{0, 1, 0}, Vec3{0, -1, 0}, 0xeeeeee, 2, 5, 1, 1)
	for i := range 2 {
		child := Mesh(g, m)
		child.Position[0] = float32(i)
		group.Add(child)
	}
	packet := &gfx.FramePacket{}
	frame := func() {
		t.Helper()
		packet.Reset()
		if err := adapter.Append(s, packet, 128, 128, gfx.TargetOffscreen); err != nil {
			t.Fatal(err)
		}
		if err := r.Render(packet); err != nil {
			t.Fatal(err)
		}
	}
	frame()
	if len(packet.Lights) != 3 || packet.Lights[1].Type != gfx.LightSpot || packet.Lights[2].Type != gfx.LightRect {
		t.Fatal("missing lights")
	}
	if len(packet.Instances) != 2 || len(adapter.meshes) != 1 || len(adapter.materials) != 1 || len(adapter.textures) != 1 {
		t.Fatal("expected two instances with shared uploads")
	}
	handle := packet.Instances[0].Mesh
	tex := adapter.textures[textureKey{pixels: m.BaseMap, srgb: true}].value
	frame()
	if packet.Instances[0].Mesh != handle || adapter.textures[textureKey{pixels: m.BaseMap, srgb: true}].value != tex {
		t.Fatal("reuploaded unchanged mesh or texture")
	}
	group.CastShadow = false
	frame()
	if len(adapter.materials) != 1 || adapter.materials[materialKey{Material: m}] == nil {
		t.Fatal("shadow change left a stale material")
	}
	mapped := *m
	mapped.Transforms[MapBase] = &TextureTransform{Scale: Vec2{1, 1}, Offset: Vec2{.3, 0}}
	mapped.ClearcoatMap = m.BaseMap
	for _, child := range group.children {
		child.Material = &mapped
	}
	frame()
	if len(adapter.atlases) != 1 || len(adapter.textures) != 1 {
		t.Fatal("unused images retained after edit")
	}
	shared := adapter.materials[materialKey{Material: &mapped}].value.maps[MapOcclusion]
	changed := mapped
	changed.Roughness = .92
	group.children[0].Material = &changed
	frame()
	if len(adapter.atlases) != 1 || len(adapter.textures) != 1 || adapter.textures[shared] == nil {
		t.Fatal("repacked shared atlas")
	}
	group.Remove()
	frame()
	if len(adapter.atlases)+len(adapter.materials)+len(adapter.textures)+len(adapter.meshes) != 0 {
		t.Fatal("uploads retained after removal")
	}
	cloud, err := NewPrimitive(PointList, []Vec3{{0, 0, 0}, {1, 1, 1}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s.Add(Mesh(cloud, m))
	}
	frame()
	if s.Stats().Points != 4 || s.Stats().Triangles != 0 || len(adapter.meshes) != 1 || len(adapter.materials) != 1 || len(s.primitiveSurfaces) != 1 {
		t.Fatal("point instances lost sharing", s.Stats())
	}
	for _, d := range s.primitiveSurfaces {
		if !d.value.Unlit || d.value.screenSize != 4 || adapter.materials[materialKey{Material: d.value}] == nil {
			t.Fatal("wrong point material")
		}
	}
	for len(s.children) > 0 {
		s.children[0].Remove()
	}
	root, err := DecodeGLB(morphAttributesSample(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	s.Add(root)
	frame()
	if len(s.primitiveSurfaces) != 0 || len(adapter.meshes) != 1 || len(packet.Instances) != 1 || packet.Instances[0].Morphs != (gfx.MorphRange{}) {
		t.Fatal("CPU morph was applied twice or leaked resources")
	}
	pose := packet.Instances[0].Mesh
	frame()
	if packet.Instances[0].Mesh != pose {
		t.Fatal("reuploaded unchanged UVs")
	}
	root.Visit(func(o *Object) {
		if o.Geometry != nil {
			o.Weights[0] = 0
		}
	})
	frame()
	if packet.Instances[0].Mesh == pose || len(adapter.meshes) != 1 {
		t.Fatal("stale attribute pose")
	}
	root.Remove()
	gpu, err := DecodeGLB(morphAttributesSample(t, func(d *gltf.Document, p *gltf.Primitive) {
		d.Materials[*p.Material].NormalTexture = nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	s.Add(gpu)
	frame()
	sharedMesh := packet.Instances[0].Mesh
	if len(packet.Morphs) != 2 || len(s.poses) != 0 {
		t.Fatal("expected two GPU morph weights")
	}
	gpu.Visit(func(o *Object) {
		if o.Geometry != nil {
			o.Weights[0] = 0
			o.Weights[1] = -.25
		}
	})
	frame()
	if len(adapter.meshes) != 1 || packet.Instances[0].Mesh != sharedMesh || len(packet.Morphs) != 1 || packet.Morphs[0] != (gfx.MorphWeight{Target: 1, Weight: -.25}) {
		t.Fatal("mesh changed or incorrect morph weights", packet.Morphs)
	}
	gpu.Remove()
	s.Add(group)
	frame()
	if len(s.poses) != 0 {
		t.Fatal("stale CPU poses")
	}
	if err := adapter.Close(); err != nil {
		t.Fatal(err)
	}
	if len(adapter.atlases)+len(adapter.materials)+len(adapter.textures)+len(adapter.meshes) != 0 {
		t.Fatal("uploads retained on close")
	}
}

func TestNativeLayerAtlas(t *testing.T) {
	m := Paint(0xffffff)
	for i, p := range m.mapSlots() {
		*p = solidPixel(byte(i), byte(i+16), byte(i+32), byte(i+48))
		m.Samplers[i] = Sampler{Mag: gltf.MagNearest, S: gltf.WrapClampToEdge, T: gltf.WrapMirroredRepeat}
	}
	scale := float32(.8)
	m.CoatNormalScale = &scale
	m.secondary = 1<<MapTransmission | 1<<MapThickness | 1<<MapMetalRough | 1<<MapSpecularColor
	m.Iridescence, m.FilmThicknessMin, m.FilmThickness = .7, 80, 350
	m.Graph = &ShaderGraph{Nodes: []ShaderNode{{Op: "parameter", Value: .5}}, Outputs: map[string]int{"glow.blue": 1}}
	r := NewRenderer(nil)
	out, d, err := r.nativeSurface(m)
	if err != nil {
		t.Fatal(err)
	}
	a := d.LayerAtlas
	if a == nil || a.Maps != 1<<MapCount-1 || a.UV1 != uint32(m.secondary) || a.CoatNormalScale != scale || a.FilmMinimum != 80 || d.Textures.UV1 != gfx.TexMetallicRoughness {
		t.Fatalf("missing layer metadata %+v", a)
	}
	if d.Surface != m.Graph || len(m.Graph.Nodes) != 1 || d.Params.Optics.PackedGlass || d.Params.Optics.PackedCoat {
		t.Fatal("atlas must leave the graph and its inputs intact")
	}
	tex := out.maps[MapOcclusion]
	if !tex.atlas || len(tex.mipmaps()) != 1 {
		t.Fatal("packed mip data must stay in one level")
	}
	for i, p := range m.mapSlots() {
		at := atlasWord(tex, i, 2)
		mode := atlasWord(tex, i, 1)
		if !bytes.Equal(tex.pixels.Pix[4*at:4*at+4], (*p).Pix) || mode&255 != 25 || (mode&256 != 0) != m.maps()[i].srgb {
			t.Fatal("incorrect map", i, at, mode)
		}
	}
	copy := *m
	copy.Roughness = .8
	again, _, err := r.nativeSurface(&copy)
	if err != nil || again.maps[MapOcclusion] != tex || len(r.atlases) != 1 {
		t.Fatal("repacked unchanged textures", err)
	}
	plain := Paint(0xabcdef)
	plain.BaseMap = image.NewNRGBA(image.Rect(0, 0, 8, 2))
	plain.OcclusionMap = m.OcclusionMap
	fast, desc, err := r.nativeSurface(plain)
	if err != nil || desc.LayerAtlas != nil || len(fast.maps[MapBase].mipmaps()) != 4 || fast.maps[MapOcclusion].pixels != plain.OcclusionMap {
		t.Fatal("ordinary material left the hardware sampling path", err)
	}
}

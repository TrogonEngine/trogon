package link_test

import (
	"context"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/link"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// These tests run the real programs and skip where one is missing.

func program(t *testing.T, name string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("runs " + name)
	}
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skip(err)
	}
	// Keep the user's settings out of the test, and the test out of them.
	t.Setenv("BLENDER_USER_RESOURCES", t.TempDir())
	return p
}

// script runs Python in a fresh Blender.
func script(t *testing.T, blender, code string, args ...string) {
	t.Helper()
	file := write(t, t.TempDir(), "script.py", "import bpy, sys\nargs = sys.argv[sys.argv.index('--') + 1:]\n"+code)
	cmd := exec.CommandContext(t.Context(), blender, append([]string{"--background", "--python-exit-code", "1", "--python", file, "--"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const twoCrates = `
bpy.ops.wm.read_factory_settings(use_empty=True)
def crate(name, x, rgba):
    bpy.ops.mesh.primitive_cube_add(size=1, location=(x, 0, 0.5))
    o = bpy.context.active_object
    o.name = o.data.name = name
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    m.node_tree.nodes["Principled BSDF"].inputs["Base Color"].default_value = rgba
    o.data.materials.append(m)
crate("Near", 0, (1, 0, 0, 1))
crate("Far", 5, (0, 0, 1, 1))
bpy.ops.wm.save_as_mainfile(filepath=args[0])
`

// imported bakes a .glb and returns its sub-assets by the name of the mesh or
// material, and the model.
func imported(t *testing.T, file string) (map[string]bake.Output, *assets.Model) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	in := bake.NewImportContext("model.glb", assets.GUID{1}, data, nil, assets.Limits{}, nil)
	if err := (bake.GLTFImporter{}).Import(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if w := in.Warnings(); len(w) != 0 {
		t.Errorf("warnings: %v", w)
	}
	out, model := map[string]bake.Output{}, (*assets.Model)(nil)
	for _, o := range in.Outputs() {
		_, a, err := assets.Decode(o.Data, assets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		switch a := a.(type) {
		case *assets.Mesh:
			out["mesh "+a.Name] = o
		case *assets.Material:
			out["material "+a.Name] = o
		case *assets.Model:
			model = a
		}
	}
	return out, model
}

// The IDs that scenes refer to outlive renames, new objects and new order.
func TestBlenderKeepsIDs(t *testing.T) {
	blender := program(t, "blender")
	dir := t.TempDir()
	file := filepath.Join(dir, "crates.blend")
	script(t, blender, twoCrates, file)
	l := open(t, link.Config{From: dir, Tools: []link.Tool{&link.Blender{Path: blender}}})
	if r := sync(t, l); len(r) != 1 || r[0].Err != nil {
		t.Fatalf("%+v", r)
	}
	before, model := imported(t, file+".glb")
	if len(model.Nodes) != 2 || len(before) != 4 {
		t.Fatalf("%d nodes, parts %v", len(model.Nodes), slices.Sorted(maps.Keys(before)))
	}

	// The add-on saves the IDs in the file, so they outlive a rename.
	addon, err := link.BlenderAddon()
	if err != nil {
		t.Fatal(err)
	}
	zip := write(t, t.TempDir(), "trogon_link.zip", string(addon))
	script(t, blender, `
bpy.ops.preferences.addon_install(filepath=args[1])
bpy.ops.preferences.addon_enable(module="trogon_link")
bpy.ops.wm.open_mainfile(filepath=args[0])
bpy.context.scene.trogon_linked = True
bpy.ops.wm.save_mainfile()
bpy.data.meshes["Near"].name = "Zebra"
bpy.data.materials["Near"].name = "Zebra"
bpy.ops.mesh.primitive_cube_add(size=1)
bpy.context.active_object.data.name = "Added"
copy = bpy.data.meshes["Far"].copy()
bpy.context.scene.collection.objects.link(bpy.data.objects.new("Copy", copy))
import os
os.remove(args[0] + ".glb")
bpy.ops.wm.save_mainfile()
assert os.path.exists(args[0] + ".glb"), "saving did not export"
`, file, zip)
	saved, err := os.ReadFile(file + ".glb")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := imported(t, file+".glb")
	for was, is := range map[string]string{"mesh Near": "mesh Zebra", "material Near": "material Zebra", "mesh Far": "mesh Far", "material Far": "material Far"} {
		if before[was].GUID != after[is].GUID || after[is].GUID.IsZero() {
			t.Errorf("%s had GUID %v, %s has %v", was, before[was].GUID, is, after[is].GUID)
		}
	}
	// Four meshes, two materials and the default one of the added cube.
	if len(after) != 7 {
		t.Errorf("parts %v", slices.Sorted(maps.Keys(after)))
	}
	// The worker makes the same file from what was saved.
	if r := sync(t, l); len(r) != 1 || r[0].Err != nil {
		t.Fatalf("%+v", r)
	}
	if again, err := os.ReadFile(file + ".glb"); err != nil || string(again) != string(saved) {
		t.Errorf("the worker and the add-on wrote different files (%v)", err)
	}
}

func TestBlenderFormats(t *testing.T) {
	blender := program(t, "blender")
	dir := t.TempDir()
	script(t, blender, `
bpy.ops.wm.read_factory_settings(use_empty=True)
bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 1.5))
bpy.ops.object.transform_apply()
bpy.ops.wm.obj_export(filepath=args[0] + "/a.obj")
bpy.ops.export_scene.fbx(filepath=args[0] + "/a.fbx")
bpy.ops.wm.usd_export(filepath=args[0] + "/a.usdc")
bpy.ops.wm.stl_export(filepath=args[0] + "/a.stl")
bpy.ops.wm.ply_export(filepath=args[0] + "/a.ply")
`, dir)
	write(t, dir, "bad.fbx", "not a model")
	write(t, dir, "bad.blend", "not a file")
	l := open(t, link.Config{From: dir, Tools: []link.Tool{&link.Blender{Path: blender}}})
	r := sync(t, l)
	if len(r) != 7 {
		t.Fatalf("%+v", r)
	}
	for _, r := range r {
		if strings.HasPrefix(r.Source, "bad") {
			if r.Err == nil {
				t.Errorf("%s: no error", r.Source)
			}
			continue
		}
		if r.Err != nil {
			t.Errorf("%s: %v", r.Source, r.Err)
			continue
		}
		// One metre a side, and standing 1 m above the ground along +Y,
		// once the node's transform is applied.
		parts, model := imported(t, filepath.Join(dir, r.Output))
		lo, hi := placed(t, parts, model)
		if math.Abs(lo[1]-1) > 1e-3 || math.Abs(hi[1]-2) > 1e-3 || math.Abs(lo[0]+.5) > 1e-3 || math.Abs(hi[2]-.5) > 1e-3 {
			t.Errorf("%s: box from %v to %v", r.Source, lo, hi)
		}
	}
}

// An image beside the .blend converts it again when it changes.
func TestBlenderDependency(t *testing.T) {
	blender := program(t, "blender")
	dir := t.TempDir()
	file := filepath.Join(dir, "a.blend")
	script(t, blender, `
import os
bpy.ops.wm.read_factory_settings(use_empty=True)
def image(path, rgba):
    i = bpy.data.images.new("wood", 4, 4)
    i.generated_color = rgba
    i.filepath_raw, i.file_format = path, "PNG"
    i.save()
    bpy.data.images.remove(i)
image(args[1], (1, 0, 0, 1))
image(args[2], (0, 0, 1, 1))
bpy.ops.mesh.primitive_cube_add(size=1)
m = bpy.data.materials.new("wood")
m.use_nodes = True
node = m.node_tree.nodes.new("ShaderNodeTexImage")
node.image = bpy.data.images.load(args[1])
m.node_tree.links.new(node.outputs["Color"], m.node_tree.nodes["Principled BSDF"].inputs["Base Color"])
bpy.context.active_object.data.materials.append(m)
bpy.ops.wm.save_as_mainfile(filepath=args[0])
`, file, filepath.Join(dir, "wood.png"), filepath.Join(dir, "blue.png"))
	l := open(t, link.Config{From: dir, Tools: []link.Tool{&link.Blender{Path: blender}}})
	if r := sync(t, l); len(r) != 1 || r[0].Err != nil {
		t.Fatalf("%+v", r)
	}
	first, err := os.ReadFile(file + ".glb")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "blue.png"), filepath.Join(dir, "wood.png")); err != nil {
		t.Fatal(err)
	}
	r, err := l.Changed(t.Context(), []string{"wood.png"})
	if err != nil || len(r) != 1 || r[0].Err != nil {
		t.Fatalf("%+v, %v", r, err)
	}
	if second, err := os.ReadFile(file + ".glb"); err != nil || string(first) == string(second) {
		t.Fatalf("the new image did not reach the model (%v)", err)
	}
}

// Cancelling ends Blender, and the next conversion starts another.
func TestBlenderRestarts(t *testing.T) {
	blender := program(t, "blender")
	dir := t.TempDir()
	file := filepath.Join(dir, "a.blend")
	script(t, blender, twoCrates, file)
	b := &link.Blender{Path: blender}
	defer b.Close()
	if _, err := b.Convert(t.Context(), file, file+".glb"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.Convert(ctx, file, file+".glb"); err == nil {
		t.Fatal("no error when cancelled")
	}
	if _, err := b.Convert(t.Context(), file, file+".glb"); err != nil {
		t.Fatal(err)
	}
}

func TestInstallBlenderAddon(t *testing.T) {
	blender := program(t, "blender")
	if err := link.InstallBlenderAddon(t.Context(), blender); err != nil {
		t.Fatal(err)
	}
	script(t, blender, `assert "trogon_link" in bpy.context.preferences.addons, "not enabled"`)
}

func TestInkscape(t *testing.T) {
	p := program(t, "inkscape")
	dir := t.TempDir()
	write(t, dir, "logo.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="8" height="4"><rect width="8" height="4" fill="#f00"/></svg>`)
	l := open(t, link.Config{From: dir, Tools: []link.Tool{link.Inkscape(p, 192)}})
	if r := sync(t, l); len(r) != 1 || r[0].Err != nil {
		t.Fatalf("%+v", r)
	}
	data, err := os.ReadFile(filepath.Join(dir, "logo.svg.png"))
	if err != nil {
		t.Fatal(err)
	}
	rgba, w, h, err := bake.DecodeImage(data, assets.DefaultLimits())
	if err != nil || w != 16 || h != 8 || !slices.Equal(rgba[:4], []byte{255, 0, 0, 255}) {
		t.Fatalf("%dx%d %v, %v", w, h, rgba[:4], err)
	}
}

func TestFFmpeg(t *testing.T) {
	p := program(t, "ffmpeg")
	dir := t.TempDir()
	if out, err := exec.CommandContext(t.Context(), p, "-v", "error", "-f", "lavfi", "-i", "sine=440:duration=0.5", filepath.Join(dir, "a.flac")).CombinedOutput(); err != nil {
		t.Skipf("%v: %s", err, out)
	}
	l := open(t, link.Config{From: dir, Tools: []link.Tool{link.FFmpeg(p)}})
	if r := sync(t, l); len(r) != 1 || r[0].Err != nil {
		t.Fatalf("%+v", r)
	}
	data, err := os.ReadFile(filepath.Join(dir, "a.flac.wav"))
	if err != nil {
		t.Fatal(err)
	}
	if err := (bake.WAVImporter{}).Import(t.Context(), bake.NewImportContext("a.wav", assets.GUID{1}, data, nil, assets.Limits{}, nil)); err != nil {
		t.Fatal(err)
	}
}

// placed returns the box around a model's meshes where its nodes put them.
func placed(t *testing.T, parts map[string]bake.Output, m *assets.Model) (lo, hi [3]float64) {
	t.Helper()
	lo, hi = [3]float64{1e9, 1e9, 1e9}, [3]float64{-1e9, -1e9, -1e9}
	boxes := map[assets.GUID]assets.AABB{}
	for _, o := range parts {
		if o.Kind != assets.KindMesh {
			continue
		}
		g, mesh, err := assets.DecodeMesh(o.Data, assets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		boxes[g] = mesh.Bounds
	}
	world := make([]mgl32.Mat4, len(m.Nodes))
	for i, n := range m.Nodes {
		r := mgl32.Quat{W: n.Rotation[3], V: mgl32.Vec3(n.Rotation[:3])}
		world[i] = mgl32.Translate3D(n.Translation[0], n.Translation[1], n.Translation[2]).Mul4(r.Mat4()).Mul4(mgl32.Scale3D(n.Scale[0], n.Scale[1], n.Scale[2]))
		if n.Parent >= 0 {
			world[i] = world[n.Parent].Mul4(world[i])
		}
		b, ok := boxes[n.Mesh]
		if !ok {
			continue
		}
		for c := range 8 {
			p := mgl32.Vec3(b.Min)
			for k := range 3 {
				if c>>k&1 == 1 {
					p[k] = b.Max[k]
				}
			}
			p = mgl32.TransformCoordinate(p, world[i])
			for k := range 3 {
				lo[k], hi[k] = min(lo[k], float64(p[k])), max(hi[k], float64(p[k]))
			}
		}
	}
	return lo, hi
}

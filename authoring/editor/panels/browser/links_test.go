package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func linkOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func contents(t *testing.T, r *os.Root, name string) []byte {
	t.Helper()
	data, err := r.ReadFile(name)
	linkOK(t, err)
	return data
}
func linksSnapshot(t *testing.T, r *os.Root) map[string][32]byte {
	t.Helper()
	h := map[string][32]byte{}
	linkOK(t, fs.WalkDir(r.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			h[name] = [32]byte{}
		} else {
			h[name] = sha256.Sum256(contents(t, r, name))
		}
		return nil
	}))
	return h
}

func linkedProject(t *testing.T) (*os.Root, Item, []Item) {
	t.Helper()
	r, png := setup(t)
	linkOK(t, os.CopyFS(r.Name(), os.DirFS("../character/testdata")))
	linkOK(t, r.WriteFile("friend.character", bytes.Replace(contents(t, r, "guide.character"), []byte(`"guide"`), []byte(`"friend"`), 1), 0600))
	linkOK(t, r.MkdirAll("assets/maps", 0700))
	linkOK(t, r.MkdirAll("parts/styles", 0700))
	tex, err := Import(t.Context(), r, "assets/red.png", png)
	linkOK(t, err)
	var items []Item
	for _, name := range []string{"coat", "hat"} {
		m, err := Import(t.Context(), r, "assets/"+name+".material", []byte(fmt.Sprintf(`{"schema_version":1,"textures":{"base_color":{"texture":"%s"}}}`, tex.ID)))
		linkOK(t, err)
		items = append(items, m)
	}
	return r, tex, items
}

func TestProjectLinks(t *testing.T) {
	r, tex, materials := linkedProject(t)
	ctx := t.Context()
	const hair = "parts/hair_a.gltf"
	const next = "parts/styles/curly.gltf"
	const moved = "assets/maps/warm.png"
	old := linksSnapshot(t, r)
	graph, err := Inspect(ctx, r)
	linkOK(t, err)
	if len(graph.Broken) != 0 || len(graph.Consumers[hair]) != 2 || len(graph.Consumers[tex.Path]) != 2 || !slices.Contains(graph.Orphans, "parts/hair_b.gltf") {
		t.Fatal(graph.Broken, graph.Consumers[hair], graph.Orphans)
	}
	review, err := ReviewMove(ctx, r, tex.Path, moved)
	linkOK(t, err)
	part, err := ReviewMove(ctx, r, hair, next)
	linkOK(t, err)
	if len(review.Links) != 2 || len(review.Rewrites) != 0 || !review.Sidecar || len(part.Links) != 2 || !slices.Equal(part.Rewrites, []string{"friend.character", "guide.character"}) {
		t.Fatal(review, part)
	}
	if !maps.Equal(old, linksSnapshot(t, r)) {
		t.Fatal("review mutated project")
	}
	linkOK(t, ConfirmMove(ctx, r, tex.Path, moved, review.Token))
	linkOK(t, ConfirmMove(ctx, r, hair, next, part.Token))
	for _, name := range []string{tex.Path, tex.Path + ".meta", hair} {
		if _, err := r.Lstat(name); !os.IsNotExist(err) {
			t.Fatal(name, err)
		}
	}
	now := linksSnapshot(t, r)
	if old[tex.Path] != now[moved] || old[tex.Path+".meta"] != now[moved+".meta"] || old[hair] != now[next] {
		t.Fatal("move changed source bytes")
	}
	// Copy only authored files into a new project before the first bake.
	dir := t.TempDir()
	linkOK(t, os.CopyFS(dir, r.FS()))
	clean, err := os.OpenRoot(dir)
	linkOK(t, err)
	defer clean.Close()
	g, err := Inspect(ctx, clean)
	linkOK(t, err)
	if len(g.Broken) > 0 || len(g.Consumers[next]) != 2 || len(g.Consumers[moved]) != 2 {
		t.Fatal(g.Broken)
	}
	b, err := bake.Open(bake.Config{Root: filepath.Join(dir, "assets")})
	linkOK(t, err)
	defer b.Close()
	for _, item := range materials {
		if old[item.Path] != now[item.Path] || len(g.Direct[item.Path]) != 1 || g.Direct[item.Path][0].Target != moved {
			t.Fatal("binding changed", item.Path)
		}
		data, err := b.Open(ctx, item.ID)
		linkOK(t, err)
		id, mat, err := assets.DecodeMaterial(data, assets.DefaultLimits())
		linkOK(t, err)
		if id != item.ID || !slices.Equal(mat.Dependencies(), []assets.GUID{tex.ID}) {
			t.Fatal(id, mat.Dependencies())
		}
		if _, err := b.Open(ctx, tex.ID); err != nil {
			t.Fatal(err)
		}
		t.Log(item.Path, "baked with", moved, tex.ID)
	}
	for _, name := range part.Rewrites {
		p, err := character.Parse(contents(t, clean, name))
		linkOK(t, err)
		a, err := character.Assemble(clean.FS(), p)
		linkOK(t, err)
		slot, ok := a.Slot("hair")
		if !ok || slot.ID != next+"#HairA" || a.Sources[next] != old[hair] {
			t.Fatal(slot)
		}
		t.Log(name, "assembled with", slot.ID)
	}
}

func TestMoveReview(t *testing.T) {
	r, tex, _ := linkedProject(t)
	const dest = "assets/maps/pink.png"
	p, err := ReviewMove(t.Context(), r, tex.Path, dest)
	linkOK(t, err)
	linkOK(t, r.WriteFile("assets/new.png", contents(t, r, tex.Path), 0600))
	linkOK(t, r.WriteFile("assets/new.material", contents(t, r, "assets/coat.material"), 0600))
	before := linksSnapshot(t, r)
	if err := ConfirmMove(t.Context(), r, p.From, p.To, p.Token); !errors.Is(err, document.ErrExternal) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := ConfirmMove(ctx, r, p.From, p.To, p.Token); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, bad := range []string{"../a.png", "assets/../b.png", "assets/hat.material", "assets/NEW.png", "assets/maps/a#1.png", "parts/hair.png", "assets/.hidden.png"} {
		if _, err := ReviewMove(t.Context(), r, tex.Path, bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if !maps.Equal(before, linksSnapshot(t, r)) {
		t.Fatal("stale or cancelled move wrote project")
	}
}
func TestMoveRollback(t *testing.T) {
	r, _, _ := linkedProject(t)
	work, err := planMove(t.Context(), r, new(inspector), "parts/hair_a.gltf", "parts/styles/short.gltf")
	linkOK(t, err)
	before := linksSnapshot(t, r)
	// Fail the second consumer's publication guard after the first rename.
	work.edits[1].before = []byte("stale")
	if err := work.commit(t.Context(), r); !errors.Is(err, document.ErrExternal) {
		t.Fatal(err)
	}
	if !maps.Equal(before, linksSnapshot(t, r)) {
		t.Fatal("incomplete rollback")
	}
}
func TestMovePaths(t *testing.T) {
	r, png := setup(t)
	linkOK(t, r.MkdirAll("models", 0700))
	write := func(name, s string) { linkOK(t, r.WriteFile(name, []byte(s), 0600)) }
	write("kit.gltf", `{"asset":{"version":"2.0"},"images":[{"uri":"map.png"},{"uri":"data:x,hi"}],"extras":{"uri":"map.png","value":1.00}}`)
	linkOK(t, r.WriteFile("map.png", png, 0600))
	write("draw.wgsl", "#include \"lighting.wgsl\"\r\n")
	write("lighting.wgsl", "// ok")
	write("trogon.project.json", `{"game_scene":"map.scene","startup":{"scenes":["map.scene"]}}`)
	write("map.scene", `{"schema_version":1,"entities":[]}`)
	bin := glbtest.Cube()
	chunk, err := glbJSON(bin)
	linkOK(t, err)
	origBin := bytes.Clone(bin[20+len(chunk):])
	oldJSON := bytes.TrimSpace(chunk)
	newJSON := append([]byte(`{"buffers_extra":0,`), oldJSON[1:]...)
	newJSON = bytes.Replace(newJSON, []byte(`"images":[`), []byte(`"images":[{"uri":"map.png"},`), 1)
	for len(newJSON)%4 != 0 {
		newJSON = append(newJSON, ' ')
	}
	bin = append(append(bin[:20], newJSON...), origBin...)
	binary.LittleEndian.PutUint32(bin[8:], uint32(len(bin)))
	binary.LittleEndian.PutUint32(bin[12:], uint32(len(newJSON)))
	linkOK(t, r.WriteFile("kit.glb", bin, 0600))
	move := func(from, to string) {
		p, err := ReviewMove(t.Context(), r, from, to)
		linkOK(t, err)
		linkOK(t, ConfirmMove(t.Context(), r, from, to, p.Token))
	}
	move("map.png", "models/new.png")
	changed := contents(t, r, "kit.glb")
	body, err := glbJSON(changed)
	linkOK(t, err)
	if !bytes.Contains(body, []byte("models/new.png")) || !bytes.Equal(changed[20+len(body):], origBin) {
		t.Fatal("GLB binding or binary payload changed incorrectly")
	}
	move("kit.gltf", "models/kit.gltf")
	move("lighting.wgsl", "models/lighting.wgsl")
	move("map.scene", "models/map.scene")
	if data := string(contents(t, r, "models/kit.gltf")); !strings.Contains(data, `"uri":"new.png"`) || !strings.Contains(data, `"extras":{"uri":"map.png","value":1.00}`) {
		t.Fatal(data)
	}
	if string(contents(t, r, "draw.wgsl")) != "#include \"models/lighting.wgsl\"\r\n" || bytes.Count(contents(t, r, "trogon.project.json"), []byte("models/map.scene")) != 2 {
		t.Fatal("unresolved paths")
	}
}
func TestLinkProblems(t *testing.T) {
	r, tex, _ := linkedProject(t)
	linkOK(t, r.Remove(tex.Path))
	linkOK(t, r.Remove("parts/hair_a.gltf"))
	graph, err := Inspect(t.Context(), r)
	linkOK(t, err)
	if len(graph.Broken) != 5 {
		t.Fatal(graph.Broken)
	}
	for _, p := range graph.Broken {
		t.Log(p.String())
	}
}

func TestLinkSourceIdentity(t *testing.T) {
	r, tex, _ := linkedProject(t)
	p, err := ReviewMove(t.Context(), r, tex.Path, "assets/maps/Red.png")
	linkOK(t, err)
	side := tex.Path + bake.MetaExt
	linkOK(t, r.WriteFile(side, append(contents(t, r, side), '\n'), 0600))
	before := linksSnapshot(t, r)
	if err := ConfirmMove(t.Context(), r, p.From, p.To, p.Token); !errors.Is(err, document.ErrExternal) || !maps.Equal(before, linksSnapshot(t, r)) {
		t.Fatal("sidecar changed after review", err)
	}
	name := "guide.character"
	linkOK(t, r.WriteFile(name, bytes.Replace(contents(t, r, name), []byte("#HairA"), []byte("#MissingNode"), 1), 0600))
	g, err := Inspect(t.Context(), r)
	linkOK(t, err)
	if len(g.Broken) != 1 || g.Broken[0].Path != name || !strings.Contains(g.Broken[0].Msg, "#MissingNode") {
		t.Fatal(g.Broken)
	}
	if err := r.Symlink("maps", "assets/alias"); err == nil {
		if _, err := ReviewMove(t.Context(), r, tex.Path, "assets/alias/new.png"); err == nil {
			t.Fatal("accepted symlink directory")
		}
	}
}

func TestLinkSubasset(t *testing.T) {
	r, _ := setup(t)
	src := glbtest.Cube()
	model, err := Import(t.Context(), r, "cube.glb", src)
	linkOK(t, err)
	in := bake.NewImportContext(model.Path, model.ID, src, nil, assets.DefaultLimits(), nil)
	linkOK(t, (bake.GLTFImporter{}).Import(t.Context(), in))
	var mesh assets.GUID
	for _, o := range in.Outputs() {
		if o.Kind == assets.KindMesh {
			mesh = o.GUID
			break
		}
	}
	if mesh.IsZero() {
		t.Fatal("no mesh output")
	}
	scene := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"gfx.mesh_instance":{"mesh":"%s"},"world.name":{"text":"%s"}}}]}`, assets.NewGUID(), mesh, assets.NewGUID())
	linkOK(t, r.WriteFile("room.scene", []byte(scene), 0600))
	p, err := ReviewMove(t.Context(), r, model.Path, "block.glb")
	linkOK(t, err)
	if len(p.Links) != 1 || p.Links[0].GUID != mesh || len(p.Rewrites) != 0 {
		t.Fatal(p)
	}
	linkOK(t, ConfirmMove(t.Context(), r, p.From, p.To, p.Token))
	g, err := Inspect(t.Context(), r)
	linkOK(t, err)
	if len(g.Broken) > 0 || len(g.Consumers["block.glb"]) != 1 || string(contents(t, r, "room.scene")) != scene {
		t.Fatal(g.Broken, g.Consumers)
	}
}

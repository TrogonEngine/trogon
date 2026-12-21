package studio

import (
	"errors"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/core"
	store "github.com/trogonengine/core/world"
	"github.com/trogonengine/editor/browser"
)

func TestAssetPanelFiles(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := core.NewApp(store.New(), previewTypes{})
	must(a.Start())
	defer func() { must(a.Shutdown()) }()
	s := &studio{root: t.TempDir(), path: "level.scene"}
	must(os.CopyFS(s.root, os.DirFS("../character/testdata")))
	must(os.Mkdir(filepath.Join(s.root, "assets"), 0o755))
	must(s.Init(a))
	group := core.NewTaskGroup(t.Context(), "studio.library", nil)
	defer func() { must(group.Shutdown(5 * time.Second)) }()
	s.library = &library{group: group}
	size := image.Pt(1280, 800)
	find := func(field string) (button, bool) {
		s.paint(size)
		for _, b := range s.buttons {
			if b.field == "assets/"+field {
				return b, true
			}
		}
		return button{}, false
	}
	click := func(field string) {
		t.Helper()
		b, ok := find(field)
		if !ok || b.disabled || !b.bounds.In(image.Rectangle{Max: size}) {
			t.Fatal("cannot press", field, ok, b.bounds, s.assetPanel.note)
		}
		s.hit(center(b.bounds), size, false)
	}
	wait := func() {
		t.Helper()
		limit := time.Now().Add(20 * time.Second)
		for s.assetPanel.done != nil && time.Now().Before(limit) {
			s.pollAssetPanel()
			time.Sleep(time.Millisecond)
		}
		if s.assetPanel.done != nil || s.assetPanel.problem {
			t.Fatal(s.assetPanel.note)
		}
	}
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(s.root, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		return err == nil
	}
	capture := func(name string) {
		s.paint(size)
		if out := os.Getenv("TROGON_LINKS_OUT"); out != "" {
			f, err := os.Create(filepath.Join(out, name+".png"))
			must(err)
			must(png.Encode(f, s.layer))
			must(f.Close())
		}
	}
	click("open")
	wait()
	ui := s.assetPanel

	// Previews are drawn on a worker: the frame that asks only sees a
	// placeholder, and a later one the picture.
	s.paint(size)
	first := ui.file
	if !strings.HasSuffix(first, ".gltf") || len(ui.want) == 0 {
		t.Fatal(first, ui.want)
	}
	s.pollAssetPanel()
	if th := ui.thumbs[first]; th == nil || !th.pending || th.img != nil {
		t.Fatal("the preview was not left to a worker", th)
	}
	thumb := func(name string) *image.RGBA {
		t.Helper()
		limit := time.Now().Add(20 * time.Second)
		for time.Now().Before(limit) {
			s.paint(size)
			s.pollAssetPanel()
			if th := ui.thumbs[name]; th != nil && th.img != nil && !th.pending && !th.stale {
				return th.img
			}
			if th := ui.thumbs[name]; th != nil && th.none && !th.pending {
				t.Fatal("no preview for", name)
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("no preview for", name)
		return nil
	}
	// A model with meshes draws; an animation-only one shows its kind.
	for limit := time.Now().Add(20 * time.Second); ui.thumbs[first].pending && time.Now().Before(limit); time.Sleep(time.Millisecond) {
		s.pollAssetPanel()
	}
	if th := ui.thumbs[first]; th.pending || th.img == nil && !th.none {
		t.Fatal("the first preview did not finish", th)
	}
	ui.selectFile("parts/body.gltf")
	thumb("parts/body.gltf")

	// Import a texture and a model from outside the project.
	click("import")
	if !ui.importing || ui.into != "assets" {
		t.Fatal(ui.importing, ui.into)
	}
	files, err := filepath.Abs("../browser/testdata/import")
	must(err)
	for _, r := range filepath.Join(files, "checker.png") + string(filepath.ListSeparator) + filepath.Join(files, "tri.gltf") {
		s.assetText(r)
	}
	capture("import")
	click("import-start")
	wait()
	if ui.importing || ui.file != "assets/tri.gltf" || !exists("assets/checker.png.meta") || !exists("assets/tri.gltf.meta") || !exists("assets/buffers/tri.bin") {
		t.Fatal(ui.note, ui.file)
	}
	if img := thumb("assets/tri.gltf"); img.Bounds().Dx() != browser.Size {
		t.Fatal(img.Bounds())
	}
	tex, ok := ui.item("assets/checker.png")
	if !ok || tex.ID.IsZero() {
		t.Fatal(tex)
	}
	thumb("assets/checker.png")

	// Duplicate: a new GUID beside the original.
	ui.selectFile(tex.Path)
	click("duplicate")
	wait()
	cp, ok := ui.item("assets/checker copy.png")
	if ui.file != cp.Path || !ok || cp.ID.IsZero() || cp.ID == tex.ID || cp.Importer != tex.Importer {
		t.Fatal(ui.file, cp, ui.note)
	}
	thumb(cp.Path)
	capture("previews")

	// A part a preset uses stays.
	ui.selectFile("parts/hair_a.gltf")
	click("delete")
	if !ui.problem || !strings.Contains(ui.note, "Used by") || !exists("parts/hair_a.gltf") || ui.done != nil {
		t.Fatal(ui.note)
	}

	// The copy goes to the trash, and Undo brings it back.
	ui.selectFile(cp.Path)
	click("delete")
	wait()
	if exists(cp.Path) || len(ui.trash) != 1 || ui.file == cp.Path {
		t.Fatal(ui.note, ui.trash)
	}
	if !strings.HasPrefix(ui.trash[0].Path, ".trash-") || !exists(ui.trash[0].Path) || !exists(ui.trash[0].Path+".meta") {
		t.Fatal(ui.trash)
	}
	capture("trash")
	click("undo")
	wait()
	back, ok := ui.item(cp.Path)
	if !ok || back != cp || ui.file != cp.Path || len(ui.trash) != 0 {
		t.Fatal(back, ui.note)
	}
	if _, ok := find("undo"); ok {
		t.Fatal("undo after the last restore")
	}
	click("close")
	if s.assetPanel != nil || s.scene.Document.Dirty() {
		t.Fatal("asset panel did not close cleanly")
	}
}

func TestImportPaths(t *testing.T) {
	sep := string(filepath.ListSeparator)
	got := importPaths("file:///tmp/a%20b.png\n /tmp/c.gltf" + sep + "/tmp/d.png \n\n")
	want := []string{filepath.FromSlash("/tmp/a b.png"), "/tmp/c.gltf", "/tmp/d.png"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatal(got)
	}
}

// TestDropImport: files dropped on the window open the asset panel and
// are imported once its scan is done.
func TestDropImport(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := core.NewApp(store.New(), previewTypes{})
	must(a.Start())
	defer func() { must(a.Shutdown()) }()
	s := &studio{root: t.TempDir(), path: "level.scene"}
	must(os.CopyFS(s.root, os.DirFS("../character/testdata")))
	must(s.Init(a))
	group := core.NewTaskGroup(t.Context(), "studio.library", nil)
	defer func() { must(group.Shutdown(5 * time.Second)) }()
	s.library = &library{group: group}
	src, err := filepath.Abs("../browser/testdata/import/checker.png")
	must(err)

	s.dropped = []string{src}
	s.importDropped()
	if s.assetPanel == nil {
		t.Fatal("a drop did not open the asset panel")
	}
	limit := time.Now().Add(20 * time.Second)
	for (len(s.dropped) > 0 || s.assetPanel.done != nil) && time.Now().Before(limit) {
		s.pollAssetPanel()
		s.importDropped()
		time.Sleep(time.Millisecond)
	}
	if len(s.dropped) > 0 || s.assetPanel.done != nil || s.assetPanel.problem {
		t.Fatal("drop not imported:", s.assetPanel.note)
	}
	if _, err := os.Stat(filepath.Join(s.root, "checker.png.meta")); err != nil {
		t.Fatal("dropped texture not imported:", err, s.assetPanel.note)
	}

	// While the panel cannot open (here a viewport drag), the drop is refused, not kept for later.
	s.closeAssets()
	s.drag = &drag{}
	s.dropped = []string{src}
	s.importDropped()
	if s.assetPanel != nil || s.dropped != nil {
		t.Fatal("a drop during a drag was kept or opened the panel")
	}
}

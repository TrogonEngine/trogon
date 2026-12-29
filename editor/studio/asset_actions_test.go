package studio

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/editor/browser"
	"github.com/trogonengine/trogon/editor/material"
)

func TestAssetPanelFiles(t *testing.T) {
	s := newAssetStudio(t)
	s.click("assets/open")
	s.wait()
	ui := s.assetPanel

	// Pictures are drawn on a worker: the frame that asks only sees a
	// placeholder, and a later one the picture.
	ui.show("parts/body.gltf")
	s.paint(s.size)
	if len(ui.want) == 0 {
		t.Fatal("nothing wants a picture")
	}
	first := ui.want[0]
	s.pollAssetPanel()
	if th := ui.thumbs[first]; th == nil || !th.pending || th.img != nil {
		t.Fatal("the picture was not left to a worker", th)
	}
	thumb := func(name string) *image.RGBA {
		t.Helper()
		ui.show(name)
		for limit := time.Now().Add(20 * time.Second); time.Now().Before(limit); time.Sleep(time.Millisecond) {
			s.paint(s.size)
			s.pollAssetPanel()
			th := ui.thumbs[name]
			if th == nil || th.pending || th.stale {
				continue
			}
			if th.none {
				t.Fatal("no picture of ", name)
			}
			if th.img != nil {
				return th.img
			}
		}
		t.Fatal("no picture of ", name)
		return nil
	}
	thumb("parts/body.gltf")
	// Once all are there, the panel asks for no more frames.
	s.paint(s.size)
	for limit := time.Now().Add(20 * time.Second); (len(ui.want) > 0 || ui.thumbsDone != nil || ui.done != nil) && time.Now().Before(limit); time.Sleep(time.Millisecond) {
		s.pollAssetPanel()
		s.paint(s.size)
	}
	done := s.painted
	for range 5 {
		s.pollAssetPanel()
	}
	if s.painted != done || done == (image.Point{}) {
		t.Fatal("the panel goes on drawing", ui.want)
	}

	// Import a texture and a model from outside the project.
	ui.open("assets")
	s.click("assets/import")
	dir, err := filepath.Abs("../browser/testdata/import")
	s.must(err)
	s.sheetEnter(filepath.Join(dir, "checker.png") + string(filepath.ListSeparator) + filepath.Join(dir, "tri.gltf"))
	s.wait()
	if ui.problem || ui.report != nil || ui.file != "assets/tri.gltf" || !s.exists("assets/checker.png.meta") || !s.exists("assets/tri.gltf.meta") || !s.exists("assets/buffers/tri.bin") {
		t.Fatal(ui.note, ui.file, ui.report)
	}
	if img := thumb("assets/tri.gltf"); img.Bounds().Dx() != browser.Size {
		t.Fatal(img.Bounds())
	}
	tex, ok := ui.item("assets/checker.png")
	if !ok || tex.ID.IsZero() {
		t.Fatal(tex)
	}
	thumb(tex.Path)

	// Duplicate: a new GUID beside the original.
	s.click("assets/more")
	s.click("menu/Duplicate")
	s.wait()
	cp, ok := ui.item("assets/checker copy.png")
	if ui.file != cp.Path || !ok || cp.ID.IsZero() || cp.ID == tex.ID || cp.Importer != tex.Importer {
		t.Fatal(ui.file, cp, ui.note)
	}
	thumb(cp.Path)
	s.capture("previews")

	// A part that presets use stays, and they are named.
	ui.show("parts/hair_a.gltf")
	s.click("assets/more")
	s.click("menu/Delete")
	s.wait()
	if s.sheet == nil || !strings.Contains(s.sheet.title, "in use") || !s.exists("parts/hair_a.gltf") {
		t.Fatal(ui.note, s.sheet)
	}
	var users []string
	for _, r := range s.sheet.rows("") {
		if r.do != nil {
			t.Fatal("a file in use can be deleted")
		}
		if !r.heading {
			users = append(users, r.label)
		}
	}
	if !slices.Equal(users, []string{"friend.character", "guide.character"}) {
		t.Fatal(users)
	}
	s.capture("in-use")
	s.closeSheet()

	// The copy goes to the trash after a question, and Undo brings it back.
	ui.show(cp.Path)
	s.askDelete()
	s.wait()
	if !s.exists(cp.Path) {
		t.Fatal("deleted without a question")
	}
	s.click("sheet/foot/Move it to the trash")
	s.wait()
	if s.exists(cp.Path) || len(s.fileSteps) != 1 || len(s.fileSteps[0].trashed) != 1 || ui.file == cp.Path {
		t.Fatal(ui.note, s.fileSteps)
	}
	if gone := s.fileSteps[0].trashed[0].Path; !strings.HasPrefix(gone, ".trash-") || !s.exists(gone) || !s.exists(gone+".meta") {
		t.Fatal(gone)
	}
	s.execute(platform.KeyZ, true) // nothing was edited since the deletion
	s.wait()
	back, ok := ui.item(cp.Path)
	if !ok || back != cp || ui.file != cp.Path || len(s.fileSteps) != 0 {
		t.Fatal(back, ui.note)
	}
	s.click("assets/close")
	if s.assetPanel != nil || s.scene.Document.Dirty() {
		t.Fatal("asset panel did not close cleanly")
	}
}

func TestNewAssets(t *testing.T) {
	s := newAssetStudio(t)
	s.toggleAssets()
	s.wait()
	ui := s.assetPanel
	make := func(what, name string) {
		t.Helper()
		s.click("assets/new")
		s.click("menu/" + what)
		s.sheetEnter(name)
	}
	refused := func(why string) {
		t.Helper()
		if s.sheet == nil || !strings.Contains(s.sheet.problem, why) {
			t.Fatal("not refused: ", s.sheet, ui.note)
		}
		s.closeSheet()
	}
	make("Folder", "Props")
	s.wait()
	if ui.dir != "assets/Props" || !s.exists("assets/Props") {
		t.Fatal(ui.dir, ui.note)
	}
	make("Material", "gold")
	s.wait()
	it, ok := ui.item("assets/Props/gold.material")
	if !ok || it.ID.IsZero() || ui.file != it.Path || ui.problem {
		t.Fatal(it, ui.note)
	}
	if _, err := material.Open(s.root, it.ID); err != nil {
		t.Fatal("the material cannot be read", err)
	}
	data := string(s.read(it.Path))
	make("Material", "GOLD.material")
	refused("exists")
	make("Scene", "cave")
	s.wait()
	if !s.exists("assets/Props/cave.scene") || ui.file != "assets/Props/cave.scene" {
		t.Fatal(ui.file, ui.note)
	}
	make("Scene", "Cave")
	refused("exists")
	ui.open("assets")
	make("Folder", "props")
	refused("exists")
	make("Folder", "../out")
	refused("")
	if string(s.read(it.Path)) != data {
		t.Fatal("a refused name changed a file")
	}
}

// What was not imported stays in sight until it is dismissed.
func TestImportProblems(t *testing.T) {
	s := newAssetStudio(t)
	s.toggleAssets()
	s.wait()
	ui := s.assetPanel
	dir := t.TempDir()
	good, err := filepath.Abs("../browser/testdata/import/checker.png")
	s.must(err)
	broken := filepath.Join(dir, "broken.glb")
	s.must(os.WriteFile(broken, []byte("no model"), 0o600))
	s.importFiles([]string{filepath.Join(dir, "gone.png"), good, broken}, nil)
	s.wait()
	if ui.report == nil || len(ui.report.failed) != 2 || ui.report.total != 3 || !s.exists("assets/checker.png") {
		t.Fatal(ui.report, ui.note)
	}
	if f := ui.report.failed; f[0].name != "gone.png" || !strings.Contains(f[0].why, "no such file") || f[1].name != "broken.glb" || f[1].why == "" {
		t.Fatal(f)
	}
	for _, size := range []image.Point{{X: 1280, Y: 800}, {X: 960, Y: 600}} {
		s.size = size
		s.capture("problems-" + strings.TrimSpace(size.String()))
		for _, field := range []string{"assets/dismiss", "assets/failed"} {
			if b, ok := s.button(field); !ok || !b.bounds.In(s.assetsRect(size)) {
				t.Fatal(size, field, b.bounds)
			}
		}
	}
	// Other work, and closing nothing, keeps it.
	ui.open(".")
	s.assetOp("Reading…", nil)
	s.wait()
	if ui.report == nil {
		t.Fatal("the report went away by itself")
	}
	s.click("assets/failed")
	if s.sheet == nil || len(s.sheet.rows("")) != 2 {
		t.Fatal(s.sheet)
	}
	s.closeSheet()
	s.click("assets/dismiss")
	if ui.report != nil || s.has("assets/dismiss") {
		t.Fatal("still there")
	}
}

// A file that changes while a sheet is open starts a silent scan. What the
// user confirms then still happens.
func TestAssetsDuringScan(t *testing.T) {
	s := newAssetStudio(t)
	s.toggleAssets()
	s.wait()
	scan := func() {
		t.Helper()
		s.assetsChanged()
		s.pollAssetPanel()
		if s.assetPanel.done == nil || s.assetPanel.busy() {
			t.Fatal("no silent scan runs: ", s.assetPanel.note)
		}
	}
	made := func(name string) {
		t.Helper()
		if s.wait(); !s.exists(name) || s.assetPanel.problem {
			t.Error("no ", name, ": ", s.assetPanel.note)
		}
	}
	src, err := filepath.Abs("../browser/testdata/import/checker.png")
	s.must(err)
	s.assetPanel.open("assets")
	scan()
	s.askImport()
	s.sheetEnter(src)
	made("assets/checker.png")
	scan()
	s.askNewAsset("material", ".material")
	s.sheetEnter("red")
	made("assets/red.material")
	s.askNewAsset("folder", "")
	scan()
	s.sheetEnter("props")
	made("assets/props")
	if s.assetPanel.note != "Created assets/props/ and opened it" {
		t.Error(s.assetPanel.note)
	}

	s.assetPanel.open(".")
	s.assetPanel.selectFile("friend.character")
	scan()
	s.click("assets/more")
	s.click("menu/Duplicate")
	made("friend copy.character")
	s.assetPanel.selectFile("friend.character")
	scan()
	s.askMove()
	s.sheetEnter("buddy.character")
	s.wait()
	scan()
	s.click("sheet/foot/Move it")
	made("buddy.character")
	s.assetPanel.selectFile("friend copy.character")
	scan()
	s.askDelete()
	s.wait()
	if s.sheet == nil || s.sheet.name != "delete" {
		t.Fatal("no question before the delete: ", s.assetPanel.note)
	}
	s.closeSheet()
	scan()
	s.showLinks()
	s.wait()
	if s.sheet == nil || s.sheet.name != "links" {
		t.Fatal("no list of links: ", s.assetPanel.note)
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
	s := newAssetStudio(t)
	src, err := filepath.Abs("../browser/testdata/import/checker.png")
	s.must(err)
	s.dropFiles([]string{src}, image.Pt(2, 2), true)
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
	if len(s.dropped) > 0 || s.assetPanel.done != nil || s.assetPanel.problem || !s.exists("assets/checker.png.meta") {
		t.Fatal("drop not imported:", s.assetPanel.note)
	}

	// While the panel cannot open (here a viewport drag), the drop is refused, not kept for later.
	s.closeAssets()
	s.drag = &drag{}
	s.dropFiles([]string{src}, image.Pt(2, 2), true)
	s.importDropped()
	if s.assetPanel != nil || s.dropped != nil {
		t.Fatal("a drop during a drag was kept or opened the panel")
	}
	s.drag = nil
	s.execute(platform.KeyEscape, false)
}

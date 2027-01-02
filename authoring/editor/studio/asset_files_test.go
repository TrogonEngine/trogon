package studio

import (
	"encoding/json/jsontext"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// pictureStudio has pictures in two folders and the panel open on the first.
func pictureStudio(t *testing.T) *assetStudio {
	t.Helper()
	s := newAssetStudio(t)
	for _, dir := range []string{"one", "two"} {
		s.must(os.Mkdir(filepath.Join(s.root, "assets", dir), 0o755))
	}
	root, err := os.OpenRoot(s.root)
	s.must(err)
	defer root.Close()
	for range 4 {
		_, err := browser.ImportFile(t.Context(), root, "assets/one", "../panels/browser/testdata/import/checker.png")
		s.must(err)
	}
	s.toggleAssets()
	s.wait()
	s.assetPanel.open("assets/one")
	return s
}

const (
	pic1 = "assets/one/checker.png"
	pic2 = "assets/one/checker 2.png"
	pic3 = "assets/one/checker 3.png"
	pic4 = "assets/one/checker 4.png"
)

func (s *assetStudio) at(field string) image.Point {
	s.t.Helper()
	b, ok := s.button(field)
	if !ok {
		s.t.Fatal("no button ", field)
	}
	return center(b.bounds)
}

func (s *assetStudio) press(field string, ctrl, shift bool) {
	s.t.Helper()
	at := s.at(field)
	s.access.shift = shift
	s.hit(at, s.size, ctrl)
	s.release()
	s.access.shift = false
}

func (s *assetStudio) picks(want ...string) {
	s.t.Helper()
	got := s.assetPanel.picks()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		s.t.Fatal("selected ", got, " not ", want)
	}
}

func (s *assetStudio) drag2(from, to string) {
	s.t.Helper()
	a, b := s.at(from), s.at(to)
	s.hit(a, s.size, false)
	s.dragTo(a.Add(image.Pt(9, 0)), s.size)
	s.dragTo(b, s.size)
}

func TestSelectSeveralAssets(t *testing.T) {
	s := pictureStudio(t)
	s.click("assets/file/" + pic1)
	s.press("assets/file/"+pic3, true, false)
	s.picks(pic1, pic3)
	s.press("assets/file/"+pic1, true, false)
	s.picks(pic3)
	s.click("assets/file/" + s.assetPanel.entries()[0].path)
	s.press("assets/file/"+s.assetPanel.entries()[2].path, false, true)
	if n := len(s.assetPanel.picks()); n != 3 {
		t.Fatal(n)
	}
	s.capture("several")
	// A click on one of them selects it alone, a right click keeps all.
	s.assetMenuAt(s.at("assets/file/" + pic2))
	if s.menu == nil || len(s.assetPanel.picks()) != 3 {
		t.Fatal("the menu dropped the selection")
	}
	s.closeMenu()
	s.click("assets/file/" + pic2)
	s.picks(pic2)
	// The keyboard has it as well.
	s.controlOrder()
	first := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == "assets/file/"+pic4 })
	s.access.focus = s.controlID(s.buttons[first])
	s.controlKey(platform.KeySpace, false, false)
	s.picks(pic2, pic4)
	s.leaveControls()
	s.click("assets/more")
	s.click("menu/Select all files here")
	s.picks(pic1, pic2, pic3, pic4)
	s.assetPanel.open("assets/two")
	s.picks()
}

func TestMoveSeveralAssets(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	it, _ := ui.item(pic1)
	s.assetKeep.Favourites = []string{pic1}
	s.click("assets/file/" + pic1)
	s.press("assets/file/"+pic2, true, false)
	s.drag2("assets/file/"+pic1, "assets/tree/assets/two")
	if d := s.assetDrag(); d == nil || d.folder != "assets/two" || len(d.files) != 2 {
		t.Fatal(d)
	}
	s.capture("move-drag")
	s.release()
	s.wait()
	if !s.exists("assets/two/checker.png.meta") || !s.exists("assets/two/checker 2.png") || s.exists(pic1) || s.exists(pic1+".meta") {
		t.Fatal(ui.note)
	}
	if now, _ := ui.item("assets/two/checker.png"); now.ID != it.ID {
		t.Fatal("the GUID changed, so scenes lose the file")
	}
	s.picks("assets/two/checker.png", "assets/two/checker 2.png")
	if !slices.Equal(s.assetKeep.Favourites, []string{"assets/two/checker.png"}) || len(s.fileSteps) != 1 {
		t.Fatal(s.assetKeep.Favourites, s.fileSteps)
	}
	s.execute(platform.KeyZ, true) // one step
	s.wait()
	if !s.exists(pic1) || !s.exists(pic2+".meta") || s.exists("assets/two/checker.png") || len(s.fileSteps) != 0 || s.assetKeep.Favourites[0] != pic1 {
		t.Fatal(ui.note)
	}

	// Drops on the path and on a folder tile, and a drop beside them.
	s.drag2("assets/file/"+pic3, "assets/crumb/assets")
	s.release()
	s.wait()
	if !s.exists("assets/checker 3.png") {
		t.Fatal(ui.note)
	}
	ui.open("assets")
	s.drag2("assets/file/assets/checker 3.png", "assets/folder/assets/one")
	s.release()
	s.wait()
	if !s.exists(pic3) {
		t.Fatal(ui.note)
	}
	ui.open("assets/one")
	n := len(s.fileSteps)
	s.drag2("assets/file/"+pic3, "assets/file/"+pic4)
	s.release()
	if ui.done != nil || !s.exists(pic3) || len(s.fileSteps) != n {
		t.Fatal("moved without a folder")
	}
}

// Ctrl+Z while files are being changed takes that change back once it is
// done, and leaves the older ones in the list.
func TestUndoWhileFilesChange(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	remove := func(name string) {
		t.Helper()
		it, ok := ui.item(name)
		if !ok {
			t.Fatal("no", name)
		}
		s.deleteAssets([]browser.Item{it})
	}
	// Nothing was changed before: the key is for the files, not the scene.
	remove(pic1)
	if s.execute(platform.KeyZ, true); !ui.busy() {
		t.Fatal("no job runs")
	}
	s.wait()
	if !s.exists(pic1) || len(s.fileSteps) != 0 {
		t.Fatal(ui.note, s.fileSteps)
	}

	remove(pic1)
	s.wait()
	remove(pic2)
	s.execute(platform.KeyZ, true)
	s.wait()
	if s.exists(pic1) || !s.exists(pic2) || len(s.fileSteps) != 1 || s.fileSteps[0].trashed[0].Item.Path != pic1 {
		t.Fatal("the older deletion was taken back", ui.note, s.fileSteps)
	}
	s.execute(platform.KeyZ, true)
	s.wait()
	if !s.exists(pic1) || len(s.fileSteps) != 0 {
		t.Fatal(ui.note, s.fileSteps)
	}

	// Twice at once, and the third time it is the turn of the scene.
	remove(pic1)
	s.wait()
	remove(pic2)
	s.execute(platform.KeyZ, true)
	s.execute(platform.KeyZ, true)
	s.wait()
	if !s.exists(pic1) || !s.exists(pic2) || len(s.fileSteps) != 0 {
		t.Fatal(ui.note, s.fileSteps)
	}

	// An edit of the scene after the deletion comes first.
	remove(pic1)
	id, err := s.add(func(p vec) vec { return p })
	s.must(err)
	s.refresh(id)
	n := len(s.nodes)
	s.execute(platform.KeyZ, true)
	if len(s.nodes) != n-1 {
		t.Fatal("the edit stayed", s.status)
	}
	s.wait()
	if s.exists(pic1) || len(s.fileSteps) != 1 {
		t.Fatal(ui.note)
	}
}

// Everything that is asked for during one scan happens, in that order.
func TestSeveralFileRequestsDuringScan(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	scan := func() {
		t.Helper()
		s.assetsChanged()
		s.pollAssetPanel()
		if ui.done == nil || ui.busy() {
			t.Fatal("no silent scan runs")
		}
	}
	scan()
	s.moveInto([]string{pic1}, "assets/two")
	s.moveInto([]string{pic2}, "assets/two")
	it, _ := ui.item(pic3)
	s.deleteAssets([]browser.Item{it})
	s.wait()
	if s.exists(pic1) || s.exists(pic2) || s.exists(pic3) || !s.exists("assets/two/checker.png") || !s.exists("assets/two/checker 2.png") || len(s.fileSteps) != 3 {
		t.Fatal(ui.note, s.fileSteps)
	}

	// One that fails says so, also after the next one went well.
	scan()
	s.moveInto([]string{pic4}, "assets/none")
	s.moveInto([]string{"assets/two/checker.png"}, "assets/one")
	s.wait()
	if !s.exists(pic4) || !s.exists(pic1) || ui.problem || !strings.Contains(s.failed, "Nothing was moved") {
		t.Fatal(ui.note, s.failed)
	}
}

func TestMoveSeveralRefused(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	still := func(why string) {
		t.Helper()
		if !ui.problem || !strings.Contains(ui.note, why) || !s.exists(pic1) || !s.exists(pic2) || len(s.fileSteps) != 0 {
			t.Fatal(ui.note)
		}
	}
	s.must(os.WriteFile(filepath.Join(s.root, "assets/two/checker 2.png"), nil, 0o600))
	s.moveInto([]string{pic1, pic2}, "assets/two")
	s.wait()
	still("checker 2.png")
	s.moveInto([]string{pic1, pic2}, "parts")
	s.wait()
	still("stay in assets/")
	s.must(os.Symlink(t.TempDir(), filepath.Join(s.root, "assets", "out")))
	s.moveInto([]string{pic1, pic2}, "assets/out")
	s.wait()
	still("link")

	s.must(os.Remove(filepath.Join(s.root, "assets/two/checker 2.png")))
	s.moveInto([]string{pic1, "level.scene"}, "assets/two")
	still("level.scene")
}

func TestDeleteSeveralAssets(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	ui.mark([]string{pic1, pic2, pic3})
	s.click("assets/delete")
	s.wait()
	if !s.exists(pic1) || s.sheet == nil {
		t.Fatal("no question", ui.note)
	}
	s.capture("delete-several")
	s.click("sheet/foot/Move them to the trash")
	s.wait()
	if s.exists(pic1) || s.exists(pic3+".meta") || !s.exists(pic4) || len(s.fileSteps) != 1 {
		t.Fatal(ui.note)
	}
	s.execute(platform.KeyZ, true)
	s.wait()
	if !s.exists(pic1) || !s.exists(pic3+".meta") || len(s.fileSteps) != 0 {
		t.Fatal(ui.note)
	}
	s.picks(pic1, pic2, pic3)

	// One that is in use keeps all of them.
	ui.mark([]string{pic1, "parts/hair_a.gltf"})
	s.askDelete()
	s.wait()
	if s.sheet == nil || !strings.Contains(s.sheet.title, "in use") || !s.exists(pic1) {
		t.Fatal(ui.note)
	}
	for _, r := range s.sheet.rows("") {
		if r.do != nil {
			t.Fatal("a file in use can be deleted")
		}
	}
}

func TestFolderTree(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	if !s.has("assets/tree/assets/two") {
		t.Fatal("no folders at the left")
	}
	s.click("assets/tree/assets/two")
	if ui.dir != "assets/two" {
		t.Fatal(ui.dir)
	}
	s.click("assets/turn/assets")
	if s.has("assets/tree/assets/two") {
		t.Fatal("it did not close")
	}
	s.capture("tree")
	s.click("assets/tree-switch")
	if s.has("assets/tree/assets") {
		t.Fatal("it did not fold")
	}
	s.assetKeep.Tree = treeAuto
	s.size = image.Pt(960, 600)
	if s.has("assets/tree/assets") {
		t.Fatal("a narrow panel shows it by itself")
	}
	s.capture("narrow")
	s.click("assets/tree-switch")
	if !s.has("assets/tree/assets") {
		t.Fatal("the person cannot open it")
	}
	s.capture("narrow-tree")
}

func TestAssetViews(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	s.must(os.WriteFile(filepath.Join(s.root, "assets/one/big.wgsl"), make([]byte, 5000), 0o600))
	old := time.Now().Add(-48 * time.Hour)
	s.must(os.Chtimes(filepath.Join(s.root, pic3), old, old))
	s.assetsChanged()
	s.wait()
	for i, name := range []string{"large", "list"} {
		s.click("assets/view")
		s.click("menu/" + assetModes[i+1].name)
		s.capture(name)
		if !s.has("assets/file/" + pic2) {
			t.Fatal(name)
		}
	}
	first := func() string { return ui.entries()[0].path }
	s.click("assets/sort/size")
	if first() != "assets/one/big.wgsl" {
		t.Fatal(first())
	}
	s.click("assets/sort/size")
	if first() == "assets/one/big.wgsl" {
		t.Fatal("the order did not turn around")
	}
	s.click("assets/sort/changed")
	s.click("assets/sort/changed")
	if first() != pic3 {
		t.Fatal(first())
	}
	s.capture("list-sorted")
}

func TestTechnicalFiles(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	s.must(os.WriteFile(filepath.Join(s.root, project.SettingsFile), []byte("{}"), 0o600))
	s.must(os.WriteFile(filepath.Join(s.root, "mesh.bin"), nil, 0o600))
	s.assetsChanged()
	s.wait()
	ui.open(".")
	if s.has("assets/file/" + project.SettingsFile) {
		t.Fatal("shows technical files")
	}
	s.click("assets/view")
	s.click("menu/Show technical files")
	if !s.has("assets/file/" + project.SettingsFile) {
		t.Fatal("hides technical files", s.paths())
	}
}

func TestAssetKeep(t *testing.T) {
	s := pictureStudio(t)
	s.userDir = t.TempDir()
	ui := s.assetPanel
	ui.selectFile(pic2)
	s.click("assets/more")
	s.click("menu/Add to favourites")
	s.assetKeep.Mode = listMode
	s.usedAsset(pic1, pic3)
	ui.showKind(recentKind)
	if got := s.paths(); !slices.Equal(got, []string{pic3, pic1}) {
		t.Fatal(got)
	}
	s.capture("recent")
	// Another start of Studio finds it, and the project has nothing of it.
	s.assetKeep = assetKeep{}
	s.closeAssets()
	s.toggleAssets()
	s.wait()
	ui = s.assetPanel
	ui.showKind(favouriteKind)
	if got := s.paths(); !slices.Equal(got, []string{pic2}) || s.assetKeep.Mode != listMode {
		t.Fatal(got)
	}
	if s.exists("assets-panel.json") {
		t.Fatal("it is in the project")
	}
	// A damaged file stays as it is.
	s.must(os.WriteFile(s.assetKeepPath(), []byte("{oh"), 0o600))
	s.assetKeep = assetKeep{}
	s.loadAssetKeep()
	s.usedAsset(pic1)
	if data, _ := os.ReadFile(s.assetKeepPath()); string(data) != "{oh" || !strings.Contains(s.status, "favourite") {
		t.Fatal(string(data), s.status)
	}
}

// quiet is a sound output that keeps what it should play.
type quiet struct {
	err    error
	fill   func([]float32)
	closed chan bool
}

func (q *quiet) Start(_ audio.Format, fill func([]float32)) error { q.fill = fill; return q.err }
func (q *quiet) Reconfigure(audio.Format) error                   { return nil }
func (q *quiet) Lost() bool                                       { return false }
func (q *quiet) Close() error                                     { close(q.closed); return nil }

func TestHearSound(t *testing.T) {
	const voice = "audio/greet.ogg"
	s := newAssetStudio(t)
	s.toggleAssets()
	s.wait()
	ui := s.assetPanel
	ui.open("audio")
	var q *quiet
	var fails error
	s.soundOut = func() audio.Device { q = &quiet{err: fails, closed: make(chan bool)}; return q }
	starts := func() {
		t.Helper()
		until := time.Now().Add(10 * time.Second)
		for s.sound != nil && !s.sound.open {
			s.pollAssetPanel()
			if time.Now().After(until) {
				t.Fatal("it does not start")
			}
			time.Sleep(time.Millisecond)
		}
	}
	silent := func() {
		t.Helper()
		select {
		case <-q.closed:
		case <-time.After(10 * time.Second):
			t.Fatal("the output is still open")
		}
		if s.sound != nil {
			t.Fatal("still plays")
		}
	}
	play := func() { t.Helper(); s.click("assets/play/" + voice); starts() }

	play()
	if s.sound == nil || ui.file != voice {
		t.Fatal(ui.note)
	}
	s.capture("sound")
	out := make([]float32, 9600)
	q.fill(out)
	if !slices.ContainsFunc(out, func(f float32) bool { return f != 0 }) {
		t.Fatal("silence")
	}
	play() // a second click
	silent()
	play()
	ui.open("parts")
	s.pollAssetPanel()
	silent()
	ui.open("audio")
	play()
	for range 400 { // to the end
		q.fill(out)
	}
	s.pollAssetPanel()
	silent()
	play()
	s.closeAssets()
	silent()

	s.toggleAssets()
	s.wait()
	ui = s.assetPanel
	ui.open("audio")
	s.click("assets/play/" + voice) // stopped before it began
	s.click("assets/play/" + voice)
	silent()
	fails = errors.New("no speakers")
	play()
	silent()
	if !ui.problem || !strings.Contains(ui.note, "no speakers") {
		t.Fatal(ui.note)
	}
	s.soundOut = func() audio.Device { return nil }
	play()
	if s.sound != nil || !ui.problem || !strings.Contains(ui.note, "no sound output") {
		t.Fatal(ui.note)
	}
}

func TestTurnModel(t *testing.T) {
	s := newAssetStudio(t)
	s.toggleAssets()
	s.wait()
	s.assetPanel.show("parts/hair_a.gltf")
	s.click("assets/turn")
	b := s.turning
	if b == nil {
		t.Fatal("no preview")
	}
	settle := func() {
		t.Helper()
		limit := time.Now().Add(20 * time.Second)
		for s.pollAssetPanel(); b.busy; s.pollAssetPanel() {
			if time.Now().After(limit) {
				t.Fatal("no picture")
			}
			time.Sleep(time.Millisecond)
		}
	}
	settle()
	if b.broken != nil || b.img == nil || b.shown != b.want {
		t.Fatal(b.broken)
	}
	s.capture("turn")
	was := b.img
	s.pollAssetPanel()
	if b.busy || b.img != was {
		t.Fatal("it draws without a change")
	}
	at := s.at("menu/turn")
	from := b.want
	s.hit(at, s.size, false)
	s.dragTo(at.Add(image.Pt(60, 20)), s.size)
	s.release()
	if b.want.yaw == from.yaw || b.want.pitch == from.pitch || s.menu == nil {
		t.Fatal(b.want)
	}
	s.scrollAssets(at, -2)
	if b.want.zoom <= from.zoom {
		t.Fatal(b.want)
	}
	settle()
	if b.img == was || b.shown != b.want {
		t.Fatal("no new picture")
	}
	s.execute(platform.KeyEscape, false)
	s.pollAssetPanel()
	if s.turning != nil {
		t.Fatal("it goes on")
	}
}

func TestImportSettings(t *testing.T) {
	s := pictureStudio(t)
	ui := s.assetPanel
	s.userDir = t.TempDir()
	side := s.read(pic1 + ".meta")
	ui.selectFile(pic1)
	it, _ := ui.item(pic1)
	s.click("assets/more")
	s.click("menu/Import settings")
	s.capture("import-settings")
	s.sheetRow("Largest size")
	s.capture("import-size")
	s.sheetRow("512 pixels")
	s.sheet.foot[0].do()
	s.wait()
	// With the colon, because a random GUID can hold 512 too.
	if ui.problem || !strings.Contains(string(s.read(pic1+".meta")), ": 512") || len(s.fileSteps) != 1 {
		t.Fatal(ui.note, string(s.read(pic1+".meta")))
	}
	if now, _ := ui.item(pic1); now.ID != it.ID {
		t.Fatal("another GUID")
	}
	s.execute(platform.KeyZ, true)
	s.wait()
	if strings.Contains(string(s.read(pic1+".meta")), ": 512") || len(s.fileSteps) != 0 {
		t.Fatal(ui.note, string(side))
	}
	if _, err := importNumber("-1", importField{whole: true, hi: 5}); err == nil {
		t.Fatal("took -1")
	}
	if v, err := importNumber(" 0,5", importField{lo: 1e-6, hi: 9}); err != nil || v != "0.5" {
		t.Fatal(v, err)
	}
}

// Every setting and choice that Studio offers is one that the importer takes.
func TestImportFieldsExist(t *testing.T) {
	s := pictureStudio(t)
	root, err := os.OpenRoot(s.root)
	s.must(err)
	defer root.Close()
	tri, err := browser.ImportFile(t.Context(), root, "assets/one", "../panels/browser/testdata/import/tri.gltf")
	s.must(err)
	ogg, err := browser.ImportFile(t.Context(), root, "assets/one", "../panels/character/testdata/audio/greet.ogg")
	s.must(err)
	png, _ := s.assetPanel.item(pic1)
	for _, it := range []browser.Item{tri, ogg, png} {
		fields := importFields(it)
		if len(fields) == 0 {
			t.Fatal(it)
		}
		for _, f := range fields {
			values := []string{f.def}
			for _, c := range f.choices {
				values = append(values, c.value)
			}
			for _, v := range values {
				old, err := browser.ReadImportSettings(root, it)
				s.must(err)
				if _, _, err := browser.Reimport(t.Context(), root, it, old, map[string]jsontext.Value{f.key: jsontext.Value(v)}); err != nil {
					t.Fatal(it.Path, f.key, v, err)
				}
			}
		}
	}
}

func TestNameLines(t *testing.T) {
	s := newAssetStudio(t)
	s.paint(s.size)
	p := painter{e: s.studio, size: s.size, out: s.size}
	for _, name := range []string{"a.png", "blender-crate-old.glb", "averyveryverylongnamewithoutanyspace.png", "Wörter mit Leerzeichen.png", "...", ""} {
		lines := p.nameLines(name, 86)
		if len(lines) > 2 || strings.ReplaceAll(strings.Join(lines, ""), " ", "") != strings.ReplaceAll(name, " ", "") {
			t.Fatal(name, lines)
		}
	}
}

// A move to a folder that sorts first must not look like a copied file.
func TestMovedAssetStaysLoadable(t *testing.T) {
	s, a := placeStudio(t)
	if err := os.MkdirAll(filepath.Join(s.root, "assets", "aaa"), 0o755); err != nil {
		t.Fatal(err)
	}
	it, _ := s.assetPanel.item("assets/crate.glb")
	idle := func() bool { s.pollAssetPanel(); return s.assetPanel.done == nil && !s.assetPanel.outdated }
	s.moveInto([]string{it.Path}, "assets/aaa")
	until(t, s, a, "move", idle)
	if _, err := s.library.Changed(t.Context(), []string{"aaa/crate.glb", "aaa/crate.glb.meta", "crate.glb", "crate.glb.meta"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.library.load(t.Context(), "aaa/crate.glb"); err != nil {
		t.Fatal(err)
	}
}

func TestPlaceSeveralIsOneStep(t *testing.T) {
	s, a := placeStudio(t)
	ui := s.assetPanel
	idle := func() bool { s.pollAssetPanel(); return ui.done == nil && !ui.outdated }
	ui.selectFile("assets/crate.glb")
	s.duplicateAsset()
	until(t, s, a, "copy", idle)
	ui.mark([]string{"assets/crate.glb", ui.file})
	before, revision := len(s.nodes), s.scene.Document.Revision()
	s.useAsset()
	until(t, s, a, "models", func() bool { return len(s.nodes) > before })
	if s.scene.Document.Revision() != revision+1 {
		t.Fatal("not one step")
	}
	s.execute(platform.KeyZ, true)
	if len(s.nodes) != before {
		t.Fatal(len(s.nodes), before)
	}
}

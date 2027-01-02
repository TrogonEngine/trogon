package studio

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// assetStudio is a Studio with the character project, whose files use each
// other, and what drives its assets panel.
type assetStudio struct {
	*studio
	t    *testing.T
	size image.Point
}

func newAssetStudio(t *testing.T) *assetStudio {
	t.Helper()
	s := &assetStudio{studio: &studio{root: t.TempDir(), path: "level.scene"}, t: t, size: image.Pt(1280, 800)}
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	s.must(a.Start())
	s.must(os.CopyFS(s.root, os.DirFS("../panels/character/testdata")))
	s.must(os.WriteFile(filepath.Join(s.root, "friend.character"), s.read("guide.character"), 0o600))
	s.must(os.Mkdir(filepath.Join(s.root, "assets"), 0o755))
	s.must(s.Init(a))
	group := core.NewTaskGroup(t.Context(), "studio.library", nil)
	t.Cleanup(func() {
		s.must(group.Shutdown(5 * time.Second))
		s.must(a.Shutdown())
	})
	s.library = &library{group: group}
	return s
}

func (s *assetStudio) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s *assetStudio) read(name string) []byte {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.root, name))
	s.must(err)
	return b
}

func (s *assetStudio) exists(name string) bool {
	_, err := os.Lstat(filepath.Join(s.root, name))
	return err == nil
}

func (s *assetStudio) button(field string) (button, bool) {
	s.paint(s.size)
	for _, b := range s.buttons {
		if b.field == field {
			return b, true
		}
	}
	return button{}, false
}

func (s *assetStudio) click(field string) {
	s.t.Helper()
	b, ok := s.button(field)
	if !ok || b.disabled || !b.bounds.In(image.Rectangle{Max: s.size}) {
		s.t.Fatal("cannot press ", field, ok, b.bounds, s.status)
	}
	s.hit(center(b.bounds), s.size, false)
	s.release()
}

func (s *assetStudio) has(field string) bool {
	_, ok := s.button(field)
	return ok
}

// wait lets the panel finish its job.
func (s *assetStudio) wait() {
	s.t.Helper()
	limit := time.Now().Add(20 * time.Second)
	for s.assetPanel.outdated || s.assetPanel.done != nil || len(s.assetPanel.soon) > 0 {
		s.pollAssetPanel()
		if time.Now().After(limit) {
			s.t.Fatal("the job did not end: ", s.assetPanel.note)
		}
		time.Sleep(time.Millisecond)
	}
}

func (s *assetStudio) capture(name string) {
	s.paint(s.size)
	if out := os.Getenv("TROGON_LINKS_OUT"); out != "" {
		f, err := os.Create(filepath.Join(out, name+".png"))
		s.must(err)
		s.must(png.Encode(f, s.layer))
		s.must(f.Close())
	}
}

// sheetEnter types into the open sheet and presses Enter.
func (s *assetStudio) sheetEnter(text string) {
	s.t.Helper()
	if s.sheet == nil {
		s.t.Fatal("no sheet is open: ", s.assetPanel.note)
	}
	s.execute(platform.KeyBackspace, true)
	for _, r := range text {
		s.sheetText(r)
	}
	s.execute(platform.KeyEnter, false)
}

func (s *assetStudio) sheetRow(label string) {
	s.t.Helper()
	if s.sheet == nil {
		s.t.Fatal("no sheet is open: ", s.assetPanel.note)
	}
	for _, r := range s.sheet.rows("") {
		if r.label == label && r.do != nil {
			r.do()
			return
		}
	}
	s.t.Fatal("no row ", label, " in ", s.sheet.title)
}

func (s *assetStudio) paths() []string {
	var out []string
	for _, a := range s.assetPanel.entries() {
		out = append(out, a.path)
	}
	return out
}

func TestAssetPanelIsADock(t *testing.T) {
	s := newAssetStudio(t)
	whole := s.viewRect(s.size)
	s.click("assets/open")
	s.wait()
	view, panel := s.viewRect(s.size), s.assetsRect(s.size)
	if panel.Empty() || view.Max.Y > panel.Min.Y || view.Min != whole.Min || panel.Dy() != assetAuto {
		t.Fatal("not under the view", view, panel)
	}
	// The scene stays at work.
	s.execute(platform.KeyN, true)
	if s.accessScope() != "" || !s.canMenu() || !s.canLook() {
		t.Fatal("the panel is in the way of the scene")
	}
	id, before := s.current().id, s.current().local
	s.execute(platform.KeyRight, false)
	if n, _ := s.find(id); n.local == before {
		t.Fatal("the arrow keys no longer move an object", s.status)
	}
	s.execute(platform.KeyZ, true)
	if s.busy() {
		t.Fatal("an open panel holds back saving")
	}
	for _, size := range []image.Point{{X: 1280, Y: 800}, {X: 960, Y: 600}} {
		s.size = size
		s.paint(size)
		panel, view := s.assetsRect(size), s.viewRect(size)
		if view.Dy() < assetViewH || !panel.In(image.Rectangle{Max: size}) {
			t.Fatal(size, view, panel)
		}
		var own []button
		for _, b := range s.buttons {
			if strings.HasPrefix(b.field, "assets/") && b.field != "assets/open" && b.field != "assets/height" {
				if !b.bounds.In(panel) {
					t.Fatal(size, b.field, b.bounds, "leaves", panel)
				}
				if b.name == "" {
					t.Fatal("no name", b.field)
				}
				for _, o := range own {
					if o.bounds.Overlaps(b.bounds) {
						t.Fatal(size, b.field, "covers", o.field, b.bounds, o.bounds)
					}
				}
				own = append(own, b)
			}
		}
		if len(own) < 7 {
			t.Fatal("too few controls", len(own))
		}
	}
	// It steps aside for another view, and the 2D view has it too.
	s.execute(keyFlat, false)
	if !s.has("assets/search") {
		t.Fatal("no panel in 2D")
	}
	s.execute(keyFlat, false)
	s.size = image.Pt(1280, 800)
	// Its height follows the edge, and a second press on the button closes it.
	b, _ := s.button("assets/height")
	at := center(b.bounds)
	s.hit(at, s.size, false)
	s.dragTo(at.Sub(image.Pt(0, 100)), s.size)
	s.release()
	if h := s.assetsRect(s.size).Dy(); h != assetAuto+100 {
		t.Fatal("height", h)
	}
	s.click("assets/open")
	if s.assetPanel != nil || s.viewRect(s.size) != whole {
		t.Fatal("still open")
	}
	s.toggleAssets()
	if h := s.assetsRect(s.size).Dy(); h != assetAuto+100 {
		t.Fatal("the height was not kept", h)
	}
	s.wait()
}

func TestAssetSearchAndKinds(t *testing.T) {
	s := newAssetStudio(t)
	s.toggleAssets()
	s.wait()
	ui := s.assetPanel
	if ui.dir != "assets" || len(ui.entries()) != 0 {
		t.Fatal(ui.dir, s.paths())
	}
	s.click("assets/crumb/.")
	if got := s.paths(); !slices.Contains(got, "parts") || !slices.Contains(got, "guide.character") || slices.Contains(got, "parts/body.gltf") {
		t.Fatal("not one folder", got)
	}
	s.click("assets/folder/parts")
	if ui.dir != "parts" || !slices.Contains(s.paths(), "parts/body.gltf") {
		t.Fatal(ui.dir, s.paths())
	}
	// Letters go to the search and not to the shortcuts of the view.
	s.click("assets/search")
	yaw := s.view.yaw
	for _, r := range "HAIR_A" {
		if !s.assetText(r) {
			t.Fatal("the search did not take", string(r))
		}
	}
	s.execute(platform.KeyE, false)
	if got := s.paths(); !slices.Equal(got, []string{"parts/hair_a.gltf"}) || s.view.yaw != yaw {
		t.Fatal(got, s.view.yaw)
	}
	s.execute(platform.KeyEnter, false)
	if ui.file != "parts/hair_a.gltf" || ui.typing {
		t.Fatal("Enter must select the first", ui.file)
	}
	s.click("assets/clear")
	if ui.dir != "parts" || ui.searching() {
		t.Fatal("clearing lost the folder", ui.dir)
	}
	s.click("assets/kind")
	s.capture("kinds")
	s.click("menu/Characters")
	if got := s.paths(); !slices.Equal(got, []string{"friend.character", "guide.character", "mesh.character"}) {
		t.Fatal(got)
	}
	s.click("assets/kind")
	s.click("menu/Not used anywhere")
	if got := s.paths(); len(got) == 0 || slices.Contains(got, "parts/hair_a.gltf") {
		t.Fatal(got)
	}
	s.click("assets/folders")
	if ui.dir != "parts" || ui.kind != everyKind {
		t.Fatal("no way back", ui.dir, ui.kind)
	}
	// Escape empties the search and leaves it.
	s.click("assets/search")
	s.assetText('x')
	s.execute(platform.KeyEscape, false)
	if ui.typing || ui.search.text != "" || s.assetPanel == nil {
		t.Fatal("Escape", ui.search.text)
	}
	// A key with Ctrl leaves the field and does what it always does.
	s.click("assets/search")
	s.execute(platform.KeyN, true)
	if ui.typing || !strings.HasPrefix(s.current().name, "Empty") {
		t.Fatal("Ctrl+N in the search", s.current().name)
	}
}

// Every file can be reached from the keyboard, also those below the list.
func TestAssetKeyboard(t *testing.T) {
	s := newAssetStudio(t)
	for _, n := range []string{"a", "b", "c", "d"} {
		for i := range 20 {
			s.must(os.WriteFile(filepath.Join(s.root, "assets", n+string(rune('a'+i))+".png"), nil, 0o600))
		}
	}
	s.toggleAssets()
	s.wait()
	s.paint(s.size)
	total := len(s.assetPanel.entries())
	first := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == "assets/file/assets/aa.png" })
	if first < 0 || total != 80 {
		t.Fatal(first, total)
	}
	s.controlOrder()
	s.access.focus = s.controlID(s.buttons[first])
	for range total - 1 {
		s.controlKey(platform.KeyDown, false, false)
		s.paint(s.size)
	}
	s.controlKey(platform.KeyEnter, false, false)
	if s.assetPanel.file != "assets/dt.png" {
		t.Fatal("reached", s.assetPanel.file, s.access.focus)
	}
}

func TestMoveAsset(t *testing.T) {
	s := newAssetStudio(t)
	old := s.read("guide.character")
	s.toggleAssets()
	s.wait()
	ui := s.assetPanel
	ui.show("parts/hair_a.gltf")
	s.showLinks()
	s.wait()
	if s.sheet == nil || !slices.ContainsFunc(s.sheet.rows(""), func(r sheetRow) bool { return r.label == "guide.character" }) {
		t.Fatal("the links do not name the user", s.sheet)
	}
	s.capture("links")
	s.closeSheet()
	const target = "parts/wavy.gltf"
	s.askMove()
	s.sheetEnter("parts/body.gltf")
	if s.sheet == nil || !strings.Contains(s.sheet.problem, "exists") {
		t.Fatal("a move over another file was not refused", s.sheet)
	}
	s.sheetEnter(target)
	s.wait()
	s.capture("review")
	s.click("sheet/foot/Cancel")
	if !bytes.Equal(old, s.read("guide.character")) || s.exists(target) {
		t.Fatal("cancel changed the project")
	}
	s.askMove()
	s.sheetEnter(target)
	s.wait()
	s.click("sheet/foot/Move it")
	s.wait()
	if ui.file != target || len(ui.index.Consumers[target]) != 2 || !bytes.Contains(s.read("guide.character"), []byte(target+"#HairA")) {
		t.Fatal(ui.note, ui.file)
	}
}

// In UI Design the panel takes its own input and leaves the rest.
func TestAssetPanelInput(t *testing.T) {
	s := newAssetStudio(t)
	for i := range 60 {
		s.must(os.WriteFile(filepath.Join(s.root, "assets", string(rune('a'+i%26))+string(rune('a'+i/26))+".png"), nil, 0o600))
	}
	s.toggleAssets()
	s.wait()
	s.paint(s.size)
	in := center(s.assetPanel.list.area)
	event := func(kind core.InputKind, dev core.InputDevice, code uint16, y float32, at image.Point) bool {
		return s.assetEvent(core.InputEvent{Kind: kind, Device: dev, Code: code, Y: y}, at)
	}
	if !event(core.InputScroll, core.DeviceMouse, 0, 1, in) || s.assetPanel.list.top != 1 {
		t.Fatal("the wheel does not turn the list", s.assetPanel.list.top)
	}
	out := center(s.viewRect(s.size))
	if event(core.InputScroll, core.DeviceMouse, 0, 1, out) || event(core.InputPress, core.DeviceMouse, platform.MouseRight, 0, out) {
		t.Fatal("it takes what belongs to the view")
	}
	if !event(core.InputPress, core.DeviceMouse, platform.MouseRight, 0, in) || s.menu == nil || !s.isAssetMenu(s.menu) {
		t.Fatal("no menu")
	}
}

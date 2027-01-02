package studio

import (
	"bytes"
	"image"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func TestStudioSettingsCatalog(t *testing.T) {
	opts := DefaultSettings()
	fields := map[any]bool{}
	ids := map[string]bool{}
	for i, section := range opts.sections() {
		if len(section.rows) > settingsRows {
			t.Fatal("section does not fit", section.title)
		}
		for _, row := range section.rows {
			if ids[row.id] {
				t.Fatal("duplicate control", row.id)
			}
			ids[row.id] = true
			if row.flag != nil {
				fields[row.flag] = true
				*row.flag = !*row.flag
			} else {
				fields[row.number] = true
				for _, n := range row.choices {
					if row.format(n) == "" {
						t.Fatal("missing label", row.id, n)
					}
				}
				*row.number = -1
				if opts.validate() == nil {
					t.Fatal("accepted invalid value", row.id)
				}
			}
		}
		opts.resetSection(i)
		if opts != DefaultSettings() {
			t.Fatal("incomplete reset", section.title)
		}
	}
	// The changed shortcuts have a list of their own, and the Studio menu
	// has the tour. The menu of the snapping steps has the corners.
	if len(fields)+3 != reflect.TypeOf(opts).NumField() {
		t.Fatal("preference missing from panel")
	}
	opts.SaveKey = opts.PlayKey
	if opts.validate() == nil {
		t.Fatal("duplicate shortcut accepted")
	}
}

func TestStudioSettingsSearchAndReset(t *testing.T) {
	root := sampleProject(t)
	e := openForUpdate(t, root, nil)
	before := digests(t, root)
	path := filepath.Join(t.TempDir(), "settings.json")
	initial := DefaultSettings()
	e.prefs = &initial
	e.apply = func(opts Settings) (Feeds, error) { return Feeds{}, opts.Write(path) }
	e.execute(platform.KeyComma, true)
	size := image.Pt(960, 600)
	click := func(id string) {
		t.Helper()
		e.paint(size)
		for _, b := range e.buttons {
			if b.field == "settings/"+id {
				e.hit(center(b.bounds), size, false)
				return
			}
		}
		t.Fatal("missing button", id)
	}
	for i, sec := range initial.sections() {
		click(sec.icon)
		e.paint(size)
		if e.page != i {
			t.Fatal(sec.title)
		}
		for _, b := range e.buttons {
			if !b.bounds.In(e.layer.Rect) {
				t.Fatal("inaccessible control", b.field)
			}
		}
	}
	click("light")
	click("theme/1")
	click("accent/2")
	if e.studioColor(theme.Jade) != accents[2][0] || e.studioColor(theme.Rail) != palettes[1][theme.Rail] {
		t.Fatal("colors did not update")
	}
	e.execute(platform.KeyF, true)
	for _, r := range "ZOOM" {
		e.searchText(r)
	}
	click("zoom/add")
	if e.options().ZoomPercent != 25 {
		t.Fatal("search did not edit zoom")
	}
	e.execute(platform.KeyEscape, false)
	if !e.panelOpen || e.query != "" {
		t.Fatal("search did not clear")
	}
	click("section-reset")
	if e.options().Theme != 0 || e.options().Accent != 0 || e.options().ZoomPercent != 25 {
		t.Fatal("section reset changed other pages")
	}
	click("button")
	click("play-key/add")
	click("save-key/add")
	click("settings-key/add")
	if e.options().SettingsKey != 3 || e.options().SaveKey != 1 || e.options().PlayKey != 6 {
		t.Fatal("shortcut conflict")
	}
	click("done")
	e.functionShortcut(platform.KeyF1 + 2) // F2 renames
	if !e.panelOpen {
		t.Fatal("custom shortcut ignored")
	}
	got, err := ReadSettings(path)
	if err != nil || got != e.options() {
		t.Fatal("preferences did not persist", err)
	}
	if !maps.Equal(before, digests(t, root)) {
		t.Fatal("changing Studio preferences modified the project")
	}
}

func TestStudioWorkspaceAndPreview(t *testing.T) {
	opts := DefaultSettings()
	opts.CameraDistance, opts.FieldOfView = 12, 75
	opts.WindowWidth, opts.WindowHeight = 1600, 900
	opts.HierarchyWidth, opts.InspectorWidth = 320, 360
	opts.ScalePercent, opts.TitleProject = 125, true
	opts.MaxFPS, opts.LowPower, opts.VSync = 45, true, false
	opts.Grid3D, opts.Highlight, opts.PreviewShadows = false, false, false
	opts.DragToMove, opts.MoveCM, opts.SnapCM = false, 50, 10
	opts.ReverseOrbit, opts.ZoomPercent, opts.WheelZoom = true, 50, true
	opts.PlayKey = 6
	root := sampleProject(t)
	if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
		t.Fatal(err)
	}
	e := settingsProject(t, root, "scenes/marker.scene", opts)
	cfg := e.windowConfig(nil)
	if cfg.Width != 1600 || cfg.Height != 900 || !cfg.LowPower || !cfg.NoVSync || cfg.MaxFPS != 45 || !strings.Contains(cfg.Title, filepath.Base(root)) {
		t.Fatal(cfg)
	}
	if size := e.displaySize(1600, 900, 1); size != image.Pt(1280, 720) {
		t.Fatal(size)
	}
	if size := e.displaySize(960, 600, 2); size != image.Pt(960, 600) {
		t.Fatal(size)
	}
	left, _, right := e.docks(image.Pt(1600, 900))
	if left.Dx() != 320 || right.Dx() != 360 {
		t.Fatal(left, right)
	}
	e.char.on = true
	if w := e.viewRect(image.Pt(960, 600)).Dx(); w < 240 {
		t.Fatal("no room for the viewport", w)
	}
	e.char.on = false
	st, _ := world.StoreOf(e.view.w)
	if st.Get(e.view.grid[0], gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh != (uuid.UUID{}) ||
		st.Get(e.view.light, gfx.SunComponentID).(*gfx.Sun).Shadows {
		t.Fatal("viewport controls ignored")
	}
	actual := st.Get(e.view.camera, gfx.CameraComponentID).(*gfx.Camera).FovY
	if math.Abs(float64(actual)-75*math.Pi/180) > .0001 || actual != e.view.angle() {
		t.Fatal("projection and picking must agree", actual)
	}
	if e.view.distance != 12 || e.stepSize() != .5 || e.snap(.12) != .1 {
		t.Fatal("editing settings ignored")
	}
	e.size = image.Pt(1280, 800)
	vp := e.viewRect(e.size)
	e.grab(center(vp), e.size)
	if e.drag != nil {
		t.Fatal("drag should be disabled")
	}
	e.scrollView(image.Pt(10, 10), 1)
	if e.view.distance != 12 {
		t.Fatal("zoomed outside viewport")
	}
	e.scrollView(center(vp), -1)
	if e.view.distance != 8 {
		t.Fatal("zoom step", e.view.distance)
	}
	yaw := e.view.yaw
	e.execute(platform.KeyQ, false)
	if e.view.yaw <= yaw {
		t.Fatal("orbit did not reverse")
	}
	e.functionShortcut(keyPlay)
	if e.play != nil {
		t.Fatal("old F5 still bound")
	}
	e.functionShortcut(platform.KeyF1 + 5)
	if e.play == nil || e.stepSize() != .25 || e.snap(.12) != 0 {
		t.Fatal("editor steps leaked into Play", e.status)
	}
	e.functionShortcut(platform.KeyF1 + 5)
	if e.play != nil || e.unsaved() || e.stepSize() != .5 {
		t.Fatal("lost editing settings after Play")
	}
}

func TestStudioStartupViews(t *testing.T) {
	for view := range 4 {
		root := sampleProject(t)
		if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
			t.Fatal(err)
		}
		opts := DefaultSettings()
		opts.StartView = view
		e := settingsProject(t, root, "scenes/marker.scene", opts)
		if e.viewIndex() != view || e.unsaved() {
			t.Fatal("opening view", view, e.viewIndex(), e.status)
		}
		e.paint(image.Pt(960, 600))
	}
}

func TestStudioSaveTriggers(t *testing.T) {
	root := sampleProject(t)
	e := openForUpdate(t, root, nil)
	opts := DefaultSettings()
	opts.Autosave = false
	e.prefs = &opts
	e.execute(platform.KeyN, true)
	e.lostFocus()
	if !e.unsaved() {
		t.Fatal("unexpected save")
	}
	opts.SaveOnBlur = true
	e.lostFocus()
	if e.unsaved() {
		t.Fatal("focus save", e.status)
	}
	opts.SaveBeforePlay = true
	e.execute(platform.KeyN, true)
	e.execute(keyPlay, false)
	if e.play == nil || e.unsaved() {
		t.Fatal("save before Play", e.status)
	}
	e.execute(keyPlay, false)
	s := e.design.s
	s.SetText("// Local\n" + s.Text())
	path := filepath.Join(root, s.Path())
	disk := []byte("Row {}\n")
	if err := os.WriteFile(path, disk, 0600); err != nil {
		t.Fatal(err)
	}
	e.lostFocus()
	e.execute(keyPlay, false)
	got, err := os.ReadFile(path)
	if e.play != nil || !s.Dirty() || err != nil || !bytes.Equal(got, disk) {
		t.Fatal("save conflict did not block preview", err, e.status)
	}
}

package studio

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestScenePickerFiltersAndTabs(t *testing.T) {
	e := hierarchyStudio(t)
	for _, name := range []string{"scenes/Água.scene", "scenes/Vila.scene"} {
		if err := project.CreateScene(e.root, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.openScene("scenes/Água.scene"); err != nil {
		t.Fatal(err)
	}
	e.execute(platform.KeyN, true)
	clickField(t, e, "tabs/list")
	e.paint(testSize)
	if !flowButton(t, e, "sheet/files/filter/open").selected || len(e.sheet.all) != 2 || !e.sheet.all[e.sheet.index].mark {
		t.Fatal("active tab missing")
	}
	origin := e.sheet.area
	clickField(t, e, "sheet/files/filter/unsaved")
	typeSheet(e, "scenes agua")
	if len(e.sheet.all) != 1 || e.sheet.all[0].id != "scenes/Água.scene" {
		t.Fatal(e.sheet.all)
	}
	typeSheet(e, "z")
	if len(e.sheet.all) != 0 || e.sheet.area != origin {
		t.Fatal("empty results moved the search bar")
	}
	e.sheetKey(platform.KeyEnter, false)
	clickField(t, e, "sheet/files/clear")
	e.paint(testSize)
	if len(e.sheet.all) != 3 || e.sheet.text != "" || !flowButton(t, e, "sheet/files/filter/all").selected {
		t.Fatal("clear")
	}
	for key, want := range map[string]string{"all": "3", "open": "2", "unsaved": "1"} {
		if flowButton(t, e, "sheet/files/filter/"+key).value != want {
			t.Fatal(key)
		}
	}
	e.editSheet("Vila")
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet != nil || e.scene.Path != "scenes/Vila.scene" || !e.open[1].Document.Dirty() {
		t.Fatal("opening a match disturbed an unsaved tab")
	}
	clickField(t, e, "tabs/new")
	e.paint(testSize)
	if !flowButton(t, e, "sheet/foot/Create").disabled {
		t.Fatal("empty name")
	}
	typeSheet(e, "Lago")
	if dest, msg := e.sheet.fileForm.destination(e.sheet.text); dest != "scenes/Lago.scene" || msg != "" {
		t.Fatal(dest, msg)
	}
	clickField(t, e, "sheet/new/clear")
	typeSheet(e, "../bad")
	if !flowButton(t, e, "sheet/foot/Create").disabled {
		t.Fatal("invalid path")
	}
	e.closeSheet()
	e.askSaveAs()
	e.paint(testSize)
	if !flowButton(t, e, "sheet/foot/Save").disabled {
		t.Fatal("same name")
	}
	e.editSheet("Água")
	e.sheetKey(platform.KeyEnter, false)
	if e.sheet == nil || !strings.HasPrefix(e.sheet.problem, "scenes/Água.scene") {
		t.Fatal("collision must preserve the spelling of the path")
	}
}

func TestSceneHistoryActions(t *testing.T) {
	e := hierarchyStudio(t)
	e.showFileHistory()
	e.paint(testSize)
	if e.sheet.ask != "" || e.versions.on {
		t.Fatal("history opt-in")
	}
	clickField(t, e, "sheet/foot/Cancel")
	n := len(e.nodes)
	e.execute(platform.KeyN, true)
	e.openHistory()
	e.paint(testSize)
	if !flowButton(t, e, "sheet/foot/Redo").disabled {
		t.Fatal("no step to redo")
	}
	clickField(t, e, "sheet/foot/Undo")
	e.paint(testSize)
	if len(e.nodes) != n || !flowButton(t, e, "sheet/foot/Undo").disabled || !e.sheet.all[0].mark {
		t.Fatal("undo")
	}
	clickField(t, e, "sheet/foot/Redo")
	e.paint(testSize)
	if len(e.nodes) != n+1 || !e.sheet.all[1].mark || !flowButton(t, e, "sheet/foot/Redo").disabled {
		t.Fatal("redo")
	}
}

func TestWindowPendingPages(t *testing.T) {
	e := hierarchyStudio(t)
	for i := range pendingPageSize + 1 {
		name := fmt.Sprintf("scenes/room-%d.scene", i)
		if err := project.CreateScene(e.root, name); err != nil {
			t.Fatal(err)
		}
		if err := e.openScene(name); err != nil {
			t.Fatal(err)
		}
		e.execute(platform.KeyN, true)
	}
	e.deferClose()
	if e.finishClose() {
		t.Fatal("closed with edits")
	}
	for _, lang := range []int{langEnglish, langPortuguese} {
		opts := e.options()
		opts.Language = lang
		e.prefs = &opts
		e.paint(image.Pt(960, 600))
		var rects []image.Rectangle
		for _, field := range []string{"prev", "next", "save", "cancel", "discard"} {
			r := flowButton(t, e, "close/"+field).bounds
			if !r.In(e.layer.Rect) {
				t.Fatal(field, r)
			}
			for _, prev := range rects {
				if r.Overlaps(prev) {
					t.Fatal(field, r, prev)
				}
			}
			rects = append(rects, r)
		}
	}
	clickField(t, e, "close/next")
	e.paint(testSize)
	if e.closing.page != 1 || !flowButton(t, e, "close/next").disabled {
		t.Fatal("last page")
	}
	e.closeKey(platform.KeyPageUp)
	if e.closing.page != 0 {
		t.Fatal("previous page")
	}
	e.closeKey(platform.KeyPageDown)
	e.closeKey(platform.KeyEscape)
	if e.closing != nil || e.quitApproved || len(e.pendingList()) != pendingPageSize+1 {
		t.Fatal("paging or cancelling lost edits")
	}
}

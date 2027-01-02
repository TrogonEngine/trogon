package studio

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func toolRow(t *testing.T, e *studio, label string) sheetRow {
	t.Helper()
	if e.sheet == nil {
		t.Fatalf("no sheet for %s: %s", label, e.status)
	}
	for _, row := range e.sheet.rows("") {
		if row.label == label {
			return row
		}
	}
	t.Fatalf("%q missing on %s: %s", label, e.sheet.title, e.sheet.problem)
	return sheetRow{}
}

func TestTransformToolHierarchy(t *testing.T) {
	e := hierarchyStudio(t)
	selectObjects(t, e, 4, 1, 3)
	doc := e.scene.Document
	before := docBytes(t, e)
	count, _, _ := doc.JournalStatus()
	e.openCommands()
	for _, row := range e.sheet.rows("Transform tools") {
		if row.id == "tools.tmod" {
			e.runRow(row)
			break
		}
	}
	e.paint(testSize)
	saveLayer(t, e, "tmod-tools.png")
	e.runRow(toolRow(t, e, "Line up on X"))
	// Picked root 4 stays put. Root 1 moves to the right of it,
	// and root 1's selected descendant inherits exactly one move.
	checkPosition(t, e, 4, vec{-2, 1, 0})
	checkPosition(t, e, 1, vec{0, 1, 0})
	checkPosition(t, e, 3, vec{1, 1, -2})
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("preview edited document")
	}
	e.runRow(toolRow(t, e, "spacing"))
	if err := e.sheet.enter("3"); err != nil {
		t.Fatal(err)
	}
	checkPosition(t, e, 1, vec{1, 1, 0})
	checkPosition(t, e, 3, vec{2, 1, -2})
	e.paint(testSize)
	saveLayer(t, e, "tmod-line.png")
	e.runRow(toolRow(t, e, "Apply in one undo step"))
	after, _, _ := doc.JournalStatus()
	if e.sheet != nil || after != count+1 || len(e.selection()) != 3 {
		t.Fatal(after, count, e.status)
	}
	checkPosition(t, e, 1, vec{1, 1, 0})
	child, _ := e.find(worldtest.ID(3))
	if child.local != (vec{1, 0, 0}) {
		t.Fatal("child double-transformed", child.local)
	}
	e.execute(platform.KeyZ, true)
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("undo failed")
	}
}

func TestTransformToolReload(t *testing.T) {
	e := hierarchyStudio(t)
	selectObjects(t, e, 1, 4)
	before := docBytes(t, e)
	e.transformTools()
	e.runRow(toolRow(t, e, "Build stairs"))
	e.runRow(toolRow(t, e, "Copy original to tools/"))
	path := filepath.Join(e.root, "tools", "stairs.tmod")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("func move(){y += index}")
	e.runRow(toolRow(t, e, "Build stairs"))
	e.runRow(toolRow(t, e, "Copy original to tools/"))
	if e.sheet.problem == "" {
		t.Fatal("overwrote project file")
	}
	e.leaveSheet()
	e.runRow(toolRow(t, e, "stairs.tmod"))
	checkPosition(t, e, 1, vec{0, 1, 0})
	checkPosition(t, e, 4, vec{-2, 3, 0})
	write("func move(){y += 1 / (2 - index)}")
	e.runRow(toolRow(t, e, "Apply in one undo step"))
	if e.sheet == nil || e.sheet.problem == "" {
		t.Fatal("applied stale preview")
	}
	now := time.Now()
	if !e.sheet.animate(now) || toolRow(t, e, "Apply in one undo step").off == "" {
		t.Fatal("invalid edit was accepted")
	}
	checkPosition(t, e, 1, vec{0, 1, 0})
	write("func move(){x += count}")
	if !e.sheet.animate(now.Add(time.Second)) {
		t.Fatal("reload did not invalidate preview")
	}
	checkPosition(t, e, 1, vec{2, 0, 0})
	checkPosition(t, e, 4, vec{0, 1, 0})
	e.closeSheet()
	checkPosition(t, e, 1, vec{})
	checkPosition(t, e, 4, vec{-2, 1, 0})
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("cancel changed document")
	}
}

func TestTransformToolGuards(t *testing.T) {
	e := hierarchyStudio(t)
	selectObjects(t, e, 1, 4)
	for _, name := range []string{"stairs", "line", "grid", "fan", "scale"} {
		tool, err := e.loadTool(name+".tmod", true)
		if err != nil {
			t.Fatal(err)
		}
		if err = e.previewTool(tool); err != nil {
			t.Fatal(err)
		}
		e.closeSheet()
	}
	for _, bad := range []string{"func move(){count=4}", "func init(){}", "func move(){index=4}", "func move(){firstX=4}"} {
		if _, err := compileTool("bad.tmod", false, []byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	if err := os.Mkdir(filepath.Join(e.root, "tools"), 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(e.root, "tools", "oversize.tmod")
	if err := os.WriteFile(file, []byte(strings.Repeat(" ", scripting.MaxBytes+1)), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readTool(e.root, "oversize.tmod"); err == nil {
		t.Fatal("oversized tool accepted")
	}
	e.transformTools()
	e.runRow(toolRow(t, e, "Scale objects"))
	e.group = nil
	e.runRow(toolRow(t, e, "Apply in one undo step"))
	if e.sheet == nil || e.sheet.problem == "" {
		t.Fatal("stale selection committed")
	}
	e.closeSheet()
}

func TestTransformToolErrorLocation(t *testing.T) {
	for src, at := range map[string]string{
		"func move( {": "line 1, column 12",
		"//line other:99\nfunc move() {\n    x = }": "line 3, column 9",
	} {
		_, err := compileTool("stairs.tmod", false, []byte(src))
		if err == nil || !strings.HasPrefix(err.Error(), "stairs.tmod: "+at+":") {
			t.Errorf("%q: %v", src, err)
		}
	}
}

func TestTransformToolStaleDocument(t *testing.T) {
	e := hierarchyStudio(t)
	selectObjects(t, e, 1, 4)
	e.transformTools()
	e.runRow(toolRow(t, e, "Build stairs"))
	e.runRow(toolRow(t, e, "rise"))
	for _, bad := range []string{"NaN", "+Inf", "1e30"} {
		if err := e.sheet.enter(bad); err == nil {
			t.Fatalf("accepted invalid rise %s", bad)
		}
	}
	e.leaveSheet()
	treeMust(t, e.scene.Document.Edit("Move", moveTo(worldtest.ID(4), vec{2, 5, 1})...))
	moved := docBytes(t, e)
	e.runRow(toolRow(t, e, "Apply in one undo step"))
	if e.sheet == nil || e.sheet.problem == "" || !bytes.Equal(moved, docBytes(t, e)) {
		t.Fatal("applied a preview over a newer edit")
	}
	e.closeSheet()
	checkPosition(t, e, 4, vec{2, 5, 1})
}

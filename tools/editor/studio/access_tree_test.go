package studio

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestAccessSceneTree(t *testing.T) {
	root := sampleProject(t)
	const doc = `{"schema_version":1,"entities":[
 {"id":"1269395b-d83c-464f-8ce8-1c42d19b59be","components":{"world.name":{"text":"Marker"},"world.transform":{"position":[1,0,0]}}},
 {"id":"1269395b-d83c-464f-8ce8-1c42d19b59bf","components":{"world.name":{"text":"Marker"},"world.parent":{"entity":"1269395b-d83c-464f-8ce8-1c42d19b59be"},"world.transform":{"position":[2,0,0]}}}]}`
	if err := os.WriteFile(filepath.Join(root, "scenes", "marker.scene"), []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	e := openForUpdate(t, root, nil)
	s := accessSnapshot(t, e)
	if len(s.Objects) != 3 {
		t.Fatal(s.Objects)
	}
	parent, child := s.Objects[1], s.Objects[2]
	if parent.ID == child.ID || parent.Name != child.Name || child.ParentID != parent.ID || child.Position != "x 3, y 0, z 0" {
		t.Fatal(s.Objects)
	}
	e.access.shift = true
	e.execute(platform.KeyEnter, true)
	e.access.shift = false
	if !accessSnapshot(t, e).Objects[1].Focused {
		t.Fatal("missing initial focus")
	}
	e.execute(platform.KeyDelete, false)
	if len(accessSnapshot(t, e).Objects) != 3 {
		t.Fatal("deleted a subtree")
	}
	e.execute(platform.KeyDown, false)
	s = accessSnapshot(t, e)
	if !s.Objects[2].Focused || !s.Objects[2].Selected || s.Objects[1].Focused || child.ID != "scene/"+e.current().id.String() {
		t.Fatal("selection", s.Objects)
	}
	st, _ := world.StoreOf(e.view.w)
	for i, cube := range e.view.cubes {
		tint := st.Get(cube, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Color
		if (tint[1] == .52) != (i == e.selected) {
			t.Fatal("highlight", i, tint)
		}
	}
	e.execute(platform.KeyDelete, false)
	s = accessSnapshot(t, e)
	if len(s.Objects) != 2 || s.Objects[1].ID != parent.ID || !s.Objects[1].Focused {
		t.Fatal("neighbor", s.Objects, e.status)
	}
	e.execute(platform.KeyEscape, false)
	e.execute(platform.KeyZ, true)
	s = accessSnapshot(t, e)
	if len(s.Objects) != 3 || s.Objects[2].ID != child.ID || s.Objects[1].Focused {
		t.Fatal("undo", s.Objects, e.status)
	}
}

func TestAccessCanvasTree(t *testing.T) {
	for _, named := range []bool{false, true} {
		t.Run(fmt.Sprint(named), func(t *testing.T) {
			first, second := "", ""
			if named {
				first, second = "id: privateFirst;", "id: privateSecond;"
			}
			a, s := accessibleDesigner(t, fmt.Sprintf(`Stack {
    Column {
      Button { %s text: "private label" }
      Button { %s text: "private label" }
      TextField { kind: password; placeholder: "private hint"; value: "private value" }
    }
   }`, first, second))
			e := a.s
			check := func() {
				t.Helper()
				if strings.Contains(strings.ToLower(fmt.Sprint(s)), "private") {
					t.Fatal("private data disclosed")
				}
			}
			send := func(k platform.Key, ctrl, shift bool) {
				t.Helper()
				if !e.controlKey(k, ctrl, shift) {
					t.Fatal("unhandled", k)
				}
				a.step(0)
				check()
			}
			check()
			if len(s.Objects) != 5 || s.Objects[1].ParentID != s.Objects[0].ID || s.Objects[2].ParentID != s.Objects[1].ID || s.Objects[2].Position == "" {
				t.Fatal(s.Objects)
			}
			before, after := s.Objects[2], s.Objects[3]
			if before.ID == after.ID || before.Name != after.Name {
				t.Fatal(before, after)
			}
			e.design.s.Select(e.design.s.File().Root.Kids()[0].Kids()[0])
			send(platform.KeyEnter, true, true)
			if !s.Objects[2].Focused {
				t.Fatal(s.Objects)
			}
			send(platform.KeyDown, false, true)
			if s.Objects[3].ID != before.ID || !s.Objects[3].Focused || s.Objects[2].ID != after.ID || s.Objects[2].Focused {
				t.Fatal("reorder", s.Objects)
			}
			send(platform.KeyUp, false, true)
			send(platform.KeyDelete, false, false)
			if len(s.Objects) != 4 || s.Objects[2].ID != after.ID || !s.Objects[2].Focused {
				t.Fatal("delete", s.Objects)
			}
			send(platform.KeyEscape, false, false)
			if s.Objects[2].Focused || !s.Objects[2].Selected {
				t.Fatal("leave", s.Objects)
			}
			a.key(keyPlay)
			if len(s.Objects) != 0 {
				t.Fatal("authoring tree in play")
			}
		})
	}
}

func TestAccessTreeScopes(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	e.panelOpen = true
	if s := accessSnapshot(t, e); len(s.Objects) > 0 {
		t.Fatal("behind settings")
	}
	e.panelOpen = false
	e.controlKey(platform.KeyEnter, true, true)
	e.leaveControls()
	if e.access.browsing {
		t.Fatal("stale tree mode")
	}
	e.controlKey(platform.KeyEnter, true, false)
	if e.access.focus == "" || e.access.browsing {
		t.Fatal("button mode")
	}
}

func TestAccessCanvasDesignerMove(t *testing.T) {
	a, s := accessibleDesigner(t, `Column {
  Button { text: "Equal"; width: 100 }
  Button { text: "Equal"; width: 110 }
 }`)
	d := a.s.design.s
	d.Select(d.File().Root.Kids()[0])
	a.s.paint(a.size)
	original := s.Objects[1].ID
	if err := d.Shift(1); err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	if s.Objects[2].ID != original || !s.Objects[2].Selected {
		t.Fatal(s.Objects)
	}
	if err := d.Delete(); err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	if len(s.Objects) != 2 || s.Objects[1].ID == original || !s.Objects[1].Selected {
		t.Fatal(s.Objects)
	}
}

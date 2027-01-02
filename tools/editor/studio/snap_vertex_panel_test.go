package studio

import (
	"bytes"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestSnapMeshVertices(t *testing.T) {
	e, a := libraryStudio(t, map[string][]byte{"block.glb": glbtest.Cube()})
	until(t, e, a, "asset list", func() bool { return len(e.library.models) > 0 })
	place := func(x float32) (node, node) {
		t.Helper()
		e.view.focus = vec{x, 0, 0}
		count := len(e.nodes)
		e.placeModel("block.glb")
		until(t, e, a, "model", func() bool { return len(e.nodes) == count+3 })
		root := e.current()
		i := slices.IndexFunc(e.nodes, func(n node) bool { return n.name == "Cube" && n.pose.Position[0] == x })
		if i < 0 {
			t.Fatal("missing cube")
		}
		until(t, e, a, "mesh", func() bool { return e.view.meshes.get(e.nodes[i].mesh.Mesh).ok })
		return root, e.nodes[i]
	}
	root, left := place(4)
	_, right := place(8)
	e.view.focus, e.view.distance, e.view.yaw, e.view.pitch = vec{6, 1, 0}, 12, 0, .25
	e.pick(e.at(root.id), false)
	before := docBytes(t, e)
	doc := e.scene.Document
	count, _, _ := doc.JournalStatus()
	e.redraw()
	e.paint(testSize)
	g := e.viewFrame(e.viewRect(testSize))
	mesh, ok := e.view.meshes.reg.Mesh(e.view.meshes.loaded[left.mesh.Mesh].h)
	if !ok {
		t.Fatal("missing mesh")
	}
	from, to := meshVertex(&left, mesh, 0), meshVertex(&right, mesh, 4)
	preview := func() {
		t.Helper()
		e.snapVertices()
		e.paint(testSize)
		s := e.sheet
		if s == nil || s.name != "vertex-snap" {
			t.Fatal("no snap panel", e.status)
		}
		for _, pos := range []vec{from, to} {
			pt := g.project(pos)
			if !pt.In(s.canvas) {
				t.Fatal(pt, s.canvas)
			}
			s.stroke(pt, true)
			e.paint(testSize)
			if s.problem != "" {
				t.Fatal(s.problem)
			}
		}
		moved, _ := e.find(left.id)
		if got := meshVertex(&moved, mesh, 0); got.Sub(to).Len() > 1e-5 {
			t.Fatalf("snap %v want %v", got, to)
		}
		if moved.local != left.local || !bytes.Equal(before, docBytes(t, e)) {
			t.Fatal("changed child or document while previewing")
		}
	}
	preview()
	e.leaveSheet()
	if n, _ := e.find(left.id); n.pose != left.pose {
		t.Fatal("cancel kept preview")
	}
	preview()
	e.runRow(toolRow(t, e, "Apply in one undo step"))
	if after, _, _ := doc.JournalStatus(); after != count+1 || e.sheet != nil {
		t.Fatal("apply", after, count, e.status)
	}
	if n, _ := e.find(left.id); meshVertex(&n, mesh, 0).Sub(to).Len() > 1e-5 {
		t.Fatal("did not keep alignment")
	}
	e.execute(platform.KeyZ, true)
	if !bytes.Equal(before, docBytes(t, e)) {
		t.Fatal("undo failed")
	}
}

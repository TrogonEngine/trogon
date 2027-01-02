package render

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestCameraBindings(t *testing.T) {
	r := &Renderer{instBuf: 3}
	m := &mesh{vbuf: 1, ibuf: 2, submeshes: []gfx.IndexRange{{First: 12, Count: 9}}}
	b := batch{first: 4, count: 2, job: -1, extraIndices: 3}
	var bindings cameraBindings
	draw := func(custom bool) []gfx.Command {
		t.Helper()
		start := len(r.cmds.Cmds)
		r.drawCameraBatch(b, m, drawCulled, custom, &bindings)
		cmds := r.cmds.Cmds[start:]
		got := cmds[len(cmds)-1]
		first := b.first
		if custom {
			first = 0
		}
		if got.Op != gfx.OpDrawIndexed || got.FirstInstance != first || got.Instances != b.count ||
			got.First != 12 || got.Count != 12 {
			t.Fatalf("incorrect draw %+v", got)
		}
		return cmds
	}
	if cmds := draw(false); len(cmds) != 4 || cmds[1].Slot != 1 || cmds[1].Offset != 0 {
		t.Fatal("missing initial bindings", cmds)
	}
	b.first = 41
	if cmds := draw(false); len(cmds) != 1 {
		t.Fatal("rebound an unchanged mesh", cmds)
	}
	m.ibuf, m.vbuf = 8, 9
	if cmds := draw(false); len(cmds) != 3 || cmds[0].ID != 9 || cmds[1].ID != 8 {
		t.Fatal("mesh switch changed the instance binding", cmds)
	}
	if cmds := draw(true); len(cmds) != 4 || cmds[1].Offset != uint64(b.first)*instanceStride {
		t.Fatal("custom vertex lost its relative instance index", cmds)
	}
	if cmds := draw(false); len(cmds) != 4 || cmds[1].Offset != 0 {
		t.Fatal("stale offset after custom draw", cmds)
	}
	r.resident.stream.active = 1
	r.resident.stream.args, r.resident.stream.out = 11, 12
	b.cameraSlot, b.extraParts = 1, 0
	r.drawCameraBatch(b, m, drawCulled, false, &bindings)
	if cmds := r.cmds.Cmds; cmds[len(cmds)-1].Op != gfx.OpDrawIndexedIndirect {
		t.Fatal("expected resident indirect draw")
	}
	b.cameraSlot = 0
	if cmds := draw(false); len(cmds) != 4 || cmds[1].ID != uint64(r.instBuf) {
		t.Fatal("stale indirect buffer", cmds)
	}
}

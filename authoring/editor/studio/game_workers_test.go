package studio

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
	"github.com/trogonengine/trogon/authoring/editor/internal/gamepreview"
	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestGameWorkerPanel(t *testing.T) {
	e := exampleStudio(t)
	e.game.host = &gamepreview.Host{}
	defer func() { e.game.host = nil }()
	m := &e.game.workers
	for _, size := range []image.Point{image.Pt(960, 600), image.Pt(1280, 800), image.Pt(1920, 1080)} {
		rows := make([]control.Status, 17)
		for i := range rows {
			rows[i] = control.Status{ID: fmt.Sprintf("game.agent.%02d", i), PID: uint32(i + 1), ResidentLimit: 64 << 20, VirtualLimit: 2048 << 20, Sampled: true, CanLimit: true}
		}
		m.sync(gamepreview.Status{PID: size.X, Workers: rows})
		paint := func() {
			t.Helper()
			e.paintAt(size, size.Mul(3).Div(2))
			_, _, dock := e.docks(size)
			for i, b := range e.buttons {
				if b.key == keyPlay || !strings.HasPrefix(b.field, "worker/") && overGame(b) {
					continue
				}
				if !strings.HasPrefix(b.field, "worker/") || !b.bounds.In(dock) || b.bounds.Empty() {
					t.Fatal(size, b.field, b.bounds, dock)
				}
				for _, other := range e.buttons[:i] {
					if b.bounds.Overlaps(other.bounds) {
						t.Fatal("overlap", size, b.field, other.field)
					}
				}
			}
		}
		click := func(field string, step int) {
			t.Helper()
			for _, b := range e.buttons {
				if b.field == field && b.step == step && !b.disabled {
					b.do()
					return
				}
			}
			t.Fatal("missing control", field, step)
		}
		paint()
		e.game.heldCtrl = true
		if !e.workerKey(platform.KeyEnter) {
			t.Fatal("cannot enter panel")
		}
		e.game.heldCtrl = false
		if !e.workerKey(platform.KeyTab) {
			t.Fatal("cannot navigate")
		}

		e.painted = image.Point{}
		if !e.workerKey(platform.KeyEnter) || m.selected != 1 {
			t.Fatal("activation during a frame update")
		}
		e.leaveControls()
		paint()
		click("worker/game.agent.01/Resident budget", 1)
		paint()
		if m.rss != 96<<20 || rows[1].ResidentLimit != 64<<20 {
			t.Fatal("draft changed running limits")
		}
		cmd := m.command(framepipe.Limits)
		if cmd.Slot != 2 || !cmd.Matches(rows) || cmd.Resident != 96<<20 {
			t.Fatal(cmd)
		}
		click("worker/game.agent.01/reset", 0)
		if m.rss != 64<<20 {
			t.Fatal("reset")
		}
		paint()
		for i := 0; i < len(rows) && m.selected < 12; i++ {
			click("worker/page/1", 0)
			paint()
		}
		if m.selected < 12 {
			t.Fatal("paging")
		}
		m.rss = 192 << 20
		fresh := append([]control.Status(nil), rows...)
		fresh[m.selected].Generation++
		m.sync(gamepreview.Status{PID: size.X, Workers: fresh})
		if m.rss != 64<<20 {
			t.Fatal("draft crossed generation")
		}
		m.sync(gamepreview.Status{})
		if len(m.rows) != 0 {
			t.Fatal("workers survived preview")
		}
	}
}

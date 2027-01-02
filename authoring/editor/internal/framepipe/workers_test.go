package framepipe

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/foundation/core"
)

type testWorker struct {
	row      control.Status
	rebuilds int
}

func (w *testWorker) ID() string                    { return w.row.ID }
func (w *testWorker) PreviewStatus() control.Status { return w.row }
func (w *testWorker) Rebuild()                      { w.rebuilds++ }
func (w *testWorker) SetLimits(rss, vm uint64) error {
	if rss == 9 {
		return errors.New("not allowed")
	}
	w.row.ResidentLimit, w.row.VirtualLimit = rss, vm
	return nil
}

func TestWorkerCommands(t *testing.T) {
	first := &testWorker{row: control.Status{ID: "nav", PID: 42, CanLimit: true}}
	second := &testWorker{row: control.Status{ID: "sound", PID: 43, Generation: 5, CanLimit: true}}
	var request, reply bytes.Buffer
	h := header{frameMagic, 1, 3, 2, 0}
	cmd := Command{Slot: 2, PID: 43, Generation: 5, Action: Limits, Resident: 32 << 20, Virtual: 1 << 30}
	binary.Write(&request, binary.LittleEndian, h)
	binary.Write(&request, binary.LittleEndian, cmd)
	if err := Serve(&request, &reply, func(img *image.RGBA, ev []core.InputEvent, _ int) error {
		if len(ev) > 0 || second.row.ResidentLimit != cmd.Resident {
			t.Fatal("wrong frame boundary")
		}
		img.Pix[0] = 123
		return nil
	}, first, second); err != nil {
		t.Fatal(err)
	}
	img, rows, err := Request(io.Discard, &reply, 1, image.Pt(3, 2), nil, nil, cmd)
	if err != nil || img.Pix[0] != 123 || len(rows) != 2 || rows[0].ResidentLimit != 0 || rows[1].VirtualLimit != cmd.Virtual {
		t.Fatal(rows, err)
	}
	reg, _ := register([]control.Worker{first, second})
	cmd = Command{Action: Rebuild, Slot: 1, PID: 42}
	if err := reg.execute(cmd); err != nil || first.rebuilds != 1 || second.rebuilds != 0 {
		t.Fatal(first, second, err)
	}
	for _, bad := range []Command{
		{Slot: 1, PID: 41, Action: Rebuild}, {Slot: 1, PID: 42, Generation: 1, Action: Rebuild},
		{Slot: 1, PID: 42, Action: Limits, Resident: 2, Virtual: 1}, {Slot: 1, PID: 42, Action: 1234},
	} {
		if err := reg.execute(bad); err != nil || reg.report()[0].Problem == "" {
			t.Fatal(bad, err)
		}
	}
	if err := reg.execute(Command{Action: SetSpeed, Resident: 4}); err != nil || reg.slow != 4 {
		t.Fatal("slow motion", reg.slow, err)
	}
	for _, bad := range []Command{{Action: SetSpeed}, {Action: SetSpeed, Resident: maxSlow + 1}, {Action: Rebuild}} {
		if err := reg.execute(bad); err == nil || reg.slow != 4 {
			t.Fatal(bad)
		}
	}
	first.row.Building = true
	reg.execute(cmd)
	if first.rebuilds != 1 || first.row.ResidentLimit != 0 {
		t.Fatal("stale edit applied")
	}
	first.row.Building = false
	reg.execute(Command{Slot: 1, Action: Limits, PID: 42, Resident: 9})
	if reg.report()[0].Problem != "not allowed" {
		t.Fatal("lost diagnostic")
	}
	first.row.ID = "other"
	if err := reg.execute(cmd); !errors.Is(err, ErrFrame) {
		t.Fatal("id changed", err)
	}
}

func TestWorkerReportBounds(t *testing.T) {
	w := &testWorker{row: control.Status{ID: "nav", Problem: strings.Repeat("é", 5000)}}
	if _, err := register([]control.Worker{w, w}); !errors.Is(err, ErrFrame) {
		t.Fatal("duplicate")
	}
	reg, err := register([]control.Worker{w})
	if err != nil || len(reg.report()[0].Problem) != 256 {
		t.Fatal(err)
	}
	if err := reg.execute(Command{Slot: 2, Action: Rebuild}); !errors.Is(err, ErrFrame) {
		t.Fatal(err)
	}
	for _, bad := range []string{"bad", `[{"ID":"bad\nname"}]`, `[{"ID":"a"},{"ID":"a"}]`, `[{"ID":""}]`} {
		var buf bytes.Buffer
		binary.Write(&buf, binary.LittleEndian, uint32(len(bad)))
		buf.WriteString(bad)
		if _, err := readReport(&buf); !errors.Is(err, ErrFrame) {
			t.Fatal(bad, err)
		}
	}
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, uint32(maxReport+1))
	if _, err := readReport(&b); !errors.Is(err, ErrFrame) {
		t.Fatal(err)
	}
}

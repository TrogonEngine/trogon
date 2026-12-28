package window

import (
	"testing"
	"testing/fstest"

	"github.com/gogpu/gpucontext"
)

func TestPenPower(t *testing.T) {
	var w Plugin
	w.pen.push(gpucontext.PointerEvent{Type: gpucontext.PointerDown, Button: gpucontext.ButtonEraser, Pressure: .3})
	if p := w.Pen(); !p.Down || !p.Eraser || p.Pressure != .3 {
		t.Fatal(p)
	}
	w.pen.push(gpucontext.PointerEvent{Type: gpucontext.PointerCancel})
	if w.Pen().InRange {
		t.Fatal("lost pen")
	}
	power := linuxPower(fstest.MapFS{"BAT/type": {Data: []byte("Battery")}, "BAT/status": {Data: []byte("Discharging")}, "BAT/capacity": {Data: []byte("43\n")}})
	if !power.OnBattery || !power.Battery || power.Percent != 43 {
		t.Fatal(power)
	}
}

package assets

import (
	"errors"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestWindMaterial(t *testing.T) {
	m := DefaultMaterial()
	still := len(EncodeMaterial(NewGUID(), &m))
	m.Wind = gfx.WindBend{Sway: .1, Bend: .2, Flutter: .3, Push: 4}
	raw := EncodeMaterial(NewGUID(), &m)
	_, got, err := DecodeMaterial(raw, DefaultLimits())
	if err != nil || got.MaterialDesc(nil).Wind != m.Wind || len(raw) <= still {
		t.Error("the wind is lost", got, err)
	}
	m.Wind.Push = -1
	if _, _, err := DecodeMaterial(EncodeMaterial(NewGUID(), &m), DefaultLimits()); !errors.Is(err, ErrCorrupt) {
		t.Error("a negative push is accepted", err)
	}
}

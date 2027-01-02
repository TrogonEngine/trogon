package assets

import (
	"errors"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestThinFilmMaterial(t *testing.T) {
	nan := float32(math.NaN())
	for _, c := range []struct {
		film gfx.MaterialOptics
		ok   bool
	}{
		{gfx.MaterialOptics{Film: 1, FilmIOR: 1.33, FilmThickness: 420}, true},
		{gfx.MaterialOptics{Film: .5, FilmThickness: 10000}, true},
		{gfx.MaterialOptics{FilmIOR: 3}, true},
		{gfx.MaterialOptics{Film: 1.1}, false},
		{gfx.MaterialOptics{Film: nan}, false},
		{gfx.MaterialOptics{Film: 1, FilmIOR: .9}, false},
		{gfx.MaterialOptics{Film: 1, FilmIOR: 3.1}, false},
		{gfx.MaterialOptics{Film: 1, FilmThickness: -1}, false},
		{gfx.MaterialOptics{Film: 1, FilmThickness: 10001}, false},
	} {
		m := DefaultMaterial()
		m.Optics = c.film
		_, got, err := DecodeMaterial(EncodeMaterial(NewGUID(), &m), DefaultLimits())
		if !c.ok {
			if !errors.Is(err, ErrCorrupt) {
				t.Error("accepted", c.film, err)
			}
		} else if err != nil || got.MaterialDesc(nil).Params.Optics != c.film {
			t.Error("lost", c.film, err)
		}
	}
}

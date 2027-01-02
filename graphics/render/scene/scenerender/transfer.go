package scenerender

import (
	"bytes"
	"cmp"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// SetUpcomingViews preloads pages for film or gameplay cuts without
// publishing additional render views. Call between extractions. Keep
// the current forecast through the cut until the new depth is available.
func (p *Plugin) SetUpcomingViews(views ...gfx.View) error {
	for _, v := range views {
		if v.Width == 0 || v.Height == 0 || v.Proj[11] != -1 || v.Proj[10] != 0 || v.Proj[0] <= 0 || v.Proj[5] <= 0 || v.Proj[14] <= 0 || !finite(v.Proj[0]+v.Proj[5]+v.Proj[14]) {
			return core.Codef(core.CodeInvalid, "scenerender: expected a perspective cut camera")
		}
		for _, x := range v.View {
			if !finite(x) {
				return core.Codef(core.CodeInvalid, "scenerender: invalid camera transform")
			}
		}
	}
	p.upcoming = append(p.upcoming[:0], views...)
	p.snapshot.drop()
	return nil
}

// TileUploadBytes excludes the indirection table and initial atlas uploads.
func (p *Plugin) TileUploadBytes() int { return p.joint.tiles }

type streamDemand struct {
	errorPixels             float32
	pending, allowance, age int
	known                   bool
}
type transferOffer struct {
	demand      *streamDemand
	benefit     float64
	cost, units int
	tile        bool
	guid        assets.GUID
}
type jointBudget struct {
	active bool
	tiles  int
	offers []transferOffer
}

func (o transferOffer) score() float64 {
	// Age breaks starvation under continuous motion, including movement
	// between two regions whose pages compete for the same physical slots.
	return o.benefit * math.Exp2(float64(min(o.demand.age, 60))/4) / float64(o.cost)
}
func (b *jointBudget) allocate(remaining int) {
	slices.SortStableFunc(b.offers, func(a, c transferOffer) int {
		if d := cmp.Compare(c.score(), a.score()); d != 0 {
			return d
		}
		return bytes.Compare(a.guid[:], c.guid[:])
	})
	for _, o := range b.offers {
		size := min(o.cost*o.units, remaining)
		if o.tile {
			size = size / o.cost * o.cost
		} else {
			size &= ^3
		}
		o.demand.allowance = size
		if size == 0 {
			o.demand.age = min(60, o.demand.age+1)
		} else {
			o.demand.age = 0
		}
		remaining -= size
	}
	clear(b.offers)
	b.offers = b.offers[:0]
}

func (p *Plugin) planTransfers() {
	b := &p.joint
	b.tiles = 0
	b.active = p.cfg.SharedUploadBytes > 0 && p.capture == nil
	if !b.active {
		return
	}
	for i := range p.streams {
		s := p.streams[(p.geometryTurn+i)%len(p.streams)]
		d := &s.transfer
		d.allowance = 0
		if d.known && d.pending == 0 {
			continue
		}
		// Peak error is measured during the last selection. Newly visible
		// objects start with a one-page probe until feedback is available.
		errorPixels := max(1, min(4096, float64(d.errorPixels)))
		if !d.known {
			errorPixels = 128
		}
		b.offers = append(b.offers, transferOffer{demand: d, benefit: errorPixels * errorPixels, cost: 64 << 10, units: min(4, max(1, d.pending))})
	}
	for _, e := range p.materials {
		s := e.pages
		if s == nil {
			continue
		}
		p.resolveUV(s)
		d := &s.transfer
		d.allowance = 0
		if len(s.regions)+len(s.visibleTiles) == 0 {
			continue
		}
		benefit, n := s.cache.FeedbackDemand(s.visibleTiles, s.regions)
		if n == 0 {
			// Intermediate mips get spare bandwidth after fine pages.
			if d.pending == 0 {
				continue
			}
			benefit, n = 1, d.pending
		}
		b.offers = append(b.offers, transferOffer{demand: d, benefit: benefit, cost: s.cache.TileBytes(), units: min(4, n), tile: true, guid: s.guid})
	}
	b.allocate(p.cfg.SharedUploadBytes)
}

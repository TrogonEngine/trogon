package worlds

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Crossing cuts a lower passage through solid terrain. By default the
// passage runs along Z and its covers cross it along X. AlongX swaps
// those axes. Floor gives the coordinates of its corner samples (both
// ends included). Each bank rises to TopCM over BankM metres,
// then stays level for ApproachM metres. A cover can be a roof or bridge.
type Crossing struct {
	Floor                       procedural.Region
	AlongX                      bool
	FloorCM, TopCM, ThicknessCM int32
	BankM                       int32 // horizontal run of the graded bank, zero means one metre
	ApproachM                   int32
	Covers                      []Cover
}

// Cover extends from Start to End in absolute metres along the passage.
// Its top is flush with both banks. The underside is TopCM-ThicknessCM.
type Cover struct{ Start, End int32 }

// Bounds includes both banks and their level approaches, in whole metres.
func (c Crossing) Bounds() procedural.Region {
	b := c.Floor
	if c.AlongX {
		b.MinZ -= max(c.BankM, 1) + c.ApproachM
		b.MaxZ += max(c.BankM, 1) + c.ApproachM
	} else {
		b.MinX -= max(c.BankM, 1) + c.ApproachM
		b.MaxX += max(c.BankM, 1) + c.ApproachM
	}
	return b
}

// Deck returns the horizontal footprint of one cover, bank to bank.
func (c Crossing) Deck(span Cover) procedural.Region {
	b := c.Floor
	if c.AlongX {
		b.MinZ -= max(c.BankM, 1)
		b.MaxZ += max(c.BankM, 1)
		b.MinX, b.MaxX = span.Start, span.End
	} else {
		b.MinX -= max(c.BankM, 1)
		b.MaxX += max(c.BankM, 1)
		b.MinZ, b.MaxZ = span.Start, span.End
	}
	return b
}

// CheckCrossings validates a layer before allocating samples. Coordinates
// must stay in the terrain's open interval (-limit, limit).
func CheckCrossings(cs []Crossing, limit int32) error {
	if limit <= 0 || limit > 1<<22 {
		return fmt.Errorf("invalid crossing coordinate limit")
	}
	var samples int64
	for i, c := range cs {
		f := c.Floor
		if c.BankM < 0 || c.BankM >= limit || c.ApproachM < 0 || c.ApproachM >= limit ||
			f.MinX <= -limit || f.MinZ <= -limit || f.MaxX >= limit || f.MaxZ >= limit ||
			f.MinX >= f.MaxX || f.MinZ >= f.MaxZ {
			return fmt.Errorf("crossing %d: invalid passage bounds", i)
		}
		b := c.Bounds()
		if b.MinX <= -limit || b.MinZ <= -limit || b.MaxX >= limit || b.MaxZ >= limit {
			return fmt.Errorf("crossing %d: banks outside terrain", i)
		}
		samples += int64(b.MaxX-b.MinX+1) * int64(b.MaxZ-b.MinZ+1)
		if samples > 1<<20 {
			return fmt.Errorf("crossing %d: layer exceeds 1048576 samples", i)
		}
		if c.ThicknessCM <= 0 || int64(c.TopCM)-int64(c.ThicknessCM) <= int64(c.FloorCM) ||
			c.TopCM > 1000000 || c.FloorCM < -1000000 {
			return fmt.Errorf("crossing %d: invalid height or clearance", i)
		}
		lo, hi := f.MinZ, f.MaxZ
		if c.AlongX {
			lo, hi = f.MinX, f.MaxX
		}
		if len(c.Covers) == 0 {
			return fmt.Errorf("crossing %d: missing cover", i)
		}
		for j, s := range c.Covers {
			if s.Start < lo || s.Start >= s.End || s.End > hi || j > 0 && s.Start <= c.Covers[j-1].End {
				return fmt.Errorf("crossing %d: cover %d outside passage, overlapping or out of order", i, j)
			}
		}
		for j, prev := range cs[:i] {
			a := prev.Bounds()
			if b.MinX <= a.MaxX && b.MaxX >= a.MinX && b.MinZ <= a.MaxZ && b.MaxZ >= a.MinZ {
				return fmt.Errorf("crossing %d overlaps crossing %d", i, j)
			}
		}
	}
	return nil
}

// WithPassages returns a copy with the lower terrain in its navigation
// samples. Never erase an existing road corridor or bury a placed prop.
// A planar network describes only the floor below each cover.
func (n *Network) WithPassages(stamps []Stamp) (*Network, error) {
	if len(stamps) == 0 {
		return n, nil
	}
	next := *n
	// A placement edit targets the generated road network, before
	// applying these local surfaces.
	next.generated = n.Revision()
	gr := *n.ground
	gr.height, gr.biome = slices.Clone(gr.height), slices.Clone(gr.biome)
	next.ground = &gr
	changed := make(map[procedural.Cell]bool)
	for _, s := range stamps {
		i, ok := gr.index(s.Cell)
		if !ok {
			continue
		}
		if !s.Path || n.Reserved(s.Cell) || changed[s.Cell] {
			return nil, fmt.Errorf("passage conflicts with terrain at %v", s.Cell)
		}
		changed[s.Cell] = true
		gr.height[i], gr.biome[i] = s.HeightCM, Path
	}
	for _, p := range n.Props {
		if changed[procedural.Cell{X: p.X, Z: p.Z}] {
			return nil, fmt.Errorf("passage conflicts with %s at %d,%d", p.Asset, p.X, p.Z)
		}
	}
	next.stamps = slices.DeleteFunc(slices.Clone(n.stamps), func(s Stamp) bool { return changed[s.Cell] })
	for _, s := range stamps {
		if changed[s.Cell] {
			next.stamps = append(next.stamps, s)
		}
	}
	slices.SortFunc(next.stamps, func(a, b Stamp) int { return cmp.Or(cmp.Compare(a.Cell.Z, b.Cell.Z), cmp.Compare(a.Cell.X, b.Cell.X)) })
	return &next, nil
}

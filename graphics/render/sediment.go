package render

import (
	"errors"
)

// PourSediment adds a tributary of depth metres and kg/m³ concentration.
func (h *Catchment) PourSediment(x, z int, depth, concentration float32) error {
	if !(concentration >= 0 && concentration <= 1e3) || x < 0 || z < 0 || max(x, z) >= h.n || h.cells[z*h.n+x].Sediment+depth*concentration > 1e8 {
		return errors.New("render: invalid sediment input")
	}
	if err := h.Pour(x, z, depth); err != nil {
		return err
	}
	h.cells[z*h.n+x].Sediment += depth * concentration
	return nil
}

// Turbidity is the local visual density, saturating at 1 kg/m³.
func (h *Catchment) Turbidity(x, z float32) float32 {
	u, v := (x-h.Min[0])/h.spacing, (z-h.Min[1])/h.spacing
	if !(min(u, v) >= 0 && max(u, v) <= float32(h.n-1)) {
		return 0
	}
	i, j := min(int(u), h.n-2), min(int(v), h.n-2)
	s, t := u-float32(i), v-float32(j)
	k := j*h.n + i
	return min(1, (1-t)*((1-s)*h.cells[k].mud()+s*h.cells[k+1].mud())+t*((1-s)*h.cells[k+h.n].mud()+s*h.cells[k+h.n+1].mud()))
}

func (c WaterCell) mud() float32 {
	if c.Depth <= .0001 {
		return 0
	}
	return min(1, c.Sediment/c.Depth)
}

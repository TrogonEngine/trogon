package render

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// SnowHeight is physical depth in metres for a mixture of loose
// (100 kg/m³) and compacted (500 kg/m³) snow.
func (c WaterCell) SnowHeight() float32 { return 10*(c.Snow-c.Packed) + 2*c.Packed }

func (c WaterCell) SnowDensity() float32 {
	if c.Snow <= 0 {
		return 0
	}
	return c.Snow * 1000 / c.SnowHeight()
}

// DriftSnow transports only loose snow. Wind is in packet XZ, m/s, at
// each column. Short terrain obstacles and fences cast a lee shadow.
// Transport that would leave the grid remains in the boundary column.
func (h *Catchment) DriftSnow(dt float32, wind func(x, z float32) mgl32.Vec2) error {
	if h.n < 2 || wind == nil || !(dt >= 0 && dt <= 1) {
		return errors.New("render: invalid drift step")
	}
	n := h.n
	for i := range h.cells {
		v := wind(h.Min[0]+float32(i%n)*h.spacing, h.Min[1]+float32(i/n)*h.spacing)
		if !(v.LenSqr() <= 1e6) {
			return errors.New("render: invalid snow wind")
		}
		h.work[i].previous = v
		h.work[i].water = 0
	}
	for i, c := range h.cells {
		loose := c.Snow - c.Packed
		if loose <= 0 {
			continue
		}
		v := h.work[i].previous
		speed := v.Len()
		if speed <= 2 {
			continue
		}
		dir := v.Mul(1 / speed)
		// Trace upwind to estimate shelter, then downwind over a short
		// saltation hop. A vertical barrier is a fence at the cell face.
		point := func(d int) int {
			x := i%n + int(math.Round(float64(dir[0])*float64(d)))
			z := i/n + int(math.Round(float64(dir[1])*float64(d)))
			if min(x, z) < 0 || max(x, z) >= n {
				return -1
			}
			return z*n + x
		}
		strength := float32(1)
		prev := i
		for d := 1; d <= 8; d++ {
			j := point(-d)
			if j < 0 {
				break
			}
			rise := h.cells[j].Bed - c.Bed
			if j%n != prev%n && h.cells[min(j%n, prev%n)+(prev/n)*n].Blocked[0] || j/n != prev/n && h.cells[min(j/n, prev/n)*n+prev%n].Blocked[1] {
				rise = max(rise, 1)
			}
			strength = min(strength, max(0, 1-rise/(.35*h.spacing*float32(d))))
			prev = j
		}
		move := loose * strength * (1 - float32(math.Exp(-.18*float64(dt*(speed-2)))))
		if move <= 0 {
			continue
		}
		dest := i
		steps := min(8, 1+int(.09*speed/h.spacing))
		for d := 1; d <= steps; d++ {
			j := point(d)
			if j < 0 {
				break
			}
			if h.cells[j].Bed-c.Bed > speed*.08 {
				break
			}
			dest = j
			if h.work[j].previous.LenSqr() < .25*speed*speed {
				break
			}
		}
		if dest != i {
			h.work[i].water -= move
			h.work[dest].water += move
		}
	}
	for i := range h.cells {
		c := &h.cells[i]
		c.Snow = max(c.Packed, c.Snow+h.work[i].water)
	}
	return nil
}

package render

import (
	"errors"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// CatchmentTiles solves adjacent terrain grids together. Its workspace
// owns the cross-tile faces so the original grids remain valid closed
// snapshots when separated. Use Domain for queries spanning seams.
type CatchmentTiles struct {
	tiles   []*Catchment
	perSide int
	domain  *Catchment
}

// JoinCatchments expects a row-major square of equal, contiguous grids,
// without a duplicated perimeter. The assembled side is at most 512.
func JoinCatchments(tiles ...*Catchment) (*CatchmentTiles, error) {
	side := int(math.Sqrt(float64(len(tiles))))
	if side < 2 || side*side != len(tiles) || tiles[0] == nil || tiles[0].n < 2 || tiles[0].n*side > 512 {
		return nil, errors.New("render: invalid water tile layout")
	}
	n := tiles[0].n * side
	h, err := NewCatchment(tiles[0].Min, tiles[0].spacing, n, make([]WaterCell, n*n))
	if err != nil {
		return nil, err
	}
	t := &CatchmentTiles{tiles: slices.Clone(tiles), perSide: side, domain: h}
	if err := t.gather(); err != nil {
		return nil, err
	}
	return t, nil
}

// Domain is the complete field after the last Step. Treat it as read-only.
// Its snapshot includes momentum across all internal tile boundaries.
func (t *CatchmentTiles) Domain() *Catchment { return t.domain }

func (t *CatchmentTiles) gather() error {
	h := t.domain
	n := h.n / t.perSide
	for k, a := range t.tiles {
		pos := t.tiles[0].Min.Add(mgl32.Vec2{float32(k % t.perSide * n), float32(k / t.perSide * n)}.Mul(h.spacing))
		if a == nil || a.n != n || a.spacing != h.spacing || !(a.Min.Sub(pos).Len() <= .001*h.spacing) {
			return errors.New("render: mismatched water tile")
		}
	}
	h.Min = t.tiles[0].Min
	for k, a := range t.tiles {
		at := k%t.perSide*n + k/t.perSide*n*h.n
		for row := range n {
			dest := h.cells[at+row*h.n : at+row*h.n+n]
			for col, c := range a.cells[row*n : row*n+n] {
				old := dest[col]
				if col == n-1 && !c.Blocked[0] {
					c.Flux[0], c.Velocity[0] = old.Flux[0], old.Velocity[0]
				}
				if row == n-1 && !c.Blocked[1] {
					c.Flux[1], c.Velocity[1] = old.Flux[1], old.Velocity[1]
				}
				dest[col] = c
			}
		}
	}
	return nil
}

// Step incorporates local pours and edits before taking a common Courant
// step. Advance the collection once instead of stepping its tiles individually.
func (t *CatchmentTiles) Step(dt float32, f Forecast, storms []Storm, drying float32) error {
	if err := t.gather(); err != nil {
		return err
	}
	h := t.domain
	if err := h.Step(dt, f, storms, drying); err != nil {
		return err
	}
	n := h.n / t.perSide
	for k, a := range t.tiles {
		at := k%t.perSide*n + k/t.perSide*n*h.n
		for row := range n {
			dst := a.cells[row*n : row*n+n]
			copy(dst, h.cells[at+row*h.n:at+row*h.n+n])
			dst[n-1].Flux[0], dst[n-1].Velocity[0] = 0, 0
			if row == n-1 {
				for col := range n {
					dst[col].Flux[1], dst[col].Velocity[1] = 0, 0
				}
			}
		}
	}
	return nil
}

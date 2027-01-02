package render

import (
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Each tile traces an overlap but resolves only [first,end). Local row
// zero is row top of the view. All tiles have equal storage and stride.
type pathTile struct {
	top, first, end, rows uint32
	buf, net              gfx.BufferID
	trace                 [2]rayTraceGroup
	filter, resolve       gfx.BindGroupID
	velocity              gfx.TextureID // in filter
}

// The five spatial passes reach 31 rows. Leave another 25 for the
// initial variance estimate and the previous frame's light candidates.
const pathGuard = 56

func pathLayout(w, h uint32, limit, stride uint64) (count, rows uint32) {
	// Heights and row offsets share one word in the header and the draw.
	if w == 0 || h == 0 || max(w, h) > math.MaxUint16 || limit <= pathPixelsAt {
		return 0, 0
	}
	// Shader storage offsets are in 32-bit words.
	capacity := min(limit, uint64(math.MaxUint32)*4)
	if pathStorage(w, h, stride) <= capacity {
		return 1, h
	}
	maxRows := uint32((capacity - pathPixelsAt) / (uint64(w) * stride))
	// Bound duplicate work and memory even on very small devices.
	if maxRows < 3*pathGuard {
		return 0, 0
	}
	inner, span := h-2*pathGuard, maxRows-2*pathGuard
	count = (inner + span - 1) / span
	return count, (inner+count-1)/count + 2*pathGuard
}

func pathBand(i, count, rows, h uint32) pathTile {
	tile := pathTile{rows: rows, end: h}
	if count == 1 {
		return tile
	}
	span := h - 2*pathGuard
	tile.top = i * span / count
	if i != 0 {
		tile.first = tile.top + pathGuard
	}
	if i+1 < count {
		tile.end = (i+1)*span/count + pathGuard
	}
	return tile
}

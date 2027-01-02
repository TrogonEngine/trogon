package render

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Independent pilot cycles are charged to the budget but excluded from
// the estimator. A lucky or unlucky pilot cannot bias the final light.
const budgetProbe = 4
const budgetSide = 8

func (c ReferenceSettings) cyclePaths() int {
	if c.Spectral {
		return 16
	}
	return 1
}

func (c ReferenceSettings) checkBudget(pixels int) error {
	if c.PathBudget == 0 {
		return nil
	}
	batch := uint64(c.cyclePaths())
	n := uint64(pixels) * uint64(max(1, c.DenoisePasses))
	if c.PathBudget%batch != 0 || c.PathBudget < n*batch*(budgetProbe+2) || c.PathBudget > n*uint64(c.Samples) {
		return fmt.Errorf("render: path budget needs %d to %d paths in multiples of %d", n*batch*(budgetProbe+2), n*uint64(c.Samples), batch)
	}
	if c.Adaptive != 0 || c.DeepSamples != 0 {
		return fmt.Errorf("render: a frame path budget excludes adaptive stopping and deep capture")
	}
	return nil
}

type noiseTile struct {
	count    int
	variance float64
}

// Distribute whole spectra. For independent estimates, minimum total
// squared error calls for sample counts proportional to standard deviation.
// Bound the allocation so rare features missed by the pilot retain a floor.
func budgetPaths(tiles []noiseTile, width, height, limit, batch int, total uint64) []uint32 {
	pixels := width * height
	production := total - uint64(pixels)*budgetProbe
	low := max(2, int(production/uint64(pixels))/4)
	high := limit/batch - budgetProbe
	var mean float64
	for i, t := range tiles {
		tiles[i].variance = math.Sqrt(t.variance / float64(t.count))
		mean += tiles[i].variance * float64(t.count) / float64(pixels)
	}
	// Normalize and give zero-variance tiles a small share of the excess
	// whenever high-variance tiles reach their per-pixel cap.
	for i := range tiles {
		if mean == 0 {
			tiles[i].variance = 1
		} else {
			tiles[i].variance = tiles[i].variance/mean + .02
		}
	}
	lo, hi := 0.0, float64(high)*50
	for range 52 {
		k := (lo + hi) * .5
		var assigned float64
		for _, t := range tiles {
			assigned += float64(t.count) * min(float64(high), max(float64(low), k*t.variance))
		}
		if assigned > float64(production) {
			hi = k
		} else {
			lo = k
		}
	}
	counts := make([]uint32, pixels)
	left := production
	var fraction float64
	for i := range counts {
		t := tiles[(i/width/budgetSide)*((width+budgetSide-1)/budgetSide)+(i%width)/budgetSide]
		fraction += min(float64(high), max(float64(low), lo*t.variance))
		n := uint64(fraction)
		fraction -= float64(n)
		// Reserve the minimum for all remaining pixels and never leave more
		// than their capacity. This also absorbs any final rounding error.
		remain := uint64(pixels - i - 1)
		n = min(n, left-remain*uint64(low))
		if left > remain*uint64(high) {
			n = max(n, left-remain*uint64(high))
		}
		counts[i] = uint32(n) * uint32(batch)
		left -= n
	}
	return counts
}

// Use the same shader, scene bindings, photon map and strip layout as
// production. The probe returns the squared RGB deviation of four cycles.
func (r *Renderer) probeBudget(ctx context.Context, reader gfx.BufferReader, c ReferenceSettings, pass, width, height, rows, stride int, raw []byte, buf gfx.BufferID, pipe gfx.PipelineID, group gfx.BindGroupID, volumes bool) ([]uint32, error) {
	across := (width + budgetSide - 1) / budgetSide
	tiles := make([]noiseTile, across*((height+budgetSide-1)/budgetSide))
	batch := c.cyclePaths()
	modes := binary.LittleEndian.Uint32(raw[64:])
	putU32(raw[64:], modes|512)
	putU32(raw[8:], uint32(budgetProbe*batch))
	putU32(raw[24:], c.Seed^0x7158fa93)
	compact := make([]byte, 4*width*rows)
	for y := 0; y < height; y += rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := min(rows, height-y)
		putU32(raw[16:], uint32(c.FirstRow+y))
		putU32(raw[20:], uint32(n))
		estimates := compact[:4*width*n]
		probeSeed := c.Seed ^ 0x7158fa93
		var restored bool
		if c.Strips != nil {
			var err error
			restored, err = c.Strips.RestoreStrip(pass, c.FirstRow+y, n, probeSeed, estimates)
			if err != nil {
				return nil, err
			}
		}
		if !restored {
			if err := r.dev.WriteBuffer(buf, 0, raw[:referenceHeader]); err != nil {
				return nil, err
			}
			if err := r.dispatchReference(pipe, group, uint32((width+7)/8), uint32((n+7)/8), volumes); err != nil {
				return nil, err
			}
			data := raw[referenceHeader : referenceHeader+width*n*stride]
			if err := reader.ReadBuffer(buf, referenceHeader, data); err != nil {
				return nil, err
			}
			for i := range width * n {
				copy(estimates[4*i:4*i+4], data[i*stride:i*stride+4])
			}
			if c.Strips != nil {
				if err := c.Strips.SaveStrip(pass, c.FirstRow+y, n, probeSeed, estimates); err != nil {
					return nil, err
				}
			}
		}
		for i := range width * n {
			v := math.Float32frombits(binary.LittleEndian.Uint32(estimates[i*4:]))
			if !(v >= 0 && v <= math.MaxFloat32) {
				return nil, fmt.Errorf("render: nonfinite path budget probe")
			}
			t := &tiles[(y+i/width)/budgetSide*across+(i%width)/budgetSide]
			t.variance += float64(v)
			t.count++
		}
	}
	putU32(raw[64:], modes)
	cycles := c.PathBudget / uint64(batch)
	passes := uint64(max(1, c.DenoisePasses))
	count := cycles / passes
	if uint64(pass) < cycles%passes {
		count++
	}
	return budgetPaths(tiles, width, height, c.Samples, batch, count), nil
}

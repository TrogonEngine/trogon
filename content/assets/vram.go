package assets

import (
	"math"
	"sync/atomic"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// VRAMAccount implements [assets.VRAM] with atomic counters, so the
// renderer can report from its own thread and the loaders can read the
// headroom without a lock. The zero value is an account with no budget.
type VRAMAccount struct {
	budget      atomic.Int64
	used        atomic.Int64
	peak        atomic.Int64
	live        atomic.Int64
	over        atomic.Uint64
	mipsDropped atomic.Uint64
	cat         [assets.NumVRAMCategories]atomic.Int64
}

var _ assets.VRAM = (*VRAMAccount)(nil)

// Alloc implements [assets.VRAM].
func (v *VRAMAccount) Alloc(c assets.VRAMCategory, n int64) {
	if n <= 0 || c >= assets.NumVRAMCategories {
		return
	}
	v.cat[c].Add(n)
	v.live.Add(1)
	used := v.used.Add(n)
	for {
		p := v.peak.Load()
		if used <= p || v.peak.CompareAndSwap(p, used) {
			break
		}
	}
	if b := v.budget.Load(); b > 0 && used > b && used-n <= b {
		v.over.Add(1)
	}
}

// Free implements [assets.VRAM].
func (v *VRAMAccount) Free(c assets.VRAMCategory, n int64) {
	if n <= 0 || c >= assets.NumVRAMCategories {
		return
	}
	v.cat[c].Add(-n)
	v.live.Add(-1)
	v.used.Add(-n)
}

// SetBudget implements [assets.VRAM].
func (v *VRAMAccount) SetBudget(n int64) { v.budget.Store(max(n, 0)) }

// Headroom implements [assets.VRAM].
func (v *VRAMAccount) Headroom() int64 {
	b := v.budget.Load()
	if b <= 0 {
		return math.MaxInt64
	}
	return b - v.used.Load()
}

// Stats implements [assets.VRAM].
func (v *VRAMAccount) Stats() assets.VRAMStats {
	return assets.VRAMStats{
		Budget:        v.budget.Load(),
		Used:          v.used.Load(),
		Peak:          v.peak.Load(),
		Textures:      v.cat[assets.VRAMTexture].Load(),
		Meshes:        v.cat[assets.VRAMMesh].Load(),
		Buffers:       v.cat[assets.VRAMBuffer].Load(),
		RenderTargets: v.cat[assets.VRAMRenderTarget].Load(),
		Other:         v.cat[assets.VRAMOther].Load(),
		Allocations:   v.live.Load(),
		OverBudget:    v.over.Load(),
		MipsDropped:   v.mipsDropped.Load(),
	}
}

// fitTexture returns t without as many top mips as it takes to fit in the
// headroom, keeping at least minEdge texels on the larger edge (or one
// mip), and counts the dropped levels. It stops only at sizes in whole
// blocks, as the GPU takes no others.
func (v *VRAMAccount) fitTexture(t *assets.Texture, minEdge uint32) *assets.Texture {
	room := v.Headroom()
	if room == math.MaxInt64 || t.GPUBytes() <= room {
		return t
	}
	drop, block := 0, t.Format.BlockSize()
	for i := 1; i < len(t.Mips); i++ {
		w, h := t.MipSize(i)
		if max(w, h) < minEdge {
			break
		}
		if w%block != 0 || h%block != 0 {
			continue
		}
		drop = i
		if t.DropMips(drop).GPUBytes() <= room {
			break
		}
	}
	if drop == 0 {
		return t
	}
	v.mipsDropped.Add(uint64(drop))
	return t.DropMips(drop)
}

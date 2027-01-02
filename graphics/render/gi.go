package render

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi"
)

// giState is the uploaded irradiance volume ([gfx.IrradianceVolume]).
type giState struct {
	buf      gfx.BufferID
	capacity uint64
	gen      uint64 // bumped when buf is replaced: lit groups are remade
	vol      *gfx.IrradianceVolume
	version  uint64
	data     []byte
	filtered bool
}

// giBuffer returns the probe buffer, made (empty) on first use.
func (r *Renderer) giBuffer() (gfx.BufferID, error) {
	g := &r.gi
	if g.buf == 0 {
		b, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "gi.probes", Size: 64,
			Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemUniform})
		if err != nil {
			return 0, err
		}
		g.buf, g.capacity = b, 64
	}
	return g.buf, nil
}

// prepareIrradiance uploads the frame's irradiance volume when it changed,
// and remakes the lit groups when the buffer was replaced.
func (r *Renderer) prepareIrradiance(p *gfx.FramePacket) error {
	g := &r.gi
	v := p.Environment.Irradiance
	if r.low() || v == nil || (v == g.vol && v.Version == g.version) {
		return nil
	}
	n := v.Res[0] * v.Res[1] * v.Res[2]
	if v.Res[0] < 1 || v.Res[1] < 1 || v.Res[2] < 1 || n > gfx.MaxIrradianceProbes || len(v.SH) != n {
		return fmt.Errorf("irradiance volume of %v probes (at most %d) with %d coefficient sets", v.Res, gfx.MaxIrradianceProbes, len(v.SH))
	}
	g.data = g.data[:0]
	filtered := r.autoGI.scene != nil && r.autoGI.scene.Volume() == v
	for i := range v.SH {
		sh := v.SH[i]
		if filtered {
			if len(r.autoGI.regions) > 1 && r.autoGI.seed != nil {
				sh = regionSeed(r.autoGI.seed, r.autoGI.scene.ProbePosition(i))
			} else {
				sh = seedProbe(v, r.autoGI.seed, i)
			}
		}
		for channel := range 3 {
			for k := range 4 {
				g.data = binary.LittleEndian.AppendUint32(g.data, math.Float32bits(sh[k][channel]))
			}
		}
	}
	if filtered {
		g.data = append(g.data, make([]byte, (dynamicgi.FilteredProbeBytes-48)*n)...)
		g.data = r.autoGI.scene.AppendRegions(g.data)
		g.data = append(g.data, make([]byte, r.autoGI.scene.FilteredSize(r.autoGI.src)-len(g.data))...)
		if r.autoGI.seed == nil && r.autoGI.src.Sky {
			for i := range n {
				binary.LittleEndian.PutUint32(g.data[dynamicgi.UnlitOffset(n, i):], math.Float32bits(dynamicgi.Unlit))
			}
		}
	}
	moved := filtered && r.autoGI.movedFrom != nil && r.autoGI.movedFrom == g.vol && g.filtered
	if _, err := r.giBuffer(); err != nil {
		return err
	}
	old := g.buf
	if size := uint64(len(g.data)); size > g.capacity || moved {
		b, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "gi.probes", Size: size,
			Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemUniform})
		if err != nil {
			return err
		}
		defer r.Defer(old.Resource()) // after the light in it was carried over
		g.buf, g.capacity = b, size
		g.gen++
		if err := r.remakeLitGroups(); err != nil {
			return err
		}
	}
	if err := r.dev.WriteBuffer(g.buf, 0, g.data); err != nil {
		return err
	}
	g.vol, g.version, g.filtered = v, v.Version, filtered
	r.autoGI.movedFrom = nil
	if moved {
		a := &r.autoGI
		idx, used, err := a.scene.Carry(old, g.buf, a.movedRegions, a.regions, a.src, a.seed != nil)
		if idx != 0 {
			r.last = idx
		}
		for _, res := range used {
			r.Defer(res)
		}
		if err != nil {
			g.vol = nil // the light in the buffer is not complete
			return err
		}
	}
	return nil
}

// remakeLitGroups makes the views' and the captures' lit groups again,
// after a buffer they bind was replaced.
func (r *Renderer) remakeLitGroups() error {
	for i := range r.views {
		t := &r.views[i]
		if t.litGroup == 0 {
			continue
		}
		r.Defer(t.litGroup.Resource())
		r.Defer(t.refractGroup.Resource())
		r.Defer(t.waterGroup.Resource())
		t.waterGroup = 0
		t.refractGroup, t.transparentGroup = 0, 0
		var err error
		if t.litGroup, err = r.litGroup("view", t.ao, &t.lb, t.rtRefl); err != nil {
			t.litGroup = 0
			return err
		}
	}
	s := &r.shared
	if s.capLitG != 0 {
		r.Defer(s.capLitG.Resource())
		var err error
		if s.capLitG, err = r.litGroup("capture", s.whiteLinear, &s.capLights, s.whiteLinear); err != nil {
			s.capLitG = 0
			return err
		}
	}
	return nil
}

// fillIrradiance sets the frame's irradiance volume fields.
func (r *Renderer) fillIrradiance(p *gfx.FramePacket, f *gpuFrame) {
	v := p.Environment.Irradiance
	if r.low() || v == nil || v != r.gi.vol {
		return
	}
	f.GiMin = v.Min.Vec4(1)
	f.GiMax = v.Max.Vec4(0)
	f.GiRes = [4]uint32{uint32(v.Res[0]), uint32(v.Res[1]), uint32(v.Res[2]), 0}
	if r.gi.filtered {
		f.GiRes[3] = uint32(max(1, len(r.autoGI.regions)))
		if r.autoGI.src.Quadratic {
			f.GiMax[3] = 1
		}
	}
}

func (g *giState) free(r *Renderer) {
	if g.buf != 0 {
		r.Defer(g.buf.Resource())
		*g = giState{}
	}
}

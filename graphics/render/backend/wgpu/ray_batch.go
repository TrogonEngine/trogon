//go:build trogon_rayquery && !rust && !(js && wasm)

package wgpu

import (
	"errors"
	"fmt"
	"math"

	gw "github.com/trogonengine/gpu"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

var _ gfx.RayPipelineDevice = (*Device)(nil)

// Keep inline traversal available when building with an SDK that predates
// the dedicated pipeline extension.
type nativeRayPipeline interface {
	SupportsRayPipeline() bool
	TraceRays(*gw.RayScene, [][8]float32) ([][4]uint32, error)
}

func (d *Device) rayPipeline() (nativeRayPipeline, error) {
	if err := d.checkRayQueries(); err != nil {
		return nil, err
	}
	p, ok := any(d.dev).(nativeRayPipeline)
	if !ok || !p.SupportsRayPipeline() {
		return nil, gfx.ErrUnsupported
	}
	return p, nil
}

func (d *Device) SupportsRayPipeline() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.rayPipeline()
	return err == nil
}

func (d *Device) TraceRays(group gfx.BindGroupID, rays []gfx.TraceRay) ([]gfx.RayHit, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, err := d.rayPipeline()
	if err != nil {
		return nil, err
	}
	g, ok := d.bindGroups.Get(core.Handle[bindGroupObj](group))
	if !ok || g.rays.scene == nil {
		return nil, gfx.ErrInvalidHandle
	}
	if len(rays) > 1<<20 {
		return nil, errors.New("wgpu: too many rays in batch")
	}
	in := make([][8]float32, len(rays))
	for i, r := range rays {
		in[i] = [8]float32{r.Origin[0], r.Origin[1], r.Origin[2], r.Min, r.Direction[0], r.Direction[1], r.Direction[2], r.Max}
	}
	out, err := p.TraceRays(g.rays.scene, in)
	if errors.Is(err, gw.ErrDeviceLost) {
		return nil, fmt.Errorf("%w: trace rays: %w", gfx.ErrDeviceLost, err)
	}
	if err != nil {
		return nil, err
	}
	if len(out) != len(rays) {
		return nil, errors.New("wgpu: incomplete ray readback")
	}
	hits := make([]gfx.RayHit, len(out))
	for i, h := range out {
		if h[3] == ^uint32(0) {
			hits[i].Instance = -1
			continue
		}
		hits[i] = gfx.RayHit{Hit: true, Instance: int32(h[3]), CustomData: h[0], Primitive: h[1], T: math.Float32frombits(h[2])}
	}
	return hits, nil
}

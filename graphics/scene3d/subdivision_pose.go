package scene3d

import (
	"errors"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Subdivision and joint transforms don't commute. Pose each original
// control point first, including its shape offsets and cached motion.
// Every material part refers to the same unsplit control mesh.
type subdivisionPose struct {
	surface  *usdSurface
	controls *Geometry
	points   []uint32
	normals  []int
}

func (d *usdReader) controlGeometry(part usdPart, skin *usdInfluences, shapes []usdShape) (*Geometry, error) {
	data := part.surface.controls
	count := len(data.Numbers) / 3
	if len(shapes)+len(part.g.morphs) > maxStoredMorphs || count > 2000000-d.skeletons.vertices ||
		len(shapes)+len(part.g.morphs) > (2000000-d.skeletons.deltas)/count {
		return nil, errors.New("animated subdivision cage exceeds vertex or shape budget")
	}
	d.skeletons.vertices += count
	d.skeletons.deltas += count * (len(shapes) + len(part.g.morphs))
	cage := &Geometry{vertices: make([]float32, stride*count)}
	if skin != nil {
		cage.influences = make([]gfx.Influence, count)
	}
	ids := make([]uint32, count)
	for i := range count {
		if i%4096 == 0 && d.ctx.Err() != nil {
			return nil, d.ctx.Err()
		}
		p := usdVec(data.Numbers[3*i:])
		copy(cage.vertices[stride*i:], p[:])
		ids[i] = uint32(i)
		if skin != nil {
			f, err := skin.at(i)
			if err != nil {
				return nil, err
			}
			cage.influences[i] = f
		}
	}
	if len(part.times) > 1 {
		for _, time := range part.times[1:] {
			sample := usdVectorsAt(data, time)
			mt := gfx.MorphTarget{Vertices: ids, Position: make([][3]float32, count)}
			for i := range count {
				mt.Position[i] = sample.at(i).Sub(cage.point(uint32(i)))
			}
			cage.morphs = append(cage.morphs, mt)
		}
	}
	for _, shape := range shapes {
		cage.morphs = append(cage.morphs, shape.target(ids))
	}
	return cage, nil
}

func (p *subdivisionPose) apply(o *Object, out *Geometry) {
	source := *o
	source.Geometry = p.controls
	controls := source.posed()
	xyz := make([]float64, len(controls.vertices)/stride*3)
	for i := range len(xyz) / 3 {
		for j := range 3 {
			xyz[3*i+j] = float64(controls.vertices[stride*i+j])
		}
	}
	points := p.surface.plan.Apply(xyz, 3, false)
	normals := subdivisionNormals(p.surface.plan, points, p.surface.left)
	for i, point := range p.points {
		v := out.vertices[i*stride:]
		n := p.normals[i]
		for j := range 3 {
			v[j] = float32(points[int(point)*3+j])
			v[3+j] = float32(normals[n*3+j])
		}
	}
	mapping := o.Geometry.morphBasis
	if mapping == nil {
		mapping = &tangentMapping{}
	}
	mapping.update(out)
}

func (o *Object) bakeAnimation() bool {
	return o.skin != nil && o.skin.dual != nil || o.Geometry != nil && o.Geometry.subdivision != nil
}

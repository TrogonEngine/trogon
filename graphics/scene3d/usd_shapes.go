package scene3d

import (
	"cmp"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

type usdShape struct {
	name             string
	weight           float64
	indices          map[int]int
	offsets, normals []float64
}

// Blend shapes belong directly to the mesh, independently of inherited
// skinning. A sparse point index applies to the main shape and its in-betweens.
func (s *usdSkeletons) blendShapes(job usdSkinJob) ([]usdShape, error) {
	f := job.prim.Fields
	names, targets := f["skel:blendShapes"].Strings, f["skel:blendShapeTargets"].Strings
	if len(names) != len(targets) || len(names) > maxStoredMorphs {
		return nil, errors.New("invalid or excessive blend shape bindings")
	}
	if len(names) == 0 {
		return nil, nil
	}
	if _, err := usdTokenOrder(names); err != nil {
		return nil, err
	}
	var shapes []usdShape
	for i, name := range names {
		p, err := usdTarget(job.layer, job.prim, targets[i], "BlendShape")
		if err != nil {
			return nil, err
		}
		count := usdPointCount(job.prim)
		if count == 0 {
			return nil, errors.New("blend shape requires authored points")
		}
		var indices map[int]int
		if ids := p.Fields["pointIndices"].Numbers; len(ids) > 0 {
			s.work += len(ids)
			if len(ids) > count || s.work > 2000000 {
				return nil, errors.New("excessive blend shape indices")
			}
			indices = make(map[int]int, len(ids))
			last := -1
			for row, v := range ids {
				j, err := usdIndex(v, count)
				if err != nil || j <= last {
					return nil, errors.New("invalid blend shape point indices")
				}
				indices[j], last = row, j
			}
			count = len(ids)
		}
		add := func(key, normal string, w float64) error {
			offsets, normals := p.Fields[key].Numbers, p.Fields[normal].Numbers
			if len(offsets) != count*3 || len(normals) > 0 && len(normals) != len(offsets) {
				return errors.New("invalid blend shape offset count")
			}
			if len(shapes) >= maxStoredMorphs {
				return errors.New("too many blend shapes including in-betweens")
			}
			shapes = append(shapes, usdShape{name, w, indices, offsets, normals})
			return nil
		}
		start := len(shapes)
		if err := add("offsets", "normalOffsets", 1); err != nil {
			return nil, err
		}
		for key, v := range p.Fields {
			if !strings.HasPrefix(key, "inbetweens:") || strings.HasSuffix(key, ":normalOffsets") {
				continue
			}
			if v.Weight == nil || *v.Weight == 0 || *v.Weight == 1 {
				return nil, errors.New("invalid in-between weight")
			}
			if err := add(key, key+":normalOffsets", *v.Weight); err != nil {
				return nil, err
			}
		}
		slices.SortFunc(shapes[start:], func(a, b usdShape) int { return cmp.Compare(a.weight, b.weight) })
		for j := start + 1; j < len(shapes); j++ {
			if shapes[j].weight == shapes[j-1].weight {
				return nil, errors.New("duplicate in-between weight")
			}
		}
	}
	return shapes, nil
}

func (s usdShape) target(points []uint32) gfx.MorphTarget {
	t := gfx.MorphTarget{Vertices: make([]uint32, len(points)), Position: make([][3]float32, len(points))}
	if len(s.normals) > 0 {
		t.Normal = make([][3]float32, len(points))
	}
	for i, point := range points {
		t.Vertices[i] = uint32(i)
		j := int(point)
		if s.indices != nil {
			var found bool
			j, found = s.indices[j]
			if !found {
				continue
			}
		}
		t.Position[i] = usdVec(s.offsets[3*j:])
		if t.Normal != nil {
			t.Normal[i] = usdVec(s.normals[3*j:])
		}
	}
	return t
}

type usdBreakpoint struct {
	weight float64
	target int
}
type usdShapeCurve struct {
	row    int
	points []usdBreakpoint
}

// The neutral shape is an implicit breakpoint at zero. Outside the
// authored interval USD extrapolates along the first or last segment.
func (c usdShapeCurve) sample(dst []float32, w float64) {
	i := sort.Search(len(c.points), func(i int) bool { return c.points[i].weight >= w })
	i = min(len(c.points)-1, max(1, i))
	lo, hi := c.points[i-1], c.points[i]
	u := (w - lo.weight) / (hi.weight - lo.weight)
	if lo.target >= 0 {
		dst[lo.target] = float32(1 - u)
	}
	if hi.target >= 0 {
		dst[hi.target] = float32(u)
	}
}

func (a *usdAnimation) blendWeights(o *Object, p *usd.Prim, shapes []usdShape, cache []float64) error {
	frames := max(0, len(cache)-1)
	width := len(shapes) + frames
	o.Weights = make([]float32, width)
	var names []string
	var v usd.Value
	if p != nil && len(shapes) > 0 {
		names = p.Fields["blendShapes"].Strings
		v = p.Fields["blendShapeWeights"]
	}
	if len(names) > 100000 {
		return errors.New("excessive blend shape animation")
	}
	index, err := usdTokenOrder(names)
	if err != nil {
		return err
	}
	if len(v.Numbers) != len(names) {
		return errors.New("invalid blend shape weight count")
	}
	var curves []usdShapeCurve
	for i, s := range shapes {
		row, ok := index[s.name]
		if !ok {
			continue
		}
		if len(curves) == 0 || row != curves[len(curves)-1].row {
			curves = append(curves, usdShapeCurve{row, []usdBreakpoint{{0, -1}}})
		}
		c := &curves[len(curves)-1]
		c.points = append(c.points, usdBreakpoint{s.weight, i})
	}
	if len(curves) == 0 && frames == 0 {
		return nil
	}
	for _, c := range curves {
		slices.SortFunc(c.points, func(a, b usdBreakpoint) int { return cmp.Compare(a.weight, b.weight) })
	}
	times := slices.Clone(cache)
	for k, s := range v.Samples {
		if len(s.Numbers) != len(names) {
			return errors.New("changing blend shape weight count")
		}
		times = append(times, s.Time)
		// A linear USD weight crossing an in-between needs a glTF key
		// exactly at that crossing, including on the return stroke.
		if k > 0 {
			prev := v.Samples[k-1]
			for _, c := range curves {
				x, y := prev.Numbers[c.row], s.Numbers[c.row]
				for _, pt := range c.points[1 : len(c.points)-1] {
					if pt.weight > min(x, y) && pt.weight < max(x, y) {
						times = append(times, prev.Time+(s.Time-prev.Time)*(pt.weight-x)/(y-x))
					}
				}
			}
		}
		if len(times) > 400000 {
			return errors.New("too many blend shape samples")
		}
	}
	times, keys, err := a.sampleTimes(times)
	if err != nil {
		return err
	}
	a.keys += len(times) * width
	if a.keys > 400000 {
		return errors.New("too many USD animation keys")
	}
	data := make([]float32, len(times)*width)
	for i, t := range times {
		row := data[i*width : (i+1)*width]
		usdFrameWeights(row[:frames], cache, t)
		for _, c := range curves {
			l, h, u := usdTuple(v, t, c.row, 1)
			c.sample(row[frames:], l[0]+(h[0]-l[0])*float64(u))
		}
		for _, v := range row {
			if !finite(v) {
				return errors.New("invalid blend shape coefficient")
			}
		}
	}
	copy(o.Weights, data)
	if len(keys) > 0 {
		a.channelWriter(o, keys, false)(gltf.TRSWeights, data)
	}
	return nil
}

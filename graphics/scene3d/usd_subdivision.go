package scene3d

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/trogonengine/trogon/graphics/scene3d/internal/subdiv"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

// Keep the original cage separate from expanded vertices. The same
// topology and stencils are shared by point samples and skeletal poses.
type usdSurface struct {
	plan     *subdiv.Plan
	controls usd.Value
	left     bool
}

func usdCage(p *usd.Prim) (subdiv.Cage, error) {
	var cage subdiv.Cage
	count := len(p.Fields["points"].Numbers)
	sizes := p.Fields["faceVertexCounts"].Numbers
	indices := p.Fields["faceVertexIndices"].Numbers
	if count == 0 || count%3 != 0 || count > 6000000 || len(sizes) == 0 || len(sizes) > 500000 || len(indices) > 1500000 {
		return cage, errors.New("invalid or excessive subdivision cage")
	}
	cage.Vertices = count / 3
	for _, name := range []string{"creaseLengths", "creaseIndices", "creaseSharpnesses", "cornerIndices", "cornerSharpnesses", "interpolateBoundary", "triangleSubdivisionRule", "subdivisionScheme", "faceVaryingLinearInterpolation"} {
		if len(p.Fields[name].Samples) != 0 {
			return cage, fmt.Errorf("time-varying subdivision property %s", name)
		}
	}
	ids := make([]int, len(indices))
	for i, v := range indices {
		j, err := usdIndex(v, cage.Vertices)
		if err != nil {
			return cage, err
		}
		ids[i] = j
	}
	for _, size := range sizes {
		n, err := usdIndex(size, 1025)
		if err != nil || n < 3 || n > len(ids) {
			return cage, errors.New("invalid subdivision face")
		}
		cage.Faces = append(cage.Faces, ids[:n:n])
		ids = ids[n:]
	}
	if len(ids) != 0 {
		return cage, errors.New("excess subdivision indices")
	}
	cage.Corners = map[int]float64{}
	cage.Creases = map[subdiv.Edge]float64{}
	corners, weights := p.Fields["cornerIndices"].Numbers, p.Fields["cornerSharpnesses"].Numbers
	if len(corners) != len(weights) {
		return cage, errors.New("inconsistent corner sharpness count")
	}
	valid := func(w float64) bool { return w >= 0 && !math.IsInf(w, 0) }
	for i, id := range corners {
		j, err := usdIndex(id, cage.Vertices)
		if err != nil || !valid(weights[i]) {
			return cage, errors.New("invalid corner sharpness")
		}
		cage.Corners[j] = weights[i]
	}
	lengths := p.Fields["creaseLengths"].Numbers
	chain, weights := p.Fields["creaseIndices"].Numbers, p.Fields["creaseSharpnesses"].Numbers
	perEdge := len(weights) != len(lengths)
	if perEdge && len(weights) != len(chain)-len(lengths) {
		return cage, errors.New("inconsistent crease sharpness count")
	}
	for i, size := range lengths {
		n, err := usdIndex(size, len(chain)+1)
		if err != nil || n < 2 {
			return cage, errors.New("invalid crease length")
		}
		a, err := usdIndex(chain[0], cage.Vertices)
		if err != nil {
			return cage, err
		}
		for k := 1; k < n; k++ {
			b, err := usdIndex(chain[k], cage.Vertices)
			if err != nil || a == b {
				return cage, errors.New("invalid crease edge")
			}
			j := i
			if perEdge {
				j = 0
			}
			if j >= len(weights) || !valid(weights[j]) {
				return cage, errors.New("invalid crease sharpness")
			}
			cage.Creases[subdiv.Pair(a, b)] = weights[j]
			a = b
			if perEdge {
				weights = weights[1:]
			}
		}
		chain = chain[n:]
	}
	if len(chain) > 0 {
		return cage, errors.New("excess crease indices")
	}
	return cage, nil
}

func (d *usdReader) refineMesh(p *usd.Prim, cache usdPointCache) (*usd.Prim, *usdSurface, error) {
	cage, err := usdCage(p)
	if err != nil {
		return nil, nil, err
	}
	opt := subdiv.Options{Levels: d.subdivisionLevel, Scheme: p.Text("subdivisionScheme"), Boundary: p.Text("interpolateBoundary"), MaxTriangles: (6000000 - d.indices) / 3}
	switch p.Text("triangleSubdivisionRule") {
	case "", "catmullClark":
	case "smooth":
		opt.SmoothTriangles = true
	default:
		return nil, nil, errors.New("invalid triangle subdivision rule")
	}
	plan, err := subdiv.Build(d.ctx, cage, opt)
	if err != nil {
		return nil, nil, err
	}
	surface := &usdSurface{plan: plan, controls: p.Fields["points"], left: p.Text("orientation") == "leftHanded"}
	// Account for the refined samples before allocating animation arrays.
	if len(cache.times) > 1 && plan.Vertices > (2000000-d.skeletons.deltas)/(len(cache.times)-1) {
		return nil, nil, errors.New("subdivision exceeds USD point delta budget")
	}
	// The input may contain bracketing samples outside the playback
	// range. Bound expanded positions and split normals independently
	// of the number of keys that will be retained in the final clip.
	if len(surface.controls.Samples)+1 > 24000000/(3*(plan.Vertices+plan.NormalCount)) {
		return nil, nil, errors.New("excessive subdivision point and normal samples")
	}
	out := *p
	out.Fields = maps.Clone(p.Fields)
	out.Children = slices.Clone(p.Children)
	f := out.Fields
	counts, indices := make([]float64, len(plan.Faces)), make([]float64, 0, len(plan.Groups))
	for i, face := range plan.Faces {
		counts[i] = float64(len(face))
		for _, v := range face {
			indices = append(indices, float64(v))
		}
	}
	f["faceVertexCounts"] = usd.Value{Numbers: counts}
	f["faceVertexIndices"] = usd.Value{Numbers: indices}
	// Descendants of a face are contiguous at every uniform level.
	starts := make([]int, len(cage.Faces)+1)
	for _, face := range plan.Parent {
		starts[face+1]++
	}
	for i := range cage.Faces {
		starts[i+1] += starts[i]
	}
	expand := func(src usd.Value) (usd.Value, error) {
		var ids []float64
		for _, v := range src.Numbers {
			id, err := usdIndex(v, len(cage.Faces))
			if err != nil {
				return usd.Value{}, err
			}
			d.spanWork += starts[id+1] - starts[id]
			if d.spanWork > 2000000 {
				return usd.Value{}, errors.New("excessive subdivision face assignments")
			}
			for i := starts[id]; i < starts[id+1]; i++ {
				ids = append(ids, float64(i))
			}
		}
		return usd.Value{Numbers: ids}, nil
	}
	holes, err := expand(f["holeIndices"])
	if err != nil {
		return nil, nil, err
	}
	for i, id := range plan.Parent {
		if plan.Hidden[id] {
			holes.Numbers = append(holes.Numbers, float64(i))
		}
	}
	f["holeIndices"] = holes
	for i, c := range p.Children {
		if !usdMaterialSubset(p, c) {
			continue
		}
		subset := *c
		subset.Fields = maps.Clone(c.Fields)
		subset.Fields["indices"], err = expand(c.Fields["indices"])
		if err != nil {
			return nil, nil, err
		}
		out.Children[i] = &subset
	}
	// Normals on subdivision surfaces are derived, even if the file
	// supplies normals on its coarse topology.
	var pts, normals usd.Value
	pts.Numbers = plan.Apply(surface.controls.Numbers, 3, false)
	normals.Interpolation = "faceVarying"
	normals.Numbers = subdivisionNormals(plan, pts.Numbers, surface.left)
	for _, s := range surface.controls.Samples {
		if err := d.ctx.Err(); err != nil {
			return nil, nil, err
		}
		v := plan.Apply(s.Numbers, 3, false)
		pts.Samples = append(pts.Samples, usd.Sample{Time: s.Time, Numbers: v})
		normals.Samples = append(normals.Samples, usd.Sample{Time: s.Time, Numbers: subdivisionNormals(plan, v, surface.left)})
	}
	f[cache.keys[0]], f[cache.keys[1]] = pts, normals
	groups := make([]float64, len(plan.Groups))
	for i, g := range plan.Groups {
		groups[i] = float64(g)
	}
	f[cache.keys[1]+":indices"] = usd.Value{Numbers: groups}
	for i, key := range cache.keys[2:] {
		if len(p.Fields[key].Numbers) == 0 {
			continue
		}
		if err := d.subdivideAttribute(p, &out, key, [4]int{2, 2, 3, 1}[i], cage, plan, opt); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", key, err)
		}
	}
	return &out, surface, nil
}

func (d *usdReader) subdivideAttribute(p, out *usd.Prim, key string, width int, cage subdiv.Cage, plan *subdiv.Plan, opt subdiv.Options) error {
	a := usdAttribute(p, key, width)
	v := p.Fields[key]
	if len(a.values)%width != 0 {
		return errors.New("incomplete attribute tuple")
	}
	if a.interp == "constant" || a.interp == "" && len(a.values) == width && len(a.indices) == 0 {
		return nil
	}
	var rows []int
	linear := a.interp == "varying"
	switch a.interp {
	case "uniform":
		ids := make([]float64, len(plan.Parent))
		for i, parent := range plan.Parent {
			row, err := a.at(0, 0, parent)
			if err != nil {
				return err
			}
			ids[i] = float64(row)
		}
		out.Fields[key+":indices"] = usd.Value{Numbers: ids}
		return nil
	case "vertex", "varying", "":
		for i := range cage.Vertices {
			row, err := a.at(i, 0, 0)
			if err != nil {
				return err
			}
			rows = append(rows, row)
		}
		delete(out.Fields, key+":indices")
	case "faceVarying":
		chart, mapping, err := subdivisionChart(cage, a, p.Text("faceVaryingLinearInterpolation"), &opt)
		if err != nil {
			return err
		}
		plan, err = subdiv.Build(d.ctx, chart, opt)
		if err != nil {
			return err
		}
		rows = mapping
		linear = p.Text("faceVaryingLinearInterpolation") == "all"
		ids := make([]float64, 0, len(plan.Groups))
		for _, face := range plan.Faces {
			for _, id := range face {
				ids = append(ids, float64(id))
			}
		}
		out.Fields[key+":indices"] = usd.Value{Numbers: ids}
	default:
		return errors.New("unknown subdivision attribute interpolation")
	}
	sample := func(values []float64) []float64 {
		data := make([]float64, width*len(rows))
		for i, j := range rows {
			copy(data[i*width:], values[j*width:(j+1)*width])
		}
		return plan.Apply(data, width, linear)
	}
	d.sampleCorners += width * plan.Vertices * (1 + len(v.Samples))
	if d.sampleCorners > 24000000 {
		return errors.New("excessive subdivision attribute samples")
	}
	v.Numbers = sample(v.Numbers)
	v.Samples = slices.Clone(v.Samples)
	for i, s := range v.Samples {
		if err := d.ctx.Err(); err != nil {
			return err
		}
		v.Samples[i].Numbers = sample(s.Numbers)
	}
	out.Fields[key] = v
	return nil
}

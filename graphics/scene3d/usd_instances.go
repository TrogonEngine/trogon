package scene3d

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

type usdTint struct {
	src   *Material
	color Color
}

func (d *usdReader) tint(o *Object, c Color) {
	if c == (Color{1, 1, 1, 1}) {
		return
	}
	o.Visit(func(n *Object) {
		if n.Material == nil {
			return
		}
		key := usdTint{n.Material, c}
		m := d.tints[key]
		if m == nil {
			copy := *n.Material
			for i, x := range c {
				copy.Base[i] *= x
			}
			if c[3] < 1 && copy.AlphaCutoff == 0 {
				copy.Blend = true
			}
			m = &copy
			d.tints[key] = m
		}
		n.Material = m
	})
}

// Integer arrays (including prototype indices and masks) use held
// interpolation. Clamp before the first key and after the last.
func usdHeld(v usd.Value, t float64) usd.Sample {
	if len(v.Samples) == 0 {
		return usd.Sample{Numbers: v.Numbers, IDs: v.IDs}
	}
	i := sort.Search(len(v.Samples), func(i int) bool { return v.Samples[i].Time > t })
	return v.Samples[max(i-1, 0)]
}

// Both PointInstancer and SkelAnimation use vectorized TRS arrays.
type usdTRS struct {
	positions, orientations, scales usd.Value
	motion                          []float64
	keys                            []float32
}
type usdPointTracks struct {
	usdTRS
	indices, ids, invisible usd.Value
	selection               []float64
}

func (d *usdReader) pointTracks(p *usd.Prim, n int) (*usdPointTracks, error) {
	a := &d.animation
	f := p.Fields
	r := &usdPointTracks{usdTRS: usdTRS{positions: f["positions"], orientations: f["orientationsf"], scales: f["scales"]}, indices: f["protoIndices"], ids: f["ids"], invisible: f["invisibleIds"]}
	if len(r.orientations.Numbers) == 0 {
		r.orientations = f["orientations"]
	}
	end := a.end
	last := a.start
	for _, field := range []struct {
		name  string
		v     usd.Value
		width int
		times *[]float64
	}{
		{"positions", r.positions, 3, &r.motion},
		{"orientations", r.orientations, 4, &r.motion},
		{"scales", r.scales, 3, &r.motion},
		{"protoIndices", r.indices, 1, &r.selection},
		{"ids", r.ids, 1, &r.selection},
		{"invisibleIds", r.invisible, 0, &r.selection},
	} {
		v := field.v
		usesIDs := field.name == "ids" || field.name == "invisibleIds"
		if (usesIDs && len(v.Numbers) > 0) || (!usesIDs && len(v.IDs) > 0) {
			return nil, fmt.Errorf("invalid PointInstancer %s type", field.name)
		}
		if field.width > 0 && len(v.Samples) == 0 {
			size := len(v.Numbers) + len(v.IDs)
			if size != n*field.width && (size != 0 || field.name == "positions") {
				return nil, fmt.Errorf("invalid PointInstancer %s count", field.name)
			}
		}
		d.instanceWork += len(v.Samples)
		if d.instanceWork > 2000000 {
			return nil, errors.New("USD point sample budget exceeded")
		}
		for _, s := range v.Samples {
			if (usesIDs && len(s.Numbers) > 0) || (!usesIDs && len(s.IDs) > 0) || (field.width != 0 && len(s.Numbers)+len(s.IDs) != n*field.width) {
				return nil, fmt.Errorf("PointInstancer %s count changed", field.name)
			}
			*field.times = append(*field.times, s.Time)
			last = max(last, s.Time)
		}
	}
	if end <= a.start {
		end = last
	}
	for _, times := range []*[]float64{&r.motion, &r.selection} {
		if len(*times) == 0 {
			*times = []float64{a.start}
			continue
		}
		if a.rate <= 0 || a.rate > 100000 || end-a.start > 400000 {
			return nil, errors.New("invalid PointInstancer time range")
		}
		values := append(*times, a.start, end)
		slices.Sort(values)
		out := values[:0]
		for _, t := range values {
			if t < a.start || t > end {
				continue
			}
			if len(out) > 0 && float32((out[len(out)-1]-a.start)/a.rate) >= float32((t-a.start)/a.rate) {
				continue
			}
			out = append(out, t)
		}
		*times = out
	}
	if len(r.motion)+len(r.selection) > (2000000-d.instanceWork)/n {
		return nil, errors.New("USD instance budget exceeded")
	}
	d.instanceWork += n * (len(r.motion) + len(r.selection))
	if len(r.motion) > 1 {
		for _, time := range r.motion {
			r.keys = append(r.keys, float32((time-a.start)/a.rate))
		}
	}
	return r, nil
}

// Get only the two tuples needed for this row, even for very large arrays.
func usdTuple(v usd.Value, t float64, row, width int) ([]float64, []float64, float32) {
	s := v.Samples
	offset := row * width
	if len(s) == 0 {
		a := v.Numbers[offset : offset+width]
		return a, a, 0
	}
	i := sort.Search(len(s), func(i int) bool { return s[i].Time >= t })
	lo, hi := s[max(0, i-1)], s[min(i, len(s)-1)]
	var u float32
	if hi.Time > lo.Time {
		u = float32((t - lo.Time) / (hi.Time - lo.Time))
	}
	return lo.Numbers[offset : offset+width], hi.Numbers[offset : offset+width], u
}

func usdPointVec(v usd.Value, time float64, row int) Vec3 {
	a, b, u := usdTuple(v, time, row, 3)
	return usdVec(a).Mul(1 - u).Add(usdVec(b).Mul(u))
}

func (r *usdTRS) pose(a *usdAnimation, o *Object, row int) error {
	a.keys += len(r.keys)
	if a.keys > 400000 {
		return errors.New("too many USD animation keys")
	}
	var positions, scales [][3]float32
	var rotations [][4]float32
	for i, time := range r.motion {
		pos, scale, q := usdPointVec(r.positions, time, row), Vec3{1, 1, 1}, mgl32.QuatIdent()
		if len(r.scales.Numbers) > 0 {
			scale = usdPointVec(r.scales, time, row)
		}
		if len(r.orientations.Numbers) > 0 {
			l, h, u := usdTuple(r.orientations, time, row, 4)
			for _, v := range [][]float64{l, h} {
				m := Vec4{float32(v[0]), float32(v[1]), float32(v[2]), float32(v[3])}.LenSqr()
				if !finite(m) || m < 1e-10 {
					return errors.New("invalid USD orientation")
				}
			}
			q = mgl32.QuatSlerp(usdQuat(l), usdQuat(h), u).Normalize()
		}
		if i == 0 {
			o.Position, o.Rotation, o.Scale = pos, q, scale
		}
		if len(r.keys) > 0 {
			if len(r.positions.Samples) > 0 {
				positions = append(positions, pos)
			}
			if len(r.scales.Samples) > 0 {
				scales = append(scales, scale)
			}
			if len(r.orientations.Samples) > 0 {
				rotations = append(rotations, [4]float32{q.V[0], q.V[1], q.V[2], q.W})
			}
		}
	}
	if len(r.keys) > 0 {
		a.channels(o, r.keys, positions, rotations, scales, false)
	}
	return nil
}

// Build the mask once per discrete sample. A missing ids array means
// ordinal IDs. Inactive IDs persist across changes to invisibleIds.
func (d *usdReader) selections(r *usdPointTracks, inactive []int64, n, targets int) ([][]int, error) {
	hidden := map[int64]bool{}
	d.instanceWork += len(inactive)
	if d.instanceWork > 2000000 {
		return nil, errors.New("USD instance mask budget exceeded")
	}
	for _, id := range inactive {
		hidden[id] = true
	}
	states := make([][]int, len(r.selection))
	for k, t := range r.selection {
		ix := usdHeld(r.indices, t).Numbers
		ids := usdHeld(r.ids, t).IDs
		invisible := usdHeld(r.invisible, t).IDs
		d.instanceWork += len(invisible)
		if d.instanceWork > 2000000 {
			return nil, errors.New("USD instance mask budget exceeded")
		}
		mask := map[int64]bool{}
		for _, id := range invisible {
			mask[id] = true
		}
		states[k] = make([]int, n)
		for row, x := range ix {
			j, err := usdIndex(x, targets)
			if err != nil {
				return nil, errors.New("invalid PointInstancer prototype index")
			}
			id := int64(row)
			if len(ids) > 0 {
				id = ids[row]
			}
			if hidden[id] || mask[id] {
				j = -1
			}
			states[k][row] = j
		}
	}
	return states, nil
}

// A STEP scale channel on a separate parent preserves the authored
// scale on the instance itself and survives animated GLB export.
func (a *usdAnimation) switchNode(parent *Object, times []float64, states [][]int, row, j int) (*Object, error) {
	var keys []float32
	var scales [][3]float32
	for i, state := range states {
		var scale [3]float32
		if state[row] == j {
			scale = [3]float32{1, 1, 1}
		}
		if i > 0 && scales[len(scales)-1] == scale && i < len(times)-1 {
			continue
		}
		scales = append(scales, scale)
		keys = append(keys, float32((times[i]-a.start)/a.rate))
	}
	a.keys += len(keys)
	if a.keys > 400000 {
		return nil, errors.New("too many USD animation keys")
	}
	branch := Group("Visibility")
	branch.Scale = scales[0]
	parent.Add(branch)
	a.channels(branch, keys, nil, nil, scales, true)
	return branch, nil
}

func (d *usdReader) instances(l *usdLayer, p *usd.Prim, node *Object, mat *Material, depth int) error {
	n := len(usdHeld(p.Fields["protoIndices"], d.animation.start).Numbers)
	if n == 0 && len(p.Fields["positions"].Numbers) == 0 && len(p.Fields["protoIndices"].Samples) == 0 {
		return nil
	}
	d.instanceRows += n
	if n == 0 || d.instanceRows > 100000 {
		return errors.New("empty or excessive PointInstancer indices")
	}
	tracks, err := d.pointTracks(p, n)
	if err != nil {
		return err
	}
	targets := p.Fields["prototypes"].Strings
	if len(targets) == 0 {
		return errors.New("missing PointInstancer prototypes")
	}
	states, err := d.selections(tracks, p.Fields["inactiveIds"].IDs, n, len(targets))
	if err != nil {
		return err
	}
	color, opacity := usdAttribute(p, "primvars:displayColor", 3), usdAttribute(p, "primvars:displayOpacity", 1)
	ids := usdHeld(tracks.ids, d.animation.start).IDs
	for row := range n {
		if err := d.ctx.Err(); err != nil {
			return err
		}
		var chosen []int
		seen := map[int]bool{}
		switched := false
		for _, state := range states {
			j := state[row]
			if j != states[0][row] {
				switched = true
			}
			if j >= 0 && !seen[j] {
				chosen = append(chosen, j)
				seen[j] = true
			}
		}
		if len(chosen) == 0 {
			continue
		}
		id := int64(row)
		if len(ids) > 0 {
			id = ids[row]
		}
		instance := Group(fmt.Sprintf("%s_%d", node.Name, id))
		if err := tracks.pose(&d.animation, instance, row); err != nil {
			return err
		}
		node.Add(instance)
		tint := Color{1, 1, 1, 1}
		if len(color.values) > 0 {
			i, err := color.at(row, row, row)
			if err != nil {
				return err
			}
			for k := range 3 {
				tint[k] = float32(color.values[i*3+k])
			}
		}
		if len(opacity.values) > 0 {
			i, err := opacity.at(row, row, row)
			if err != nil {
				return err
			}
			tint[3] = float32(opacity.values[i])
		}
		// Count the work of constructing each visibility channel, including
		// unchanged keys that will be omitted from the final channel.
		if len(chosen) > (2000000-d.instanceWork)/len(states) {
			return errors.New("USD prototype switch budget exceeded")
		}
		d.instanceWork += len(chosen) * len(states)
		for _, j := range chosen {
			target := targets[j]
			if !path.IsAbs(target) {
				target = path.Join(p.Path, target)
			}
			proto := l.Paths[target]
			if proto == nil || proto == l.Root {
				return fmt.Errorf("missing PointInstancer prototype %.128q", target)
			}
			parent := instance
			if switched {
				parent, err = d.animation.switchNode(instance, tracks.selection, states, row, j)
				if err != nil {
					return err
				}
			}
			prior := d.instanceRoot
			d.instanceRoot = parent
			err = d.referencedPrim(l, proto, parent, mat, depth+2)
			d.instanceRoot = prior
			if err != nil {
				return err
			}
		}
		d.tint(instance, tint)
	}
	return nil
}

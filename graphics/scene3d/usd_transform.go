package scene3d

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

func usdVec(n []float64) Vec3 { return Vec3{float32(n[0]), float32(n[1]), float32(n[2])} }
func usdQuat(n []float64) mgl32.Quat {
	return mgl32.Quat{W: float32(n[0]), V: usdVec(n[1:])}.Normalize()
}

// USD stores row vectors and row-major matrix tuples. Reading them in
// order gives the transpose required by Trogon's column-vector convention.
func usdMatrix(p *usd.Prim, ops []string, t float64) (Mat4, error) {
	m := mgl32.Ident4()
	for _, key := range ops {
		name, inverse := strings.CutPrefix(key, "!invert!")
		prop := p.Fields[name]
		op, _, _ := strings.Cut(strings.TrimPrefix(name, "xformOp:"), ":")
		v := prop.Numbers
		if s := prop.Samples; len(s) > 0 {
			k := sort.Search(len(s), func(i int) bool { return s[i].Time >= t })
			switch {
			case k == len(s) && s[k-1].Blocked, k < len(s) && (k == 0 || s[k].Time == t) && s[k].Blocked:
				continue
			case k == len(s):
				v = s[k-1].Numbers
			case k == 0 || s[k].Time == t:
				v = s[k].Numbers
			default:
				a, b := s[k-1], s[k]
				if a.Blocked {
					continue
				}
				if b.Blocked {
					b.Numbers = a.Numbers
				}
				f := (t - a.Time) / (b.Time - a.Time)
				if len(a.Numbers) != len(b.Numbers) || len(a.Numbers) > 16 {
					return m, errors.New("inconsistent transform keys")
				}
				if op == "orient" && len(a.Numbers) == 4 {
					q := mgl32.QuatSlerp(usdQuat(a.Numbers), usdQuat(b.Numbers), float32(f))
					v = []float64{float64(q.W), float64(q.V[0]), float64(q.V[1]), float64(q.V[2])}
				} else {
					v = make([]float64, len(a.Numbers))
					for i := range v {
						v[i] = (1-f)*a.Numbers[i] + f*b.Numbers[i]
					}
				}
			}
		}
		a := mgl32.Ident4()
		switch {
		case op == "transform" && len(v) == 16:
			for i, n := range v {
				a[i] = float32(n)
			}
		case op == "translate" && len(v) == 3:
			a = mgl32.Translate3D(float32(v[0]), float32(v[1]), float32(v[2]))
		case op == "scale" && len(v) == 3:
			a = mgl32.Scale3D(float32(v[0]), float32(v[1]), float32(v[2]))
		case op == "orient" && len(v) == 4:
			a = usdQuat(v).Mat4()
		case strings.HasPrefix(op, "rotate") && (len(v) == 1 || len(v) == 3) && len(op) == 6+len(v):
			for _, axis := range op[6:] {
				i := strings.IndexRune("XYZ", axis)
				if i < 0 {
					return m, errors.New("invalid rotation axis")
				}
				var dir Vec3
				dir[i] = 1
				a = mgl32.HomogRotate3D(float32(v[min(len(v)-1, i)]*math.Pi/180), dir).Mul4(a)
			}
		default:
			return m, fmt.Errorf("invalid or unsupported transform %.80q", key)
		}
		if inverse {
			a = a.Inv()
		}
		m = m.Mul4(a)
	}
	for _, x := range m {
		if !finite(x) {
			return m, errors.New("invalid USD transform")
		}
	}
	return m, nil
}

type usdAnimation struct {
	nodeIDs          map[*Object]int
	reader           glbReader
	start, end, rate float64
	keys             int
}

func (a *usdAnimation) init(root *usd.Prim) {
	a.reader.Document = *gltf.NewDocument()
	a.reader.nodes = map[int]*Object{}
	a.nodeIDs = map[*Object]int{}
	a.start = root.Float("startTimeCode", 0)
	a.end = root.Float("endTimeCode", 0)
	a.rate = root.Float("timeCodesPerSecond", 24)
}

// Keep visibility on a separate STEP channel so authored scale and
// transform interpolation stay independent from show/hide transitions.
func (d *usdReader) visibilityNode(parent *Object, v usd.Value) (*Object, error) {
	d.nodes++
	d.instanceWork += len(v.Samples)
	if d.nodes > 100000 || d.instanceWork > 2000000 {
		return nil, errors.New("excessive visibility animation")
	}
	times := make([]float64, len(v.Samples))
	for i, s := range v.Samples {
		times[i] = s.Time
	}
	times, _, err := d.animation.sampleTimes(times)
	if err != nil {
		return nil, err
	}
	states := make([][]int, len(times))
	for i, t := range times {
		switch token := usdHeld(v, t).Token; token {
		case "invisible":
			states[i] = []int{0}
		case "inherited", "":
			states[i] = []int{1}
		default:
			return nil, fmt.Errorf("invalid USD visibility %.128q", token)
		}
	}
	if len(times) == 1 {
		if states[0][0] == 1 {
			return parent, nil
		}
		branch := Group("Visibility")
		branch.Scale = Vec3{}
		parent.Add(branch)
		return branch, nil
	}
	return d.animation.switchNode(parent, times, states, 0, 1)
}

func (a *usdAnimation) transform(o *Object, p *usd.Prim, ops []string) error {
	if len(ops) > 128 {
		return errors.New("too many USD transforms")
	}
	var times []float64
	for _, name := range ops {
		samples := p.Fields[strings.TrimPrefix(name, "!invert!")].Samples
		if len(times)+len(samples) > 400000 {
			return errors.New("too many transform samples")
		}
		for _, s := range samples {
			times = append(times, s.Time)
		}
	}
	if len(times) == 0 {
		var err error
		o.matrix, err = usdMatrix(p, ops, a.start)
		return err
	}
	if a.rate <= 0 || a.rate > 100000 {
		return errors.New("invalid USD playback rate")
	}
	// Sample intermediate frames as well as authored times. For example,
	// converting just the endpoints of a 360 degree Euler turn loses it.
	end := a.end
	if end <= a.start {
		end = slices.Max(times)
	}
	if end < a.start || end-a.start > 400000 || a.keys+int(end-a.start) > 400000 {
		return errors.New("USD animation budget exceeded")
	}
	for i := 0; i < int(end-a.start); i++ {
		times = append(times, a.start+float64(i))
	}
	times = append(times, a.start, end)
	slices.Sort(times)
	var keys []float32
	var positions, scales [][3]float32
	var rotations [][4]float32
	for _, time := range times {
		t := float32((time - a.start) / a.rate)
		if t < 0 || time > end || len(keys) > 0 && keys[len(keys)-1] >= t {
			continue
		}
		a.keys++
		if a.keys > 400000 {
			return errors.New("too many USD animation keys")
		}
		m, err := usdMatrix(p, ops, time)
		if err != nil {
			return err
		}
		pos := m.Col(3).Vec3()
		var scale Vec3
		sign := float32(1)
		if m.Det() < 0 {
			sign = -1
		}
		for i := range 3 {
			axis := m.Col(i).Vec3()
			scale[i] = axis.Len() * sign
			sign = 1
			if scale[i] == 0 {
				return errors.New("animated zero scale")
			}
			unit := axis.Mul(1 / scale[i])
			copy(m[4*i:4*i+3], unit[:])
		}
		if math.Abs(float64(m.Det())-1) > 1e-4 {
			return errors.New("animated shear is unsupported")
		}
		q := mgl32.Mat4ToQuat(m).Normalize()
		if len(keys) == 0 {
			o.Position = pos
			o.Rotation = q
			o.Scale = scale
		}
		keys = append(keys, t)
		positions = append(positions, pos)
		rotations = append(rotations, [4]float32{q.V[0], q.V[1], q.V[2], q.W})
		scales = append(scales, scale)
	}
	a.channels(o, keys, positions, rotations, scales, false)
	return nil
}

// Keep instance tracks and ordinary xforms on the same USD timeline.
func (a *usdAnimation) channels(o *Object, keys []float32, positions [][3]float32, rotations [][4]float32, scales [][3]float32, step bool) {
	write := a.channelWriter(o, keys, step)
	if positions != nil {
		write(gltf.TRSTranslation, positions)
	}
	if rotations != nil {
		write(gltf.TRSRotation, rotations)
	}
	if scales != nil {
		write(gltf.TRSScale, scales)
	}
}

func (a *usdAnimation) channelWriter(o *Object, keys []float32, step bool) func(gltf.TRSProperty, any) {
	r := &a.reader
	if len(r.Animations) == 0 {
		r.Animations = []*gltf.Animation{{Name: "Timeline"}}
	}
	clip := r.Animations[0]
	id, exists := a.nodeIDs[o]
	if !exists {
		id = len(r.Nodes)
		r.Nodes = append(r.Nodes, &gltf.Node{})
		r.nodes[id] = o
		a.nodeIDs[o] = id
	}
	input := modeler.WriteAccessor(&r.Document, gltf.TargetNone, keys)
	return func(prop gltf.TRSProperty, data any) {
		out := modeler.WriteAccessor(&r.Document, gltf.TargetNone, data)
		clip.Channels = append(clip.Channels, &gltf.AnimationChannel{Sampler: len(clip.Samplers), Target: gltf.AnimationChannelTarget{Node: gltf.Index(id), Path: prop}})
		sampler := &gltf.AnimationSampler{Input: input, Output: out}
		if step {
			sampler.Interpolation = gltf.InterpolationStep
		}
		clip.Samplers = append(clip.Samplers, sampler)
	}
}
func (a *usdAnimation) mixer() (*Mixer, error) { return a.reader.mixer() }

func (d *usdReader) attachment(p *usd.Prim, node *Object) error {
	switch p.Kind {
	case "Camera":
		x, y := p.Float("horizontalAperture", 20.955), p.Float("verticalAperture", 15.2908)
		c := &CameraLens{Name: node.Name, Near: d.units, Far: 1e6 * d.units}
		if v := p.Fields["clippingRange"].Numbers; len(v) == 2 {
			c.Near = float32(v[0]) * d.units
			c.Far = float32(v[1]) * d.units
		}
		if p.Text("projection") == "orthographic" {
			c.Kind = OrthographicLens
			c.XMag, c.YMag = float32(x)*d.units/20, float32(y)*d.units/20
		} else {
			c.Aspect = float32(x / y)
			c.FovY = float32(2 * math.Atan(y/(2*p.Float("focalLength", 50))))
		}
		node.Lens = c
		return c.Validate()
	case "DistantLight", "SphereLight":
		l := &PunctualLight{Name: node.Name, Color: [3]float32{1, 1, 1}, Intensity: float32(p.Float("inputs:intensity", 1) * math.Exp2(p.Float("inputs:exposure", 0)))}
		if color := p.Fields["inputs:color"].Numbers; len(color) == 3 {
			l.Color = usdVec(color)
		}
		if p.Kind == "DistantLight" {
			l.Kind = PunctualDirectional
		} else if angle := p.Float("inputs:shaping:cone:angle", 180); angle <= 90 {
			l.Kind = PunctualSpot
			l.Outer = float32(angle * math.Pi / 180)
			l.Inner = l.Outer * float32(1-max(.001, p.Float("inputs:shaping:cone:softness", .01)))
		}
		node.Punctual = l
		return l.Validate()
	}
	return nil
}

package scene3d

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

// A relationship can point forward. Collect the mesh jobs during traversal,
// then bind them once the skeleton transforms exist. Prototype and reference
// instances may share the source prim while owning different joint objects.
type usdSkeletons struct {
	binding                usdBinding
	jobs                   []usdSkinJob
	rigs                   map[usdRigKey]*usdRig
	attached               map[usdMeshKey][]*Geometry
	shapes                 map[*usd.Prim][]usdShape
	dualLayouts            map[*Geometry]*dualLayout
	vertices, deltas, work int
}
type usdSpace struct {
	parent    *usdSpace
	skeletons map[*usd.Prim]usdSkeletonNode
}
type usdSkeletonNode struct {
	node      *Object
	animation *usd.Prim
}

func newUSDSpace(parent *usdSpace) *usdSpace {
	return &usdSpace{parent: parent, skeletons: map[*usd.Prim]usdSkeletonNode{}}
}
func (d *usdReader) referencedPrim(l *usdLayer, p *usd.Prim, parent *Object, m *Material, depth int) error {
	b := &d.skeletons.binding
	outer := b.space
	b.space = newUSDSpace(outer)
	defer func() { b.space = outer }()
	return d.prim(l, p, parent, m, depth)
}

type usdBinding struct {
	space                                     *usdSpace
	active                                    bool
	skeleton, animation, boundAnimation       *usd.Prim
	indices, weights, order, geomBind, method *usd.Prim
}
type usdSkinJob struct {
	usdBinding
	layer  *usdLayer
	prim   *usd.Prim
	node   *Object
	leaves []*Object
	parts  []usdPart
}
type usdRigKey struct {
	node      *Object
	animation *usd.Prim
}
type usdRig struct {
	joints  []*Object
	index   map[string]int
	inverse []Mat4
}
type usdMeshKey struct {
	prim, skeleton, indices, weights, order *usd.Prim
}

func usdTarget(l *usdLayer, p *usd.Prim, target, kind string) (*usd.Prim, error) {
	if !path.IsAbs(target) {
		target = path.Join(p.Path, target)
	}
	src := l.Paths[target]
	if src == nil || src.Kind != kind {
		return nil, fmt.Errorf("expected %s at %.128q", kind, target)
	}
	return src, nil
}

func (b *usdBinding) enter(l *usdLayer, p *usd.Prim, node *Object) error {
	if p.Kind == "SkelRoot" {
		b.active = true
	}
	if !b.active && p.Kind != "Skeleton" {
		return nil
	}
	relation := func(key, kind string, dest **usd.Prim) error {
		rel, ok := p.Fields[key]
		if !ok {
			return nil
		}
		*dest = nil
		if len(rel.Strings) == 0 {
			return nil
		}
		if len(rel.Strings) != 1 {
			return fmt.Errorf("expected a single %s target", key)
		}
		var err error
		*dest, err = usdTarget(l, p, rel.Strings[0], kind)
		return err
	}
	if err := relation("skel:animationSource", "SkelAnimation", &b.animation); err != nil {
		return err
	}
	if p.Kind == "Skeleton" {
		b.space.skeletons[p] = usdSkeletonNode{node, b.animation}
	}
	if _, ok := p.Fields["skel:skeleton"]; ok {
		if err := relation("skel:skeleton", "Skeleton", &b.skeleton); err != nil {
			return err
		}
		// Inherited animation is captured where the skeleton is bound.
		b.boundAnimation = b.animation
	}
	if _, ok := p.Fields["primvars:skel:jointIndices"]; ok {
		b.indices = p
	}
	if _, ok := p.Fields["primvars:skel:jointWeights"]; ok {
		b.weights = p
	}
	if _, ok := p.Fields["primvars:skel:geomBindTransform"]; ok {
		b.geomBind = p
	}
	if _, ok := p.Fields["primvars:skel:skinningMethod"]; ok {
		b.method = p
	}
	if _, ok := p.Fields["skel:joints"]; ok {
		b.order = p
	}
	return nil
}
func (b *usdBinding) deforms(p *usd.Prim) bool {
	return b.active && (b.indices != nil || b.weights != nil || len(p.Fields["skel:blendShapes"].Strings) > 0 || len(p.Fields["skel:blendShapeTargets"].Strings) > 0)
}

func (d *usdReader) bindSkeletons() error {
	if len(d.skeletons.jobs) == 0 {
		return nil
	}
	d.skeletons.shapes = make(map[*usd.Prim][]usdShape)
	d.skeletons.rigs = make(map[usdRigKey]*usdRig)
	d.skeletons.attached = make(map[usdMeshKey][]*Geometry)
	for _, job := range d.skeletons.jobs {
		if err := d.ctx.Err(); err != nil {
			return err
		}
		if err := d.bindMesh(job); err != nil {
			return fmt.Errorf("%.128s: %w", job.prim.Path, err)
		}
	}
	return nil
}

func (d *usdReader) bindMesh(job usdSkinJob) error {
	source := job.boundAnimation
	var entry usdSkeletonNode
	if job.skeleton != nil {
		for space := job.space; space != nil; space = space.parent {
			if n, ok := space.skeletons[job.skeleton]; ok {
				entry = n
				break
			}
		}
		if entry.node == nil {
			return errors.New("bound skeleton outside the active hierarchy")
		}
		if source == nil || job.skeleton.Text("skel:animationSource") != "" {
			source = entry.animation
		}
	} else if job.indices != nil || job.weights != nil {
		return errors.New("missing skel:skeleton binding")
	} else {
		source = job.animation
	}
	var sk *skin
	var rig *usdRig
	if job.indices != nil || job.weights != nil {
		if job.indices == nil || job.weights == nil {
			return errors.New("joint indices and weights must be paired")
		}
		dual := false
		if job.method != nil {
			const method = "primvars:skel:skinningMethod"
			if len(job.method.Fields[method].Samples) != 0 {
				return errors.New("animated skinning method")
			}
			switch job.method.Text(method) {
			case "classicLinear":
			case "dualQuaternion":
				dual = true
			default:
				return errors.New("unknown skinning method")
			}
		}
		key := usdRigKey{entry.node, source}
		rig = d.skeletons.rigs[key]
		if rig == nil {
			var err error
			rig, err = d.makeRig(entry.node, job.skeleton, source)
			if err != nil {
				return err
			}
			d.skeletons.rigs[key] = rig
		}
		geom := mgl32.Ident4()
		if job.geomBind != nil {
			v := job.geomBind.Fields["primvars:skel:geomBindTransform"]
			if len(v.Numbers) != 16 || len(v.Samples) > 0 {
				return errors.New("expected a constant geomBindTransform")
			}
			geom = usdMat4(v.Numbers)
		}
		sk = &skin{mesh: job.node, joints: rig.joints, inverse: rig.inverse}
		if dual {
			if !validUSDAffine(geom) || geom.Det() == 0 {
				return errors.New("invalid dual quaternion geometry bind")
			}
			sk.dual = &dualBinding{root: entry.node, bind: geom}
		} else {
			sk.inverse = make([]Mat4, len(rig.inverse))
			for j, m := range rig.inverse {
				sk.inverse[j] = m.Mul4(geom)
				if !validUSDAffine(sk.inverse[j]) {
					return errors.New("invalid skeleton bind transform")
				}
			}
		}
	}
	shapes, cached := d.skeletons.shapes[job.prim]
	var err error
	if !cached {
		shapes, err = d.skeletons.blendShapes(job)
		if err != nil {
			return err
		}
		d.skeletons.shapes[job.prim] = shapes
	}
	key := usdMeshKey{job.prim.Identity(), job.skeleton.Identity(), job.indices.Identity(), job.weights.Identity(), job.order.Identity()}
	geometries := d.skeletons.attached[key]
	if geometries == nil {
		geometries, err = d.deformParts(job, rig, shapes)
		if err != nil {
			return err
		}
		d.skeletons.attached[key] = geometries
	}
	if len(shapes) > 0 || len(job.parts[0].times) > 1 {
		if source != nil {
			d.skeletons.work += len(source.Fields["blendShapes"].Strings) + len(source.Fields["blendShapeWeights"].Samples)
			if d.skeletons.work > 2000000 {
				return errors.New("too many USD blend shape bindings")
			}
		}
		if err := d.animation.blendWeights(job.node, source, shapes, job.parts[0].times); err != nil {
			return err
		}
	}
	for i, o := range job.leaves {
		o.Geometry = geometries[i]
		o.skin = sk
		if sk != nil && sk.dual != nil {
			if d.skeletons.dualLayouts == nil {
				d.skeletons.dualLayouts = make(map[*Geometry]*dualLayout)
			}
			mesh := o.Geometry
			if mesh.subdivision != nil {
				mesh = mesh.subdivision.controls
			}
			layout := d.skeletons.dualLayouts[mesh]
			if layout == nil {
				layout = dualUpload(mesh)
				d.skeletons.dualLayouts[mesh] = layout
			}
			leaf, binding := *sk, *sk.dual
			binding.layout = layout
			leaf.dual = &binding
			o.skin = &leaf
		}
		o.Weights = job.node.Weights
	}
	return nil
}

func usdMat4(v []float64) (m Mat4) {
	for i := range m {
		m[i] = float32(v[i])
	}
	return m
}
func validUSDAffine(m Mat4) bool {
	for _, v := range m {
		if !finite(v) {
			return false
		}
	}
	return m[3] == 0 && m[7] == 0 && m[11] == 0 && m[15] == 1
}

func usdTokenOrder(names []string) (map[string]int, error) {
	out := make(map[string]int, len(names))
	for i, name := range names {
		if _, ok := out[name]; ok || name == "" || len(name) > 4096 {
			return nil, errors.New("empty, duplicate or oversized skeletal token")
		}
		out[name] = i
	}
	return out, nil
}

func (d *usdReader) makeRig(node *Object, p, animation *usd.Prim) (*usdRig, error) {
	names := p.Fields["joints"].Strings
	n := len(names)
	binds, rest := p.Fields["bindTransforms"].Numbers, p.Fields["restTransforms"].Numbers
	if n == 0 || n > gfx.MaxPaletteJoints || d.nodes+n > 100000 || len(binds) != n*16 || len(rest) != 0 && len(rest) != n*16 {
		return nil, errors.New("invalid skeleton size or transform count")
	}
	d.nodes += n
	index, err := usdTokenOrder(names)
	if err != nil {
		return nil, err
	}
	rig := &usdRig{joints: make([]*Object, n), index: index, inverse: make([]Mat4, n)}
	var rows map[string]int
	var tracks usdTRS
	if animation != nil {
		ordered := animation.Fields["joints"].Strings
		d.skeletons.work += len(ordered) + len(animation.Fields["translations"].Samples) + len(animation.Fields["rotations"].Samples) + len(animation.Fields["scales"].Samples)
		if len(ordered) > 100000 || d.skeletons.work > 2000000 {
			return nil, errors.New("excessive animation joint count")
		}
		rows, err = usdTokenOrder(ordered)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			tracks, err = d.animation.jointTracks(animation, len(rows))
			if err != nil {
				return nil, err
			}
		}
	}
	for j, name := range names {
		parent := node
		bind := usdMat4(binds[j*16:])
		if !validUSDAffine(bind) || bind.Det() == 0 {
			return nil, errors.New("invalid joint bind transform")
		}
		rig.inverse[j] = bind.Inv()
		// Avoid round-off in the homogeneous row of the inverse.
		rig.inverse[j][15] = 1
		if !validUSDAffine(rig.inverse[j]) || rig.inverse[j].Det() == 0 {
			return nil, errors.New("singular joint bind transform")
		}
		local := bind
		for k := strings.LastIndexByte(name, '/'); k > 0; k = strings.LastIndexByte(name[:k], '/') {
			if i, ok := index[name[:k]]; ok {
				if i >= j {
					return nil, errors.New("skeleton parent must precede child")
				}
				parent = rig.joints[i]
				local = rig.inverse[i].Mul4(bind)
				break
			}
		}
		joint := Group(path.Base(name))
		rig.joints[j] = joint
		parent.Add(joint)
		if row, ok := rows[name]; ok {
			if err := tracks.pose(&d.animation, joint, row); err != nil {
				return nil, err
			}
		} else {
			if len(rest) > 0 {
				local = usdMat4(rest[j*16:])
			}
			if !validUSDAffine(local) {
				return nil, errors.New("invalid joint rest transform")
			}
			joint.matrix = local
		}
	}
	return rig, nil
}

// Skeletal tracks are already TRS. Sample the union of their keys,
// retaining exact endpoints and clamping to the stage's playback range.
func (a *usdAnimation) sampleTimes(times []float64) ([]float64, []float32, error) {
	if len(times) == 0 {
		return []float64{a.start}, nil, nil
	}
	end := a.end
	if end <= a.start {
		end = max(a.start, slices.Max(times))
	}
	if a.rate <= 0 || a.rate > 100000 || end-a.start > 400000 || len(times) > 400000 {
		return nil, nil, errors.New("invalid USD animation time range")
	}
	times = append(times, a.start, end)
	slices.Sort(times)
	out := times[:0]
	var keys []float32
	for _, t := range times {
		if t < a.start || t > end {
			continue
		}
		sec := float32((t - a.start) / a.rate)
		if !finite(sec) {
			return nil, nil, errors.New("invalid USD animation key time")
		}
		if len(keys) > 0 && keys[len(keys)-1] >= sec {
			continue
		}
		out = append(out, t)
		keys = append(keys, sec)
	}
	if len(keys) < 2 {
		keys = nil
	}
	return out, keys, nil
}

func (a *usdAnimation) jointTracks(p *usd.Prim, n int) (usdTRS, error) {
	v := p.Fields
	tracks := usdTRS{positions: v["translations"], orientations: v["rotations"], scales: v["scales"]}
	for _, attr := range []struct {
		values usd.Value
		width  int
	}{{tracks.positions, 3}, {tracks.orientations, 4}, {tracks.scales, 3}} {
		if len(attr.values.Numbers) != n*attr.width {
			return tracks, errors.New("invalid skeleton animation array size")
		}
		for _, s := range attr.values.Samples {
			if len(s.Numbers) != n*attr.width {
				return tracks, errors.New("changing skeleton animation array size")
			}
			tracks.motion = append(tracks.motion, s.Time)
		}
	}
	var err error
	tracks.motion, tracks.keys, err = a.sampleTimes(tracks.motion)
	return tracks, err
}

package scene3d

import (
	"errors"
	"io"

	"github.com/qmuntal/gltf"
)

// WriteVertexAnimationGLB samples visible vertex graphs as one standard
// glTF morph clip, starting at the current shader clock. Duration is in
// seconds and intervals is the number of equal steps, excluding frame 0.
// Unlike WriteSceneGLB, this does not require a graph-aware player.
func (o *Object) WriteVertexAnimationGLB(w io.Writer, duration float32, intervals int) error {
	return o.writeVertexAnimation(w, duration, intervals, true)
}

// WriteVertexAnimationGLTF writes the same animation as embedded JSON.
func (o *Object) WriteVertexAnimationGLTF(w io.Writer, duration float32, intervals int) error {
	return o.writeVertexAnimation(w, duration, intervals, false)
}

type vertexBake struct {
	clip  gltf.Animation
	times []float32
	keys  int
}

func (o *Object) writeVertexAnimation(w io.Writer, duration float32, intervals int, binaryFile bool) error {
	if !finite(duration) || duration <= 0 || duration > 65535 || intervals < 1 || intervals > maxStoredMorphs {
		return errors.New("scene3d: vertex animation needs a positive duration up to 65535 seconds and 1 to 512 intervals")
	}
	b := vertexBake{times: make([]float32, intervals+1)}
	b.clip.Name = "Vertex motion"
	for i := 1; i <= intervals; i++ {
		b.times[i] = float32(float64(duration) * float64(i) / float64(intervals))
		if b.times[i] <= b.times[i-1] {
			return errors.New("scene3d: vertex animation step is too small")
		}
	}
	return o.writeModel(w, true, binaryFile, &b)
}

func (b *vertexBake) frames(o *Object, budget *deformationExport, samples *frameSequence) (*Geometry, []float32, error) {
	g := o.Geometry
	if o.skin != nil || len(g.influences) != 0 || g.program.direct && len(g.morphs) != 0 {
		return nil, nil, errors.New("scene3d: bake vertex motion on a mesh without existing skin or morph tracks")
	}
	state, _ := o.ShaderState()
	start := state.Time
	if err := state.Validate(); err != nil {
		return nil, nil, err
	}
	if !finite(start + b.times[len(b.times)-1]) {
		return nil, nil, errors.New("scene3d: vertex animation clock overflow")
	}
	width := len(g.morphs)
	if g.program.direct {
		width = len(b.times) - 1
	}
	b.keys += width * len(b.times)
	if b.keys > 2_000_000 {
		return nil, nil, errors.New("scene3d: too many vertex animation keys")
	}
	weights := make([]float32, len(b.times)*width)
	// An isolated leaf keeps the live scene clock and weights unchanged.
	leaf := Mesh(g, o.Material)
	leaf.shaderInputs = &state
	if !g.program.direct {
		// Reuse the exact authored targets. Only their scalar weights vary.
		out := &Geometry{primitive: g.primitive, vertices: g.vertices, indices: g.indices, uv1: g.uv1, colors: g.colors,
			authoredTangents: g.authoredTangents, morphs: g.morphs}
		var scratch vertexWeights
		for i, t := range b.times {
			state.Time = start + t
			copy(weights[i*width:], leaf.poseWeights(&scratch))
		}
		return out, weights, nil
	}
	n := g.VertexCount()
	if n > (2_000_000-budget.deltas)/width {
		return nil, nil, errors.New("scene3d: too many vertex samples, reduce intervals or vertex count")
	}
	budget.deltas += n * width
	base := leaf.posed()
	samples.prepare(base, leaf, b.times[1:], func(t float32) { state.Time = start + t })
	for k := range width {
		weights[(k+1)*width+k] = 1
	}
	return base, weights, nil
}

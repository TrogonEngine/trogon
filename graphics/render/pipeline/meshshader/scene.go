package meshshader

import (
	"fmt"
	"image"
	"maps"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Scene retains immutable geometry, a graphics pipeline and reverse-Z targets
// on one Vulkan device. Use it serially. Close it after the final frame.
type Scene struct{ *sceneState }

type sceneState struct {
	native        nativeScene
	width, height int
	meshes        map[gfx.MeshID][]meshPart
	draws         []command
}

// NewScene uploads all rigid meshes. Keys correspond to Instance.Mesh.
// The source mesh arrays are only read during this call.
func NewScene(width, height int, meshes map[gfx.MeshID]*gfx.MeshData) (*Scene, error) {
	if !available {
		return nil, gfx.ErrUnsupported
	}
	if width < 1 || width > 8192 || height < 1 || height > 8192 || len(meshes) == 0 {
		return nil, fmt.Errorf("meshshader: invalid scene dimensions or missing meshes")
	}
	s := &Scene{&sceneState{width: width, height: height, meshes: make(map[gfx.MeshID][]meshPart, len(meshes))}}
	var words []uint32
	var largest uint32
	for _, id := range slices.Sorted(maps.Keys(meshes)) {
		var err error
		words, s.meshes[id], err = pack(words, meshes[id])
		if err != nil {
			return nil, fmt.Errorf("mesh %d: %w", id, err)
		}
		for _, part := range s.meshes[id] {
			largest = max(largest, part.groups)
		}
	}
	if err := s.native.open(width, height, words, largest); err != nil {
		return nil, err
	}
	return s, nil
}

// Close releases the scene, including its device and all resident meshes.
func (s *Scene) Close() {
	if s != nil && s.sceneState != nil && s.meshes != nil {
		s.native.close()
		s.meshes = nil
		s.draws = nil
	}
}

// The first 128 bytes are push constants. The final word is the number
// of mesh workgroups. Unused lanes in the three normal rows hold offsets.
type command [33]uint32

func (s *Scene) appendDraw(part meshPart, vp, model mgl32.Mat4, tint mgl32.Vec4, toward mgl32.Vec3) error {
	clip := vp.Mul4(model)
	if !finite(clip[:]) || !finite(tint[:]) || !finite(toward[:]) {
		return fmt.Errorf("meshshader: invalid transform, tint or light")
	}
	var c command
	for i, x := range clip {
		c[i] = math.Float32bits(x)
	}
	if toward.LenSqr() > 0 {
		// Express the inverse-transposed normal in an orthonormal
		// basis with Z towards the sun. Normalize after nonuniform scale.
		z := toward.Normalize()
		axis := mgl32.Vec3{0, 1, 0}
		if mgl32.Abs(z[1]) > .9 {
			axis = mgl32.Vec3{1, 0, 0}
		}
		x := axis.Cross(z).Normalize()
		normal := mgl32.Mat3FromRows(x, z.Cross(x), z).Mul3(model.Mat3().Inv().Transpose())
		if !finite(normal[:]) {
			return fmt.Errorf("meshshader: invalid normal transform")
		}
		for i := range 3 {
			for j, v := range normal.Row(i) {
				c[16+4*i+j] = math.Float32bits(v)
			}
		}
		c[27] = 1
	}
	c[19], c[23], c[32] = part.vertices, part.clusters, part.groups
	for i, x := range tint {
		c[28+i] = math.Float32bits(x)
	}
	s.draws = append(s.draws, c)
	return nil
}

// Render draws a packet's rigid instances from one camera into a tightly
// packed linear RGBA image. It uses vertex colour, instance tint and the
// sun, with a transparent background. Material programs, textures, shadows
// and post effects belong to the full renderer and are ignored here.
func (s *Scene) Render(p *gfx.FramePacket, view int, dst *image.NRGBA) error {
	if s == nil || s.sceneState == nil || s.meshes == nil {
		return gfx.ErrClosed
	}
	if p == nil || view < 0 || view >= len(p.Views) || dst == nil || dst.Rect.Dx() != s.width || dst.Rect.Dy() != s.height || dst.Stride != s.width*4 || len(dst.Pix) < s.width*s.height*4 {
		return fmt.Errorf("meshshader: invalid view or destination")
	}
	v := p.Views[view]
	if v.Clip != (mgl32.Vec4{}) {
		return gfx.ErrUnsupported
	}
	vp := v.Proj.Mul4(v.View)
	s.draws = s.draws[:0]
	for _, in := range p.Instances {
		parts, ok := s.meshes[in.Mesh]
		if !ok {
			return fmt.Errorf("meshshader: mesh %d: %w", in.Mesh, gfx.ErrInvalidHandle)
		}
		if uint64(in.Submesh) >= uint64(len(parts)) {
			continue
		}
		if in.Play != 0 || in.Palette != 0 || in.Morphs.Count != 0 {
			return gfx.ErrUnsupported
		}
		color := in.Color
		var toward mgl32.Vec3
		sun := p.Sun
		if sun.Direction.LenSqr() > 0 && sun.Color != (mgl32.Vec3{}) && (in.Channels == 0 || sun.Channels == 0 || in.Channels&sun.Channels != 0) {
			toward = sun.Direction.Mul(-1)
			for j := range 3 {
				color[j] *= sun.Color[j]
			}
		}
		if err := s.appendDraw(parts[in.Submesh], vp, in.Transform, color, toward); err != nil {
			return err
		}
	}
	return s.native.submit(s.draws, dst.Pix)
}

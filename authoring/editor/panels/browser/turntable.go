package browser

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// A Turntable is a model that is drawn from any side, as [Preview] draws it.
// It does not change, so any goroutine may use it.
type Turntable struct {
	parts     []modelPart
	middle    mgl32.Vec3
	reach     float32    // from the middle to the farthest corner
	Size      mgl32.Vec3 // of the model, in metres
	Triangles int
}

// The side that the picture of a model in a list shows.
const (
	TableYaw   = -.55
	TablePitch = .34
)

// OpenTurntable reads a model. Call it on a worker.
func OpenTurntable(ctx context.Context, root *os.Root, item Item) (*Turntable, error) {
	if !valid(item.Path) || !character.IsSource(item.Path) {
		return nil, ErrNoPreview
	}
	data, err := read(root, item.Path, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return nil, err
	}
	_, outputs, err := importOnce(ctx, root, item, data)
	if err != nil {
		return nil, err
	}
	t := &Turntable{}
	if t.parts, err = modelParts(outputs); errors.Is(err, errNoMesh) {
		return nil, ErrNoPreview
	} else if err != nil {
		return nil, err
	}
	lo := mgl32.Vec3{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	hi := lo.Mul(-1)
	for _, part := range t.parts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, s := range part.mesh.Submeshes {
			t.Triangles += int(s.IndexCount) / 3
		}
		for i := range part.mesh.VertexCount {
			v := part.at.Mul4x1(mgl32.Vec3(part.mesh.Position(int(i))).Vec4(1)).Vec3()
			for k := range 3 {
				lo[k], hi[k] = min(lo[k], v[k]), max(hi[k], v[k])
			}
		}
	}
	t.Size = hi.Sub(lo)
	t.middle, t.reach = lo.Add(hi).Mul(.5), max(t.Size.Len()/2, 1e-6)
	return t, nil
}

// Picture draws the model after a turn of yaw and pitch, in radians. At a
// zoom of 1 it fits from every side, so its size does not jump as it turns.
func (t *Turntable) Picture(ctx context.Context, size image.Point, yaw, pitch, zoom float32) (*image.RGBA, error) {
	if size.X < 1 || size.Y < 1 || size.X > 4096 || size.Y > 4096 || !(zoom > 0) {
		return nil, fmt.Errorf("no picture of %v at zoom %v", size, zoom)
	}
	dst := image.NewRGBA(image.Rectangle{Max: size})
	turn := mgl32.HomogRotate3DX(pitch).Mul4(mgl32.HomogRotate3DY(yaw))
	return dst, drawView(ctx, dst, t.parts, turn, &framing{middle: t.middle, scale: zoom * float32(min(size.X, size.Y)-4) / (2 * t.reach)})
}

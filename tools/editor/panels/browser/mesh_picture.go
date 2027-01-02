package browser

import (
	"context"
	"image"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// MeshPicture draws a mesh that has no file, such as a built-in shape, as
// [Preview] draws a model.
func MeshPicture(ctx context.Context, m *assets.Mesh, tint mgl32.Vec3) (*image.RGBA, error) {
	part := modelPart{mesh: m, at: mgl32.Ident4()}
	for range m.Submeshes {
		part.tints = append(part.tints, tint)
	}
	dst := image.NewRGBA(image.Rect(0, 0, Size, Size))
	return dst, drawParts(ctx, dst, []modelPart{part})
}

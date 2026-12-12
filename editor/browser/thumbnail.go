package browser

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/plugins/assets/bake"
)

const Size = 48

// Thumbnail uses the actual importer to validate the source and its settings.
// Rasterization is CPU-only and runs on the browser worker.
func Thumbnail(ctx context.Context, root *os.Root, item Item) (*image.RGBA, error) {
	return ThumbnailFromList(ctx, root, item, nil)
}

// ThumbnailFromList reuses the full browser index for off-page dependencies.
// Pass nil to resolve the index lazily for a single standalone thumbnail.
func ThumbnailFromList(ctx context.Context, root *os.Root, item Item, index []Item) (*image.RGBA, error) {
	data, outputs, err := load(ctx, root, item)
	if err != nil {
		return nil, err
	}
	lim := assets.DefaultLimits()
	dst := image.NewRGBA(image.Rect(0, 0, Size, Size))
	for _, o := range outputs {
		switch {
		case o.Kind == assets.KindMaterial && o.GUID == item.ID:
			_, mat, err := assets.DecodeMaterial(o.Data, lim)
			if err != nil {
				return nil, err
			}
			maps, err := sampleMaps(ctx, root, mat, index)
			if err != nil {
				return nil, err
			}
			return maps.render(ctx, mat, dst)
		case o.Kind == assets.KindTexture && o.GUID == item.ID:
			src, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				return nil, err
			}
			b := src.Bounds()
			for y := range Size {
				for x := range Size {
					dst.Set(x, y, src.At(b.Min.X+x*b.Dx()/Size, b.Min.Y+y*b.Dy()/Size))
				}
			}
			return dst, nil
		case o.Kind == assets.KindMesh:
			_, mesh, err := assets.DecodeMesh(o.Data, lim)
			if err != nil {
				return nil, err
			}
			if err := project(ctx, dst, mesh); err != nil {
				return nil, err
			}
			return dst, nil
		}
	}
	return nil, fmt.Errorf("no preview for %s", item.Path)
}

func project(ctx context.Context, dst *image.RGBA, m *assets.Mesh) error {
	// Orthographic three-quarter view, framed from the projected bounds.
	rot := mgl32.HomogRotate3DX(.34).Mul4(mgl32.HomogRotate3DY(-.55))
	pos := func(i int) mgl32.Vec3 {
		p := rot.Mul4x1(mgl32.Vec3(m.Position(i)).Vec4(1)).Vec3()
		p[1] = -p[1]
		return p
	}
	if m.VertexCount == 0 {
		return fmt.Errorf("empty mesh")
	}
	lo, hi := pos(0), pos(0)
	for i := range int(m.VertexCount) {
		v := pos(i)
		for k := range 2 {
			lo[k] = min(lo[k], v[k])
			hi[k] = max(hi[k], v[k])
		}
	}
	center := lo.Add(hi).Mul(.5)
	scale := float32(Size-4) / max(hi[0]-lo[0], hi[1]-lo[1], 1e-8)
	vertex := func(i int) mgl32.Vec3 {
		return pos(int(m.Index(i))).Sub(center).Mul(scale).Add(mgl32.Vec3{Size / 2, Size / 2, 0})
	}
	var depth [Size * Size]float32
	for i := range depth {
		depth[i] = -math.MaxFloat32
	}
	edge := func(a, b, p mgl32.Vec3) float32 { return (b[0]-a[0])*(p[1]-a[1]) - (b[1]-a[1])*(p[0]-a[0]) }
	for i := 0; i+2 < m.IndexCount(); i += 3 {
		if i%768 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		a, b, c := vertex(i), vertex(i+1), vertex(i+2)
		area := edge(a, b, c)
		if mgl32.Abs(area) < 1e-6 {
			continue
		}
		n := b.Sub(a).Cross(c.Sub(a)).Normalize()
		if n[2] < 0 {
			n = n.Mul(-1)
		}
		light := max(float32(0), n.Dot(mgl32.Vec3{-.4, -.7, .55}))
		col := color.RGBA{byte(61 + 133*light), byte(96 + 135*light), byte(117 + 131*light), 255}
		for y := max(0, int(min(a[1], b[1], c[1]))); y <= min(Size-1, int(max(a[1], b[1], c[1]))); y++ {
			for x := max(0, int(min(a[0], b[0], c[0]))); x <= min(Size-1, int(max(a[0], b[0], c[0]))); x++ {
				p := mgl32.Vec3{float32(x) + .5, float32(y) + .5, 0}
				u, v := edge(b, c, p)/area, edge(c, a, p)/area
				w := 1 - u - v
				if min(u, v, w) < -1e-5 {
					continue
				}
				z := u*a[2] + v*b[2] + w*c[2]
				if z > depth[y*Size+x] {
					depth[y*Size+x] = z
					dst.SetRGBA(x, y, col)
				}
			}
		}
	}
	return nil
}

func checkedImporter(root *os.Root, item Item) (bake.Importer, *bake.Meta, error) {
	if !valid(item.Path) {
		return nil, nil, fmt.Errorf("invalid asset path")
	}
	m, err := meta(root, item.Path)
	if err != nil {
		return nil, nil, err
	}
	imp := importer(item.Path)
	if imp == nil || m.GUID != item.ID || m.Importer != "" && m.Importer != imp.Name() {
		return nil, nil, fmt.Errorf("unsupported or changed asset %s", item.Path)
	}
	return imp, m, nil
}

func load(ctx context.Context, root *os.Root, item Item) ([]byte, []bake.Output, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	imp, m, err := checkedImporter(root, item)
	if err != nil {
		return nil, nil, err
	}
	data, err := read(root, item.Path, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return nil, nil, err
	}
	outputs, err := decode(ctx, root, imp, item.Path, m, data)
	if err != nil {
		return nil, nil, err
	}
	return data, outputs, nil
}

// Mesh rechecks the sidecar before resolving the first glTF subasset.
func Mesh(ctx context.Context, root *os.Root, item Item) ([]bake.Output, assets.AABB, error) {
	_, outputs, err := load(ctx, root, item)
	if err == nil {
		for _, o := range outputs {
			if o.Kind == assets.KindMesh && o.GUID == assets.DeriveGUID(item.ID, assets.KindMesh, "mesh/0") {
				_, m, err := assets.DecodeMesh(o.Data, assets.DefaultLimits())
				if err != nil {
					return nil, assets.AABB{}, err
				}
				return outputs, m.Bounds, nil
			}
		}
		err = fmt.Errorf("no mesh/0 for %s", item.Path)
	}
	return nil, assets.AABB{}, err
}

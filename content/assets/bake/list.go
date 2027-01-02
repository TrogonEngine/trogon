package bake

import (
	"context"
	"slices"

	"github.com/qmuntal/gltf"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Listing names the assets that an import would emit.
type Listing struct {
	// Sure holds those that a bake emits if it does not fail.
	Sure []assets.GUID
	// Maybe holds those that depend on the content of images: the textures
	// of MaterialX materials. Only an import can tell.
	Maybe []assets.GUID
}

// lister is an importer that can name its outputs without baking them.
type lister interface {
	list(ctx context.Context, in *ImportContext) (Listing, error)
}

// ListOutputs names the assets that imp would emit for in. For glTF and
// MaterialX files it reads the document only: it decodes no geometry and no
// image, so a damaged one is not an error here. Any other source is imported.
func ListOutputs(ctx context.Context, imp Importer, in *ImportContext) (Listing, error) {
	if l, ok := imp.(lister); ok {
		return l.list(ctx, in)
	}
	var out Listing
	err := imp.Import(ctx, in)
	for _, o := range in.Outputs() {
		out.Sure = append(out.Sure, o.GUID)
	}
	return out, err
}

func (GLTFImporter) list(ctx context.Context, in *ImportContext) (Listing, error) {
	im, err := openGLTF(ctx, in)
	if err != nil {
		return Listing{}, err
	}
	im.listing = &Listing{}
	if err := im.nameParts(); err != nil {
		return Listing{}, im.failed(err)
	}
	for i, m := range im.doc.Meshes {
		drawn := false
		for _, p := range m.Primitives {
			if im.drawn(p) {
				drawn = true
				im.materialGUID(p)
			}
		}
		if drawn {
			im.lists(assets.KindMesh, "mesh/"+im.meshID[i])
		}
	}
	for i, m := range im.doc.Materials {
		if _, err := im.material(i, m); err != nil {
			return Listing{}, im.failed(materialError(i, err))
		}
		im.lists(assets.KindMaterial, "material/"+im.materialID[i])
	}
	if im.defMat {
		im.lists(assets.KindMaterial, "material/default")
	}
	for _, k := range im.textures {
		im.lists(assets.KindTexture, im.imageName(k))
	}
	im.lists(assets.KindModel, "")
	return *im.listing, nil
}

func (im *gltfImport) lists(kind assets.Kind, name string) {
	im.listing.Sure = append(im.listing.Sure, im.in.GUIDOf(kind, name))
}

// drawn reports whether primitive p gives any triangle, by the counts of its
// accessors.
func (im *gltfImport) drawn(p *gltf.Primitive) bool {
	if !slices.Contains([]gltf.PrimitiveMode{gltf.PrimitiveTriangles, gltf.PrimitiveTriangleStrip, gltf.PrimitiveTriangleFan}, p.Mode) {
		return false
	}
	corners, ok := p.Attributes[gltf.POSITION]
	if ok && p.Indices != nil {
		corners = *p.Indices
	}
	all := im.doc.Accessors
	return ok && corners >= 0 && corners < len(all) && all[corners] != nil && all[corners].Count >= 3
}

func (MaterialXImporter) list(ctx context.Context, in *ImportContext) (Listing, error) {
	var out Listing
	err := importMaterialX(ctx, in, &out)
	return out, err
}

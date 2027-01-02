package render

import (
	"fmt"
	"math"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// SurfaceTexture packs XY slices into a linear RGBA8 image. Upload the
// returned image as MaterialTextures.Occlusion and assign the settings
// to SurfaceGraph.Field. Translate Min to place the grid in world space.
// The returned settings start with sun shadows and AO disabled.
func (f *LiquidField) SurfaceTexture() (*gfx.TextureData, *gfx.SurfaceField, error) {
	if f == nil || f.validate() != nil {
		return nil, nil, fmt.Errorf("render: invalid surface distance field")
	}
	nx, ny, nz := f.Size[0], f.Size[1], f.Size[2]
	columns := fieldColumns(f.Size)
	w, h := nx*columns, ny*((nz+columns-1)/columns)
	data := make([]byte, 4*w*h)
	for i, d := range f.Distance {
		x, y, z := i%nx, i/nx%ny, i/(nx*ny)
		at := 4 * ((y+z/columns*ny)*w + x + z%columns*nx)
		// Fixed point in cell units. Linear filtering commutes with
		// decoding the high and low bytes. Red stays neutral for AO.
		v := uint16(math.Round(min(65535, max(0, 32768+64*float64(d)/float64(f.Cell)))))
		data[at], data[at+1], data[at+2], data[at+3] = 255, byte(v>>8), byte(v), 255
	}
	tex := &gfx.TextureData{Label: "surface.distance", Width: uint32(w), Height: uint32(h), Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{data}}
	return tex, &gfx.SurfaceField{Min: f.Min, Cell: f.Cell, Size: f.Size}, nil
}

// Prefer a square atlas. Each side must fit 4096 even on elongated grids.
func fieldColumns(n [3]int) int {
	rows := 4096 / n[1]
	want := int(math.Ceil(math.Sqrt(float64(n[1]*n[2]) / float64(n[0]))))
	return min(n[2], 4096/n[0], max((n[2]+rows-1)/rows, want))
}

func surfaceFieldCode(f *gfx.SurfaceField) string {
	src, _ := builtinFile("surface_field.wgsl")
	return strings.NewReplacer(
		"FIELD_MIN", fmt.Sprintf("vec3<f32>(%s,%s,%s)", wgslFloat(f.Min[0]), wgslFloat(f.Min[1]), wgslFloat(f.Min[2])),
		"FIELD_SIZE", fmt.Sprintf("vec3<f32>(%d.0,%d.0,%d.0)", f.Size[0], f.Size[1], f.Size[2]),
		"FIELD_COLS", fmt.Sprintf("%d.0", fieldColumns(f.Size)),
		"FIELD_CELL", wgslFloat(f.Cell),
		"FIELD_SHADOW_REACH", wgslFloat(f.ShadowReach),
		"FIELD_SLOPE", wgslFloat(f.ShadowSlope),
		"FIELD_AO_REACH", wgslFloat(f.AOReach),
	).Replace(src)
}

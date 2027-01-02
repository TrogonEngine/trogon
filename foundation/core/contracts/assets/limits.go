package assets

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// Limits is the table every decoder and importer checks counts and sizes
// against before it allocates (§15.15, rule W10). A hostile or corrupt file
// therefore fails with [ErrLimit] or [ErrCorrupt] instead of exhausting
// memory.
type Limits struct {
	MaxFileBytes    int64  // a whole baked file or source file
	MaxChunks       int    // chunks in one bake container
	MaxVertices     int    // vertices of one mesh
	MaxIndices      int    // indices of one mesh
	MaxSubmeshes    int    // submeshes of one mesh
	MaxMorphTargets int    // morph targets of one mesh
	MaxMorphDeltas  int    // vertices that the morph targets of one mesh move, summed over them
	MaxTextureSize  uint32 // texels along either edge of mip 0
	MaxMips         int    // mip levels of one texture
	MaxNodes        int    // nodes of one model or glTF file
	MaxStringBytes  int    // one name, path or shader source string
	MaxShaderLines  int    // lines of one expanded shader
	MaxIncludeDepth int    // nesting of WGSL includes
	MaxGLTFElements int    // accessors, buffer views, images, materials, meshes ... of one glTF file each
	MaxBakedWords   int    // words of the baked motion of one mesh
}

// DefaultLimits returns the engine's limits table. Meshes may use 32-bit
// indices (§15.12).
//
// The texture edge is the baseline tier's MaxTextureDimension2D (8192
// texels, gfx.BaselineLimits, §6), so the bake clamps every texture to a
// size every supported device takes: the baseline is the one tier every
// built-in pass runs on, and the others differ by optional features, not
// by texture size. A device that reports less (gfx.Caps.BelowBaseline) is
// handled at upload, where the renderer drops top mip levels to fit it.
func DefaultLimits() Limits {
	return Limits{
		MaxFileBytes:    1 << 30,
		MaxChunks:       4096,
		MaxVertices:     1 << 24,
		MaxIndices:      3 << 24,
		MaxSubmeshes:    4096,
		MaxMorphTargets: 1024,
		MaxMorphDeltas:  1 << 24,
		MaxTextureSize:  uint32(gfx.BaselineLimits().MaxTextureDimension2D),
		MaxMips:         14,
		MaxNodes:        1 << 16,
		MaxStringBytes:  4 << 20,
		MaxShaderLines:  1 << 18,
		MaxIncludeDepth: 32,
		MaxGLTFElements: 1 << 16,
		MaxBakedWords:   1 << 27,
	}
}

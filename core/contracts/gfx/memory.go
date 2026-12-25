package gfx

// MemoryTag says what a GPU allocation is for, so VRAM can be accounted by
// asset type (§6 VRAM accounting). Every buffer and texture carries one.
type MemoryTag uint8

// Memory tags.
const (
	MemOther        MemoryTag = iota
	MemMesh                   // vertex and index buffers of meshes
	MemTexture                // material textures (assets)
	MemRenderTarget           // view colour, depth, HDR and AO targets
	MemShadow                 // shadow maps
	MemProbe                  // environment and room probes, the BRDF table
	MemUniform                // uniform buffers
	MemInstance               // per-instance data
	NumMemoryTags
)

func (t MemoryTag) String() string {
	switch t {
	case MemMesh:
		return "mesh"
	case MemTexture:
		return "texture"
	case MemRenderTarget:
		return "render-target"
	case MemShadow:
		return "shadow"
	case MemProbe:
		return "probe"
	case MemUniform:
		return "uniform"
	case MemInstance:
		return "instance"
	}
	return "other"
}

// MemoryBytes is live GPU memory in bytes, by tag.
type MemoryBytes [NumMemoryTags]uint64

// Total returns the sum over every tag.
func (m MemoryBytes) Total() uint64 {
	var n uint64
	for _, v := range m {
		n += v
	}
	return n
}

// MemoryStats is the renderer's VRAM accounting: what the device holds, by
// tag, against a budget. Textures uploaded while the budget would be
// exceeded lose their top mip levels first (§6, §15.12).
type MemoryStats struct {
	Live   MemoryBytes
	Total  uint64
	Budget uint64 // 0: no budget
	// DroppedMips counts mip levels left out at upload to stay in budget
	// or after a failed allocation.
	DroppedMips uint64
	// OverBudget counts uploads that still did not fit with one mip level.
	OverBudget uint64
}

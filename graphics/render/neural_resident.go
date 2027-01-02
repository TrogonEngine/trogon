package render

import (
	"fmt"
	"image"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

const neuralShader = "trogon.neural"

// On raster-only devices each handle owns a packed chain. Otherwise
// the handle identifies a range of the shared raster and ray texture.
type residentNeural struct {
	base   uint32 // word address in the shared atlas
	slot   int
	shared *neuralSet
	words  []byte // immutable compressed words, only on ray-capable renderers
	alpha  bool
}

type neuralSet struct {
	remaining int
	bundled   bool
	start     uint32
}

func (r *Renderer) registerNeuralMaterial() error {
	if r.cache.has(neuralShader) {
		return nil
	}
	features := append(litFeatures(), "NEURAL_BASE_COLOR")
	if r.dev.Caps().Features.Has(gfx.FeatureSubgroupOperations) {
		features = append(features, "NEURAL_QUAD")
	}
	return r.registerShapeProgram(neuralShader, "#include \"lit.wgsl\"", r.lay.material, features...)
}

type neuralTail struct {
	first          int
	prefix, blocks []byte
	bytes          uint64
}

func (r *Renderer) chooseNeuralTail(d *neuraltexture.Decoder) (neuralTail, error) {
	return r.chooseNeuralTailFrom(d, 0)
}

func (r *Renderer) chooseNeuralTailFrom(d *neuraltexture.Decoder, start int) (neuralTail, error) {
	return r.neuralTailWithin(d, start, r.StreamingHeadroom())
}

func (r *Renderer) neuralTailWithin(d *neuraltexture.Decoder, start int, limit uint64) (neuralTail, error) {
	for first := start; first < d.Levels(); first++ {
		prefix, blocks, err := d.PackedTail(first)
		if err != nil {
			return neuralTail{}, err
		}
		w, h := wordExtent(uint64(len(prefix)+len(blocks)), r.limits.MaxTextureDimension2D)
		if w > 0 && w*h*4 <= limit && uint64(len(prefix)+len(blocks)) <= r.cullLimit() {
			return neuralTail{first, prefix, blocks, w * h * 4}, nil
		}
	}
	return neuralTail{}, fmt.Errorf("render: no packed mip fits: %w", gfx.ErrUnsupported)
}

// The CPU-only automatic GI baker consumes a bounded sample grid. It
// never enters a device texture, and is skipped when GI is disabled.
func (r *Renderer) neuralGI(id gfx.TextureID, c neuralChannel) error {
	if r.autoGI.src.Textures == nil {
		return nil
	}
	d := c.d
	w, h := d.Size()
	level := c.tail.first
	w, h = gfx.MipSize(w, h, uint32(level))
	for max(w, h) > 128 && level+1 < d.Levels() {
		level++
		w, h = max(w/2, 1), max(h/2, 1)
	}
	pw, ph := min(w, 128), min(h, 128)
	dst := image.NewNRGBA(image.Rect(0, 0, int(pw), int(ph)))
	if err := d.SampleGrid(level, dst, func(i int) int { return (2*i + 1) * int(w) / (2 * int(pw)) }, func(i int) int { return (2*i + 1) * int(h) / (2 * int(ph)) }); err != nil {
		return err
	}
	format := d.Format()
	if scale := d.EmissiveRange(); scale > 0 {
		// The CPU baker samples RGBA8. Separate the common gain so a
		// bright emitter is not clipped to white in the indirect pass.
		for i, v := range dst.Pix {
			if i%4 != 3 {
				dst.Pix[i] = byte((int(v)*int(v) + 127) / 255)
			}
		}
		format = gfx.FormatRGBA8Unorm
		if r.autoGI.emissionScale == nil {
			r.autoGI.emissionScale = make(map[gfx.TextureID]float32)
		}
		r.autoGI.emissionScale[id] = scale
	}
	r.autoGI.texture(id, format, pw, ph, [][]byte{dst.Pix})
	return nil
}

// UploadNeuralBaseColor keeps a neuraltexture.Compress payload compressed
// for trilinear sampling. Use the handle in MaterialTextures.BaseColor.
// Call DestroyTexture after the last material that references the handle.
func (r *Renderer) UploadNeuralBaseColor(label string, payload []byte) (gfx.TextureID, error) {
	ids, err := r.UploadNeuralMaterial(label, NeuralMaterial{BaseColor: payload})
	return ids.BaseColor, err
}

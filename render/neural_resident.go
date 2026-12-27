package render

import (
	"fmt"
	"image"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/neuraltexture"
)

const neuralShader = "trogon.neural"

// Each handle owns one packed chain. Visibility, material and projector
// draws all bind the same physical resource in the original texture slot.
type residentNeural struct {
	slot   int
	shared *neuralSet
	ray    []byte // immutable compressed words, only on ray-capable renderers
	alpha  bool
}

type neuralSet struct{ remaining int }

func (r *Renderer) registerNeuralMaterial() error {
	if r.cache.has(neuralShader) {
		return nil
	}
	return r.registerShapeProgram(neuralShader, "#include \"lit.wgsl\"", r.lay.material, append(litFeatures(), "NEURAL_BASE_COLOR")...)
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
	limit := r.StreamingHeadroom()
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
	r.autoGI.texture(id, d.Format(), pw, ph, [][]byte{dst.Pix})
	return nil
}

// UploadNeuralBaseColor keeps a neuraltexture.Compress payload compressed
// for trilinear sampling. Use the handle in MaterialTextures.BaseColor.
// Call DestroyTexture after the last material that references the handle.
func (r *Renderer) UploadNeuralBaseColor(label string, payload []byte) (gfx.TextureID, error) {
	ids, err := r.UploadNeuralMaterial(label, NeuralMaterial{BaseColor: payload})
	return ids.BaseColor, err
}

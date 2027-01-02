package ktx2

import (
	"encoding/binary"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Khronos Data Format Specification 1.3 constants used by the basic
// descriptor block.
const (
	ModelRGBSDA = 1
	ModelBC1A   = 128
	ModelBC4    = 131
	ModelBC5    = 132
	ModelBC7    = 134
	ModelETC2   = 161
	ModelASTC   = 162

	PrimariesBT709 = 1

	TransferLinear = 1
	TransferSRGB   = 2

	// Sample qualifiers, in the high nibble of a sample's channel byte.
	QualifierLinear = 0x10

	versionNumber = 2 // KHR_DF_VERSIONNUMBER_1_3
)

// Sample is one sample of a basic descriptor block.
type Sample struct {
	BitOffset uint16
	BitLength uint8 // bits minus one
	Channel   uint8 // channel id (low nibble) and qualifiers (high nibble)
	Position  [4]uint8
	Lower     uint32
	Upper     uint32
}

// Descriptor is a basic data format descriptor block.
type Descriptor struct {
	Model, Primaries, Transfer, Flags uint8
	BlockDim                          [4]uint8 // texel block dimensions minus one
	BytesPlane                        [8]uint8
	Samples                           []Sample
}

// vkFormat is what the package knows of a VkFormat: the engine format and
// the descriptor it is written with.
type vkFormat struct {
	tex      assets.TextureFormat
	model    uint8
	channels []uint8 // per sample, 64 bits each for compressed formats
}

// Channel ids by model (khr_df.h).
const (
	chR, chG, chB, chA = 0, 1, 2, 15
	chBC1AAlphaPresent = 1
	chETC2Red          = 0
	chETC2Green        = 1
	chETC2Color        = 2
	chETC2Alpha        = 15
)

var formats = map[uint32]vkFormat{
	37:  {assets.TexRGBA8, ModelRGBSDA, []uint8{chR, chG, chB, chA}},
	43:  {assets.TexRGBA8SRGB, ModelRGBSDA, []uint8{chR, chG, chB, chA}},
	133: {assets.TexBC1, ModelBC1A, []uint8{chBC1AAlphaPresent}},
	134: {assets.TexBC1SRGB, ModelBC1A, []uint8{chBC1AAlphaPresent}},
	139: {assets.TexBC4, ModelBC4, []uint8{0}},
	141: {assets.TexBC5, ModelBC5, []uint8{chR, chG}},
	145: {assets.TexBC7, ModelBC7, []uint8{0}},
	146: {assets.TexBC7SRGB, ModelBC7, []uint8{0}},
	147: {assets.TexETC2RGB8, ModelETC2, []uint8{chETC2Color}},
	148: {assets.TexETC2RGB8SRGB, ModelETC2, []uint8{chETC2Color}},
	151: {assets.TexETC2RGBA8, ModelETC2, []uint8{chETC2Alpha, chETC2Color}},
	152: {assets.TexETC2RGBA8SRGB, ModelETC2, []uint8{chETC2Alpha, chETC2Color}},
	153: {assets.TexEACR11, ModelETC2, []uint8{chETC2Red}},
	155: {assets.TexEACRG11, ModelETC2, []uint8{chETC2Red, chETC2Green}},
	157: {assets.TexASTC4x4, ModelASTC, []uint8{0}},
	158: {assets.TexASTC4x4SRGB, ModelASTC, []uint8{0}},
	165: {assets.TexASTC6x6, ModelASTC, []uint8{0}},
	166: {assets.TexASTC6x6SRGB, ModelASTC, []uint8{0}},
	171: {assets.TexASTC8x8, ModelASTC, []uint8{0}},
	172: {assets.TexASTC8x8SRGB, ModelASTC, []uint8{0}},
}

// BasicDFD returns the data format descriptor (dfdTotalSize included) the
// KTX 2.0 specification requires for vkFormat. Supercompression preserves
// the original block size, including bytesPlane0 (KTX 2.0 §3.10.3.1).
func BasicDFD(vk uint32, _ bool) ([]byte, error) {
	vf, ok := formats[vk]
	if !ok {
		return nil, fmt.Errorf("%w: ktx2: no descriptor for vkFormat %d", assets.ErrUnsupported, vk)
	}
	d := Descriptor{Model: vf.model, Primaries: PrimariesBT709, Transfer: TransferLinear}
	if vf.tex.SRGB() {
		d.Transfer = TransferSRGB
	}
	d.BytesPlane[0] = uint8(vf.tex.BlockBytes())
	if vf.tex.Compressed() {
		n := uint8(vf.tex.BlockSize() - 1)
		d.BlockDim = [4]uint8{n, n, 0, 0}
		bits := uint16(vf.tex.BlockBytes() * 8 / len(vf.channels))
		for i, c := range vf.channels {
			d.Samples = append(d.Samples, Sample{BitOffset: uint16(i) * bits, BitLength: uint8(bits - 1), Channel: c, Upper: 0xFFFFFFFF})
		}
	} else {
		for i, c := range vf.channels {
			s := Sample{BitOffset: uint16(8 * i), BitLength: 7, Channel: c, Upper: 255}
			if c == chA && d.Transfer == TransferSRGB {
				s.Channel |= QualifierLinear // alpha is linear in an sRGB format
			}
			d.Samples = append(d.Samples, s)
		}
	}
	return d.Encode(), nil
}

// Encode returns the descriptor with its dfdTotalSize.
func (d *Descriptor) Encode() []byte {
	size := 24 + 16*len(d.Samples)
	le := binary.LittleEndian
	b := make([]byte, 4+size)
	le.PutUint32(b, uint32(4+size))
	// vendorId 0 (Khronos), descriptorType 0 (basic).
	le.PutUint32(b[4:], 0)
	le.PutUint32(b[8:], versionNumber|uint32(size)<<16)
	b[12], b[13], b[14], b[15] = d.Model, d.Primaries, d.Transfer, d.Flags
	copy(b[16:20], d.BlockDim[:])
	copy(b[20:28], d.BytesPlane[:])
	for i, s := range d.Samples {
		o := 28 + 16*i
		le.PutUint32(b[o:], uint32(s.BitOffset)|uint32(s.BitLength)<<16|uint32(s.Channel)<<24)
		copy(b[o+4:o+8], s.Position[:])
		le.PutUint32(b[o+8:], s.Lower)
		le.PutUint32(b[o+12:], s.Upper)
	}
	return b
}

// ParseDFD decodes the first descriptor block of a data format
// descriptor, which in a KTX 2.0 file is the basic block.
func ParseDFD(b []byte) (Descriptor, error) {
	le := binary.LittleEndian
	var d Descriptor
	if len(b) < 4+24 || le.Uint32(b) != uint32(len(b)) {
		return d, corrupt("data format descriptor of %d bytes", len(b))
	}
	if w := le.Uint32(b[4:]); w != 0 {
		return d, corrupt("descriptor block vendor %d type %d, want the Khronos basic block", w&0x1FFFF, w>>17)
	}
	w := le.Uint32(b[8:])
	size := int(w >> 16)
	if size < 24 || (size-24)%16 != 0 || 4+size > len(b) {
		return d, corrupt("descriptor block of %d bytes", size)
	}
	if w&0xFFFF != versionNumber {
		return d, corrupt("descriptor version %d", w&0xFFFF)
	}
	d.Model, d.Primaries, d.Transfer, d.Flags = b[12], b[13], b[14], b[15]
	copy(d.BlockDim[:], b[16:20])
	copy(d.BytesPlane[:], b[20:28])
	for o := 28; o < 4+size; o += 16 {
		v := le.Uint32(b[o:])
		s := Sample{BitOffset: uint16(v), BitLength: uint8(v >> 16), Channel: uint8(v >> 24), Lower: le.Uint32(b[o+8:]), Upper: le.Uint32(b[o+12:])}
		copy(s.Position[:], b[o+4:o+8])
		d.Samples = append(d.Samples, s)
	}
	return d, nil
}

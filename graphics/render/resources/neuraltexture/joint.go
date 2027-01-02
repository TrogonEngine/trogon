package neuraltexture

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const (
	jointMaps   = 4
	jointInput  = jointMaps * inputs
	jointHeader = headerBytes + modelBytes
	jointStart  = jointMaps * jointHeader
	jointBytes  = jointMaps*8 + hidden
)

// JointSource supplies four aligned RGBA8 maps. Only base colour may be
// sRGB. Width, height, omitted mips and level count must match.
type JointSource struct {
	BaseColor, MetallicRoughness, Normal, Occlusion *gfx.TextureData
}

type jointPatch [jointInput]float32
type jointWeights [hidden]jointPatch

func (x *jointPatch) dot(y *jointPatch) float32 {
	var v float32
	for j, a := range x {
		v += a * y[j]
	}
	return v
}

func (x *jointPatch) add(y *jointPatch, a float32) {
	for j, v := range y {
		x[j] += v * a
	}
}

func extractJoint(maps [jointMaps]*gfx.TextureData, level, b int, out []byte) (x jointPatch) {
	for i, m := range maps {
		w, h := gfx.MipSize(m.Width, m.Height, uint32(level))
		p := extract(m.Mips[level], int(w), int(h), b, out[i*8:])
		copy(x[i*inputs:], p[:])
	}
	return
}

// Fit a linear autoencoder to joint, normalized residuals. Power iteration
// finds eight orthogonal features without building a 256×256 covariance
// matrix. Move each feature's gain into its decoder to use the int8 range.
func trainJoint(maps [jointMaps]*gfx.TextureData) (encoder, decoder jointWeights) {
	n := blocks(maps[0].Width, maps[0].Height)
	samples := make([]jointPatch, min(512, n))
	var buf [jointBytes]byte
	for i := range samples {
		b := int((uint64(i)*2 + 1) * uint64(n) / (2 * uint64(len(samples))))
		samples[i] = extractJoint(maps, 0, b, buf[:])
	}
	var basis jointWeights
	for k := range hidden {
		var v jointPatch
		for j := range v {
			v[j] = float32(math.Sin(float64((k+1)*(j+1)) * 1.327))
		}
		for range 16 {
			var y jointPatch
			for i := range samples {
				x := &samples[i]
				y.add(x, x.dot(&v))
			}
			for j := range k {
				y.add(&basis[j], -y.dot(&basis[j]))
			}
			length := float32(math.Sqrt(float64(y.dot(&y))))
			if length < 1e-5 {
				return
			}
			for j := range y {
				v[j] = y[j] / length
			}
		}
		basis[k] = v
		gain := float32(0)
		for i := range samples {
			gain = max(gain, float32(math.Abs(float64(v.dot(&samples[i])))))
		}
		for _, a := range v {
			if a != 0 {
				gain = min(gain, 4/float32(math.Abs(float64(a))))
			}
		}
		if gain < 1e-5 {
			return
		}
		for j, a := range v {
			encoder[k][j] = a / gain
			decoder[k][j] = a * gain
		}
	}
	return
}

// CompressJoint fits one set of eight latent coefficients per 4×4 block
// across all four maps. Each map retains a separate 512-byte decoder.
func CompressJoint(src JointSource) ([]byte, error) {
	maps := [jointMaps]*gfx.TextureData{src.BaseColor, src.MetallicRoughness, src.Normal, src.Occlusion}
	var count int
	for i, m := range maps {
		if m == nil || m.Format != gfx.FormatRGBA8Unorm && (i != 0 || m.Format != gfx.FormatRGBA8UnormSRGB) ||
			m.Width != maps[0].Width || m.Height != maps[0].Height || m.OmittedMips != maps[0].OmittedMips || len(m.Mips) != len(maps[0].Mips) {
			return nil, fmt.Errorf("neuraltexture: invalid or unaligned joint map %d", i)
		}
		length, err := size(m.Width, m.Height, uint32(len(m.Mips)))
		if err != nil {
			return nil, err
		}
		count = (length - jointHeader) / blockBytes
		for l, p := range m.Mips {
			if uint64(len(p)) != gfx.LevelBytes(m.Format, m.Width, m.Height, uint32(l)) {
				return nil, fmt.Errorf("neuraltexture: invalid joint mip %d", l)
			}
		}
	}
	encoder, decoder := trainJoint(maps)
	data := make([]byte, jointStart+jointBytes*count)
	for i, m := range maps {
		head := data[i*jointHeader:]
		copy(head, magic)
		binary.LittleEndian.PutUint32(head[4:], m.Width)
		binary.LittleEndian.PutUint32(head[8:], m.Height)
		binary.LittleEndian.PutUint32(head[12:], m.OmittedMips)
		head[16], head[18] = byte(len(m.Mips)), byte(2+i*4)
		if m.Format.IsSRGB() {
			head[17] = 1
		}
		for k := range hidden {
			for j := range inputs {
				head[headerBytes+k*inputs+j] = quantize(decoder[k][i*inputs+j] / 4)
			}
		}
	}
	pos := jointStart
	for l := range maps[0].Mips {
		w, h := gfx.MipSize(maps[0].Width, maps[0].Height, uint32(l))
		for b := range blocks(w, h) {
			dst := data[pos : pos+jointBytes]
			x := extractJoint(maps, l, b, dst)
			for k := range hidden {
				dst[32+k] = quantize(encoder[k].dot(&x))
			}
			pos += jointBytes
		}
	}
	return data, nil
}

// Joint is a validated view of immutable CompressJoint bytes.
type Joint struct{ data []byte }

// OpenJoint validates the shared block count and all four decoder headers.
func OpenJoint(data []byte) (Joint, error) {
	if len(data) < jointStart {
		return Joint{}, fmt.Errorf("neuraltexture: truncated joint header")
	}
	w, h := binary.LittleEndian.Uint32(data[4:]), binary.LittleEndian.Uint32(data[8:])
	n, err := size(w, h, uint32(data[16]))
	if err != nil || len(data) != jointStart+jointBytes*((n-jointHeader)/blockBytes) {
		return Joint{}, fmt.Errorf("neuraltexture: invalid joint extent")
	}
	for i := range jointMaps {
		h := data[i*jointHeader:]
		if string(h[:4]) != magic || string(h[4:17]) != string(data[4:17]) || h[17] > 1 || i != 0 && h[17] != 0 || h[18] != byte(2+i*4) || h[19] != 0 {
			return Joint{}, fmt.Errorf("neuraltexture: invalid joint map %d", i)
		}
	}
	return Joint{data}, nil
}

// Headers reports the byte offsets in BaseColor, MetallicRoughness,
// Normal, Occlusion order.
func (j Joint) Headers() [4]int { return [4]int{0, jointHeader, 2 * jointHeader, 3 * jointHeader} }

// Channel extracts one ordinary TNTC chain without retraining or decoding.
// Its reconstructed texels match the shared payload exactly.
func (j Joint) Channel(slot int) ([]byte, error) {
	if slot < 0 || slot >= jointMaps || j.data == nil {
		return nil, fmt.Errorf("neuraltexture: invalid joint slot")
	}
	n := (len(j.data) - jointStart) / jointBytes
	data := make([]byte, jointHeader+n*blockBytes)
	copy(data[:jointHeader], j.data[slot*jointHeader:])
	data[18] = 0
	for i := range n {
		at := j.data[jointStart+i*jointBytes:]
		dst := data[jointHeader+i*blockBytes:]
		copy(dst[:8], at[slot*8:])
		copy(dst[8:16], at[32:])
	}
	return data, nil
}

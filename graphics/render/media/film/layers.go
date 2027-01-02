package film

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"math"
	"math/bits"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/graphics/render"
)

// Cryptomatte uses the non-cryptographic MurmurHash3 x86_32 identifier
// with seed zero, applied to the bytes of each UTF-8 label.
func matteHash(label string) uint32 {
	mix := func(k uint32) uint32 {
		return bits.RotateLeft32(k*0xcc9e2d51, 15) * 0x1b873593
	}
	var h uint32
	b := []byte(label)
	for len(b) >= 4 {
		h ^= mix(le.Uint32(b))
		h = bits.RotateLeft32(h, 13)*5 + 0xe6546b64
		b = b[4:]
	}
	var k uint32
	for i, v := range b {
		k |= uint32(v) << (8 * i)
	}
	h ^= mix(k) ^ uint32(len(label))
	h = (h ^ (h >> 16)) * 0x85ebca6b
	h = (h ^ (h >> 13)) * 0xc2b2ae35
	return h ^ (h >> 16)
}

func matteID(hash uint32) uint32 {
	if exp := hash >> 23 & 255; exp == 0 || exp == 255 {
		hash ^= 1 << 23
	}
	return hash
}

type exrLayers struct {
	channels   []string
	attributes [][2]string
	ids        [2][]uint32
	ranks      []render.ReferenceCoverage
	values     []uint32
}

func extraLayers(f *render.ReferenceFrame) (exrLayers, error) {
	var out exrLayers
	if f.Confidence != nil {
		if len(f.Confidence) != len(f.Pixels) {
			return out, fmt.Errorf("film: invalid confidence dimensions")
		}
		out.channels = append(out.channels, "Variance.R", "Variance.G", "Variance.B", "EffectiveSamples")
	}
	if f.Glass != nil {
		if len(f.Glass) != len(f.Pixels) {
			return out, fmt.Errorf("film: invalid glass dimensions")
		}
		out.channels = append(out.channels, "Glass.ID", "Glass.Z", "Glass.N.X", "Glass.N.Y", "Glass.N.Z", "Glass.Motion.X", "Glass.Motion.Y")
	}
	if f.Passes != nil {
		if len(f.Passes) != len(f.Pixels) {
			return out, fmt.Errorf("film: invalid light pass dimensions")
		}
		for _, name := range []string{"MeshEmission", "Environment", "Scattering", "PhotonGather"} {
			out.channels = append(out.channels, name+".R", name+".G", name+".B")
		}
	}
	if len(f.LightLayers) > 0 {
		used := map[string]bool{"Other": true}
		for _, layer := range f.LightLayers {
			name := layer.Name
			if name == "" || used[name] || len(name) > 22 || strings.ContainsAny(name, ".\x00") || len(layer.Pixels) != len(f.Pixels) {
				return out, fmt.Errorf("film: invalid light layer %q", name)
			}
			used[name] = true
			for _, part := range []string{".R", ".G", ".B"} {
				out.channels = append(out.channels, "Light."+name+part)
			}
		}
		out.channels = append(out.channels, "Light.Other.R", "Light.Other.G", "Light.Other.B")
	}
	if f.Coverage != nil {
		if len(f.Coverage) != len(f.Pixels) {
			return out, fmt.Errorf("film: invalid matte dimensions")
		}
		for _, hits := range f.Coverage {
			var sum float32
			for _, h := range hits {
				if h.Object == 0 || int(h.Object) > len(f.Instances) || !(h.Weight >= 0) {
					return out, fmt.Errorf("film: invalid matte hit")
				}
				sum += h.Weight
			}
			if !(sum <= 1.002) {
				return out, fmt.Errorf("film: invalid matte coverage %g", sum)
			}
		}
		for kind, layer := range []string{"CryptoObject", "CryptoMaterial"} {
			ids := make([]uint32, len(f.Instances)+1)
			seen := make(map[uint32]string)
			manifest := make(map[string]string)
			labels := make(map[string]string)
			for i, in := range f.Instances {
				name := fmt.Sprintf("object_%d", i+1)
				switch {
				case kind == 1:
					name = fmt.Sprintf("material_%d", in.Material)
					if mat, ok := f.Materials[in.Material]; ok && mat.AssetID != [16]byte{} {
						name = mat.AssetID.String()
						if prev, seen := labels[name]; seen && prev != mat.Label {
							return out, fmt.Errorf("film: conflicting labels for material %s", name)
						}
						labels[name] = mat.Label
					}
				case in.Entity != [16]byte{}:
					name = in.Entity.String()
				case in.MotionID != 0:
					name = fmt.Sprintf("motion_%d", in.MotionID)
				}
				id := matteID(matteHash(name))
				if other := seen[id]; other != "" && other != name {
					return out, fmt.Errorf("film: matte collision %q and %q", name, other)
				}
				ids[i+1] = id
				// Compositors look up the value of the pixels here.
				manifest[name] = fmt.Sprintf("%08x", id)
				seen[id] = name
			}
			out.ids[kind] = ids
			if len(labels) > 0 {
				names, err := json.Marshal(labels, json.Deterministic(true))
				if err != nil {
					return out, err
				}
				out.attributes = append(out.attributes, [2]string{"trogonMaterialLabels", string(names)})
			}
			b, err := json.Marshal(manifest, json.Deterministic(true))
			if err != nil {
				return out, err
			}
			prefix := "cryptomatte/" + fmt.Sprintf("%08x", matteHash(layer))[:7] + "/"
			out.attributes = append(out.attributes, [2]string{prefix + "name", layer}, [2]string{prefix + "hash", "MurmurHash3_32"}, [2]string{prefix + "conversion", "uint32_to_float32"}, [2]string{prefix + "manifest", string(b)})
			for _, suffix := range []string{"00.R", "00.G", "00.B", "00.A", "01.R", "01.G", "01.B", "01.A"} {
				out.channels = append(out.channels, layer+suffix)
			}
		}
	}
	out.values = make([]uint32, len(out.channels))
	return out, nil
}

func (out *exrLayers) sample(f *render.ReferenceFrame, pixel int) {
	dst := out.values
	if f.Confidence != nil {
		c := f.Confidence[pixel]
		for k, v := range c.Variance {
			dst[k] = math.Float32bits(v)
		}
		dst[3] = math.Float32bits(c.Effective)
		dst = dst[4:]
	}
	if f.Glass != nil {
		g := f.Glass[pixel]
		dst[0] = g.Object
		for k, v := range [...]float32{g.Depth, g.Normal[0], g.Normal[1], g.Normal[2], g.Motion[0], g.Motion[1]} {
			dst[k+1] = math.Float32bits(v)
		}
		dst = dst[7:]
	}
	if f.Passes != nil {
		b := f.Passes[pixel]
		for _, color := range [4][3]float32{b.PrimaryMesh.Add(b.SecondaryMesh), b.Environment, b.Scattering, b.PhotonGather} {
			for i, v := range color {
				dst[i] = math.Float32bits(v)
			}
			dst = dst[3:]
		}
	}
	if len(f.LightLayers) > 0 {
		rest := f.Pixels[pixel].Beauty()
		for _, layer := range f.LightLayers {
			c := layer.Pixels[pixel]
			for i, v := range c {
				dst[i] = math.Float32bits(v)
			}
			dst = dst[3:]
			rest = rest.Sub(c)
		}
		for i, v := range rest {
			dst[i] = math.Float32bits(v)
		}
		dst = dst[3:]
	}
	if f.Coverage == nil {
		return
	}
	clear(dst)
	for _, ids := range out.ids {
		ranks := out.ranks[:0]
		for _, hit := range f.Coverage[pixel] {
			ranks = render.AddCoverage(ranks, ids[hit.Object], hit.Weight)
		}
		slices.SortFunc(ranks, func(a, b render.ReferenceCoverage) int {
			return cmp.Or(cmp.Compare(b.Weight, a.Weight), cmp.Compare(a.Object, b.Object))
		})
		for j, h := range ranks[:min(4, len(ranks))] {
			dst[j*2] = h.Object
			dst[j*2+1] = math.Float32bits(min(1, h.Weight))
		}
		out.ranks = ranks
		dst = dst[8:]
	}
}

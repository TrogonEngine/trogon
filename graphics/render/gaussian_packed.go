package render

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const gaussianChunk = 256
const gaussianDC = .28209479177387814

var packedBounds = []string{
	"min_x", "min_y", "min_z", "max_x", "max_y", "max_z",
	"min_scale_x", "min_scale_y", "min_scale_z", "max_scale_x", "max_scale_y", "max_scale_z",
	"min_r", "min_g", "min_b", "max_r", "max_g", "max_b",
}
var packedVertex = []string{"packed_position", "packed_rotation", "packed_scale", "packed_color"}

// The PlayCanvas layout groups 256 vertices per set of bounds. Require
// canonical property order because the four packed words are positional.
func (h *gaussianLayout) packedHeader(count string, header, data []byte) (*gaussianLayout, []byte, error) {
	next := func() string {
		for len(header) > 0 {
			line, tail, ok := bytes.Cut(header, []byte{'\n'})
			header = tail
			if !ok {
				break
			}
			fields := strings.Fields(string(line))
			if len(fields) > 0 && fields[0] != "comment" && fields[0] != "obj_info" {
				return strings.Join(fields, " ")
			}
		}
		return ""
	}
	bad := fmt.Errorf("render: invalid compressed Gaussian PLY header")
	n, err := strconv.Atoi(count)
	if err != nil || n <= 0 {
		return nil, nil, bad
	}
	h.chunks = n
	line := next()
	for _, name := range packedBounds {
		if line != "property float "+name {
			break
		}
		h.bounds++
		line = next()
	}
	if h.bounds != 12 && h.bounds != 18 || !strings.HasPrefix(line, "element vertex ") {
		return nil, nil, bad
	}
	h.count, err = strconv.Atoi(strings.TrimPrefix(line, "element vertex "))
	if err != nil || h.count <= 0 || (h.count-1)/gaussianChunk+1 != n {
		return nil, nil, bad
	}
	for _, name := range packedVertex {
		if next() != "property uint "+name {
			return nil, nil, bad
		}
	}
	line = next()
	if line == "element sh "+strconv.Itoa(h.count) {
		line = next()
		for h.shBytes < 45 && line == "property uchar f_rest_"+strconv.Itoa(h.shBytes) {
			h.shBytes++
			line = next()
		}
		if h.shBytes != 9 && h.shBytes != 24 && h.shBytes != 45 {
			return nil, nil, bad
		}
	}
	if line != "end_header" {
		return nil, nil, bad
	}
	return h, data[min(len(data), 65536)-len(header):], nil
}

func unpackRotation(word uint32) (mgl32.Quat, error) {
	var q mgl32.Vec4
	omit := int(word >> 30)
	sum := float32(0)
	shift := 20
	for i := range q {
		if i == omit {
			continue
		}
		q[i] = (float32(word>>shift&1023)/1023 - .5) * math.Sqrt2
		shift -= 10
		sum += q[i] * q[i]
	}
	if sum > 1 {
		return mgl32.Quat{}, fmt.Errorf("render: invalid packed Gaussian rotation")
	}
	q[omit] = float32(math.Sqrt(float64(1 - sum)))
	return mgl32.Quat{W: q[0], V: mgl32.Vec3{q[1], q[2], q[3]}}, nil
}

func (h *gaussianLayout) unpack(body []byte) ([]Gaussian, error) {
	return h.readPacked(body, nil)
}

// The resident path validates bounds and constructs the sort records
// without allocating a decoded cloud or expanding the SH byte stream.
func (h *gaussianLayout) readPacked(body []byte, visit func(int, gfx.Billboard)) ([]Gaussian, error) {
	size := h.bounds * 4
	// Check all lengths by division before allocating or multiplying.
	if h.chunks > len(body)/size || h.count > (len(body)-h.chunks*size)/(16+h.shBytes) || h.count*(16+h.shBytes) != len(body)-h.chunks*size {
		return nil, fmt.Errorf("render: compressed Gaussian PLY length mismatch")
	}
	data := body[h.chunks*size:]
	sh := data[h.count*16:]
	span := h.shBytes / 3
	var cloud []Gaussian
	var coeff []mgl32.Vec3
	if visit == nil {
		cloud = make([]Gaussian, h.count)
		coeff = make([]mgl32.Vec3, h.count*(1+span))
	}
	var bounds [18]float32
	word := binary.LittleEndian.Uint32
	for i := range h.count {
		if i%gaussianChunk == 0 {
			bounds[15], bounds[16], bounds[17] = 1, 1, 1
			for k := range h.bounds {
				x := math.Float32frombits(word(body[k*4:]))
				if !finite(x) || k%6 >= 3 && x < bounds[k-3] {
					return nil, fmt.Errorf("render: invalid packed Gaussian bounds")
				}
				bounds[k] = x
			}
			body = body[size:]
		}
		lerp := func(k int, u float32) float32 { return (1-u)*bounds[k] + u*bounds[k+3] }
		var g Gaussian
		pos, scl, col := word(data), word(data[8:]), word(data[12:])
		q, err := unpackRotation(word(data[4:]))
		if err != nil {
			return nil, err
		}
		g.Rotation = q
		g.Color = mgl32.Vec4{1, 1, 1, float32(col&255) / 255}
		if visit == nil {
			g.SH = coeff[: 1+span : 1+span]
			coeff = coeff[1+span:]
		}
		for k, shift := range []int{21, 11, 0} {
			mask := uint32(2047)
			if k == 1 {
				mask = 1023
			}
			g.Position[k] = lerp(k, float32(pos>>shift&mask)/float32(mask))
			logScale := lerp(6+k, float32(scl>>shift&mask)/float32(mask))
			g.Scale[k] = float32(math.Exp(float64(logScale)))
			dc := lerp(12+k, float32(col>>(24-8*k)&255)/255)
			if visit != nil {
				if !finite((dc - .5) / gaussianDC) {
					return nil, fmt.Errorf("render: non-finite packed colour")
				}
				continue
			}
			g.SH[0][k] = (dc - .5) / gaussianDC
			for j := range span {
				g.SH[j+1][k] = float32(sh[k*span+j])*(8.0/255) - 4
			}
		}
		b, err := g.billboard()
		if err != nil {
			return nil, err
		}
		if visit != nil {
			visit(i, b)
		} else {
			if err := validateSH(g.SH); err != nil {
				return nil, err
			}
			cloud[i] = g
		}
		data = data[16:]
		sh = sh[h.shBytes:]
	}
	return cloud, nil
}

func quantizeUnit(x float32, mask uint32) uint32 {
	return uint32(min(1, max(0, x))*float32(mask) + .5)
}

func packRotation(q mgl32.Quat) uint32 {
	if q == (mgl32.Quat{}) {
		q = mgl32.QuatIdent()
	}
	q = q.Normalize()
	v := mgl32.Vec4{q.W, q.V[0], q.V[1], q.V[2]}
	omit := 0
	for i, x := range v {
		if mgl32.Abs(x) > mgl32.Abs(v[omit]) {
			omit = i
		}
	}
	if v[omit] < 0 {
		v = v.Mul(-1)
	}
	word := uint32(omit)
	for i, x := range v {
		if i != omit {
			word = word<<10 | quantizeUnit(x/math.Sqrt2+.5, 1023)
		}
	}
	return word
}

// EncodeCompressedPLY packs consecutive sets of 256 splats. Keeping
// spatial neighbours together improves precision. SH clouds need a
// common degree and white tint. Their higher bands cover [-4,4].
func EncodeCompressedPLY(cloud []Gaussian) ([]byte, error) {
	if len(cloud) == 0 {
		return nil, fmt.Errorf("render: empty compressed Gaussian cloud")
	}
	n := len(cloud)
	chunks := 1 + (n-1)/gaussianChunk
	degreeSize := len(cloud[0].SH)
	if degreeSize != 0 && !completeSH(degreeSize) {
		return nil, fmt.Errorf("render: unsupported SH degree")
	}
	span := max(0, degreeSize-1)
	var header bytes.Buffer
	fmt.Fprintf(&header, "ply\nformat binary_little_endian 1.0\nelement chunk %d\n", chunks)
	for _, name := range packedBounds {
		fmt.Fprintf(&header, "property float %s\n", name)
	}
	fmt.Fprintf(&header, "element vertex %d\n", n)
	for _, name := range packedVertex {
		fmt.Fprintf(&header, "property uint %s\n", name)
	}
	if span > 0 {
		fmt.Fprintf(&header, "element sh %d\n", n)
		for j := range 3 * span {
			fmt.Fprintf(&header, "property uchar f_rest_%d\n", j)
		}
	}
	header.WriteString("end_header\n")
	size := uint64(header.Len()) + uint64(chunks)*72 + uint64(n)*uint64(16+3*span)
	if size > math.MaxInt {
		return nil, fmt.Errorf("render: compressed PLY too large")
	}
	out := make([]byte, int(size))
	bounds := out[copy(out, header.Bytes()):]
	verts := bounds[chunks*72:]
	sh := verts[n*16:]
	put := binary.LittleEndian.PutUint32
	for start := 0; start < n; start += gaussianChunk {
		part := cloud[start:min(n, start+gaussianChunk)]
		var values [gaussianChunk][9]float32
		var limits [18]float32
		for j, g := range part {
			if g.Material != nil {
				return nil, fmt.Errorf("render: standard compressed PLY cannot store Gaussian surface %d", start+j)
			}
			if _, err := g.billboard(); err != nil {
				return nil, fmt.Errorf("render: splat %d: %w", start+j, err)
			}
			if len(g.SH) != degreeSize || degreeSize > 0 && (g.Color.Vec3() != (mgl32.Vec3{1, 1, 1}) || validateSH(g.SH) != nil) {
				return nil, fmt.Errorf("render: splat %d has incompatible harmonics or tint", start+j)
			}
			for k := range 3 {
				values[j][k] = g.Position[k]
				values[j][3+k] = float32(math.Log(float64(g.Scale[k])))
				if degreeSize > 0 {
					values[j][6+k] = .5 + g.SH[0][k]*gaussianDC
				} else {
					c := g.Color[k]
					values[j][6+k] = 12.92 * c
					if c > .0031308 {
						values[j][6+k] = float32(1.055*math.Pow(float64(c), 1/2.4) - .055)
					}
				}
				for l := range span {
					x := g.SH[l+1][k]
					if x < -4 || x > 4 {
						return nil, fmt.Errorf("render: splat %d harmonic out of range", start+j)
					}
					sh[k*span+l] = byte(quantizeUnit((x+4)/8, 255))
				}
			}
			sh = sh[3*span:]
			for k, v := range values[j] {
				a := k/3*6 + k%3
				if j == 0 {
					limits[a], limits[a+3] = v, v
				}
				limits[a] = min(v, limits[a])
				limits[a+3] = max(v, limits[a+3])
			}
		}
		for k, x := range limits {
			put(bounds[k*4:], math.Float32bits(x))
		}
		bounds = bounds[72:]
		for j, g := range part {
			component := func(k int, mask uint32) uint32 {
				a := k/3*6 + k%3
				lo, hi := limits[a], limits[a+3]
				if lo == hi {
					return 0
				}
				return quantizeUnit(float32((float64(values[j][k])-float64(lo))/(float64(hi)-float64(lo))), mask)
			}
			triple := func(k int) uint32 { return component(k, 2047)<<21 | component(k+1, 1023)<<11 | component(k+2, 2047) }
			put(verts, triple(0))
			put(verts[4:], packRotation(g.Rotation))
			put(verts[8:], triple(3))
			put(verts[12:], component(6, 255)<<24|component(7, 255)<<16|component(8, 255)<<8|quantizeUnit(g.Color[3], 255))
			verts = verts[16:]
		}
	}
	return out, nil
}

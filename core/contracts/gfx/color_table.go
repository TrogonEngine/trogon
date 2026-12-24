package gfx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx/ibl"
)

// ColorTable is a colour look made in a grading program: curves, then a cube
// of colours, either of which may be missing.
//
// The renderer applies it last, to the display-referred picture: after
// exposure, the tone curve and the other grading, before the HUD. Input and
// output are Rec. 709 colours with the sRGB transfer curve, from 0 for black to
// 1 for white, which is what a grading program exports for "Rec. 709" or
// "sRGB" footage. A table for camera footage in a log curve does not fit. HDR
// displays use the same table for everything up to paper white, and its hue and
// saturation for what is brighter.
type ColorTable struct {
	Title string
	// Curve maps each channel by itself, in even steps from CurveMin to
	// CurveMax. It has none or at least 2 entries.
	Curve              []mgl32.Vec3
	CurveMin, CurveMax mgl32.Vec3
	// Cube has Size entries a side, red fastest and then green. Min is the
	// colour of the first and Max of the last.
	Size     int
	Cube     []mgl32.Vec3
	Min, Max mgl32.Vec3
}

// The sizes that a .cube file may have.
const (
	MaxColorCurve = 65536
	MaxColorCube  = 256
)

// ColorTableID identifies a colour table by its name. It holds no pointer, so
// a packet can carry it.
type ColorTableID uint64

// ColorTableOf returns the identifier of a name, or zero for an empty name.
func ColorTableOf(name string) ColorTableID { return ColorTableID(ParticleShaderOf(name)) }

// ColorTables is what a renderer with colour tables adds to [Renderer].
type ColorTables interface {
	// SetColorTable adds a table, replaces the one with that name or, for
	// nil, takes it away. The renderer keeps a copy. A look with a table
	// that it does not have shows none.
	SetColorTable(name string, t *ColorTable) error
}

var one = mgl32.Vec3{1, 1, 1}

// Validate checks t's sizes and values.
func (t *ColorTable) Validate() error {
	n := len(t.Curve)
	if n == 0 && t.Size == 0 || n == 1 || n > MaxColorCurve || t.Size == 1 || t.Size < 0 || t.Size > MaxColorCube || len(t.Cube) != t.Size*t.Size*t.Size {
		return fmt.Errorf("gfx: colour table with a curve of %d and a cube of side %d with %d entries", n, t.Size, len(t.Cube))
	}
	for i := range 3 {
		if n > 0 && !(t.CurveMax[i] > t.CurveMin[i] && t.CurveMax[i]-t.CurveMin[i] <= math.MaxFloat32) ||
			t.Size > 0 && !(t.Max[i] > t.Min[i] && t.Max[i]-t.Min[i] <= math.MaxFloat32) {
			return errors.New("gfx: colour table with an empty domain")
		}
	}
	for _, list := range [2][]mgl32.Vec3{t.Curve, t.Cube} {
		for _, c := range list {
			if !within(-65504, 65504, c[:]...) {
				return errors.New("gfx: colour table with a value out of range")
			}
		}
	}
	return nil
}

// ParseCube reads a .cube file: a 1D table, a 3D table, or both, where the 1D
// table comes first. It follows Adobe's Cube LUT Specification 1.0, and the
// input ranges that DaVinci Resolve writes.
func ParseCube(data []byte) (*ColorTable, error) {
	t := &ColorTable{CurveMax: one, Max: one}
	curve, rows := 0, 0
	fail := func(line int, format string, args ...any) error {
		return fmt.Errorf("gfx: .cube line %d: "+format, append([]any{line}, args...)...)
	}
	number := func(s string) (float32, error) {
		v, err := strconv.ParseFloat(s, 32)
		if err == nil && v-v != 0 {
			err = strconv.ErrRange
		}
		return float32(v), err
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	n := 0
	for raw := range bytes.Lines(data) {
		n++
		line := strings.TrimSpace(string(raw))
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Fields(line)
		if c := f[0][0]; c >= '0' && c <= '9' || c == '-' || c == '+' || c == '.' {
			if curve == 0 && t.Size == 0 {
				return nil, fail(n, "colours before LUT_1D_SIZE or LUT_3D_SIZE")
			}
			if rows == curve+t.Size*t.Size*t.Size {
				return nil, fail(n, "more colours than the size says")
			}
			if len(f) != 3 {
				return nil, fail(n, "%d numbers in place of 3", len(f))
			}
			var v mgl32.Vec3
			for i := range v {
				var err error
				if v[i], err = number(f[i]); err != nil {
					return nil, fail(n, "%q is not a number", f[i])
				}
			}
			if rows < curve {
				t.Curve = append(t.Curve, v)
			} else {
				t.Cube = append(t.Cube, v)
			}
			rows++
			continue
		}
		if f[0] == "TITLE" {
			t.Title = strings.Trim(strings.TrimSpace(line[len("TITLE"):]), `"`)
			continue
		}
		if rows > 0 {
			return nil, fail(n, "%s after the first colour", f[0])
		}
		want := 0
		switch f[0] {
		case "LUT_1D_SIZE", "LUT_3D_SIZE":
			want = 1
		case "LUT_1D_INPUT_RANGE", "LUT_3D_INPUT_RANGE":
			want = 2
		case "DOMAIN_MIN", "DOMAIN_MAX":
			want = 3
		default:
			return nil, fail(n, "unknown keyword %q", f[0])
		}
		if len(f)-1 != want {
			return nil, fail(n, "%s needs %d numbers", f[0], want)
		}
		if want == 1 {
			size, err := strconv.Atoi(f[1])
			limit := MaxColorCurve
			if f[0] == "LUT_3D_SIZE" {
				limit = MaxColorCube
			}
			if err != nil || size < 2 || size > limit {
				return nil, fail(n, "%s %s is not between 2 and %d", f[0], f[1], limit)
			}
			if f[0] == "LUT_3D_SIZE" {
				t.Size = size
			} else {
				curve = size
			}
			continue
		}
		var v mgl32.Vec3
		for i := range want {
			var err error
			if v[i], err = number(f[i+1]); err != nil {
				return nil, fail(n, "%q is not a number", f[i+1])
			}
		}
		switch f[0] {
		case "LUT_1D_INPUT_RANGE":
			t.CurveMin, t.CurveMax = one.Mul(v[0]), one.Mul(v[1])
		case "LUT_3D_INPUT_RANGE":
			t.Min, t.Max = one.Mul(v[0]), one.Mul(v[1])
		case "DOMAIN_MIN":
			t.CurveMin, t.Min = v, v
		case "DOMAIN_MAX":
			t.CurveMax, t.Max = v, v
		}
	}
	if want := curve + t.Size*t.Size*t.Size; rows != want || want == 0 {
		return nil, fmt.Errorf("gfx: .cube file has %d colours in place of %d", rows, want)
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return t, nil
}

// Look returns what the table makes of a colour. The cube is interpolated in
// the tetrahedron around it, which keeps greys free of colour casts, as the
// renderer does. Colours outside the domain are those at its edge.
func (t *ColorTable) Look(c mgl32.Vec3) mgl32.Vec3 {
	if n := len(t.Curve); n > 0 {
		for i := range c {
			at := min(max((c[i]-t.CurveMin[i])/(t.CurveMax[i]-t.CurveMin[i]), 0), 1) * float32(n-1)
			k := min(int(at), n-2)
			a, b := t.Curve[k][i], t.Curve[k+1][i]
			c[i] = a + (b-a)*(at-float32(k))
		}
	}
	if t.Size == 0 {
		return c
	}
	var cell [3]int
	var f mgl32.Vec3
	for i := range c {
		at := min(max((c[i]-t.Min[i])/(t.Max[i]-t.Min[i]), 0), 1) * float32(t.Size-1)
		cell[i] = min(int(at), t.Size-2)
		f[i] = at - float32(cell[i])
	}
	step := [3]int{1, t.Size, t.Size * t.Size}
	base := cell[0] + cell[1]*step[1] + cell[2]*step[2]
	// Walk from the darkest corner to the brightest, along the axis with
	// the largest fraction first.
	order := [3]int{0, 1, 2}
	if f[order[0]] < f[order[1]] {
		order[0], order[1] = order[1], order[0]
	}
	if f[order[1]] < f[order[2]] {
		order[1], order[2] = order[2], order[1]
	}
	if f[order[0]] < f[order[1]] {
		order[0], order[1] = order[1], order[0]
	}
	out := t.Cube[base].Mul(1 - f[order[0]])
	for i, axis := range order {
		base += step[axis]
		w := f[axis]
		if i < 2 {
			w -= f[order[i+1]]
		}
		out = out.Add(t.Cube[base].Mul(w))
	}
	return out
}

// Resize returns the table with a cube of another size. A smaller one loses
// detail.
func (t *ColorTable) Resize(size int) *ColorTable {
	out := *t
	out.Size, out.Cube = size, make([]mgl32.Vec3, 0, size*size*size)
	cube := ColorTable{Size: t.Size, Cube: t.Cube, Min: t.Min, Max: t.Max}
	at := func(i, axis int) float32 {
		return t.Min[axis] + (t.Max[axis]-t.Min[axis])*float32(i)/float32(size-1)
	}
	for b := range size {
		for g := range size {
			for r := range size {
				out.Cube = append(out.Cube, cube.Look(mgl32.Vec3{at(r, 0), at(g, 1), at(b, 2)}))
			}
		}
	}
	return &out
}

const colorTableMagic = "TROGCLUT"

// EncodeColorTable packs a table as the assets module bakes it, with the
// precision that the renderer keeps.
func EncodeColorTable(t *ColorTable) ([]byte, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	if len(t.Title) > 1<<16 {
		return nil, errors.New("gfx: colour table with a title too long")
	}
	le := binary.LittleEndian
	out := append([]byte(nil), colorTableMagic...)
	out = le.AppendUint32(out, uint32(len(t.Title)))
	out = le.AppendUint32(out, uint32(len(t.Curve)))
	out = le.AppendUint32(out, uint32(t.Size))
	for _, v := range [4]mgl32.Vec3{t.CurveMin, t.CurveMax, t.Min, t.Max} {
		for _, x := range v {
			out = le.AppendUint32(out, math.Float32bits(x))
		}
	}
	out = append(out, t.Title...)
	for _, list := range [2][]mgl32.Vec3{t.Curve, t.Cube} {
		for _, c := range list {
			for _, x := range c {
				out = le.AppendUint16(out, ibl.F16(x))
			}
		}
	}
	return out, nil
}

// OpenColorTable reads what EncodeColorTable wrote.
func OpenColorTable(data []byte) (*ColorTable, error) {
	const head = len(colorTableMagic) + 12 + 48
	bad := errors.New("gfx: damaged colour table")
	if len(data) < head || string(data[:8]) != colorTableMagic {
		return nil, bad
	}
	le := binary.LittleEndian
	title, curve, size := uint64(le.Uint32(data[8:])), uint64(le.Uint32(data[12:])), uint64(le.Uint32(data[16:]))
	if title > 1<<16 || curve > MaxColorCurve || size > MaxColorCube || uint64(len(data)) != uint64(head)+title+6*(curve+size*size*size) {
		return nil, bad
	}
	t := &ColorTable{Size: int(size)}
	for i, v := range [4]*mgl32.Vec3{&t.CurveMin, &t.CurveMax, &t.Min, &t.Max} {
		for j := range v {
			v[j] = math.Float32frombits(le.Uint32(data[20+12*i+4*j:]))
		}
	}
	data = data[head:]
	t.Title = string(data[:title])
	data = data[title:]
	read := func(n uint64) []mgl32.Vec3 {
		if n == 0 {
			return nil
		}
		list := make([]mgl32.Vec3, n)
		for i := range list {
			for j := range list[i] {
				list[i][j] = halfFloat(le.Uint16(data[6*i+2*j:]))
			}
		}
		data = data[6*n:]
		return list
	}
	t.Curve = read(curve)
	t.Cube = read(size * size * size)
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return t, nil
}

func halfFloat(h uint16) float32 {
	sign, exp, frac := uint32(h>>15)<<31, uint32(h>>10&31), uint32(h&1023)
	switch exp {
	case 0:
		v := float32(frac) / (1 << 24)
		if sign != 0 {
			v = -v
		}
		return v
	case 31:
		return math.Float32frombits(sign | 0xff<<23 | frac<<13)
	}
	return math.Float32frombits(sign | (exp+112)<<23 | frac<<13)
}

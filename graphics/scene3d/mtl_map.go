package scene3d

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path"
	"strconv"
	"strings"

	"github.com/qmuntal/gltf"
)

type mtlMap struct {
	textureSource
	file       string
	multiplier float32
	remap      Vec2
}

func mtlFile(parts []string) (string, error) {
	s := strings.Join(parts, " ")
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[0] == s[len(s)-1] {
		s = s[1 : len(s)-1]
	}
	if s == "" || path.IsAbs(s) {
		return "", errors.New("expected a relative MTL texture or library path")
	}
	return s, nil
}

// MTL vector options have one to three components. The optional third
// component applies to volume maps. Preserve negative numeric arguments
// and stop before the next option or a multi-word filename.
func parseMTLMap(args []string) (mtlMap, error) {
	t := mtlMap{textureSource: textureSource{channel: mapLuminance, transform: TextureTransform{Scale: Vec2{1, 1}}}, multiplier: 1, remap: Vec2{0, 1}}
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		op := args[0]
		args = args[1:]
		if len(args) == 0 {
			return t, fmt.Errorf("missing argument for %.64s", op)
		}
		switch op {
		case "-s", "-o":
			var xyz Vec3
			if op == "-s" {
				xyz = Vec3{1, 1, 1}
			}
			n := 0
			for n < 3 && len(args) > 0 {
				v, err := strconv.ParseFloat(args[0], 32)
				if err != nil && !errors.Is(err, strconv.ErrRange) {
					break
				}
				if err != nil || !finite(float32(v)) {
					return t, errors.New("invalid MTL texture transform")
				}
				xyz[n] = float32(v)
				args = args[1:]
				n++
			}
			if n == 0 {
				return t, fmt.Errorf("missing coordinate for %s", op)
			}
			if op == "-s" {
				t.transform.Scale = xyz.Vec2()
			} else {
				t.transform.Offset = xyz.Vec2()
			}
		case "-clamp":
			switch strings.ToLower(args[0]) {
			case "on":
				t.sampler.S, t.sampler.T = gltf.WrapClampToEdge, gltf.WrapClampToEdge
			case "off":
				t.sampler = Sampler{}
			default:
				return t, errors.New("expected -clamp on or off")
			}
			args = args[1:]
		case "-bm":
			var v [1]float32
			if err := readNumbers(v[:], args); err != nil {
				return t, err
			}
			t.multiplier = v[0]
			args = args[1:]
		case "-mm":
			if err := readNumbers(t.remap[:], args); err != nil {
				return t, err
			}
			args = args[2:]
		case "-imfchan":
			switch strings.ToLower(args[0]) {
			case "r":
				t.channel = 0
			case "g":
				t.channel = 1
			case "b":
				t.channel = 2
			case "m", "a":
				t.channel = 3
			case "l":
				t.channel = mapLuminance
			default:
				return t, errors.New("unsupported MTL image channel")
			}
			args = args[1:]
		default:
			return t, fmt.Errorf("unsupported MTL texture option %.64q", op)
		}
	}
	t.transform = flipTextureTransform(t.transform)
	if !finite(t.transform.Offset[1]) {
		return t, errors.New("invalid MTL texture offset")
	}
	var err error
	t.file, err = mtlFile(args)
	return t, err
}

func (d *objReader) readMTLMap(ctx context.Context, library string, args []string) (mtlMap, error) {
	t, err := parseMTLMap(args)
	if err != nil {
		return t, err
	}
	file := path.Join(path.Dir(library), t.file)
	im := d.textures[file]
	if im == nil {
		b, err := d.resources.read(ctx, file, true)
		if err != nil {
			return t, err
		}
		im, err = decodeImageBudget(ctx, b, "", 16_777_216-d.pixels)
		if err != nil {
			return t, fmt.Errorf("MTL image %.128q: %w", file, err)
		}
		d.textures[file] = im
		d.pixels += im.Rect.Dx() * im.Rect.Dy()
	}
	t.img = im
	if t.remap != (Vec2{0, 1}) {
		// Never edit cached pixels shared with another map or material.
		out, err := d.derived(im)
		if err != nil {
			return t, err
		}
		var table [256]byte
		for i := range table {
			value := 255*float64(t.remap[0]) + float64(t.remap[1])*float64(i)
			table[i] = byte(min(255, max(0, value+.5)))
		}
		for y := range im.Rect.Dy() {
			if err := ctx.Err(); err != nil {
				return t, err
			}
			for x := range im.Rect.Dx() {
				i := y*im.Stride + 4*x
				for c := range 3 {
					out.Pix[i+c] = table[im.Pix[i+c]]
				}
				out.Pix[i+3] = im.Pix[i+3]
				if t.channel == 3 {
					out.Pix[i+3] = table[im.Pix[i+3]]
				}
			}
		}
		t.img = out
	}
	return t, nil
}

func (d *objReader) derived(src *image.NRGBA) (*image.NRGBA, error) {
	count := src.Rect.Dx() * src.Rect.Dy()
	if count > 16_777_216-d.pixels {
		return nil, errors.New("OBJ texture budget exceeded")
	}
	d.pixels += count
	return image.NewNRGBA(src.Rect), nil
}

// A height map becomes tangent-space normals using central differences
// and the same edge behavior as the texture sampler. Strength remains
// editable as NormalScale, including a negative or zero multiplier.
func (d *objReader) bumpNormals(ctx context.Context, t textureSource) (*image.NRGBA, error) {
	out, err := d.derived(t.img)
	if err != nil {
		return nil, err
	}
	w, h := out.Rect.Dx(), out.Rect.Dy()
	address := func(i, n int, mode gltf.WrappingMode) int {
		if mode == gltf.WrapClampToEdge {
			return min(n-1, max(0, i))
		}
		return (i + n) % n
	}
	height := func(x, y int) float32 {
		x = address(x, w, t.sampler.S)
		y = address(y, h, t.sampler.T)
		return float32(mapChannel(t.img, x, y, t.channel)) / 255
	}
	for y := range h {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for x := range w {
			n := Vec3{.5 * (height(x-1, y) - height(x+1, y)), .5 * (height(x, y-1) - height(x, y+1)), 1}.Normalize()
			i := y*out.Stride + x*4
			for c, v := range n {
				out.Pix[i+c] = byte(128 + v*127.5)
			}
			out.Pix[i+3] = 255
		}
	}
	return out, nil
}

package studio

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

type meshTexture struct {
	img     *image.NRGBA
	coords  [][2]float32 // continuous texel coordinates, origin at the top left
	sampler gltf.Sampler
	factor  [4]float32
	cutoff  float32
}

// meshUVTransform is the KHR_texture_transform of a texture binding. A part
// has one set of texture coordinates here, so the transform is applied to
// them, as the import in assets/bake does.
type meshUVTransform struct {
	Offset   [2]float64 `json:"offset"`
	Rotation float64    `json:"rotation"`
	Scale    [2]float64 `json:"scale"`
	TexCoord *int       `json:"texCoord"`
}

// readUVTransform returns the transform of a binding and the coordinate set
// it uses, which the extension may override. An unreadable one is ignored.
func readUVTransform(ext gltf.Extensions, coords int) (meshUVTransform, int) {
	t := meshUVTransform{Scale: [2]float64{1, 1}}
	if raw, ok := ext["KHR_texture_transform"].(json.RawMessage); !ok || json.Unmarshal(raw, &t) != nil {
		return meshUVTransform{Scale: [2]float64{1, 1}}, coords
	}
	if t.TexCoord != nil && *t.TexCoord >= 0 {
		coords = *t.TexCoord
	}
	return t, coords
}

// apply scales, turns and then moves the coordinates. V points down, so a
// positive rotation turns them counter-clockwise as one sees the image.
func (t meshUVTransform) apply(coords [][2]float32) {
	s, c := math.Sincos(t.Rotation)
	for i, uv := range coords {
		u, v := float64(uv[0])*t.Scale[0], float64(uv[1])*t.Scale[1]
		coords[i] = [2]float32{float32(c*u + s*v + t.Offset[0]), float32(c*v - s*u + t.Offset[1])}
	}
}

func (b *meshBudget) material(d *gltf.Document, pr *gltf.Primitive, m *gltf.Material, p *meshPart) error {
	_, p.unlit = m.Extensions["KHR_materials_unlit"]
	p.blend, p.alpha = m.AlphaMode == gltf.AlphaBlend, 1
	var cutoff float32
	if m.AlphaMode == gltf.AlphaMask {
		cutoff = float32(m.AlphaCutoffOrDefault())
	}
	p.look.name, p.look.cutoff = m.Name, cutoff
	for i, v := range m.EmissiveFactor {
		p.look.emissive[i] = float32(v)
	}
	mat := m.PBRMetallicRoughness
	if mat == nil {
		if p.unlit {
			p.color = 0xffffff
			p.look.color = [4]float32{1, 1, 1, 1}
		}
		p.hidden = cutoff > 1
		return nil
	}
	f := mat.BaseColorFactorOrDefault()
	for i, v := range f {
		p.look.color[i] = float32(max(0, min(1, v)))
	}
	p.look.metallic, p.look.roughness = float32(mat.MetallicFactorOrDefault()), float32(mat.RoughnessFactorOrDefault())
	rgb := func(x float64) uint32 {
		x = max(0, min(1, x))
		if p.unlit {
			return meshSRGB[int(x*4096+.5)]
		}
		return uint32(255*math.Sqrt(x) + .5)
	}
	p.color = rgb(f[0])<<16 | rgb(f[1])<<8 | rgb(f[2])
	p.alpha = float32(max(0, min(1, f[3])))
	p.hidden = p.alpha < cutoff || (p.blend && p.alpha == 0)
	info := mat.BaseColorTexture
	if info == nil || p.hidden {
		return nil
	}
	if info.Index < 0 || info.Index >= len(d.Textures) || d.Textures[info.Index] == nil {
		return errors.New("invalid base color texture")
	}
	tex := d.Textures[info.Index]
	if tex.Source == nil || *tex.Source < 0 || *tex.Source >= len(d.Images) || d.Images[*tex.Source] == nil {
		return errors.New("missing texture image")
	}
	t := &meshTexture{cutoff: cutoff}
	for i, x := range f {
		t.factor[i] = float32(max(0, min(1, x)))
	}
	if tex.Sampler != nil {
		i := *tex.Sampler
		if i < 0 || i >= len(d.Samplers) || d.Samplers[i] == nil {
			return errors.New("invalid texture sampler")
		}
		t.sampler = *d.Samplers[i]
	}
	transform, set := readUVTransform(info.Extensions, info.TexCoord)
	i, ok := pr.Attributes[fmt.Sprintf("TEXCOORD_%d", set)]
	a, err := meshAccessor(d, i, len(p.base))
	if !ok || set < 0 || err != nil || a.Count != len(p.base) {
		return errors.New("invalid texture coordinate set")
	}
	if t.coords, err = modeler.ReadTextureCoord(d, a, nil); err != nil {
		return err
	}
	if t.img, err = b.textureImage(d, d.Images[*tex.Source]); err != nil {
		return err
	}
	transform.apply(t.coords)
	for i, uv := range t.coords {
		for _, v := range uv {
			if !(v >= -1e5 && v <= 1e5) {
				return errors.New("invalid texture coordinate")
			}
		}
		t.coords[i] = [2]float32{uv[0] * float32(t.img.Rect.Dx()), uv[1] * float32(t.img.Rect.Dy())}
	}
	p.texture = t
	return nil
}

// maps reads the textures besides the base colour. They are detail: one that
// cannot be read, or that uses another coordinate set, is left out. The first
// texture on the set decides its transform, as in the import.
func (b *meshBudget) maps(d *gltf.Document, pr *gltf.Primitive, m *gltf.Material, p *meshPart) {
	set := 0
	if pbr := m.PBRMetallicRoughness; pbr != nil && pbr.BaseColorTexture != nil && p.texture != nil {
		_, set = readUVTransform(pbr.BaseColorTexture.Extensions, pbr.BaseColorTexture.TexCoord)
	}
	var transform *meshUVTransform
	read := func(index, coords int, ext gltf.Extensions) *image.NRGBA {
		t, coords := readUVTransform(ext, coords)
		if coords != set {
			return nil
		}
		if transform == nil {
			transform = &t
		}
		if index < 0 || index >= len(d.Textures) || d.Textures[index] == nil {
			return nil
		}
		src := d.Textures[index].Source
		if src == nil || *src < 0 || *src >= len(d.Images) || d.Images[*src] == nil {
			return nil
		}
		img, err := b.textureImage(d, d.Images[*src])
		if err != nil {
			return nil
		}
		return img
	}
	l := &p.look
	if pbr := m.PBRMetallicRoughness; pbr != nil && pbr.MetallicRoughnessTexture != nil {
		t := pbr.MetallicRoughnessTexture
		l.metalRough = read(t.Index, t.TexCoord, t.Extensions)
	}
	if t := m.NormalTexture; t != nil && t.Index != nil {
		l.normal, l.normalScale = read(*t.Index, t.TexCoord, t.Extensions), float32(t.ScaleOrDefault())
	}
	if t := m.OcclusionTexture; t != nil && t.Index != nil {
		l.occlusion = read(*t.Index, t.TexCoord, t.Extensions)
	}
	if t := m.EmissiveTexture; t != nil {
		if l.glow = read(t.Index, t.TexCoord, t.Extensions); l.glow == nil {
			l.emissive = [3]float32{}
		}
	}
	if p.texture != nil || l.normal == nil && l.occlusion == nil && l.glow == nil && l.metalRough == nil {
		return
	}
	if id, ok := pr.Attributes[gltf.TEXCOORD_0]; ok {
		if a, err := meshAccessor(d, id, len(p.base)); err == nil && a.Count == len(p.base) {
			l.uv, _ = modeler.ReadTextureCoord(d, a, nil)
			transform.apply(l.uv)
		}
	}
}

// Never resolve an external URI. Charge compressed bytes and decoded pixels
// once per image across all selected parts, before the full decoder runs.
func (b *meshBudget) textureImage(d *gltf.Document, im *gltf.Image) (*image.NRGBA, error) {
	if img := b.images[im]; img != nil {
		return img, nil
	}
	if err := meshLimit("images", len(b.images)+1, maxMeshImages); err != nil {
		return nil, err
	}
	mime := im.MimeType
	var data []byte
	var err error
	if im.BufferView != nil {
		i := *im.BufferView
		if im.URI != "" || i < 0 || i >= len(d.BufferViews) || d.BufferViews[i] == nil {
			return nil, errors.New("invalid image buffer view")
		}
		data, err = modeler.ReadBufferView(d, d.BufferViews[i])
	} else {
		header, enc, ok := strings.Cut(im.URI, ",")
		if !ok || (header != "data:image/png;base64" && header != "data:image/jpeg;base64") {
			return nil, errors.New("expected embedded PNG or JPEG")
		}
		if len(enc) > base64.StdEncoding.EncodedLen(maxImageBytes) {
			n := base64.StdEncoding.DecodedLen(len(enc))
			if strings.HasSuffix(enc, "==") {
				n -= 2
			} else if strings.HasSuffix(enc, "=") {
				n--
			}
			if err := meshLimit("image bytes", n, maxImageBytes); err != nil {
				return nil, err
			}
			return nil, errors.New("invalid encoded image size")
		}
		mime = strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
		data, err = base64.StdEncoding.DecodeString(enc)
	}
	if err != nil {
		return nil, err
	}
	if err := meshLimit("image bytes", len(data), maxImageBytes); err != nil {
		return nil, err
	}
	if err := meshLimit("total image bytes", b.compressed+len(data), maxTextureBytes); err != nil {
		return nil, err
	}
	config, decode := png.DecodeConfig, png.Decode
	switch mime {
	case "image/png":
	case "image/jpeg":
		config, decode = jpeg.DecodeConfig, jpeg.Decode
	default:
		return nil, errors.New("unsupported preview image type")
	}
	cfg, err := config(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := cfg.Width, cfg.Height
	if w <= 0 || h <= 0 {
		return nil, errors.New("invalid image size")
	}
	if err := meshLimit("image side", max(w, h), maxTextureSide); err != nil {
		return nil, err
	}
	if err := meshLimit("texture pixels", b.pixels+w*h, maxTexturePixels); err != nil {
		return nil, err
	}
	src, err := decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	img, ok := src.(*image.NRGBA)
	if !ok {
		img = image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Rect, src, src.Bounds().Min, draw.Src)
	}
	if b.images == nil {
		b.images = make(map[*gltf.Image]*image.NRGBA)
	}
	b.images[im] = img
	b.pixels += w * h
	b.compressed += len(data)
	return img, nil
}

// Orthographic projection makes the UV gradients constant per triangle.
type meshUV struct {
	origin, ds, dt [2]float32
	nearest        bool
}

func (t *meshTexture) project(idx []uint32, u, v vec, inv float32) meshUV {
	uv := meshUV{origin: t.coords[idx[0]], nearest: t.sampler.MagFilter == gltf.MagNearest}
	var dx2, dy2 float32
	for k, x := range uv.origin {
		ds, dt := t.coords[idx[1]][k]-x, t.coords[idx[2]][k]-x
		uv.ds[k], uv.dt[k] = ds, dt
		dx, dy := (ds*v[1]-dt*u[1])*inv, (dt*u[0]-ds*v[0])*inv
		dx2 += dx * dx
		dy2 += dy * dy
	}
	if max(dx2, dy2) > 1 {
		f := t.sampler.MinFilter
		uv.nearest = f == gltf.MinNearest || f == gltf.MinNearestMipMapLinear || f == gltf.MinNearestMipMapNearest
	}
	return uv
}

func meshWrap(i, n int, mode gltf.WrappingMode) int {
	if i >= 0 && i < n {
		return i
	}
	switch mode {
	case gltf.WrapClampToEdge:
		return max(0, min(i, n-1))
	case gltf.WrapMirroredRepeat:
		i %= 2 * n
		if i < 0 {
			i += 2 * n
		}
		return min(i, 2*n-1-i)
	default:
		i %= n
		if i < 0 {
			i += n
		}
		return i
	}
}

// Filter and multiply base colors in linear space. Alpha is always linear.
var meshLinear, meshSRGB = func() ([256]float32, [4097]uint32) {
	var linear [256]float32
	var srgb [4097]uint32
	for i := range linear {
		x := float64(i) / 255
		y := x / 12.92
		if x > .04045 {
			y = math.Pow((x+.055)/1.055, 2.4)
		}
		linear[i] = float32(y)
	}
	for i := range srgb {
		x := float64(i) / 4096
		y := x * 12.92
		if x > .0031308 {
			y = 1.055*math.Pow(x, 1/2.4) - .055
		}
		srgb[i] = uint32(y*255 + .5)
	}
	return linear, srgb
}()

func (t *meshTexture) texel(x, y int) [4]float32 {
	x = meshWrap(x, t.img.Rect.Dx(), t.sampler.WrapS)
	y = meshWrap(y, t.img.Rect.Dy(), t.sampler.WrapT)
	c := t.img.NRGBAAt(x, y)
	return [4]float32{meshLinear[c.R], meshLinear[c.G], meshLinear[c.B], float32(c.A) / 255}
}

func (t *meshTexture) sample(uv meshUV, s, r float32) (uint32, float32, bool) {
	x := uv.origin[0] + uv.ds[0]*s + uv.dt[0]*r
	y := uv.origin[1] + uv.ds[1]*s + uv.dt[1]*r
	var sample [4]float32
	if uv.nearest {
		sample = t.texel(int(math.Floor(float64(x))), int(math.Floor(float64(y))))
	} else {
		x, y = x-.5, y-.5
		i, j := int(math.Floor(float64(x))), int(math.Floor(float64(y)))
		fx, fy := x-float32(i), y-float32(j)
		a, b, c, d := t.texel(i, j), t.texel(i+1, j), t.texel(i, j+1), t.texel(i+1, j+1)
		for k := range sample {
			top := a[k] + fx*(b[k]-a[k])
			bottom := c[k] + fx*(d[k]-c[k])
			sample[k] = top + fy*(bottom-top)
		}
	}
	alpha := sample[3] * t.factor[3]
	if alpha < t.cutoff {
		return 0, 0, false
	}
	channel := func(k int) uint32 { return meshSRGB[int(sample[k]*t.factor[k]*4096+.5)] }
	return channel(0)<<16 | channel(1)<<8 | channel(2), alpha, true
}

// Materialx draws the materials of MaterialX documents on balls.
package main

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

//go:embed studio.mtlx
var studio []byte

func main() {
	out := flag.String("out", "materialx.png", "the picture to write")
	width, height := flag.Uint("width", 1600, "width of the picture"), flag.Uint("height", 720, "height of the picture")
	relief := flag.Float64("relief", .05, "how much of a document's displacement to use")
	columns := flag.Int("columns", 6, "balls in a row")
	flag.Parse()
	if err := run(*out, uint32(*width), uint32(*height), *relief, max(1, *columns), flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// read imports a document. Its images lie in its folder or below.
func read(file string, src []byte, relief float64) (*bake.ImportContext, error) {
	dir := filepath.Dir(file)
	settings, err := json.Marshal(map[string]any{"displacement_scale": relief})
	if err != nil {
		return nil, err
	}
	id := assets.DeriveGUID(assets.MustParseGUID("4c949a24-9da1-5350-8bc0-ad4fcf84e211"), assets.KindMaterial, file)
	in := bake.NewImportContext(filepath.Base(file), id, src, settings, assets.Limits{}, func(p string) ([]byte, error) {
		return os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
	})
	if err := (bake.MaterialXImporter{}).Import(context.Background(), in); err != nil {
		return nil, err
	}
	for _, w := range in.Warnings() {
		fmt.Printf("%s: %s\n", filepath.Base(file), w)
	}
	return in, nil
}

// upload gives the renderer the materials of an import and their textures.
func upload(r *render.Renderer, in *bake.ImportContext) ([]gfx.MaterialID, error) {
	textures, flat := map[assets.GUID]gfx.TextureID{}, map[assets.GUID]bool{}
	var out []gfx.MaterialID
	for _, o := range in.Outputs() {
		switch o.Kind {
		case assets.KindTexture: // always before the material that uses it
			_, t, err := assets.DecodeTexture(o.Data, in.Limits)
			if err != nil {
				return nil, err
			}
			flat[o.GUID] = t.Flags&assets.TexNormalXY != 0
			data := t.TextureData()
			if textures[o.GUID], err = r.UploadTexture(&data); err != nil {
				return nil, err
			}
		case assets.KindMaterial:
			_, m, err := assets.DecodeMaterial(o.Data, in.Limits)
			if err != nil {
				return nil, err
			}
			desc := m.MaterialDesc(func(g assets.GUID) gfx.TextureID { return textures[g] })
			desc.NormalXY = flat[m.Textures[assets.SlotNormal].Texture]
			id, err := r.CreateMaterial(&desc)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m.Name, err)
			}
			out = append(out, id)
		}
	}
	return out, nil
}

func run(out string, w, h uint32, relief float64, columns int, files []string) (err error) {
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.Backend(cmp.Or(os.Getenv("GOD3_GFX_BACKEND"), "vulkan"))})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dev.Close()) }()
	r, err := render.New(dev, render.Config{ShadowSize: 2048, ProbeSize: 128, AntiAliasing: render.AATemporal})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	if err := r.PrewarmBuiltins(); err != nil {
		return err
	}

	var balls []gfx.MaterialID
	add := func(name string, src []byte) error {
		in, err := read(name, src, relief)
		if err != nil {
			return err
		}
		m, err := upload(r, in)
		balls = append(balls, m...)
		return err
	}
	if len(files) == 0 {
		if err := add("studio.mtlx", studio); err != nil {
			return err
		}
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if err := add(f, src); err != nil {
			return err
		}
	}
	// Twice the size, averaged below: patterns have finer edges than pixels.
	p, err := scene(r, balls, columns, 2*w, 2*h)
	if err != nil {
		return err
	}
	img, err := draw(r, p, 2*w, 2*h)
	if err != nil {
		return err
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(f, half(img)), f.Close())
}

// half averages every four pixels.
func half(img *image.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, img.Rect.Dx()/2, img.Rect.Dy()/2))
	for i := range out.Pix {
		x, y, c := i%out.Stride/4, i/out.Stride, i%4
		at := func(dx, dy int) int { return int(img.Pix[(2*y+dy)*img.Stride+4*(2*x+dx)+c]) }
		out.Pix[i] = byte((at(0, 0) + at(1, 0) + at(0, 1) + at(1, 1) + 2) / 4)
	}
	return out
}

// globe is a ball of one metre with 4 by 2 repeats of a texture.
func globe() *gfx.MeshData {
	const rings, parts = 48, 96
	m := &gfx.MeshData{Label: "globe", Format: gfx.MeshPosNormalUVTangent}
	for i := range rings + 1 {
		for j := range parts + 1 {
			a, b := math.Pi*float64(i)/rings, 2*math.Pi*float64(j%parts)/parts
			n := [3]float32{float32(math.Sin(a) * math.Sin(b)), float32(math.Cos(a)), float32(math.Sin(a) * math.Cos(b))}
			if i == 0 || i == rings {
				n = [3]float32{0, float32(1 - 2*i/rings), 0}
			}
			m.Vertices = append(m.Vertices, n[0]/2, n[1]/2, n[2]/2, n[0], n[1], n[2],
				4*float32(j)/parts, 2*float32(i)/rings, float32(math.Cos(b)), 0, -float32(math.Sin(b)), 1)
		}
	}
	for i := range uint32(rings) {
		for j := range uint32(parts) {
			a := i*(parts+1) + j
			m.Indices = append(m.Indices, a, a+parts+1, a+parts+2, a, a+parts+2, a+1)
		}
	}
	return m
}

func scene(r *render.Renderer, balls []gfx.MaterialID, columns int, w, h uint32) (*gfx.FramePacket, error) {
	meshes, err := testscene.Upload(r)
	if err != nil {
		return nil, err
	}
	ball, err := r.CreateMesh(globe())
	if err != nil {
		return nil, err
	}
	floor, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "floor", Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.075, .075, .08, 1}, Roughness: .42}})
	if err != nil {
		return nil, err
	}
	p := &gfx.FramePacket{Elapsed: 1. / 60, Views: []gfx.View{{Width: w, Height: h}}}
	white := mgl32.Vec4{1, 1, 1, 1}
	p.Instances = append(p.Instances, gfx.Instance{Mesh: meshes.Cube, Material: floor, Color: white, Transform: mgl32.Translate3D(0, -.1, 0).Mul4(mgl32.Scale3D(40, .1, 40))})
	columns = min(columns, max(1, len(balls)))
	rows := (len(balls) + columns - 1) / columns
	const step = 1.18
	for i, m := range balls {
		row := i / columns
		n := min(columns, len(balls)-row*columns)
		x := (float32(i%columns) - float32(n-1)/2) * step
		// The rows behind stand on steps.
		y := float32(row) * .92
		p.Instances = append(p.Instances, gfx.Instance{Mesh: ball, Material: m, Color: white, Transform: mgl32.Translate3D(x, y+.5, -float32(row)*1.15)})
	}
	for row := 1; row < rows; row++ {
		y := float32(row) * .92
		p.Instances = append(p.Instances, gfx.Instance{Mesh: meshes.Cube, Material: floor, Color: white,
			Transform: mgl32.Translate3D(0, y/2, -float32(row)*1.15-.05).Mul4(mgl32.Scale3D(float32(columns)*step/2+.2, y/2, .56))})
	}
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-.55, -.75, -.5}, Color: mgl32.Vec3{1.9, 1.75, 1.5}, Ambient: .8, Shadows: true}
	p.Environment.Sky = weather.Sky{Zenith: mgl32.Vec3{.16, .24, .40}, Horizon: mgl32.Vec3{.52, .56, .62}, Ground: mgl32.Vec3{.10, .095, .09}}
	v := &p.Views[0]
	aspect := float32(w) / float32(h)
	const fov = .42
	side := float32(columns)*step/2 + .1
	far := max(side/aspect, float32(rows)*.62) / float32(math.Tan(fov/2))
	at := mgl32.Vec3{0, .46 + .46*float32(rows-1), 0}
	v.View = mgl32.LookAtV(at.Add(mgl32.Vec3{0, .16 * far, far}), at, mgl32.Vec3{0, 1, 0})
	v.Proj = gfx.PerspectiveReverseZ(fov, aspect, .05)
	return p, nil
}

// draw renders until no pipeline, probe or mesh is still on the way.
func draw(r *render.Renderer, p *gfx.FramePacket, w, h uint32) (*image.NRGBA, error) {
	start := time.Now()
	for n := 0; n < 32; {
		if err := r.Render(p); err != nil {
			return nil, err
		}
		p.Frame++
		if s := r.Settled(0); !s.Incomplete && s.PendingPipelines == 0 && s.PendingProbes == 0 {
			n++
		} else if time.Since(start) > time.Minute {
			return nil, errors.New("the picture is not ready after a minute")
		} else {
			time.Sleep(time.Millisecond)
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	return img, r.ReadView(0, img.Pix)
}

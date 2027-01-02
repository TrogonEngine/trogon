// Command prism compares RGB and spectral captures, or straight and
// focused glass shadows, with identical geometry, camera and random seeds.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

type vec = mgl32.Vec3

// A narrow white ring and vertical slits give the prism sharp edges to
// disperse. All highlights come from geometry in the path-traced scene.
func ring() *gfx.MeshData {
	m := &gfx.MeshData{Label: "light ring"}
	const segments = 192
	for i := uint32(0); i < segments; i++ {
		s, c := math.Sincos(2 * math.Pi * float64(i) / segments)
		for _, radius := range []float32{.973, 1} {
			m.Vertices = append(m.Vertices, radius*float32(c), radius*float32(s), 0, 0, 0, 1)
		}
		a, b := 2*i, 2*((i+1)%segments)
		m.Indices = append(m.Indices, a, a+1, b+1, a, b+1, b)
	}
	return m
}

// Backlight the glass with a smooth blue studio backdrop.
func backdrop(r *render.Renderer, p *gfx.FramePacket, compressed bool) error {
	const n = 128
	pixels := make([]byte, 4*n*n)
	for y := range n {
		for x := range n {
			u, v := float64(x)/n-.62, float64(y)/n-.25
			a := math.Exp(-22*u*u - 9*v*v)
			i := 4 * (y*n + x)
			pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] = byte(1+48*a), byte(3+100*a), byte(8+180*a), 255
		}
	}
	image := &gfx.TextureData{Width: n, Height: n, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{pixels}}
	var id gfx.TextureID
	var err error
	if compressed {
		payload, e := neuraltexture.Compress(image)
		if e != nil {
			return e
		}
		set, e := r.UploadNeuralMaterial("studio", render.NeuralMaterial{Emissive: payload})
		id, err = set.Emissive, e
	} else {
		id, err = r.UploadTexture(image)
	}
	if err != nil {
		return err
	}
	material, err := r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Emissive: vec{1, 1, 1}}, Textures: gfx.MaterialTextures{Emissive: id}})
	if err != nil {
		return err
	}
	mesh, err := r.CreateMesh(&gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: []float32{
		-8, -2, -5, 0, 0, 1, 0, 0, 1, 0, 0, 1, 8, -2, -5, 0, 0, 1, 1, 0, 1, 0, 0, 1,
		8, 8, -5, 0, 0, 1, 1, 1, 1, 0, 0, 1, -8, 8, -5, 0, 0, 1, 0, 1, 1, 0, 0, 1,
	}, Indices: []uint32{0, 1, 2, 0, 2, 3}})
	if err != nil {
		return err
	}
	p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Color: mgl32.Vec4{1, 1, 1, 1}, Material: material, Transform: mgl32.Ident4()})
	return nil
}

func scene(r *render.Renderer, w, h int, abbe float32, focus, demo bool) (*gfx.FramePacket, error) {
	p := &gfx.FramePacket{Environment: gfx.Environment{NoAO: true, NoBloom: true, NoContactShadows: true}}
	p.Views = []gfx.View{{Width: uint32(w), Height: uint32(h),
		View: mgl32.LookAtV(vec{-3.2, 4.2, 7.1}, vec{0, 1.1, .1}, vec{0, 1, 0}),
		Proj: gfx.PerspectiveReverseZ(.51, float32(w)/float32(h), .05)}}
	white := mgl32.Vec4{1, 1, 1, 1}
	glass := gfx.MaterialParams{BaseColor: white, GlassIOR: 1.55, Optics: gfx.MaterialOptics{SolidGlass: true, AbbeNumber: abbe}, Absorption: vec{.055, .018, .009}}
	light := func(c vec) gfx.MaterialParams {
		return gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Emissive: c}
	}
	bright := light(vec{3.6, 3.6, 3.6})
	floor := gfx.MaterialParams{BaseColor: mgl32.Vec4{.23, .27, .35, 1}, Metallic: 1, Roughness: .13}
	cube := shapes.CubeMesh()
	meshes := make(map[*gfx.MeshData]gfx.MeshID)
	materials := make(map[gfx.MaterialParams]gfx.MaterialID)
	add := func(shape *gfx.MeshData, params gfx.MaterialParams, pos, scale vec, angle float32) error {
		mesh, ok := meshes[shape]
		var err error
		if !ok {
			mesh, err = r.CreateMesh(shape)
			if err != nil {
				return err
			}
			meshes[shape] = mesh
		}
		mat, ok := materials[params]
		if !ok {
			desc := gfx.MaterialDesc{Params: params}
			if params.GlassIOR != 0 {
				desc.Alpha = gfx.AlphaBlend
			}
			mat, err = r.CreateMaterial(&desc)
			if err != nil {
				return err
			}
			materials[params] = mat
		}
		transform := mgl32.Translate3D(pos[0], pos[1], pos[2]).Mul4(mgl32.HomogRotate3DY(angle)).Mul4(mgl32.Scale3D(scale[0], scale[1], scale[2]))
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Material: mat, Color: white, Transform: transform})
		return nil
	}
	if focus {
		// The sun grazes the ball from the right. A dark floor and broad
		// studio lights make the bent beam and the glass boundary visible.
		p.Views[0].View = mgl32.LookAtV(vec{-1.95, 4.63, 4.87}, vec{.0, .53, .06}, vec{0, 1, 0})
		p.Sun = gfx.DirectionalLight{Color: vec{7, 6.9, 6.6}, Direction: vec{-.825, -.55, .13}.Normalize(), Shadows: true, Angle: .009}
		floor = gfx.MaterialParams{BaseColor: mgl32.Vec4{.105, .145, .21, 1}, Roughness: 1}
		glass.GlassIOR = 1.55
		shade := gfx.MaterialParams{BaseColor: mgl32.Vec4{.008, .01, .012, 1}, Roughness: 1}
		halo := ring()
		if demo {
			// The two halves of the emitter follow different joints. This
			// produces real changes in both triangle area and orientation.
			halo.Skin = make([]gfx.Influence, len(halo.Vertices)/halo.Format.Floats())
			for i := range halo.Skin {
				x := halo.Vertices[6*i]
				halo.Skin[i].Weights[0], halo.Skin[i].Weights[1] = .5-.5*x, .5+.5*x
				halo.Skin[i].Joints[1] = 1
			}
			if err := add(halo, light(vec{3.1, 4.6, 6.8}), vec{1.3, 2.6, -4.3}, vec{1.98, 1.98, 1}, 0); err != nil {
				return nil, err
			}
			pal, bones := p.AddPalette(2)
			p.Instances[len(p.Instances)-1].Palette = pal
			bones[0] = mgl32.HomogRotate3DY(-.36)
			bones[1] = mgl32.Translate3D(.08, .18, .12).Mul4(mgl32.HomogRotate3DY(.5))
			frost := glass
			frost.Roughness = .18
			frost.Absorption = vec{.03, .51, 1.7}
			if err := add(cube, light(vec{5.4, 2.2, .8}), vec{-3.5, 1.6, -3.5}, vec{.48, 1.42, .05}, -.7); err != nil {
				return nil, err
			}
			if err := add(cube, light(vec{3.2, 6.5, 9.8}), vec{-2.9, 3.8, -1}, vec{.24, 1.6, .06}, 1.18); err != nil {
				return nil, err
			}
			if err := add(shapes.SphereMesh(48, 96), frost, vec{-.65, .53, -1.76}, vec{.53, .53, .53}, 0); err != nil {
				return nil, err
			}
		} else if err := add(halo, light(vec{2.7, 3.8, 5}), vec{1.3, 2.6, -4.3}, vec{1.98, 1.98, 1}, 0); err != nil {
			return nil, err
		}
		return p, errors.Join(
			add(shapes.SphereMesh(96, 192), glass, vec{.75, .91, 0}, vec{.91, .91, .91}, 0),
			add(cube, floor, vec{0, -.1, 0}, vec{14, .1, 14}, 0),
			backdrop(r, p, demo),
			add(cube, shade, vec{7, 4, -6.9}, vec{6, .05, 5}, 0),
			add(cube, shade, vec{7, 4, 5.1}, vec{6, .05, 5}, 0),
			add(cube, light(vec{1.8, 2.3, 3.4}), vec{-4, 3, 3}, vec{.05, 2.5, .65}, .28),
			add(cube, light(vec{1.8, 1.9, 2.1}), vec{4, 4, 4}, vec{2.2, 1.2, .05}, .35),
			add(cube, light(vec{1.2, .65, .3}), vec{-4, 2, -2}, vec{.05, 2, .16}, 0),
			add(cube, light(vec{.85, 1.6, 2.4}), vec{0, 5, -.5}, vec{2.7, .02, .48}, 0),
		)
	}
	if err := errors.Join(
		add(shapes.PrismMesh(), glass, vec{-.55, 1.18, .43}, vec{.88, 1.18, 1.08}, .32),
		add(shapes.SphereMesh(48, 96), glass, vec{1.08, .85, .58}, vec{.85, .85, .85}, 0),
		add(cube, floor, vec{0, -.1, 0}, vec{14, .1, 14}, 0),
		backdrop(r, p, demo),
		add(cube, light(vec{1.7, 2.2, 2.7}), vec{5.4, 1.7, 8}, vec{2.4, 2, .1}, 0),
		add(cube, light(vec{2.4, 2.2, 1.9}), vec{-3, 2, 8}, vec{1, 2, .1}, 0),
		add(ring(), bright, vec{2.4, 1.34, -3.15}, vec{1.14, 1.14, 1}, 0),
		add(cube, light(vec{1.2, 2.4, 3.8}), vec{-4.8, 2, 1}, vec{.05, 2, 1.7}, 0),
		add(cube, light(vec{4.5, 3.3, 1.95}), vec{5.2, 2, .4}, vec{.05, 2, .55}, 0),
		add(cube, light(vec{3.8, 4, 4.5}), vec{0, 5, -.5}, vec{3, .02, .6}, 0),
	); err != nil {
		return nil, err
	}
	for _, x := range []float32{-1.28, -.38, .52} {
		if err := add(cube, bright, vec{x, 1.20, -3.2}, vec{.065, 1.20, .01}, 0); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func display(v float32) byte {
	x := float64(max(v, 0))
	x = x / (1 + x)
	if x <= .0031308 {
		x *= 12.92
	} else {
		x = 1.055*math.Pow(x, 1.0/2.4) - .055
	}
	return byte(x*255 + .5)
}

func run() (err error) {
	demo := flag.Bool("demo", false, "compare raw and denoised samples with a posed emitter, neural backdrop and frosted glass")
	out := flag.String("out", "prism.png", "output PNG")
	single := flag.Bool("single", false, "render only the spectral view, with focused light when photons are enabled")
	passes := flag.Int("passes", 1, "independent captures per view with the given samples and photons per capture")
	denoise := flag.Bool("denoise", true, "filter indirect light using at least 32 samples or two passes")
	raw := flag.String("raw", "", "optional unfiltered PNG from the same samples")
	photons := flag.Uint("photons", 0, "compare straight and focused spectral shadows using 256–1048576 photons in groups of 64")
	progressive := flag.Bool("progressive", false, "shrink photon gather radius across independent passes")
	elliptical := flag.Bool("elliptical", false, "orient gather footprints along focused photon filaments")
	beams := flag.Bool("beams", false, "gather focused photon segments in participating volumes")
	w := flag.Int("width", 640, "width per view in pixels")
	samples := flag.Int("samples", 256, "paths per pixel, a multiple of 16")
	budget := flag.Uint64("path-budget", 0, "total camera paths per capture including independent allocation probes")
	adaptive := flag.Float64("adaptive", 0, "target relative RMS error (0–1), zero for fixed sample counts")
	sobol := flag.Bool("sobol", false, "use scrambled Sobol camera and surface samples")
	volumePaths := flag.Bool("volume-paths", false, "sample free flights and scattering directions inside volumes")
	abbe := flag.Float64("abbe", 18, "glass Abbe number, zero disables dispersion")
	flag.Parse()
	if *demo {
		if *photons == 0 {
			*photons = 8192
		}
		if !*denoise || *samples < 32 && *passes == 1 {
			return fmt.Errorf("the comparison needs denoising and at least 32 samples or two passes")
		}
	}
	if !(*adaptive >= 0 && *adaptive <= 1) {
		return fmt.Errorf("adaptive error target must be in [0,1]")
	}
	if *passes < 1 || *passes > 64 || *raw != "" && (!strings.EqualFold(filepath.Ext(*raw), ".png") || filepath.Clean(*raw) == filepath.Clean(*out)) {
		return fmt.Errorf("expected 1–64 passes and a distinct PNG for raw output")
	}
	if *photons > 1<<20 || (*photons != 0 && (*photons < 256 || *photons%64 != 0)) {
		return fmt.Errorf("expected zero or 256–1048576 photons in groups of 64")
	}
	if *w < 16 || *w > 4096 || *samples < 16 || *samples > 1024 || *samples%16 != 0 || !(*abbe >= 0 && *abbe <= math.MaxFloat32) || !strings.EqualFold(filepath.Ext(*out), ".png") {
		return fmt.Errorf("expected a PNG, width 16–4096, 16–1024 samples in multiples of 16 and a nonnegative Abbe number")
	}
	filter := *denoise && (*passes > 1 || *samples >= 32)
	if *denoise && !filter {
		fmt.Fprintln(os.Stderr, "prism: a single 16-sample pass has only one spectrum, saving unfiltered output")
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")), NoFallback: true})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dev.Close()) }()
	r, err := render.New(dev, render.Config{NoBackgroundPrewarm: true, HardwareRayQueries: true, AntiAliasing: render.AAOff, ShadowSize: 128, ProbeSize: 16})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	h := *w * 4 / 5
	p, err := scene(r, *w, h, float32(*abbe), *photons > 0, *demo)
	if err != nil {
		return err
	}
	if err = r.PrewarmBuiltins(); err != nil {
		return err
	}
	if err = r.PrewarmMaterials(); err != nil {
		return err
	}
	views := 2
	if *single {
		views = 1
	}
	img := image.NewNRGBA(image.Rect(0, 0, views*(*w), h))
	var unfiltered *image.NRGBA
	if *raw != "" {
		rawViews := views
		if *demo {
			// Both halves of the comparison share one capture.
			rawViews = 1
		}
		unfiltered = image.NewNRGBA(image.Rect(0, 0, rawViews*(*w), h))
	}
	for side := range views {
		final := side == views-1
		if *demo && !final {
			continue
		}
		settings := render.ReferenceSettings{Spectral: final || *photons > 0, Samples: *samples, Bounces: 8, Seed: 120, ResetHistory: true}
		if *demo {
			settings.Sources.Emissive = true
		}
		settings.Adaptive = float32(*adaptive)
		settings.PathBudget = *budget
		settings.Sobol = *sobol
		settings.VolumePaths = *volumePaths
		if final && *photons > 0 {
			radius := .055
			// Sixteen wavelengths share each launch direction. Use a
			// broader gather for the sparse demonstration on this floor.
			if *demo {
				radius = min(.16, max(radius, .081*math.Sqrt(8192/float64(*photons))))
			}
			settings.Caustics = render.ReferenceCaustics{Photons: uint32(*photons), Radius: float32(radius), Progressive: *progressive, Elliptical: *elliptical, Beams: *beams}
		}
		if filter || *passes > 1 {
			settings.DenoisePasses = *passes
		}
		p.Frame++
		frame, err := r.TraceReference(context.Background(), p, settings)
		if err != nil {
			return err
		}
		if *demo && views == 2 {
			drawView(img, 0, frame, false)
		}
		drawView(img, side, frame, filter)
		if len(frame.SampleCounts) > 0 {
			var total uint64
			for _, n := range frame.SampleCounts {
				total += uint64(n)
			}
			fmt.Printf("view %d averaged %.2f of %d paths/pixel across all passes\n", side+1, float64(total)/float64(len(frame.SampleCounts)), *passes**samples)
		}
		if unfiltered != nil {
			rawSide := side
			if *demo {
				rawSide = 0
			}
			drawView(unfiltered, rawSide, frame, false)
		}
	}
	if unfiltered != nil {
		if err := save(*raw, unfiltered); err != nil {
			return err
		}
	}
	if err := save(*out, img); err != nil {
		return err
	}
	fmt.Printf("%s, %d × %d samples, denoise=%t, Vd %.2f, %s\n", r.Caps().Adapter, *passes, *samples, filter, *abbe, *out)
	return nil
}

func drawView(img *image.NRGBA, side int, frame *render.ReferenceFrame, filter bool) {
	w := frame.Width
	for i := range frame.Pixels {
		color := frame.Pixels[i].Beauty()
		if filter {
			color = frame.Denoised[i]
		}
		j := img.PixOffset(side*w+i%w, i/w)
		for k, c := range color {
			img.Pix[j+k] = display(c)
		}
		img.Pix[j+3] = 255
	}
}

func save(path string, img *image.NRGBA) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(file, img), file.Close())
}

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

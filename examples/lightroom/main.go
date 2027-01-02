// Command lightroom plays one packed scene through Studio's game preview
// or a standalone SDK build. Each requested frame advances one camera key.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/preview"
	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

var roomID = assets.GUID{15: 1}

type object struct {
	Name                 string
	Sphere, Glass        bool
	Center, Scale, Color mgl32.Vec3
	Metallic, Roughness  float32
}
type room struct {
	Exposure         float32
	Eye, Target, Sky mgl32.Vec3
	Objects          []object
	Lights           []gfx.Light
	Shots            []struct {
		X, Door float32
		Lights  int
	}
}
type player struct {
	room
	r    *render.Renderer
	p    gfx.FramePacket
	step int
}

func main() {
	pack := flag.String("pack", "", "pack room JSON into the specified asset file")
	scene := flag.String("scene", "assets/room.pak", "scene pak")
	capture := flag.String("capture", "", "write one PNG per camera key to this directory")
	flag.Parse()
	if err := run(*pack, *scene, *capture); err != nil {
		log.Fatal(err)
	}
}
func run(pack, scene, capture string) (err error) {
	if pack != "" {
		b, err := os.ReadFile(pack)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(scene, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		return errors.Join(pak.Write(f, []pak.Entry{{GUID: roomID, Data: b}}), f.Close())
	}
	raw, err := os.ReadFile(scene)
	if err != nil {
		return err
	}
	reader, err := pak.OpenBytes(raw, pak.DefaultLimits())
	if err != nil {
		return err
	}
	b, err := reader.Read(roomID)
	if err != nil {
		return err
	}
	var game player
	if err = json.Unmarshal(b, &game.room); err != nil {
		return err
	}
	if len(game.Shots) == 0 || len(game.Objects) == 0 || game.Exposure <= 0 {
		return errors.New("incomplete room")
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dev.Close()) }()
	game.r, err = render.New(dev, render.Config{AntiAliasing: render.AAOff, ShadowSize: 512, ProbeSize: 16, NoBackgroundPrewarm: true})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, game.r.Close()) }()
	if err = game.prepare(); err != nil {
		return err
	}
	app := core.NewApp()
	if capture == "" {
		return preview.Run(app, game.draw)
	}
	if err = app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()
	if err = os.MkdirAll(capture, 0755); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, 256, 160))
	for i := range game.Shots {
		if err = app.Frame(time.Second / 60); err != nil {
			return err
		}
		if err = game.draw(img); err != nil {
			return err
		}
		f, err := os.Create(filepath.Join(capture, fmt.Sprintf("frame-%02d.png", i)))
		if err != nil {
			return err
		}
		if err = errors.Join(png.Encode(f, img), f.Close()); err != nil {
			return err
		}
	}
	return nil
}

func (g *player) prepare() error {
	r := g.r
	if err := r.PrewarmBuiltins(); err != nil {
		return err
	}
	cube, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		return err
	}
	sphere, err := r.CreateMesh(shapes.SphereMesh(40, 64))
	if err != nil {
		return err
	}
	p := &g.p
	p.Environment = gfx.Environment{Exposure: g.Exposure, NoBloom: true, RayTracing: true, Sky: weather.Sky{Zenith: g.Sky, Horizon: g.Sky, Ground: g.Sky}}
	for _, obj := range g.Objects {
		mesh := cube
		if obj.Sphere {
			mesh = sphere
		}
		rough := obj.Roughness
		if rough == 0 {
			rough = .8
		}
		d := gfx.MaterialDesc{Label: obj.Name, Params: gfx.MaterialParams{BaseColor: obj.Color.Vec4(1), Roughness: rough, Metallic: obj.Metallic}}
		if obj.Glass {
			d.Alpha = gfx.AlphaBlend
			d.Params.GlassIOR = 1.5
			d.Params.BaseColor[3] = .35
		}
		mat, err := r.CreateMaterial(&d)
		if err != nil {
			return err
		}
		c, s := obj.Center, obj.Scale
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(c[0], c[1], c[2]).Mul4(mgl32.Scale3D(s[0], s[1], s[2]))})
	}
	return nil
}

func (g *player) draw(img *image.RGBA) error {
	shot := g.Shots[g.step%len(g.Shots)]
	g.step++
	w, h := img.Rect.Dx(), img.Rect.Dy()
	p := &g.p
	p.Revision++
	p.Views = []gfx.View{{Width: uint32(w), Height: uint32(h), View: mgl32.LookAtV(g.Eye.Add(mgl32.Vec3{shot.X, 0, 0}), g.Target, mgl32.Vec3{0, 1, 0}), Proj: gfx.PerspectiveReverseZ(.88, float32(w)/float32(h), .1)}}
	if shot.Lights < 0 || shot.Lights > len(g.Lights) {
		return errors.New("invalid shot light count")
	}
	p.Lights = g.Lights[:shot.Lights]
	for i, obj := range g.Objects {
		if obj.Name == "door" {
			p.Instances[i].Transform[12] = shot.Door
		}
	}
	// Cold Vulkan drivers may spend most of the first draw compiling
	// pipelines. Keep the shorter bound for later camera changes.
	limit := 20 * time.Second
	if g.step == 1 {
		limit = time.Minute
	}
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		p.Frame++
		if err := g.r.Render(p); err != nil {
			return err
		}
		if err := g.r.ReadView(0, img.Pix); err != nil {
			return err
		}
		if g.r.Settled(p.Revision).Settled {
			return nil
		}
		for g.r.Settled(p.Revision).PendingPipelines > 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
	}
	return fmt.Errorf("camera %d did not settle: %+v", g.step, g.r.Settled(p.Revision))
}

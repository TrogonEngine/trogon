package studio

import (
	"errors"
	"fmt"
	"image"
	"math"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A cameraShot is the small picture of what the selected camera sees. It is
// drawn again only after something in it changed, at most ten times a second.
type cameraShot struct {
	hdr    bool
	scopes render.HDRScopes
	view   shotView
	size   image.Point // of the picture in pixels, or zero while none shows
	img    *image.RGBA
	stale  bool
	tries  int
	last   time.Time
	issue  error
}

// shotView is everything the picture depends on.
type shotView struct {
	waveHeight int
	id         uuid.UUID
	revision   uint64
	pos        vec
	turn       [4]float32
	camera     gfx.Camera
	lens       gfx.Lens
	meshes     int // that are loaded
	size       image.Point
	background uint64 // how much of the ground has come in
}

const (
	shotPause = 100 * time.Millisecond
	shotTries = 80 // while pipelines, textures and probes come in
)

// due reports whether the picture waits to be drawn.
func (c *cameraShot) due(now time.Time) bool {
	return c.stale && c.size != (image.Point{}) && now.Sub(c.last) >= shotPause
}

// sceneCameras counts the cameras of the scene.
func (e *studio) sceneCameras() int {
	st, count := e.store(), 0
	for i := range st.Len() {
		if st.Has(st.At(i), gfx.CameraComponentID) {
			count++
		}
	}
	return count
}

func (e *studio) selectedCamera() (node, *gfx.Camera, gfx.Lens, bool) {
	if e.none() || e.play != nil {
		return node{}, nil, gfx.Lens{}, false
	}
	n, st := e.current(), e.store()
	obj, ok := st.Lookup(n.id)
	if !ok {
		return n, nil, gfx.Lens{}, false
	}
	c, ok := st.Get(obj, gfx.CameraComponentID).(*gfx.Camera)
	if !ok || c == nil {
		return n, nil, gfx.Lens{}, false
	}
	var lens gfx.Lens
	if l, _ := st.Get(obj, gfx.SceneLensComponentID).(*gfx.SceneLens); l != nil {
		lens = l.Lens()
	}
	return n, c, lens, true
}

// paintCameraShot shows the picture in the lower left corner of the view,
// with what the camera means for the game.
func (e *studio) paintCameraShot(p painter) {
	s := &e.shot
	s.size = image.Point{}
	n, c, lens, ok := e.selectedCamera()
	r := e.viewRect(p.size)
	const head = 24
	foot := 38
	hdr := s.hdr && r.Dy() >= 290 && r.Dx() >= 400
	if hdr {
		foot = 112
	}
	w := min(240, r.Dx()/2-20, (r.Dy()-head-foot-70)*16/9)
	if w < 200 && !hdr {
		foot = 4 // the note is in the tip
	}
	if !ok || w < 112 || !e.canLook() {
		return
	}
	h := w * 9 / 16
	box := image.Rect(r.Min.X+12, r.Max.Y-12-head-h-foot, r.Min.X+12+w+8, r.Max.Y-12)
	p.box(box, 6, theme.Rail, theme.Bevel)
	p.icon("camera", box.Min.X+15, box.Min.Y+head/2, 14, theme.Soft)
	right := box.Max.X - 6
	if r.Dy() >= 290 && r.Dx() >= 400 {
		p.button(image.Rect(right-44, box.Min.Y+2, right, box.Min.Y+head-2), action{label: "HDR", primary: hdr}, button{
			name: "HDR exposure scopes", field: "camera/hdr", tip: "Show luminance in nits and a logarithmic waveform. Green marks paper white, orange highlights and red the peak.",
			do: func() {
				s.hdr = !s.hdr
				s.img = nil
				s.scopes = render.HDRScopes{}
				s.stale = true
				s.tries = 0
				e.painted = image.Point{}
			},
		})
		right -= 49
	}
	p.own().text(image.Rect(box.Min.X+27, box.Min.Y, right, box.Min.Y+head), n.name, theme.Small, theme.Bright, true)
	pic := image.Rect(box.Min.X+4, box.Min.Y+head, box.Min.X+4+w, box.Min.Y+head+h)
	p.fill(pic, theme.Coal)
	note := "This camera can take the place of the one the game makes itself."
	if k := e.sceneCameras(); k > 1 {
		note = fmt.Sprintf("%d cameras are here. The game shows the first one it finds.", k)
	}
	var wave image.Rectangle
	if hdr {
		wave = image.Rect(pic.Min.X, pic.Max.Y+4, pic.Max.X, pic.Max.Y+68)
		p.fill(wave, theme.Coal)
	} else if foot > 4 {
		p.paragraph(box.Min.X+8, box.Max.X-6, pic.Max.Y+2, note, theme.Quiet, 2)
	}
	look := box
	look.Min.Y = pic.Min.Y
	p.register(look, button{name: "What " + n.name + " sees", field: "camera/look", tip: "Click to look through this camera\n" + note, do: func() { e.lookThrough(n) }})

	s.size = p.px(pic).Size()
	v := shotView{id: n.id, revision: e.scene.Document.Revision(), pos: n.pose.Position, turn: n.pose.Rotation.V.Vec4(n.pose.Rotation.W), camera: *c, lens: lens, size: s.size}
	if hdr {
		v.waveHeight = p.px(wave).Dy()
	}
	if e.land != nil {
		v.background = uint64(e.land.Uploads())
	}
	for i := range e.nodes {
		if m := e.nodes[i].mesh.Mesh; m != (uuid.UUID{}) && e.view.meshes.get(m).ok {
			v.meshes++
		}
	}
	if v != s.view {
		if v.id != s.view.id || v.size != s.view.size || v.waveHeight != s.view.waveHeight {
			s.img = nil
			s.scopes = render.HDRScopes{}
		}
		s.view, s.stale, s.tries, s.issue = v, true, 0, nil
	}
	switch {
	case s.img != nil:
		p.picture(pic, s.img)
		if hdr && s.scopes.Waveform != nil {
			a := &s.scopes
			p.picture(wave, a.Waveform)
			levels := fmt.Sprintf("Scene %.0f   HUD %.0f nits", a.ScenePeak, a.HUDPeak)
			axis := fmt.Sprintf("0 – %.0f    White %.0f", a.Display.Peak, a.Display.PaperWhite)
			p.put(image.Rect(pic.Min.X, wave.Max.Y+1, pic.Max.X, wave.Max.Y+20), levels, theme.Caption, theme.Bright, true, alignMid)
			p.put(image.Rect(pic.Min.X, wave.Max.Y+20, pic.Max.X, wave.Max.Y+39), axis, theme.Caption, theme.Soft, false, alignMid)
		}
	case s.issue != nil:
		p.put(pic, sentence(s.issue), theme.Small, theme.Soft, false, alignMid)
	case e.gpu == nil:
		p.put(pic, "The picture needs the graphics card", theme.Small, theme.Quiet, false, alignMid)
	default:
		p.put(pic, "Drawing…", theme.Small, theme.Quiet, false, alignMid)
	}
}

// shootCamera draws the packet of the view once more, small and from the
// camera, before the view itself is drawn. Studio's grid and the boxes that
// stand for objects without a mesh are left out: the game does not have them.
func (e *studio) shootCamera(r *render.Renderer, pk *gfx.Packets) {
	s := &e.shot
	now := time.Now()
	if r == nil || e.pendingPick != nil || !s.due(now) {
		return
	}
	src, ok := pk.Front()
	if !ok || src == nil {
		return
	}
	s.last = now
	s.tries++
	img, done, err := e.photograph(r, src)
	if err != nil {
		s.issue, s.stale = err, false
	} else {
		s.img, s.stale = img, !done && s.tries < shotTries
	}
	e.painted = image.Point{}
}

func (e *studio) photograph(r *render.Renderer, src *gfx.FramePacket) (*image.RGBA, bool, error) {
	s := &e.shot
	p, v := *src, s.view
	st := e.view.store()
	skip := make(map[uuid.UUID]bool, len(e.view.gridIDs))
	for id := range e.view.gridIDs {
		skip[id] = true
	}
	for i, proxy := range e.view.cubes {
		if i >= len(e.nodes) || e.nodes[i].mesh.Mesh == (uuid.UUID{}) {
			skip[st.ID(proxy)] = true
		}
	}
	p.Instances = make([]gfx.Instance, 0, len(src.Instances))
	for _, it := range src.Instances {
		if !skip[it.Entity] {
			p.Instances = append(p.Instances, it)
		}
	}
	inv := quatOf(v.turn).Inverse()
	look, at := inv.Mat4(), inv.Rotate(v.pos.Mul(-1))
	look[12], look[13], look[14] = at[0], at[1], at[2]
	c := v.camera
	p.Views = []gfx.View{{Target: gfx.TargetOffscreen, Width: uint32(s.size.X), Height: uint32(s.size.Y), View: look, Lens: v.lens,
		Proj:  gfx.PerspectiveReverseZ(c.FovY, float32(s.size.X)/float32(s.size.Y), c.Near),
		Clear: gfx.Color{R: float64(c.Clear[0]), G: float64(c.Clear[1]), B: float64(c.Clear[2]), A: 1}}}
	if v.waveHeight > 0 {
		scopes, err := r.RenderHDRScopes(&p, v.waveHeight)
		if err != nil {
			return nil, false, err
		}
		s.scopes = scopes
		done := r.Settled(0)
		return scopes.FalseColor, !done.Incomplete && done.PendingPipelines == 0 && done.PendingProbes == 0, nil
	}
	if err := r.Render(&p); err != nil {
		return nil, false, err
	}
	done := r.Settled(0)
	img := image.NewRGBA(image.Rectangle{Max: s.size})
	if err := r.ReadView(0, img.Pix); err != nil {
		return nil, false, err
	}
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img, !done.Incomplete && done.PendingPipelines == 0 && done.PendingProbes == 0, nil
}

// lookThrough puts the user where the camera is. A tilted horizon is not
// kept, since the view of the editor is always level.
func (e *studio) lookThrough(n node) {
	f := n.pose.Rotation.Normalize().Rotate(vec{0, 0, -1})
	v := &e.view
	v.ortho = false
	v.pitch = max(-steepest, min(steepest, float32(-math.Asin(float64(max(-1, min(1, f[1])))))))
	if v.pitch == 0 {
		v.pitch = 1e-4 // 0 stands for the project's default
	}
	if math.Abs(float64(f[1])) < .999 {
		v.yaw = float32(math.Atan2(float64(-f[0]), float64(-f[2])))
	}
	v.focus = n.pose.Position.Add(v.forward().Mul(v.distance))
	e.status = "Looking through " + n.name
	e.redraw()
}

// cameraItem adds a camera that sees what the user sees now, or one that
// looks the same way from the place under at.
func (e *studio) cameraItem(at *image.Point) popupItem {
	_, known := e.store().Types().ByID(gfx.CameraComponentID)
	return popupItem{action{icon: "camera", label: "Camera", off: !known}, func() {
		if e.scene == nil || e.play != nil {
			e.fail(errors.New("stop Play before editing the scene"))
			return
		}
		pos, turn := e.view.stand(), e.view.rotation()
		if at != nil {
			p, err := e.placeFor(at, 1.6) // the height of a person's eyes
			if err != nil {
				e.fail(err)
				return
			}
			pos = p
		}
		first := e.sceneCameras() == 0
		id, err := e.scene.Document.Spawn("Add camera", []world.SceneComponent{
			{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText(e.freeName("Camera")))}}},
			{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: core.Vec3Value(pos)}, {ID: 2, Value: core.QuatValue(turn.V.Vec4(turn.W))}}},
			{Name: "gfx.camera", Fields: []world.SceneField{{ID: 1, Value: core.Float32Value(e.view.angle())}}},
		})
		e.added(id, "camera", err)
		if err != nil {
			return
		}
		e.status = "Added camera    /    The game may show this one instead of its own"
		if !first {
			e.status = "Added camera    /    The game shows only the first camera it finds"
		}
	}}
}

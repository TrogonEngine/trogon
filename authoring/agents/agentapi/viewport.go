//go:build agentapi

package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Capture defaults: a low resolution, so a capture costs the agent little
// context (blueprint §10, "Text before pixels").
const (
	defaultCaptureWidth  = 320
	defaultCaptureHeight = 180
	maxDescribed         = 1000 // entities listed by describe before truncation
	maxOccluders         = 8
)

// captureClear is the background of captures.
func captureClear() gfx.Color { return gfx.Color{R: 0.05, G: 0.07, B: 0.12, A: 1} }

// defaultCamera is a new session's camera: above and in front of the
// origin, looking at it.
func defaultCamera() agent.Camera {
	return agent.Camera{Eye: [3]float32{6, 5, 8}, Target: [3]float32{0, 0.5, 0}, Up: [3]float32{0, 1, 0}, FovY: 1, Near: 0.1}
}

// fillCamera completes a camera from the defaults and checks it.
func fillCamera(c agent.Camera) (agent.Camera, error) {
	if c.FovY == 0 {
		c.FovY = 1
	}
	if c.Near == 0 {
		c.Near = 0.1
	}
	if c.Up == ([3]float32{}) {
		c.Up = [3]float32{0, 1, 0}
		if !upright(c) { // straight down or up: as if the camera tilted there from -Z
			c.Up = [3]float32{0, 0, float32(math.Copysign(1, float64(c.Target[1]-c.Eye[1])))}
		}
	}
	ok := c.FovY > 0.01 && c.FovY < 3.1 && c.Near > 0 && c.Eye != c.Target
	for _, x := range [...]float32{c.Eye[0], c.Eye[1], c.Eye[2], c.Target[0], c.Target[1], c.Target[2], c.Up[0], c.Up[1], c.Up[2], c.FovY, c.Near} {
		ok = ok && !math.IsNaN(float64(x)) && !math.IsInf(float64(x), 0)
	}
	if !ok {
		return c, errorf(core.CodeInvalid, "bad camera: eye and target must differ, fov_y in (0.01, 3.1) radians, near > 0, all finite")
	}
	if !upright(c) {
		return c, errorf(core.CodeInvalid, "bad camera: up points along the view direction; leave it out to look straight down")
	}
	return c, nil
}

// upright reports whether up says which way is up in the picture: it has a
// length and does not point along the view.
func upright(c agent.Camera) bool {
	fwd := mgl32.Vec3(c.Target).Sub(c.Eye).Normalize()
	return fwd.Cross(mgl32.Vec3(c.Up).Normalize()).Len() > 1e-5
}

// matrices returns the camera's view and reverse-Z projection matrices.
func matrices(c agent.Camera, w, h int) (view, proj mgl32.Mat4) {
	view = mgl32.LookAtV(mgl32.Vec3(c.Eye), mgl32.Vec3(c.Target), mgl32.Vec3(c.Up))
	proj = gfx.PerspectiveReverseZ(c.FovY, float32(w)/float32(h), c.Near)
	return view, proj
}

// viewportSetup reads the common viewport parameters and updates the
// session's camera.
func (p *Plugin) viewportSetup(c *conn, prm *agent.ViewportParams) (agent.Camera, int, int, error) {
	s := c.sess
	if prm.Camera != nil {
		cam, err := fillCamera(*prm.Camera)
		if err != nil {
			return cam, 0, 0, err
		}
		s.camera = cam
	}
	w, h := prm.Width, prm.Height
	if w == 0 {
		w = defaultCaptureWidth
	}
	if h == 0 {
		h = defaultCaptureHeight
	}
	if w < 1 || h < 1 || w > p.limits.MaxCaptureWidth || h > p.limits.MaxCaptureHeight {
		return s.camera, 0, 0, errorf(core.CodeQuota, "viewport %dx%d is outside 1x1 to %dx%d", w, h, p.limits.MaxCaptureWidth, p.limits.MaxCaptureHeight)
	}
	if r := prm.Crop; r != nil && (r.X < 0 || r.Y < 0 || r.W < 1 || r.H < 1 || r.X+r.W > w || r.Y+r.H > h) {
		return s.camera, 0, 0, errorf(core.CodeInvalid, "crop %+v is not inside the %dx%d viewport", *r, w, h)
	}
	return s.camera, w, h, nil
}

func (p *Plugin) viewportDescribe(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.ViewportParams](params)
	if err != nil {
		return nil, err
	}
	cam, w, h, err := p.viewportSetup(c, &prm)
	if err != nil {
		return nil, err
	}
	res := &agent.DescribeResult{Width: w, Height: h, Camera: cam, Method: "bounds"}
	err = p.do(ctx, func() error {
		wd, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		res.Revision = ws.rev
		res.Visible, res.Truncated = p.describe(wd, ws, cam, w, h)
		return nil
	})
	return res, err
}

// placedBox is an entity's screen box with the world box it comes from.
type placedBox struct {
	agent.ScreenBox
	lo, hi [3]float32
	behind bool // it goes on behind the camera
}

// project returns the entities whose bounds are in view, nearest first. It
// runs on the App goroutine.
func (p *Plugin) project(w *core.World, ws *worldState, cam agent.Camera, width, height int) []placedBox {
	view, proj := matrices(cam, width, height)
	vp := proj.Mul4(view)
	eye := mgl32.Vec3(cam.Eye)
	fwd := mgl32.Vec3(cam.Target).Sub(eye).Normalize()
	var out []placedBox
	ws.ents.Each(func(id uuid.UUID) bool {
		lo, hi, ok := p.bounds(w, ws, id)
		if !ok {
			return true
		}
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)
		var corners [8]mgl32.Vec4
		front := 0
		see := func(clip mgl32.Vec4) {
			x := (float64(clip[0]/clip[3])*0.5 + 0.5) * float64(width)
			y := (0.5 - float64(clip[1]/clip[3])*0.5) * float64(height)
			minX, maxX = math.Min(minX, x), math.Max(maxX, x)
			minY, maxY = math.Min(minY, y), math.Max(maxY, y)
		}
		for i := range corners {
			corner := mgl32.Vec4{lo[0], lo[1], lo[2], 1}
			if i&1 != 0 {
				corner[0] = hi[0]
			}
			if i&2 != 0 {
				corner[1] = hi[1]
			}
			if i&4 != 0 {
				corner[2] = hi[2]
			}
			corners[i] = vp.Mul4x1(corner)
			if corners[i][3] > cam.Near {
				front++
				see(corners[i])
			}
		}
		if front == 0 {
			return true
		}
		// Of an edge that goes on behind the camera, the part in front ends at
		// the near plane.
		for i, a := range corners {
			for axis := range 3 {
				b := corners[i^1<<axis]
				if a[3] > cam.Near && b[3] <= cam.Near {
					at := a.Add(b.Sub(a).Mul((a[3] - cam.Near) / (a[3] - b[3])))
					at[3] = cam.Near
					see(at)
				}
			}
		}
		x0, y0 := int(math.Max(0, math.Floor(minX))), int(math.Max(0, math.Floor(minY)))
		x1, y1 := int(math.Min(float64(width), math.Ceil(maxX))), int(math.Min(float64(height), math.Ceil(maxY)))
		if x1 <= x0 || y1 <= y0 {
			return true // off screen
		}
		centre := mgl32.Vec3{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2, (lo[2] + hi[2]) / 2}
		out = append(out, placedBox{lo: lo, hi: hi, behind: front < 8, ScreenBox: agent.ScreenBox{Entity: id,
			Box: agent.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, Depth: centre.Sub(eye).Dot(fwd), Occlusion: "none"}})
		return true
	})
	slices.SortStableFunc(out, func(a, b placedBox) int {
		switch {
		case a.Depth < b.Depth:
			return -1
		case a.Depth > b.Depth:
			return 1
		}
		return a.Entity.Compare(b.Entity)
	})
	return out
}

// along returns how far a ray goes until it meets the box, in lengths of dir.
// From inside the box, that is where it leaves it.
func (b *placedBox) along(from, dir mgl32.Vec3) (float32, bool) {
	in, out := float32(math.Inf(-1)), float32(math.Inf(1))
	for a := range 3 {
		if dir[a] == 0 {
			if from[a] < b.lo[a] || from[a] > b.hi[a] {
				return 0, false
			}
			continue
		}
		t0, t1 := (b.lo[a]-from[a])/dir[a], (b.hi[a]-from[a])/dir[a]
		in, out = max(in, min(t0, t1)), min(out, max(t0, t1))
	}
	if in > out || out < 0 {
		return 0, false
	}
	if in < 0 {
		return out, true
	}
	return in, true
}

// describe returns the entities in view, nearest first and at most
// maxDescribed of them, with occlusion judged from the screen boxes of nearer
// entities. It runs on the App goroutine.
func (p *Plugin) describe(w *core.World, ws *worldState, cam agent.Camera, width, height int) ([]agent.ScreenBox, bool) {
	out := p.project(w, ws, cam, width, height)
	truncated := false
	// Keep the nearest: storage order says nothing about what is in view.
	if len(out) > maxDescribed {
		out, truncated = out[:maxDescribed], true
	}
	for i := range out {
		bi := out[i].Box
		for j := range i {
			bj := out[j].Box
			if bj.X >= bi.X+bi.W || bi.X >= bj.X+bj.W || bj.Y >= bi.Y+bi.H || bi.Y >= bj.Y+bj.H {
				continue
			}
			// A floor or a room around the camera covers much of the picture and
			// hides only what is on its other side.
			if out[j].behind {
				centre := mgl32.Vec3(out[i].lo).Add(out[i].hi).Mul(.5)
				if t, hit := out[j].along(cam.Eye, centre.Sub(cam.Eye)); !hit || t >= 1 {
					continue
				}
			}
			if bj.X <= bi.X && bj.Y <= bi.Y && bj.X+bj.W >= bi.X+bi.W && bj.Y+bj.H >= bi.Y+bi.H {
				out[i].Occlusion = "full"
			} else if out[i].Occlusion == "none" {
				out[i].Occlusion = "partial"
			}
			if len(out[i].OccludedBy) < maxOccluders {
				out[i].OccludedBy = append(out[i].OccludedBy, out[j].Entity)
			}
		}
	}
	boxes := make([]agent.ScreenBox, len(out))
	for i := range out {
		boxes[i] = out[i].ScreenBox
	}
	return boxes, truncated
}

// bounds returns an entity's world-space box.
func (p *Plugin) bounds(w *core.World, ws *worldState, id uuid.UUID) (lo, hi [3]float32, ok bool) {
	if p.cfg.Bounds != nil {
		return p.cfg.Bounds(w, ws.ents, id)
	}
	if s, found := world.StoreOf(w); found {
		if e, found := s.Lookup(id); found {
			if lo, hi, ok := storeBounds(s, e, p.cfg.LocalBounds); ok {
				return lo, hi, true
			}
		}
	}
	return standinBounds(ws, id)
}

// storeBounds places an entity of the world store by its whole parent
// chain ([world.WorldTransform]), so a prefab's nested parts get their
// world boxes: its local box (local, or the unit cube) scaled, rotated
// and moved, then bounded.
func storeBounds(s world.Store, e world.Entity, local func(world.Store, world.Entity) ([3]float32, [3]float32, bool)) (lo, hi [3]float32, ok bool) {
	g, found := world.WorldTransform(s, e)
	if !found {
		return lo, hi, false
	}
	box := [2][3]float32{{-.5, -.5, -.5}, {.5, .5, .5}}
	if local != nil {
		if l, h, ok := local(s, e); ok {
			box = [2][3]float32{l, h}
		}
	}
	lo = [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	hi = [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	// Without rotation each axis is independent, including mirrored scales.
	// Keep quaternion arithmetic for signed zero and non-finite products.
	step := 1
	if g.Rotation == mgl32.QuatIdent() {
		if l, h, ok := unrotatedBounds(g, box); ok {
			return l, h, true
		}
		step = 7 // two opposite corners still cover all extrema
	}
	for i := 0; i < 8; i += step {
		var c mgl32.Vec3
		for a := range 3 {
			c[a] = box[i>>a&1][a] * g.Scale[a]
		}
		c = g.Rotation.Rotate(c).Add(g.Position)
		for a := range 3 {
			lo[a], hi[a] = min(lo[a], c[a]), max(hi[a], c[a])
		}
	}
	return lo, hi, true
}

func unrotatedBounds(g world.GlobalTransform, box [2][3]float32) (lo, hi [3]float32, ok bool) {
	for i := range 3 {
		x := float32(box[0][i] * g.Scale[i])
		y := float32(box[1][i] * g.Scale[i])
		if x == 0 || y == 0 || !(math.Abs(float64(x)) <= math.MaxFloat32 && math.Abs(float64(y)) <= math.MaxFloat32) {
			return lo, hi, false
		}
		x, y = x+g.Position[i], y+g.Position[i]
		lo[i], hi[i] = min(float32(math.MaxFloat32), x, y), max(float32(-math.MaxFloat32), x, y)
	}
	return lo, hi, true
}

// MeshBounds returns a [Config.LocalBounds] that reads an entity's
// [gfx.MeshInstance] and answers with the bounds of that mesh among
// baked, the baked mesh assets the host draws with. Entities without a
// mesh, or with one not in baked, are left to the unit cube.
func MeshBounds(baked [][]byte) (func(world.Store, world.Entity) (lo, hi [3]float32, ok bool), error) {
	boxes := map[uuid.UUID]assets.AABB{}
	for _, b := range baked {
		if kind, _, _, err := assets.PeekHeader(b); err != nil || kind != assets.KindMesh {
			continue
		}
		id, m, err := assets.DecodeMesh(b, assets.DefaultLimits())
		if err != nil {
			return nil, err
		}
		boxes[id.UUID()] = m.Bounds
	}
	return func(s world.Store, e world.Entity) (lo, hi [3]float32, ok bool) {
		mi, found := s.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		if !found {
			return lo, hi, false
		}
		b, found := boxes[mi.Mesh]
		return b.Min, b.Max, found
	}, nil
}

// SourceBounds is [MeshBounds] for a host that draws from files: open returns
// the baked bytes of an asset, as an asset source does. It reads a mesh when an
// entity with it is first asked for, and keeps its bounds.
func SourceBounds(open func(context.Context, assets.GUID) ([]byte, error)) func(world.Store, world.Entity) (lo, hi [3]float32, ok bool) {
	boxes := map[uuid.UUID]*assets.AABB{} // nil for one that is broken
	return func(s world.Store, e world.Entity) (lo, hi [3]float32, ok bool) {
		mi, found := s.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		if !found || mi.Mesh == (uuid.UUID{}) {
			return lo, hi, false
		}
		b, found := boxes[mi.Mesh]
		if !found {
			raw, err := open(context.Background(), assets.GUID(mi.Mesh))
			if err != nil {
				return lo, hi, false // it may be baked later
			}
			if _, m, err := assets.DecodeMesh(raw, assets.DefaultLimits()); err == nil {
				b = new(m.Bounds)
			}
			boxes[mi.Mesh] = b
		}
		if b == nil {
			return lo, hi, false
		}
		return b.Min, b.Max, true
	}
}

// standinBounds is the stand-in rule until the world plugin has
// transforms and meshes: the first vec3 field named "position" is the
// centre; a vec3 "scale" in the same component is the size (1 m cube
// otherwise).
func standinBounds(ws *worldState, id uuid.UUID) (lo, hi [3]float32, ok bool) {
	for _, cid := range ws.ents.Components(id) {
		s, found := ws.reg.Component(cid)
		if !found {
			continue
		}
		pos, ok := readVec3(ws, id, s, "position")
		if !ok {
			continue
		}
		size := [3]float32{1, 1, 1}
		if sc, ok := readVec3(ws, id, s, "scale"); ok {
			size = sc
		}
		for i := range 3 {
			half := float32(math.Abs(float64(size[i]))) / 2
			lo[i], hi[i] = pos[i]-half, pos[i]+half
		}
		return lo, hi, true
	}
	return lo, hi, false
}

func readVec3(ws *worldState, id uuid.UUID, s *core.ComponentSchema, name string) ([3]float32, bool) {
	i := slices.IndexFunc(s.Fields, func(f core.FieldSchema) bool { return f.Name == name && f.Kind == core.KindVec3 })
	if i < 0 {
		return [3]float32{}, false
	}
	v, err := ws.ents.ReadField(core.FieldRef{Entity: id, Component: s.ID, Field: s.Fields[i].ID})
	if err != nil {
		return [3]float32{}, false
	}
	return v.Vec3(), true
}

// captureKey is everything a capture's image depends on (blueprint
// §15.9: "The key includes size, overlays, asset epoch, and animation
// time"): the world (name, epoch, API revision and the store's change
// counter, which also counts writes made outside the API), the
// simulation tick (animation time: clips and transforms advance per
// tick), the asset registry's event count (a load, reload or failure),
// the camera, the size and the overlays. The crop is applied to the
// cached image and is not part of it. Headless captures draw no human
// selection or gizmos, so there is nothing of a human's to leave out.
type captureKey struct {
	world      string
	epoch      uint64
	rev        uint64
	changes    uint64
	tick       uint64
	assetEpoch uint64
	camera     agent.Camera
	w, h       int
	withIDs    bool
}

// captureCache is a session's last complete capture: settled, with no
// load pending. pix is never written after it is stored.
type captureCache struct {
	key     captureKey
	pix     []byte
	boxes   []agent.ScreenBox
	backend string
}

func (p *Plugin) viewportCapture(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.ViewportParams](params)
	if err != nil {
		return nil, err
	}
	cam, w, h, err := p.viewportSetup(c, &prm)
	if err != nil {
		return nil, err
	}
	// The connection owns its pixel bucket. Reserve against a copy so a
	// throttled request can retry without losing the cost of a whole frame.
	pixels := c.sess.pixels
	if err := pixels.take(int64(w*h), p.now(), "capture pixels"); err != nil {
		return nil, err
	}
	var overlay *image.RGBA
	if prm.Screen != "" {
		if overlay, err = p.drawScreen(ctx, prm.Screen, w, h); err != nil {
			return nil, err
		}
	}
	var res *agent.CaptureResult
	var pix []byte
	for {
		res, pix, err = p.captureOnce(ctx, c.sess, &prm, cam, w, h)
		// Never sleep on the App goroutine for a throttled redraw. Only
		// callers explicitly waiting for settlement wait on this connection.
		delay := 10 * time.Millisecond
		if err != nil {
			var busy *apiError
			if !prm.Settle || p.cfg.CaptureInterval <= 0 || !errors.As(err, &busy) || busy.code != core.CodeBusy || busy.retry <= 0 {
				return nil, err
			}
			delay = busy.retry
		} else if !prm.Settle || (res.Settled && res.PendingLoads == 0) {
			break
		}
		// settle: let frames run so loads complete, then draw again,
		// until the request's deadline.
		select {
		case <-ctx.Done():
			return nil, &apiError{code: core.CodeQuota, msg: "the capture did not settle before the request's deadline: assets are still loading; capture without settle to see pending_loads"}
		case <-time.After(delay):
		}
	}
	c.sess.pixels = pixels
	// Encode off the App goroutine.
	img := &image.NRGBA{Pix: pix, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
	if overlay != nil {
		img.Pix = slices.Clone(pix) // the capture cache keeps pix
		draw.Draw(img, img.Rect, overlay, image.Point{}, draw.Over)
	}
	var sub image.Image = img
	if r := prm.Crop; r != nil {
		sub = img.SubImage(image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H))
		res.Width, res.Height = r.W, r.H
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, sub); err != nil {
		return nil, errorf(core.CodeInternal, "PNG encoding failed: %v", err)
	}
	res.PNG = buf.Bytes()
	return res, nil
}

// drawScreen draws a UI screen file for a capture of w by h pixels.
func (p *Plugin) drawScreen(ctx context.Context, path string, w, h int) (*image.RGBA, error) {
	if p.cfg.Screen == nil {
		return nil, errorf(core.CodeInvalid, "this host draws no UI screens; capture without screen")
	}
	if !filepath.IsLocal(filepath.FromSlash(path)) || strings.Contains(path, `\`) || !strings.HasSuffix(path, ".screen") {
		return nil, errorf(core.CodeInvalid, "screen %q is not the path of a .screen file inside the project", path)
	}
	img, err := p.cfg.Screen(ctx, path, w, h)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errorf(core.CodeNotFound, "the project has no screen %q", path)
	case err != nil:
		return nil, errorf(core.CodeInvalid, "screen %s: %v", path, err)
	case img == nil || img.Rect != image.Rect(0, 0, w, h):
		return nil, errorf(core.CodeInternal, "the host drew screen %s at another size than %dx%d", path, w, h)
	}
	return img, nil
}

// captureOnce draws one capture on the App goroutine, or serves the
// session's cached one when its key is unchanged. It returns the result
// without the PNG and the uncropped pixels, which the caller must not
// write to.
func (p *Plugin) captureOnce(ctx context.Context, s *session, prm *agent.ViewportParams, cam agent.Camera, w, h int) (*agent.CaptureResult, []byte, error) {
	res := &agent.CaptureResult{Width: w, Height: h, Camera: cam}
	var pix []byte
	var ids *gfx.IDBuffer
	err := p.do(ctx, func() error {
		wd, ws, err := p.world(prm.World)
		if err != nil {
			return err
		}
		res.Revision = ws.rev
		r, ok := p.app.Resource[gfx.Renderer]()
		if !ok || r == nil {
			return errorf(core.CodeInvalid, "this engine instance has no renderer; use viewport.describe")
		}
		key := captureKey{world: wd.Name(), epoch: wd.Epoch(), rev: ws.rev, tick: wd.Tick(),
			assetEpoch: p.assetEpoch.Load(), camera: cam, w: w, h: h, withIDs: prm.WithIDs}
		if st, ok := world.StoreOf(wd); ok {
			key.changes = st.Changes()
		}
		if cc := s.capture; cc != nil && cc.key == key {
			pix, res.Boxes, res.Backend = cc.pix, cc.boxes, cc.backend
			res.Settled, res.Cached = true, true
			return nil
		}
		pk, pending, err := p.capturePacket(wd, ws, cam, w, h)
		if err != nil {
			return err
		}
		pix = make([]byte, w*h*4)
		res.PendingLoads = pending
		settled, err := p.renderSettled(r, &pk, pix)
		if err != nil {
			return err
		}
		res.Settled = settled
		res.Backend = string(r.Caps().Backend)
		if prm.WithIDs {
			res.Boxes, _ = p.describe(wd, ws, cam, w, h)
			if reader, ok := r.(gfx.IDReader); ok && res.Backend != string(gfx.BackendNull) && settled && res.PendingLoads == 0 && len(pk.Instances) > 0 {
				if ids, err = reader.ReadIDs(&pk); err != nil {
					return errorf(core.CodeInternal, "reading capture IDs failed: %v", err)
				}
				p.rootBoxes(wd, res.Boxes)
			}
		}
		if settled && res.PendingLoads == 0 {
			s.capture = &captureCache{key: key, pix: pix, boxes: res.Boxes, backend: res.Backend}
		}
		return nil
	})
	if err == nil && ids != nil {
		groundBoxes(res.Boxes, ids) // not on the App goroutine: it reads every pixel
	}
	return res, pix, err
}

// capturePacket builds a capture's own packet: the scene's, the named
// world's from the scene extractor, or a shallow copy of the last
// published packet (read only; its slices are never appended to), always
// with a view of its own. pending counts the objects left out because an
// asset is still loading.
func (p *Plugin) capturePacket(wd *core.World, ws *worldState, cam agent.Camera, w, h int) (pk gfx.FramePacket, pending int, err error) {
	// Both capture and pixel picking run here on the App goroutine.
	// Reject a busy slot before asset requests, extraction and readback
	// allocation. Cache hits bypass this path. Only a draw spends the slot.
	if p.cfg.CaptureInterval > 0 {
		if wait := p.nextCapture.Sub(p.now()); wait > 0 {
			return pk, 0, &apiError{code: core.CodeBusy, msg: "capture rate limited", retry: wait}
		}
	}
	ex, hasEx := p.app.Resource[gfx.SceneExtractor]()
	if p.cfg.Scene != nil {
		if err := p.cfg.Scene(wd, ws.ents, &pk); err != nil {
			return pk, 0, &apiError{code: core.CodeInternal, msg: "building the capture scene failed: " + err.Error()}
		}
	} else if hasEx && ex != nil {
		if pending, err = ex.ExtractWorld(wd, &pk); err != nil {
			return pk, 0, &apiError{code: core.CodeInternal, msg: "extracting the world failed: " + err.Error()}
		}
	} else if packets, ok := p.app.Resource[*gfx.Packets](); ok {
		if front, ok := packets.Front(); ok {
			pk = *front
		}
	}
	view, proj := matrices(cam, w, h)
	pk.Views = []gfx.View{{Width: uint32(w), Height: uint32(h), Target: gfx.TargetOffscreen,
		View: view, Proj: proj, Clear: captureClear()}}
	pk.Tick, pk.Alpha, pk.Revision = wd.Tick(), 1, ws.rev
	return pk, pending, nil
}

// captureSettleTime bounds how long a capture redraws while the renderer
// builds pipelines and captures probes. The App's frames wait meanwhile.
const captureSettleTime = 2 * time.Second

// renderSettled draws pk and reads view 0 into pix, again until the
// renderer has settled for pk's revision (render.settled, §6) or the
// deadline passes. It reports whether it settled.
func (p *Plugin) renderSettled(r gfx.Renderer, pk *gfx.FramePacket, pix []byte) (bool, error) {
	now := p.now
	start := now()
	if interval := p.cfg.CaptureInterval; interval > 0 {
		p.nextCapture = start.Add(interval)
	}
	deadline := start.Add(captureSettleTime)
	for {
		if err := r.Render(pk); err != nil {
			return false, &apiError{code: core.CodeInternal, msg: "rendering the capture failed: " + err.Error()}
		}
		if err := r.ReadView(0, pix); err != nil { // waits for the GPU
			return false, &apiError{code: core.CodeInternal, msg: "reading the capture back failed: " + err.Error()}
		}
		st := r.Settled(pk.Revision)
		if st.Settled {
			return true, nil
		}
		if p.cfg.CaptureInterval > 0 || now().After(deadline) {
			return false, nil
		}
		if st.PendingPipelines > 0 {
			time.Sleep(time.Millisecond)
		}
	}
}

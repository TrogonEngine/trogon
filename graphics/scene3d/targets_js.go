//go:build !scene3d_webgpu

package scene3d

import (
	"errors"
	"syscall/js"
)

type glTarget struct{ fbo, color, depth js.Value }

func (r *glViewer) releaseTarget(t glTarget) error {
	r.Call("deleteFramebuffer", t.fbo)
	r.Call("deleteRenderbuffer", t.depth)
	return r.deleteTexture(t.color)
}

func (r *glViewer) newTarget(view *RenderTexture) (glTarget, error) {
	t := glTarget{r.Call("createFramebuffer"), r.Call("createTexture"), r.Call("createRenderbuffer")}
	r.Call("bindFramebuffer", framebuffer, t.fbo)
	r.Call("activeTexture", texture0)
	r.Call("bindTexture", texture2D, t.color)
	r.configure2D(0x2601)
	r.Call("texImage2D", texture2D, 0, rgba, view.width, view.height, 0, rgba, unsignedByte, js.Null())
	r.Call("framebufferTexture2D", framebuffer, 0x8ce0, texture2D, t.color, 0)
	r.Call("bindTexture", texture2D, js.Null())
	r.Call("bindRenderbuffer", 0x8d41, t.depth)
	r.Call("renderbufferStorage", 0x8d41, 0x81a6, view.width, view.height)
	r.Call("framebufferRenderbuffer", framebuffer, 0x8d00, 0x8d41, t.depth)
	if r.Call("checkFramebufferStatus", framebuffer).Int() != 0x8cd5 {
		r.releaseTarget(t)
		return glTarget{}, errors.New("scene3d: incomplete camera framebuffer")
	}
	return t, nil
}

func (r *glViewer) camera(c *Camera, vp Mat4, w, h int) {
	r.Call("uniform2f", r.uniforms["viewportSize"], w, h)
	r.setMatrix("vp", vp)
	r.setMatrix("view", c.view())
	r.setVec("eye", c.Position)
	var ortho Vec3
	if c.OrthoHeight > 0 {
		f, _, _ := c.basis()
		ortho = f.Mul(-1)
	}
	r.setVec("orthoView", ortho)
}

func (r *glViewer) feeds(s *Scene) error {
	if !r.hasFeeds {
		return nil
	}
	// Skip screens in secondary views so no pass samples its own attachment.
	r.secondaryView = true
	defer func() { r.secondaryView = false; r.Call("bindFramebuffer", framebuffer, js.Null()) }()
	for _, b := range r.queue {
		view := b.mat.View
		if view == nil {
			continue
		}
		if e := r.targets[view]; e != nil && e.used {
			continue
		}
		target, err := r.targets.get(view, r.newTarget)
		if err != nil {
			return err
		}
		r.Call("bindFramebuffer", framebuffer, target.fbo)
		r.Call("viewport", 0, 0, view.width, view.height)
		r.Call("clear", 0x4100)
		c := view.Camera
		r.camera(c, c.projection(float32(view.width)/float32(view.height), false).Mul4(c.view()), view.width, view.height)
		if err := r.draw(false); err != nil {
			return err
		}
		for _, batch := range r.queue {
			if batch.mat.View == nil && batch.mat.Transmission == 0 {
				s.stats.Draws++
			}
		}
	}
	return nil
}

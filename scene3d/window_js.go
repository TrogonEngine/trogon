//go:build !scene3d_webgpu

package scene3d

import (
	"errors"
	"syscall/js"
)

func (a *App) run(update func(float32)) error {
	win := js.Global()
	canvas := win.Get("document").Call("querySelector", a.Canvas)
	if !canvas.Truthy() {
		return errors.New("scene3d: missing canvas")
	}
	r, err := openGL(canvas)
	if err != nil {
		return err
	}
	defer r.close()
	unbind := a.bind(canvas)
	defer unbind()
	// Yield the JS event loop before running user code. A frame callback may
	// load a URL, which needs the browser to resolve a promise.
	frames := make(chan float64, 1)
	tick := js.FuncOf(func(_ js.Value, args []js.Value) any { frames <- args[0].Float(); return nil })
	defer tick.Release()
	last := float64(0)
	advance := func(now float64) {
		if last == 0 {
			last = now
		}
		if update != nil {
			update(float32(max(0, min(100, now-last)) / 1000))
		}
		last = now
	}
	// makeXRCompatible may move the context to a different adapter.
	// Resources from a lost context must be rebuilt, never reused.
	lost := false
	onLoss := js.FuncOf(func(_ js.Value, args []js.Value) any {
		args[0].Call("preventDefault")
		lost = true
		return nil
	})
	var restoreErr error
	onRestore := js.FuncOf(func(_ js.Value, args []js.Value) any {
		next, e := openGL(canvas)
		restoreErr = e
		if e == nil {
			*r = *next
		}
		lost = false
		a.Invalidate()
		return nil
	})
	canvas.Call("addEventListener", "webglcontextlost", onLoss)
	canvas.Call("addEventListener", "webglcontextrestored", onRestore)
	defer func() {
		canvas.Call("removeEventListener", "webglcontextlost", onLoss)
		canvas.Call("removeEventListener", "webglcontextrestored", onRestore)
		onLoss.Release()
		onRestore.Release()
	}()
	xr := xrRenderer{app: a, renderer: r, advance: advance}
	bridge := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) != 1 {
			return nil
		}
		if args[0].Get("op").String() == "end" {
			last = 0
		}
		if (lost || restoreErr != nil) && args[0].Get("op").String() != "end" {
			return "WebGL context unavailable"
		}
		return xr.receive(args[0])
	})
	canvas.Set("trogonXR", bridge)
	defer func() { canvas.Set("trogonXR", js.Undefined()); bridge.Release() }()
	a.Invalidate()
	var previous Camera
	var inputs ShaderInputs
	for !a.closed {
		win.Call("requestAnimationFrame", tick)
		now := <-frames
		if restoreErr != nil {
			return restoreErr
		}
		// WebGL may report a loss one frame before the DOM event is
		// dispatched. Keep the listeners alive through that interval.
		if xr.active || lost || r.Call("isContextLost").Bool() {
			continue
		}
		advance(now)
		if a.closed {
			break
		}
		ratio := min(2, win.Get("devicePixelRatio").Float())
		w := int(float64(canvas.Get("clientWidth").Int()) * ratio)
		h := int(float64(canvas.Get("clientHeight").Int()) * ratio)
		if w <= 0 || h <= 0 {
			continue
		}
		if canvas.Get("width").Int() != w {
			canvas.Set("width", w)
			a.Invalidate()
		}
		if canvas.Get("height").Int() != h {
			canvas.Set("height", h)
			a.Invalidate()
		}
		a.scene.syncCamera()
		if a.OnDemand && !a.dirty && previous == a.scene.Camera && inputs == a.scene.Shaders {
			continue
		}
		previous, inputs, a.dirty = a.scene.Camera, a.scene.Shaders, false
		a.updateHandles()
		if err := r.frame(a.Scene(), w, h); err != nil {
			if r.Call("isContextLost").Bool() {
				continue
			}
			return err
		}
	}
	return nil
}

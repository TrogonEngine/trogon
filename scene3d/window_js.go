//go:build !scene3d_webgpu

package scene3d

import (
	"errors"
	"math"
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
	for !a.closed {
		win.Call("requestAnimationFrame", tick)
		now := <-frames
		if last == 0 {
			last = now
		}
		if update != nil {
			update(float32(min(100, now-last) / 1000))
		}
		last = now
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
		}
		if canvas.Get("height").Int() != h {
			canvas.Set("height", h)
		}
		if err := r.frame(a.Scene(), w, h); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) bind(canvas js.Value) func() {
	listeners := map[string]js.Func{}
	style := canvas.Get("style")
	oldTouch := style.Get("touchAction")
	style.Set("touchAction", "none")
	on := func(name string, fn func(js.Value)) {
		f := js.FuncOf(func(_ js.Value, args []js.Value) any { fn(args[0]); return nil })
		canvas.Call("addEventListener", name, f, map[string]any{"passive": false})
		listeners[name] = f
	}
	points := map[int]Vec2{}
	var start Vec2
	var moved, pan bool
	xy := func(e js.Value) Vec2 {
		return Vec2{float32(e.Get("clientX").Float()), float32(e.Get("clientY").Float())}
	}
	on("contextmenu", func(e js.Value) { e.Call("preventDefault") })
	on("pointerdown", func(e js.Value) {
		id := e.Get("pointerId").Int()
		canvas.Call("setPointerCapture", id)
		points[id] = xy(e)
		pan = e.Get("button").Int() != 0
		start, moved = points[id], pan || len(points) > 1
	})
	on("pointermove", func(e js.Value) {
		id := e.Get("pointerId").Int()
		prev, ok := points[id]
		if !ok {
			return
		}
		p := xy(e)
		points[id] = p
		moved = moved || p.Sub(start).LenSqr() > 16
		c := a.orbit
		if c == nil {
			return
		}
		delta := p.Sub(prev)
		h := float32(max(1, canvas.Get("clientHeight").Int()))
		if len(points) == 2 {
			for other, q := range points {
				if id != other {
					c.Zoom(prev.Sub(q).Len() / max(1, p.Sub(q).Len()))
					c.Pan(delta[0]/(2*h), delta[1]/(2*h))
				}
			}
		} else if pan {
			c.Pan(delta[0]/h, delta[1]/h)
		} else {
			c.Orbit(-delta[0]*.008, delta[1]*.008)
		}
	})
	on("pointerup", func(e js.Value) {
		id := e.Get("pointerId").Int()
		if _, ok := points[id]; !ok {
			return
		}
		delete(points, id)
		if !moved && len(points) == 0 {
			rect := canvas.Call("getBoundingClientRect")
			pos := xy(e)
			a.click(pos[0]-float32(rect.Get("left").Float()), pos[1]-float32(rect.Get("top").Float()), float32(rect.Get("width").Float()), float32(rect.Get("height").Float()))
		}
	})
	on("lostpointercapture", func(e js.Value) { delete(points, e.Get("pointerId").Int()) })
	on("wheel", func(e js.Value) {
		if a.orbit == nil {
			return
		}
		e.Call("preventDefault")
		dy := e.Get("deltaY").Float()
		switch e.Get("deltaMode").Int() {
		case 1:
			dy *= 16
		case 2:
			dy *= 600
		}
		a.orbit.Zoom(float32(math.Exp(.001 * max(-500, min(500, dy)))))
	})
	return func() {
		style.Set("touchAction", oldTouch)
		for name, f := range listeners {
			canvas.Call("removeEventListener", name, f)
			f.Release()
		}
	}
}

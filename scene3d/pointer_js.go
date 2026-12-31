package scene3d

import (
	"errors"
	"math"
	"syscall/js"
)

// Feed both browser renderers the original pointer events. Sampling only
// the latest fixed-tick state can coalesce a short drag into one click.
func (a *App) bindBrowser() (func(), error) {
	canvas := js.Global().Get("document").Call("querySelector", a.Canvas)
	if !canvas.Truthy() {
		return nil, errors.New("scene3d: missing canvas")
	}
	return a.bind(canvas), nil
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
	ndc := func(p Vec2) (float32, float32, float32) {
		rect := canvas.Call("getBoundingClientRect")
		w, h := float32(max(1, rect.Get("width").Float())), float32(max(1, rect.Get("height").Float()))
		return 2*(p[0]-float32(rect.Get("left").Float()))/w - 1, 1 - 2*(p[1]-float32(rect.Get("top").Float()))/h, w / h
	}
	on("pointerdown", func(e js.Value) {
		id := e.Get("pointerId").Int()
		canvas.Call("setPointerCapture", id)
		points[id] = xy(e)
		pan = e.Get("button").Int() != 0
		start, moved = points[id], pan || len(points) > 1
		if len(points) > 1 {
			a.endTransform(true)
		} else if !pan && a.gizmo != nil {
			a.beginTransform(ndc(start))
		}
	})
	on("pointermove", func(e js.Value) {
		id := e.Get("pointerId").Int()
		prev, ok := points[id]
		if !ok {
			return
		}
		p := xy(e)
		points[id] = p
		if a.gizmo != nil && a.moveTransform(ndc(p)) {
			moved = true
			return
		}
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
		if a.endTransform(false) {
			return
		}
		if !moved && len(points) == 0 {
			rect := canvas.Call("getBoundingClientRect")
			pos := xy(e)
			a.click(pos[0]-float32(rect.Get("left").Float()), pos[1]-float32(rect.Get("top").Float()), float32(rect.Get("width").Float()), float32(rect.Get("height").Float()))
		}
	})
	on("lostpointercapture", func(e js.Value) { delete(points, e.Get("pointerId").Int()); a.endTransform(true) })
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

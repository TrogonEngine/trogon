package main

import (
	"bytes"
	"fmt"
	"strconv"
	"syscall/js"

	"github.com/trogonengine/trogon/scene3d"
)

func (v *viewer) start() error {
	win := js.Global()
	doc := win.Get("document")
	el := func(id string) js.Value { return doc.Call("getElementById", id) }
	canvas := el("view")
	v.app.Canvas = "#view"
	status := func(message string) { el("status").Set("textContent", message) }
	var cleanup []func()
	defer func() {
		for _, fn := range cleanup {
			fn()
		}
	}()
	listen := func(id, event string, fn func(js.Value)) {
		node := el(id)
		f := js.FuncOf(func(_ js.Value, _ []js.Value) any { fn(node); return nil })
		node.Call("addEventListener", event, f)
		cleanup = append(cleanup, func() { node.Call("removeEventListener", event, f); f.Release() })
	}
	selected := func(o *object) {
		v.selected = o
		enabled := o != nil && o.Material != nil
		el("surface").Set("disabled", !enabled)
		if !enabled {
			el("selection").Set("textContent", "Select a part")
			return
		}
		name := o.Name
		if name == "" {
			name = "Mesh"
		}
		el("selection").Set("textContent", name)
		el("rough").Set("value", o.Material.Roughness)
		el("metal").Set("value", o.Material.Metallic)
		el("paint").Set("value", fmt.Sprintf("#%06x", o.Material.Hex()))
	}
	v.app.OnPick = selected
	info := func() {
		var triangles, count int
		v.model.Visit(func(o *object) {
			if o.Geometry != nil {
				triangles += o.Geometry.Triangles()
				count++
				if v.selected == nil {
					selected(o)
				}
			}
		})
		noun := "meshes"
		if count == 1 {
			noun = "mesh"
		}
		status(fmt.Sprintf("%d %s · %d triangles", count, noun, triangles))
	}
	listen("scene", "change", func(node js.Value) {
		fn := map[string]func() *object{"radio": radio, "vases": vessels, "knot": knot, "grid": grid, "columns": columns}[node.Get("value").String()]
		if fn != nil {
			v.show(fn())
			info()
		}
	})
	listen("reset", "click", func(js.Value) { v.reset() })
	listen("spin", "click", func(b js.Value) {
		v.spin = !v.spin
		b.Call("setAttribute", "aria-pressed", strconv.FormatBool(v.spin))
	})
	for _, id := range []string{"rough", "metal", "paint"} {
		listen(id, "input", func(node js.Value) {
			if v.selected == nil {
				return
			}
			m := *v.selected.Material
			switch id {
			case "rough":
				m.Roughness = float32(node.Get("valueAsNumber").Float())
			case "metal":
				m.Metallic = float32(node.Get("valueAsNumber").Float())
			case "paint":
				hex, _ := strconv.ParseUint(node.Get("value").String()[1:], 16, 32)
				alpha := m.Base[3]
				m.Base = scene3d.RGB(uint32(hex))
				m.Base[3] = alpha
			}
			v.selected.Material = &m
		})
	}
	listen("file", "change", func(node js.Value) {
		files := node.Get("files")
		if files.Length() == 0 {
			return
		}
		f := files.Index(0)
		node.Set("value", "")
		if f.Get("size").Float() > 64<<20 {
			status("Choose a file smaller than 64 MiB")
			return
		}
		reader := win.Get("FileReader").New()
		var done js.Func
		done = js.FuncOf(func(_ js.Value, _ []js.Value) any {
			defer done.Release()
			if reader.Get("error").Truthy() {
				status("Could not read file")
				return nil
			}
			b := win.Get("Uint8Array").New(reader.Get("result"))
			data := make([]byte, b.Get("length").Int())
			js.CopyBytesToGo(data, b)
			o, err := scene3d.DecodeGLB(data)
			if err != nil {
				status(err.Error())
				return nil
			}
			v.show(o)
			info()
			el("scene").Set("value", "imported")
			el("imported").Set("textContent", f.Get("name").String())
			return nil
		})
		reader.Set("onloadend", done)
		reader.Call("readAsArrayBuffer", f)
	})
	listen("save", "click", func(js.Value) {
		var buf bytes.Buffer
		if err := v.model.WriteGLB(&buf); err != nil {
			status(err.Error())
			return
		}
		data := win.Get("Uint8Array").New(buf.Len())
		js.CopyBytesToJS(data, buf.Bytes())
		url := win.Get("URL")
		href := url.Call("createObjectURL", win.Get("Blob").New([]any{data}))
		link := doc.Call("createElement", "a")
		link.Set("href", href)
		link.Set("download", "trogon.glb")
		link.Call("click")
		url.Call("revokeObjectURL", href)
	})
	if path := win.Get("URLSearchParams").New(win.Get("location").Get("search")).Call("get", "hdr"); path.Truthy() {
		if err := v.app.Scene().Environment(path.String()); err != nil {
			return err
		}
	}
	if path := win.Get("URLSearchParams").New(win.Get("location").Get("search")).Call("get", "model"); path.Truthy() {
		o, err := v.app.Scene().LoadGLB(path.String())
		if err != nil {
			return err
		}
		v.show(o)
		el("scene").Set("value", "imported")
		el("imported").Set("textContent", "Imported model")
	}
	info()
	el("tools").Set("disabled", false)
	frames := 0
	elapsed := float32(0)
	return v.app.Run(func(dt float32) {
		ratio := float32(canvas.Get("clientWidth").Int()) / float32(max(1, canvas.Get("clientHeight").Int()))
		if ratio > 0 && ratio != v.aspect {
			v.aspect = ratio
			v.reset()
		}
		if v.spin {
			v.model.RotateY(dt * .6)
		}
		frames++
		elapsed += dt
		if elapsed > .5 {
			el("fps").Set("textContent", fmt.Sprintf("%.0f fps", float32(frames)/elapsed))
			frames = 0
			elapsed = 0
		}
	})
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"strings"
	"syscall/js"

	"github.com/trogonengine/trogon/graphics/scene3d"
)

func (v *viewer) start() error {
	win := js.Global()
	doc := win.Get("document")
	el := func(id string) js.Value { return doc.Call("getElementById", id) }
	canvas := el("view")
	v.app.Canvas = "#view"
	v.app.OnDemand = true
	status := func(message string) { el("status").Set("textContent", message) }
	var cleanup []func()
	defer func() {
		for _, fn := range cleanup {
			fn()
		}
	}()
	listen := func(id, event string, fn func(js.Value)) {
		node := el(id)
		f := js.FuncOf(func(_ js.Value, _ []js.Value) any { fn(node); v.app.Invalidate(); return nil })
		node.Call("addEventListener", event, f)
		cleanup = append(cleanup, func() { node.Call("removeEventListener", event, f); f.Release() })
	}
	selected := func(o *object) {
		v.selected = o
		v.app.TransformControls(o, scene3d.TransformMode(el("mode").Get("value").String()))
		enabled := o != nil && o.Material != nil
		el("surface").Set("disabled", !enabled)
		screen := enabled && o.Geometry != nil && o.Geometry.Primitive() != scene3d.TriangleList
		el("widthPanel").Set("hidden", !screen)
		el("rough").Get("parentElement").Set("hidden", screen)
		el("metal").Get("parentElement").Set("hidden", screen)
		if screen {
			size, label := o.Material.LineWidth, "Line width"
			if o.Geometry.Points() > 0 {
				size, label = o.Material.PointSize, "Point size"
				if size == 0 {
					size = 4
				}
			} else if size == 0 {
				size = 2
			}
			el("widthLabel").Set("textContent", label)
			el("stroke").Set("max", max(24, size))
			el("stroke").Set("value", size)
			el("pixels").Set("textContent", fmt.Sprintf("%g px", size))
		}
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
	listen("mode", "change", func(node js.Value) {
		v.app.TransformControls(v.selected, scene3d.TransformMode(node.Get("value").String()))
	})
	seek, play := el("seek"), el("play")
	syncPlayback := func() {
		if m := v.model.Mixer; m != nil {
			seek.Set("value", m.Time())
			label := "Play"
			if m.Playing() {
				label = "Pause"
			}
			if play.Get("textContent").String() != label {
				play.Set("textContent", label)
			}
		}
	}
	layerSelect, layerWeight, layerAdd := el("overlayClip"), el("overlayWeight"), el("overlayAdd")
	syncLayer := func() {
		m := v.model.Mixer
		if m == nil {
			return
		}
		clip := layerSelect.Get("selectedIndex").Int()
		weight, additive := float32(0), false
		for _, l := range m.Layers() {
			if l.Clip == clip {
				weight, additive = l.Weight, l.Additive
				break
			}
		}
		layerWeight.Set("value", weight)
		layerAdd.Set("checked", additive)
		el("overlayValue").Set("textContent", fmt.Sprintf("%.0f%%", weight*100))
	}
	adjustLayer := func(js.Value) {
		if m := v.model.Mixer; m != nil {
			weight := float32(layerWeight.Get("valueAsNumber").Float())
			m.SetLayer(layerSelect.Get("selectedIndex").Int(), weight, layerAdd.Get("checked").Bool())
			el("overlayValue").Set("textContent", fmt.Sprintf("%.0f%%", weight*100))
		}
	}
	listen("overlayClip", "change", func(js.Value) { syncLayer() })
	listen("overlayWeight", "input", adjustLayer)
	listen("overlayAdd", "change", adjustLayer)
	listen("clip", "change", func(node js.Value) {
		if m := v.model.Mixer; m != nil {
			m.CrossFade(node.Get("selectedIndex").Int(), .24)
			seek.Set("max", m.Clips()[m.Current()].Duration)
		}
	})
	listen("loop", "change", func(node js.Value) {
		if m := v.model.Mixer; m != nil {
			m.Loop = node.Get("checked").Bool()
		}
	})
	listen("speed", "change", func(node js.Value) {
		if m := v.model.Mixer; m != nil {
			n, _ := strconv.ParseFloat(node.Get("value").String(), 32)
			m.Speed = float32(n)
		}
	})
	listen("play", "click", func(js.Value) {
		if m := v.model.Mixer; m != nil {
			if m.Playing() {
				m.Pause()
			} else if m.Speed < 0 && m.Time() == 0 || m.Speed > 0 && m.Time() == m.Clips()[m.Current()].Duration {
				m.Play(m.Current())
			} else {
				m.Resume()
			}
			syncPlayback()
		}
	})
	listen("seek", "input", func(node js.Value) {
		if m := v.model.Mixer; m != nil {
			m.Seek(float32(node.Get("valueAsNumber").Float()))
		}
	})
	camera := el("camera")
	syncCamera := func() {
		camera.Set("selectedIndex", v.cameraIndex)
		aspect := v.app.Scene().Camera.Aspect
		canvas.Get("style").Call("setProperty", "--aspect", fmt.Sprint(aspect))
		canvas.Get("classList").Call("toggle", "fixed", aspect > 0)
		canvas.Get("classList").Call("toggle", "attached", v.cameraIndex != 0)
		el("ortho").Set("disabled", v.cameraIndex != 0)
		el("ortho").Set("checked", v.app.Scene().Camera.OrthoHeight > 0)
	}
	listen("camera", "change", func(node js.Value) {
		v.useCamera(node.Get("selectedIndex").Int())
		syncCamera()
	})
	listen("nodeLights", "change", func(node js.Value) { v.app.Scene().DisableNodeLights = !node.Get("checked").Bool() })
	inputs := shaderPanel{inputs: &v.app.Scene().Shaders, el: el}
	variant := el("variant")
	listen("variant", "change", func(node js.Value) {
		if err := v.model.Variants.Select(node.Get("selectedIndex").Int()); err != nil {
			status(err.Error())
			return
		}
		inputs.show(v.model)
		selected(v.selected)
	})
	var lastModel *object
	var study string
	info := func() {
		inputs.show(v.model)
		if v.model != lastModel {
			lastModel = v.model
			study = ""
			el("saveStudy").Set("disabled", true)
			el("texturePanel").Set("hidden", true)
			if api := win.Get("trogon"); api.Truthy() && api.Get("xr").Truthy() {
				api.Get("xr").Call("recenter")
			}
		}
		variant.Set("textContent", "")
		names := v.model.Variants.Names()
		el("variantPanel").Set("hidden", len(names) == 0)
		for _, name := range append([]string{"Original"}, names...) {
			opt := doc.Call("createElement", "option")
			opt.Set("textContent", name)
			variant.Call("appendChild", opt)
		}
		variant.Set("selectedIndex", v.model.Variants.Active())
		el("cameraPanel").Set("hidden", len(v.cameras) == 0)
		camera.Set("textContent", "")
		add := func(name string) {
			opt := doc.Call("createElement", "option")
			opt.Set("textContent", name)
			camera.Call("appendChild", opt)
		}
		add("Orbit")
		for i, n := range v.cameras {
			name := n.Lens.Name
			if name == "" {
				name = n.Name
			}
			if name == "" {
				name = fmt.Sprintf("Camera %d", i+1)
			}
			add(name)
		}
		syncCamera()
		el("nodeLights").Set("checked", !v.app.Scene().DisableNodeLights)
		var lights bool
		m := v.model.Mixer
		el("motion").Set("hidden", m == nil)
		layerSelect.Set("textContent", "")
		el("pose").Set("hidden", m == nil && !inputs.deforms)
		el("motionGLB").Set("hidden", !inputs.deforms)
		if m != nil {
			clip := el("clip")
			clip.Set("textContent", "")
			clips := m.Clips()
			for _, c := range clips {
				opt := doc.Call("createElement", "option")
				opt.Set("textContent", c.Name)
				clip.Call("appendChild", opt)
				layerSelect.Call("appendChild", opt.Call("cloneNode", true))
			}
			seek.Set("max", clips[m.Current()].Duration)
			el("loop").Set("checked", m.Loop)
			speed := fmt.Sprint(m.Speed)
			if speed == "0.5" {
				speed = ".5"
			}
			el("speed").Set("value", speed)
			clip.Set("selectedIndex", m.Current())
			layerSelect.Set("selectedIndex", (m.Current()+1)%len(clips))
			syncLayer()
			syncPlayback()
		}
		var triangles, points, lines, count int
		v.model.Visit(func(o *object) {
			lights = lights || o.Punctual != nil
			if o.Geometry != nil {
				triangles += o.Geometry.Triangles()
				points += o.Geometry.Points()
				lines += o.Geometry.Lines()
				count++
				if v.selected == nil {
					selected(o)
				}
			}
		})
		el("lightsPanel").Set("hidden", !lights)
		noun := "meshes"
		if count == 1 {
			noun = "mesh"
		}
		detail := fmt.Sprintf("%d %s", count, noun)
		if triangles != 0 {
			detail += fmt.Sprintf(" · %d triangles", triangles)
		}
		if lines != 0 {
			detail += fmt.Sprintf(" · %d lines", lines)
		}
		if points != 0 {
			detail += fmt.Sprintf(" · %d points", points)
		}
		el("stl").Set("disabled", triangles == 0)
		canvas.Get("classList").Call("toggle", "night", triangles == 0)
		status(detail)
	}
	var loader scene3d.Loader
	defer loader.Close()
	var pending <-chan scene3d.LoadResult
	var cancel context.CancelFunc
	// Retain the selected files only while a material-purpose switch can
	// reload them. A canceled or failed replacement leaves that source alive.
	type modelSource struct {
		url, title string
		blobs      map[string]string
	}
	var current, opening *modelSource
	var name, purpose, requested string
	menu := el("usdPurpose")
	release := func(src *modelSource) {
		if src != nil {
			for _, url := range src.blobs {
				win.Get("URL").Call("revokeObjectURL", url)
			}
		}
	}
	retain := func(src *modelSource, choice string, names []string) {
		if current != src {
			release(current)
		}
		current, purpose = src, choice
		menu.Set("textContent", "")
		el("purposePanel").Set("hidden", len(names) == 0)
		if len(names) == 0 {
			return
		}
		for _, key := range append([]string{""}, names...) {
			label := key
			switch key {
			case "":
				label = "All-purpose"
			case "preview":
				label = "Preview"
			case "full":
				label = "Full"
			}
			opt := doc.Call("createElement", "option")
			opt.Set("textContent", label)
			opt.Set("value", key)
			menu.Call("appendChild", opt)
		}
		menu.Set("value", purpose)
		if menu.Get("selectedIndex").Int() < 0 {
			purpose = ""
			menu.Set("selectedIndex", 0)
		}
	}
	stopLoad := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		pending = nil
		if opening != current {
			release(opening)
		}
		opening = nil
		menu.Set("disabled", false)
		menu.Set("value", purpose)
		el("usdPanel").Set("hidden", true)
		el("usdRoot").Set("textContent", "")
		el("cancel").Set("hidden", true)
	}
	defer func() { stopLoad(); release(current) }()
	load := func(src *modelSource, choice string) {
		opening, name, requested = src, src.title, choice
		menu.Set("disabled", true)
		loader.SetUSDOptions(scene3d.USDOptions{SubdivisionLevel: 2, MaterialPurpose: choice})
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		if src.blobs != nil {
			pending = loader.LoadBundle(ctx, src.url, path.Ext(name), src.blobs)
		} else {
			pending = loader.Load(ctx, src.url, "")
		}
		el("cancel").Set("hidden", false)
		status("Loading " + name)
	}
	listen("usdPurpose", "change", func(node js.Value) {
		if current != nil && opening == nil {
			load(current, node.Get("value").String())
		}
	})
	listen("cancel", "click", func(js.Value) { stopLoad(); info() })
	listen("scene", "change", func(node js.Value) {
		stopLoad()
		if o, ok := example(node.Get("value").String()); ok {
			retain(nil, "", nil)
			v.show(o)
			info()
		}
	})
	listen("reset", "click", func(js.Value) { v.useCamera(0); syncCamera(); v.reset() })
	listen("ortho", "change", func(node js.Value) {
		s := v.app.Scene()
		if node.Get("checked").Bool() {
			s.OrthographicCamera(4)
		} else {
			s.PerspectiveCamera(36)
		}
		v.reset()
	})
	listen("shadows", "change", func(node js.Value) { v.app.Scene().Sun.Shadows = node.Get("checked").Bool() })
	listen("spin", "click", func(b js.Value) {
		v.spin = !v.spin
		b.Call("setAttribute", "aria-pressed", strconv.FormatBool(v.spin))
	})
	for _, id := range []string{"rough", "metal", "paint", "stroke"} {
		listen(id, "input", func(node js.Value) {
			if v.selected == nil {
				return
			}
			m := *v.selected.Material
			switch id {
			case "stroke":
				size := float32(node.Get("valueAsNumber").Float())
				if v.selected.Geometry.Points() > 0 {
					m.PointSize = size
				} else {
					m.LineWidth = size
				}
				el("pixels").Set("textContent", fmt.Sprintf("%g px", size))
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
	listen("usdRoot", "change", func(node js.Value) {
		key := node.Get("value").String()
		if opening == nil || pending != nil {
			return
		}
		if url, ok := opening.blobs[key]; ok {
			el("usdPanel").Set("hidden", true)
			opening.url, opening.title = url, key
			load(opening, "")
		}
	})
	listen("file", "change", func(node js.Value) {
		files := node.Get("files")
		if files.Length() == 0 {
			return
		}
		defer node.Set("value", "")
		var main string
		var layers []string
		var size float64
		selected := map[string]js.Value{}
		for i := 0; i < files.Length(); i++ {
			f := files.Index(i)
			key := f.Get("name").String()
			size += f.Get("size").Float()
			if size > 64<<20 {
				status("Choose a model with resources totaling at most 64 MiB")
				return
			}
			if _, ok := selected[key]; ok {
				status("Choose files with unique names")
				return
			}
			selected[key] = f
			lower := strings.ToLower(key)
			switch path.Ext(lower) {
			case ".usd", ".usda", ".usdc":
				layers = append(layers, key)
			case ".glb", ".gltf", ".fbx", ".usdz", ".obj", ".ply", ".stl":
				if main != "" {
					status("Choose one model at a time")
					return
				}
				main = key
			}
		}
		if len(layers) != 0 {
			if main != "" {
				status("Choose one model at a time")
				return
			}
			main = layers[0]
		}
		if main == "" {
			status("Include a GLB, glTF, USD, USDZ, FBX, OBJ, PLY or STL model")
			return
		}
		stopLoad()
		opening = &modelSource{blobs: map[string]string{}}
		for key, file := range selected {
			opening.blobs[key] = win.Get("URL").Call("createObjectURL", file).String()
		}
		if len(layers) > 1 {
			menu.Set("disabled", true)
			root := el("usdRoot")
			for _, key := range append([]string{""}, layers...) {
				opt := doc.Call("createElement", "option")
				opt.Set("value", key)
				if key == "" {
					key = "Choose a layer…"
					opt.Set("disabled", true)
				}
				opt.Set("textContent", key)
				root.Call("appendChild", opt)
			}
			root.Set("selectedIndex", 0)
			el("usdPanel").Set("hidden", false)
			el("cancel").Set("hidden", false)
			status("Choose the USD root layer")
			root.Call("focus")
			return
		}
		opening.url, opening.title = opening.blobs[main], main
		load(opening, "")
	})
	encode := func(format string) (js.Value, error) {
		var glb glbWriter
		var output []byte
		var err error
		switch format {
		case "scene":
			output, err = saveStudy(study, v.model, v.app.Scene().Shaders)
		case "motionGLB":
			err = v.model.WriteVertexAnimationGLB(&glb, 4, 96)
		case "glb":
			err = loader.Export(v.model, format, &glb)
		case "pose":
			err = v.model.WriteGLB(&glb)
		default:
			var buf bytes.Buffer
			if format == "motionGLTF" {
				err = v.model.WriteVertexAnimationGLTF(&buf, 4, 96)
			} else {
				err = loader.Export(v.model, format, &buf)
			}
			output = buf.Bytes()
		}
		if err != nil {
			return js.Undefined(), err
		}
		if format == "glb" || format == "motionGLB" || format == "pose" {
			return glb.result()
		}
		data := win.Get("Uint8Array").New(len(output))
		js.CopyBytesToJS(data, output)
		return data, nil
	}
	save := func(format string) {
		data, err := encode(format)
		if err != nil {
			status(err.Error())
			return
		}
		name := "trogon." + format
		if format == "motionGLB" {
			name = "trogon-motion.glb"
		}
		if format == "pose" {
			name = "trogon-pose.glb"
		}
		url := win.Get("URL")
		href := url.Call("createObjectURL", win.Get("Blob").New([]any{data}))
		link := doc.Call("createElement", "a")
		link.Set("href", href)
		link.Set("download", name)
		// WebKit schedules the download after the click handler returns.
		link.Set("hidden", true)
		doc.Get("body").Call("appendChild", link)
		link.Call("click")
		link.Call("remove")
		win.Call("setTimeout", url.Get("revokeObjectURL").Call("bind", url, href), 5000)
	}
	listen("saveStudy", "click", func(js.Value) { save("scene") })
	listen("save", "click", func(js.Value) { save("glb") })
	for _, format := range []string{"motionGLB", "pose", "gltf", "usda", "usdz", "obj", "ply", "stl"} {
		listen(format, "click", func(js.Value) { save(format) })
	}
	if path := win.Get("URLSearchParams").New(win.Get("location").Get("search")).Call("get", "hdr"); path.Truthy() {
		if err := v.app.Scene().Environment(path.String()); err != nil {
			return err
		}
	}
	if path := win.Get("URLSearchParams").New(win.Get("location").Get("search")).Call("get", "model"); path.Truthy() {
		load(&modelSource{url: path.String(), title: "Imported model"}, "")
	}
	info()
	el("tools").Set("disabled", false)
	api := win.Get("Object").New()
	expose := func(name string, fn func([]js.Value) any) {
		f := js.FuncOf(func(_ js.Value, args []js.Value) any { return fn(args) })
		api.Set(name, f)
		cleanup = append(cleanup, func() { f.Release() })
	}
	inputs.bind(listen, expose)
	expose("layer", func(args []js.Value) any {
		m := v.model.Mixer
		if len(args) != 3 || m == nil || !m.SetLayer(args[0].Int(), float32(args[1].Float()), args[2].Bool()) {
			return false
		}
		layerSelect.Set("selectedIndex", args[0].Int())
		syncLayer()
		return true
	})
	expose("draw", func(args []js.Value) any {
		if len(args) != 1 {
			return "Expected a scene description"
		}
		o, effects, err := parseRecipe(args[0].String())
		if err != nil {
			return err.Error()
		}
		stopLoad()
		retain(nil, "", nil)
		v.show(o)
		v.app.Scene().Effects = effects.Effects
		v.app.Scene().Shaders = effects.shaders
		v.reset()
		el("scene").Set("value", "imported")
		label := o.Name
		if label == "" {
			label = "Playground"
		}
		el("imported").Set("textContent", label)
		info()
		study = args[0].String()
		el("saveStudy").Set("disabled", false)
		return ""
	})
	expose("load", func(args []js.Value) any {
		if len(args) > 0 {
			stopLoad()
			choice := ""
			if len(args) > 1 && args[1].Type() == js.TypeObject {
				if val := args[1].Get("materialPurpose"); val.Type() == js.TypeString {
					choice = val.String()
				}
			}
			load(&modelSource{url: args[0].String(), title: "Imported model"}, choice)
		}
		return nil
	})
	expose("encode", func(args []js.Value) any {
		if len(args) != 1 || args[0].Type() != js.TypeString {
			return "Expected an export format"
		}
		data, err := encode(args[0].String())
		if err != nil {
			return err.Error()
		}
		return data
	})
	expose("stats", func([]js.Value) any {
		data, _ := json.Marshal(v.app.Scene().Stats())
		return win.Get("JSON").Call("parse", string(data))
	})
	expose("intersect", func(args []js.Value) any {
		// connectTrogon validates the options and flattens the coordinates.
		if len(args) != 8 && len(args) != 12 {
			return nil
		}
		f := func(i int) float32 { return float32(args[i].Float()) }
		r := scene3d.Raycaster{
			Near: f(0), Far: f(1), Layers: uint32(args[2].Float()),
			PointThreshold: f(3), LineThreshold: f(4), Limit: args[5].Int(),
		}
		if r.Limit < 1 || r.Limit > 4096 {
			return nil
		}
		var hits []scene3d.Hit
		if len(args) == 8 {
			hits = r.Intersect(v.app.Scene(), f(6), f(7), v.aspect, nil)
		} else {
			hits = r.IntersectRay(v.app.Scene(), scene3d.Vec3{f(6), f(7), f(8)}, scene3d.Vec3{f(9), f(10), f(11)}, nil)
		}
		result := make([]any, len(hits))
		for i, h := range hits {
			result[i] = h.JSValue()
		}
		return result
	})
	expose("orbit", func(args []js.Value) any {
		if len(args) == 2 && args[0].Type() == js.TypeNumber && args[1].Type() == js.TypeNumber {
			if v.cameraIndex != 0 {
				v.useCamera(0)
				syncCamera()
			}
			v.app.Scene().Camera.Orbit(float32(args[0].Float()), float32(args[1].Float()))
		}
		return nil
	})
	win.Call("connectTrogon", api)
	defer win.Set("trogon", js.Undefined())
	var lastFrame uint64
	elapsed := float32(0)
	return v.app.Run(func(dt float32) {
		if pending != nil {
			select {
			case result := <-pending:
				if result.Err != nil {
					stopLoad()
					status(result.Err.Error())
				} else {
					reload := current == opening
					if names := result.Model.USDMaterialPurposes; len(names) > 0 {
						retain(opening, requested, names)
					} else {
						if reload {
							opening = nil
						}
						retain(nil, "", nil)
					}
					stopLoad()
					if reload {
						v.reload(result.Model)
					} else {
						v.show(result.Model)
					}
					info()
					el("scene").Set("value", "imported")
					el("imported").Set("textContent", name)
				}
			default:
				p := loader.Progress()
				if p.Unknown == 0 && p.Bytes >= p.TotalBytes {
					status("Decoding " + name)
				} else {
					status(fmt.Sprintf("Loading %s · %d KiB", name, p.Bytes/1024))
				}
			}
		}
		ratio := float32(canvas.Get("clientWidth").Int()) / float32(max(1, canvas.Get("clientHeight").Int()))
		if ratio > 0 && ratio != v.aspect {
			v.aspect = ratio
			v.reset()
		}
		v.tick(dt)
		syncPlayback()
		elapsed += dt
		if elapsed > .5 {
			inputs.sync()
			stats := v.app.Scene().Stats()
			rate := fmt.Sprintf("%.0f fps", float32(stats.Frames-lastFrame)/elapsed)
			if lastFrame == stats.Frames {
				rate = "Idle · 0 fps"
			}
			el("fps").Set("textContent", rate)
			lastFrame = stats.Frames
			el("metrics").Set("textContent", fmt.Sprintf("%d draws · %d shadow draws\n%d instances · %d culled\n%d triangles\n%d lines · %d points\n%d B dynamic uploads", stats.Draws, stats.ShadowDraws, stats.Instances, stats.Culled, stats.Triangles, stats.Lines, stats.Points, stats.UploadBytes))
			elapsed = 0
		}
	})
}

// A material purpose can change how faces are split into meshes. Restore
// playback and the camera on the replacement, without retaining old nodes.
func (v *viewer) reload(o *object) {
	s := v.app.Scene()
	camera, idx, noLights := s.Camera, v.cameraIndex, s.DisableNodeLights
	prev := v.model.Mixer
	v.show(o)
	if m := o.Mixer; m != nil && prev != nil && m.Play(prev.Current()) {
		m.Speed, m.Loop = prev.Speed, prev.Loop
		m.Seek(prev.Time())
		if !prev.Playing() {
			m.Pause()
		}
	}
	s.DisableNodeLights = noLights
	if idx == 0 {
		s.Camera = camera
	} else {
		v.useCamera(idx)
	}
}

package studio

import (
	"fmt"
	"image"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Preview lighting is a view setting. It never writes into the preset or
// the scene, including when adjusting a light during an audition.
// Project the key direction into a front view of the unit sphere.
// Keep this on the UI layer so the mesh remains the only image upload.
func lightDirection(p painter, l meshLighting, cx, cy int) {
	key := l.light().key
	circle := func(x, y, r int, fill, edge uint32) { p.box(image.Rect(x-r, y-r, x+r, y+r), r, fill, edge) }
	circle(cx, cy, 43, theme.Coal, theme.Bevel)
	circle(cx, cy, 22, theme.Coal, theme.Seam)
	p.hline(cx-42, cx+42, cy, theme.Seam)
	p.vline(cx, cy-42, cy+42, theme.Seam)
	x := cx + int(math.Round(38*float64(key[0])))
	y := cy + int(math.Round(38*float64(key[1])))
	circle(x, y, 6, theme.Orange, theme.Orange)
	if key[2] < 0 {
		circle(x, y, 3, theme.Coal, theme.Coal)
	}
}

func (e *studio) paintLight(p painter, dock image.Rectangle) {
	c := &e.char
	l := c.mesh.lighting.settings()
	x, z := dock.Min.X+pad, dock.Max.X-pad
	m := (x + z) / 2
	y := p.panel(dock, "Lighting", "Preview only") + 14
	lightDirection(p, l, m, y+43)
	y += 94
	y = p.section(dock, y, "Key light", "")
	row := func(name, field, value string, share float64, change func(*meshLighting, float64), slide func(*meshLighting, float64), n number) {
		split := x + 76
		p.text(image.Rect(x, y, split, y+ctlH), name, theme.Small, theme.Soft, false)
		var pair [2]button
		for i, dir := range []int{-1, 1} {
			pair[i] = button{field: "light/" + field, step: dir, do: func() {
				next := c.mesh.lighting.settings()
				change(&next, float64(dir))
				next = next.settings()
				c.mesh.lighting = &next
			}}
		}
		p.stepNumber(image.Rect(split, y, z, y+ctlH), "", value, 0, &pair, n)
		y += ctlH
		e.paintViewSlider(p, image.Rect(x, y, z, y+16), share, button{name: name + " slider", field: "light/" + field + "/slider", value: value,
			do: func() {}, slide: func(dir int) { pair[(dir+1)/2].do() }}, func(share float64) {
			next := c.mesh.lighting.settings()
			slide(&next, share)
			next = next.settings()
			c.mesh.lighting = &next
		})
		y += 16
	}
	light := func(put func(*meshLighting, float64)) func(float64) error {
		return func(v float64) error {
			next := c.mesh.lighting.settings()
			put(&next, v)
			next = next.settings()
			c.mesh.lighting = &next
			return nil
		}
	}
	row("Yaw", "yaw", fmt.Sprintf("%+.1f°", l.yaw), (l.yaw+180)/360, func(s *meshLighting, d float64) { s.yaw += d * 10 },
		func(s *meshLighting, at float64) { s.yaw = min(179, math.Round(at*360)-180) },
		number{unit: "°", now: l.yaw, lo: -endless, hi: endless, set: light(func(s *meshLighting, v float64) { s.yaw = v })})
	row("Pitch", "pitch", fmt.Sprintf("%+.1f°", l.pitch), (l.pitch+90)/180, func(s *meshLighting, d float64) { s.pitch += d * 5 },
		func(s *meshLighting, at float64) { s.pitch = math.Round(at*180) - 90 },
		number{unit: "°", now: l.pitch, lo: -90, hi: 90, set: light(func(s *meshLighting, v float64) { s.pitch = v })})
	row("Ambient", "ambient", fmt.Sprintf("%.0f%%", l.ambient*100), l.ambient, func(s *meshLighting, d float64) { s.ambient = math.Round(s.ambient*100+d*5) / 100 },
		func(s *meshLighting, at float64) { s.ambient = math.Round(at*100) / 100 },
		number{unit: "%", now: l.ambient * 100, hi: 100, set: light(func(s *meshLighting, v float64) { s.ambient = v / 100 })})
	y = p.section(dock, y+6, "Presets", "")
	for i, choice := range []struct {
		name  string
		light meshLighting
	}{
		{"Default", defaultMeshLighting()}, {"Front", meshLighting{0, 10, .4}}, {"Side", meshLighting{68, 25, .28}}, {"Back", meshLighting{-145, 45, .3}},
	} {
		a, b := x, m-2
		if i%2 == 1 {
			a, b = m+2, z
		}
		p.button(image.Rect(a, y, b, y+ctlH), action{label: choice.name, primary: choice.light == l}, button{field: "light/" + choice.name, selected: choice.light == l, do: func() { c.mesh.lighting = &choice.light }})
		if i%2 == 1 {
			y += ctlH + 5
		}
	}
	p.button(image.Rect(x, dock.Max.Y-pad-ctlH, z, dock.Max.Y-pad), action{label: "Show morphs", key: "H"}, press(platform.KeyH, false))
}

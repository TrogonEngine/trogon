// Command gameui drives a HUD, pause and options with no editor or window.
// It writes the actual layouts and navigation traces as JSON for a host painter.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	ui "github.com/trogonengine/gameui"
)

func check(ok bool, format string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(format, args...))
	}
}
func must(err error) {
	if err != nil {
		panic(err)
	}
}

func hud(field string) *ui.Widget {
	return &ui.Widget{ID: "hud", Box: ui.Fill(0), Children: []*ui.Widget{
		{ID: "health", Use: "meter", Bind: map[string]string{"label": field}, Box: ui.Box{Offsets: ui.Rect{Left: 16, Top: 16, Right: 336, Bottom: 72}}},
	}}
}

func invalid(lib ui.Library) []string {
	var messages []string
	reject := func(err error, parts ...string) {
		check(err != nil, "accepted invalid input %v", parts)
		for _, s := range parts {
			check(strings.Contains(err.Error(), s), "missing %q in %v", s, err)
		}
		messages = append(messages, err.Error())
	}
	_, err := lib.Compile(hud("player.missing"), "player.hp")
	reject(err, "health", "player.missing")
	ref := func(name string) ui.Component {
		return ui.Component{Root: &ui.Widget{Children: []*ui.Widget{{ID: "child", Use: name, Box: ui.Fill(0)}}}}
	}
	_, err = ui.Library{"bag": ref("slot"), "slot": ref("bag")}.Compile(hud("player.hp"), "player.hp")
	reject(err, "bag -> slot -> bag")
	return messages
}

func menu(id ui.ID, ids ...ui.ID) *ui.Widget {
	root := &ui.Widget{ID: id, Box: ui.Fill(0)}
	for i, k := range ids {
		y := float64(i)*74 - 68
		root.Children = append(root.Children, &ui.Widget{
			ID: k, Use: "button", Bind: map[string]string{"label": string(k)}, Action: ui.Action(k),
			Box: ui.Box{Anchors: ui.Rect{Left: .5, Top: .5, Right: .5, Bottom: .5}, Offsets: ui.Rect{Left: -228, Top: y, Right: 228, Bottom: y + 62}},
		})
	}
	return root
}

type snapshot struct {
	Screen      string
	Focus       ui.ID
	Items       []ui.Item
	Unreachable []ui.ID
}

// Check the same four directions the keyboard and gamepad use. Focus()
// alone would hide controls that only Tab can reach.
func inspect(name string, focus ui.ID, frame *ui.Frame) snapshot {
	result := snapshot{Screen: name, Focus: focus, Items: slices.Collect(frame.Items())}
	seen := map[ui.ID]bool{focus: true}
	queue := []ui.ID{focus}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, key := range []ui.Button{ui.Left, ui.Right, ui.Up, ui.Down} {
			next := frame.Navigate(id, key)
			if next != "" && !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	for _, item := range result.Items {
		if item.Action != "" && !item.Disabled && !seen[item.ID] {
			result.Unreachable = append(result.Unreachable, item.ID)
		}
	}
	return result
}

func broken(lib ui.Library) snapshot {
	root := menu("pause", "resume", "options")
	// The second control is narrower but has exactly the same center.
	root.Children[1].Box = root.Children[0].Box
	root.Children[1].Box.Offsets.Left = -48
	root.Children[1].Box.Offsets.Right = 48
	screen, err := lib.Compile(root, "resume", "options")
	must(err)
	frame, err := screen.Layout(ui.Viewport{Width: 960, Height: 720, Scale: 1}, map[string]string{"resume": "[Resume gameplay]", "options": "[Game settings]"})
	must(err)
	return inspect("pause", "resume", frame)
}

type route struct {
	Width         int
	Device        string
	Reduced       bool
	Trace         []snapshot
	GameplayEdges int
}

type controls struct {
	device                             ui.Device
	name, pause, down, confirm, cancel string
}

func run(lib ui.Library, width int, device controls, reduced bool) route {
	out := route{Width: width, Device: device.name, Reduced: reduced}
	v := ui.Viewport{Width: float64(width), Height: 720, Scale: 1, Safe: ui.Insets{Left: 32, Top: 18, Right: 32, Bottom: 18}}
	values := map[string]string{"player.hp": "[Health 75 / 100]", "resume": "[Resume gameplay]", "options": "[Game settings]", "sound": "[Sound level 70%]", "captions": "[Dialogue captions on]"}
	layout := func(root *ui.Widget) *ui.Frame {
		s, err := lib.Compile(root, "player.hp", "resume", "options", "sound", "captions")
		must(err)
		f, err := s.Layout(v, values)
		must(err)
		return f
	}
	r := ui.NewRouter(ui.Options{Pause: "pause", ReducedMotion: reduced, Glide: 80 * time.Millisecond})
	must(r.Define(ui.Layer{Name: "hud"}, layout(hud("player.hp"))))
	for _, root := range []*ui.Widget{menu("pause", "resume", "options"), menu("settings", "sound", "captions")} {
		must(r.Define(ui.Layer{Name: string(root.ID), Modal: true, Open: 120 * time.Millisecond, Close: 120 * time.Millisecond}, layout(root)))
	}
	must(r.Push("hud"))
	snapshotAt := func(top string, id ui.ID) {
		check(r.Top() == top && r.Focused() == id, "wanted %s/%s got %s/%s", top, id, r.Top(), r.Focused())
		for view := range r.Layers() {
			if view.Name != top {
				continue
			}
			check(view.Open == 1, "layer %s still in motion", view.Name)
			if id != "" {
				item, ok := view.Frame.Lookup(id)
				check(ok && item.Bounds == view.Highlight, "highlight missed %q", id)
			}
			out.Trace = append(out.Trace, inspect(top, id, view.Frame))
		}
	}
	keys := ui.DefaultKeymap()
	press := func(code string, want ui.Action) {
		c := ui.Control{Device: device.device, Code: code}
		edge := func(phase ui.Phase) ui.Action {
			result := r.Handle(keys.Input(c, phase))
			if !result.Consumed {
				out.GameplayEdges++
			}
			return result.Event.Action
		}
		got := edge(ui.Press)
		check(got == want, "action %q wanted %q", got, want)
		switch got {
		case "options":
			must(r.Push("settings"))
		case "captions":
			values["captions"] = "[Dialogue captions off]"
			must(r.SetFrame("settings", layout(menu("settings", "captions", "sound"))))
		case "resume":
			r.Resume()
		}
		if !reduced {
			r.Advance(150 * time.Millisecond)
		}
		if code == device.confirm {
			check(edge(ui.Repeat) == "" && !r.Held(c), "repeat reached gameplay")
		}
		check(edge(ui.Release) == "", "release activated a control")
	}
	snapshotAt("hud", "")
	press(device.pause, "")
	check(r.Paused(), "not paused")
	snapshotAt("pause", "resume")
	press(device.down, "")
	snapshotAt("pause", "options")
	press(device.confirm, "options")
	snapshotAt("settings", "sound")
	press(device.down, "")
	snapshotAt("settings", "captions")
	press(device.confirm, "captions")
	snapshotAt("settings", "captions")
	changed := out.Trace[len(out.Trace)-1].Items[1]
	check(changed.ID == "captions" && changed.Text == "[Dialogue captions off]", "edited setting did not follow ID")
	press(device.cancel, "")
	snapshotAt("pause", "options")
	// Relayout both layers. The selected option changes position while the
	// HUD keeps its value and the router keeps focus by stable ID.
	old := out.Trace[len(out.Trace)-1].Items
	must(r.SetFrame("pause", layout(menu("pause", "options", "resume"))))
	must(r.SetFrame("hud", layout(hud("player.hp"))))
	snapshotAt("pause", "options")
	next := out.Trace[len(out.Trace)-1].Items
	check(old[2].ID == next[1].ID && old[2].Text == next[1].Text && old[2].Bounds != next[1].Bounds, "reorder lost identity")
	press(device.down, "")
	snapshotAt("pause", "resume")
	press(device.confirm, "resume")
	snapshotAt("hud", "")
	check(!r.Paused() && out.GameplayEdges == 0 && slices.Equal(out.Trace[0].Items, out.Trace[len(out.Trace)-1].Items), "gameplay leaked input or HUD changed")
	return out
}

func main() {
	lib := ui.Library{
		"meter":  {Params: []string{"label"}, Root: &ui.Widget{Children: []*ui.Widget{{ID: "value", Binding: "label", Box: ui.Fill(0)}}}},
		"button": {Params: []string{"label"}, Root: &ui.Widget{Binding: "label"}},
	}
	result := struct {
		Rejected []string
		Routes   []route
		Broken   snapshot
	}{Rejected: invalid(lib), Broken: broken(lib)}
	for _, w := range []int{960, 1280, 1680} {
		for _, d := range []controls{{ui.Keyboard, "keyboard", "Escape", "ArrowDown", "Enter", "Escape"}, {ui.Gamepad, "gamepad", "Start", "DPadDown", "A", "B"}} {
			for _, reduced := range []bool{false, true} {
				result.Routes = append(result.Routes, run(lib, w, d, reduced))
			}
		}
	}
	must(json.NewEncoder(os.Stdout).Encode(result))
}

package studio

import (
	"fmt"
	"image"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// A keyPreset gives commands the keys that people know from another program.
// Commands it does not name keep the keys of Studio. It is stored like keys
// that the user changed one by one.
type keyPreset struct {
	name, note string
	keys       map[string]chord
}

var keyPresets = func() []keyPreset {
	k := func(key platform.Key) chord { return chord{key: key} }
	ctrl := func(key platform.Key) chord { return chord{key: key, ctrl: true} }
	shift := func(key platform.Key) chord { return chord{key: key, shift: true} }
	both := func(key platform.Key) chord { return chord{key: key, ctrl: true, shift: true} }
	return []keyPreset{
		{name: "Trogon Studio", note: "The keys Studio comes with"},
		// G, R, S, Shift+A, Home and Space are the same in Blender and here.
		{name: "Blender", note: "Shift+D duplicates, X deletes, F3 searches commands", keys: map[string]chord{
			"scene.new":       ctrl(platform.KeyN),
			"add.marker":      both(platform.KeyN),
			"add.tile":        both(platform.KeyN),
			"character.line":  both(platform.KeyN),
			"edit.all":        k(platform.KeyA),
			"edit.duplicate":  shift(platform.KeyD),
			"edit.delete":     k(platform.KeyX),
			"edit.redo":       both(platform.KeyZ),
			"edit.history":    {key: platform.KeyZ, ctrl: true, alt: true},
			"help.commands":   k(platform.KeyF1 + 2),
			"tool.pivot":      k(platform.KeyComma),
			"tool.x":          shift(platform.KeyX),
			"tool.turn.graph": k(platform.KeyR),
			"graph.run":       k(platform.KeyT),
			"view.frame":      k(platform.KeyPeriod),
			"view.ortho":      k(platform.Key5),
			"play.step":       shift(platform.KeyRight),
		}},
		{name: "Unity", note: "W, E and R choose the handles, Ctrl+P plays", keys: map[string]chord{
			"scene.new":       ctrl(platform.KeyN),
			"add.marker":      both(platform.KeyN),
			"add.tile":        both(platform.KeyN),
			"add.player":      {key: platform.KeyP, alt: true},
			"character.line":  both(platform.KeyN),
			"edit.history":    ctrl(platform.KeyU),
			"help.commands":   ctrl(platform.KeyK),
			"tool.move":       k(platform.KeyW),
			"tool.turn":       k(platform.KeyE),
			"tool.turn.graph": k(platform.KeyE),
			"tool.scale":      k(platform.KeyR),
			"tool.pivot":      k(platform.KeyX),
			"tool.x":          shift(platform.KeyX),
			"graph.run":       k(platform.KeyT),
			"view.all":        k(platform.KeyA),
			"view.flat":       k(platform.Key2),
			"view.turnleft":   shift(platform.KeyQ),
			"view.turnright":  shift(platform.KeyE),
			"view.log":        both(platform.KeyC),
			"play.toggle":     ctrl(platform.KeyP),
			"play.pause":      both(platform.KeyP),
			"play.step":       {key: platform.KeyP, ctrl: true, alt: true},
		}},
	}
}()

// keyPreset is the preset in use, or -1 for keys of the user's own.
func (e *studio) keyPreset() int {
	now := e.options().Shortcuts
	for i, p := range keyPresets {
		if formatShortcuts(p.keys) == now {
			return i
		}
	}
	return -1
}

// useKeyPreset returns what went wrong, for the list to show.
func (e *studio) useKeyPreset(p keyPreset) string {
	if problem := e.changeShortcuts(formatShortcuts(p.keys), nil); problem != "" {
		return problem
	}
	e.status = "Shortcuts: " + p.name + "    /    Press ? to see them all"
	return ""
}

func (e *studio) openKeyPresets() {
	s := &sheet{name: "key-presets", rowHeight: 60, paintDetail: paintKeyPreset, title: "Shortcut presets", note: "Pick the keys you know. You can still change each one."}
	asked := -1 // the preset that waits for a second press
	s.rows = func(string) []sheetRow {
		var rows []sheetRow
		now := e.keyPreset()
		for i, p := range keyPresets {
			row := sheetRow{id: "preset/" + p.name, icon: "button", label: p.name, note: p.note, mark: i == now}
			if row.mark {
				row.icon = "check"
			}
			if e.apply == nil {
				row.off = "this Studio cannot store settings"
			}
			row.do = func() {
				if now < 0 && (asked != i || s.problem == "") {
					asked = i
					s.problem = fmt.Sprintf("This replaces the keys you changed (%d). Press %s again to do it", len(e.changedKeys()), p.name)
					return
				}
				asked = -1
				s.problem = e.useKeyPreset(p)
			}
			rows = append(rows, row)
		}
		return rows
	}
	s.foot = []popupItem{{action{icon: "search", label: "All shortcuts"}, e.openShortcuts}}
	e.showSheet(s)
	e.painted = image.Point{}
}

package studio

import (
	"fmt"
	"image"
	"maps"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/platform"
)

// matches reports whether every word of the query is in the text.
func matches(query, text string) bool {
	text = plainText(text)
	for word := range strings.FieldsSeq(plainText(query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

func commandIcon(c *command) string {
	switch c.id {
	case "scene.new", "add.open":
		return "add"
	case "scene.open", "project.open":
		return "assets"
	case "file.save":
		return "save"
	case "studio.settings", "project.settings":
		return "settings"
	case "edit.undo":
		return "undo"
	case "edit.redo":
		return "redo"
	case "help.shortcuts":
		return "button"
	case "help.tour":
		return "flag"
	case "help.docs":
		return "text"
	}
	switch c.group {
	case "Add":
		return "add"
	case "Edit":
		return "copy"
	case "Play":
		return "play"
	case "Move":
		return "move-tool"
	case "Objects":
		return "cube"
	case "Character":
		return "person"
	case "UI Design":
		return "screen"
	case "Rooms and graphs":
		return "hierarchy"
	case "View":
		return "eye"
	case "Tools", "Extensions":
		return "settings"
	case "Help":
		return "search"
	}
	return "scene-file"
}

// Group the unfiltered list in command-table order. The keyboard steps
// over headings and can still reach unavailable commands to read why.
func commandGroups(on, off []sheetRow) []sheetRow {
	var order []string
	groups := make(map[string][]sheetRow)
	for _, row := range on {
		group := row.note
		if groups[group] == nil {
			order = append(order, group)
		}
		groups[group] = append(groups[group], row)
	}
	var rows []sheetRow
	for _, group := range order {
		rows = append(rows, sheetRow{heading: true, label: group})
		rows = append(rows, groups[group]...)
	}
	if len(off) > 0 {
		rows = append(rows, sheetRow{heading: true, label: "Unavailable here"})
		rows = append(rows, off...)
	}
	return rows
}

// openCommands is the search over everything Studio can do.
func (e *studio) openCommands() {
	list := e.commandList()
	e.showSheet(&sheet{name: "commands", title: "Commands", ask: "Search commands or type a shortcut", rows: func(query string) []sheetRow {
		var on, off []sheetRow
		query = strings.TrimSpace(query)
		keyQuery := strings.ReplaceAll(plainText(query), " ", "")
		for i := range list {
			c := &list[i]
			if c.id == "help.commands" || c.id == "view.all.alt" {
				continue
			}
			key := e.keyLabel(c)
			if query != "" && !matches(query, e.both(c.label)+" "+e.both(c.group)) && !slices.Contains(strings.Fields(plainText(key)), keyQuery) {
				continue
			}
			row := sheetRow{id: c.id, icon: commandIcon(c), label: c.label, note: c.group, key: key, do: func() {
				e.closeSheet()
				e.runCommand(c)
			}}
			if err := e.whyOff(c); err != nil {
				row.off = err.Error()
				off = append(off, row)
			} else {
				on = append(on, row)
			}
		}
		if query == "" {
			return commandGroups(on, off)
		}
		return append(on, off...)
	}})
}

// openMainMenu lists the commands about the whole project. The top bar has
// no room for a button of each.
func (e *studio) openMainMenu() {
	list := e.commandList()
	e.showSheet(&sheet{name: "menu", title: "Studio menu", foot: e.menuFoot(), rows: func(string) []sheetRow {
		var rows []sheetRow
		for _, it := range [][2]string{
			{"scene.new", "add"}, {"scene.open", "assets"}, {"project.open", "scene-file"}, {"file.save", "save"},
			{"edit.history", "undo"}, {"files.history", "copy"}, {"view.assets", "cube"}, {"help.commands", "search"}, {"help.shortcuts", "button"}, {"help.tour", "flag"}, {"help.docs", "text"}, {"project.settings", "settings"}, {"studio.settings", "settings"},
		} {
			c := findCommand(list, it[0])
			if c.id == "view.assets" && !e.applies(c) {
				continue // the character view has no room for it
			}
			row := sheetRow{id: c.id, icon: it[1], label: c.label, key: e.keyLabel(c), do: func() {
				e.closeSheet()
				e.runCommand(c)
			}}
			if err := e.whyOff(c); err != nil {
				row.off = err.Error()
			}
			rows = append(rows, row)
		}
		return rows
	}})
}

// openShortcuts lists every key. A press on a row changes its key.
func (e *studio) openShortcuts() {
	s := &sheet{name: "shortcuts", title: "Shortcuts", ask: "Find a shortcut"}
	const hint = "Choose a row to change its key"
	s.note = hint
	list := e.commandList()
	var take []*command // who has the key that was pressed last
	var wanted chord
	stop := func() { s.listen, s.note, take = nil, hint, nil }
	change := func(c *command) {
		take = nil
		s.problem = ""
		s.note = "Press the new key for “" + c.label + "”. Backspace takes its key away, Esc cancels"
		s.listen = func(key chord) {
			s.problem = ""
			if key.key == platform.KeyEscape {
				stop()
				return
			}
			if key == (chord{key: platform.KeyBackspace}) {
				if s.problem = e.setShortcut(c, chord{}); s.problem == "" {
					stop()
				}
				return
			}
			if err := key.free(); err != nil {
				s.problem = sentence(err)
				return
			}
			others := e.keyHolders(list, c, key)
			if len(others) > 0 && (!slices.Equal(take, others) || wanted != key) {
				if slices.ContainsFunc(others, func(o *command) bool { return o.id == "play.toggle" }) {
					s.problem = "Play has " + key.String() + ". Give Play another key first"
					return
				}
				take, wanted = others, key
				s.problem = fmt.Sprintf("“%s” has %s. Press it again to take it", others[0].label, key)
				if n := len(others) - 1; n > 0 {
					s.problem = fmt.Sprintf("“%s” and %d more have %s. Press it again to take it", others[0].label, n, key)
				}
				return
			}
			if s.problem = e.setShortcut(c, key, others...); s.problem == "" {
				stop()
			}
		}
	}
	s.rows = func(query string) []sheetRow {
		var rows []sheetRow
		group := ""
		changed := e.changedKeys()
		add := func(title string, row sheetRow) {
			if title != group {
				group = title
				rows = append(rows, sheetRow{heading: true, label: title})
			}
			rows = append(rows, row)
		}
		for i := range list {
			c := &list[i]
			key := e.keyLabel(c)
			if !matches(query, e.both(c.label)+" "+e.both(c.group)+" "+key) {
				continue
			}
			row := sheetRow{id: c.id, label: c.label, key: key, do: func() { change(c) }}
			if c.where != everywhere && c.where != inScene {
				row.note = sentence(errorText(c.where.String()))
			}
			if key == "" {
				row.note = "No key"
			}
			if e.apply == nil {
				row.do = nil
			}
			if _, ok := changed[c.id]; ok {
				row.mark = true
				row.side = &popupItem{action{icon: "undo", label: "Reset"}, func() { stop(); s.problem = e.resetShortcut(list, c) }}
			}
			add(c.group, row)
		}
		for _, g := range fixedKeys {
			for _, k := range g.rows {
				if matches(query, e.both(k[0])+" "+e.both(k[1])+" "+e.both(g.group)) {
					add(g.group, sheetRow{label: k[1], key: k[0], dim: true})
				}
			}
		}
		s.foot = []popupItem{{action{icon: "button", label: "Presets"}, e.openKeyPresets}}
		if len(changed) > 0 {
			s.foot = append(s.foot, popupItem{action{icon: "undo", label: "Reset all"}, func() { stop(); s.problem = e.changeShortcuts("", nil) }})
		}
		return rows
	}
	if e.apply == nil {
		s.note = ""
	}
	e.showSheet(s)
}

// share reports whether a and b can meet in one view.
func (c *command) shares(o *command) bool {
	return c.where&o.where != 0 && c.graph*o.graph >= 0
}

// usedFunctionKeys are the function keys that a setting or a command has.
func (e *studio) usedFunctionKeys(s *Settings) []int {
	used := s.functionKeysSet()
	list := e.commandList()
	for i := range list {
		if n := e.keyOf(&list[i]).function(); n > 0 {
			used = append(used, n)
		}
	}
	return used
}

// keyHolders are the commands that key belongs to now, in the views where c
// works too. Each view can have one of its own.
func (e *studio) keyHolders(list []command, c *command, key chord) []*command {
	var holders []*command
	s := e.personal()
	for i := range list {
		o := &list[i]
		if o.id == c.id {
			continue
		}
		if o.shares(c) && e.keyOf(o) == key || o.fn != nil && key.function() != 0 && *o.fn(&s) == key.function() {
			holders = append(holders, o)
		}
	}
	return holders
}

// setShortcut gives key to c and takes it from its holders. It returns what
// went wrong, for the list to show.
func (e *studio) setShortcut(c *command, key chord, holders ...*command) string {
	if strings.ContainsAny(c.id, " |") {
		return "This command cannot have a key"
	}
	keys := maps.Clone(e.changedKeys())
	if keys == nil {
		keys = map[string]chord{}
	}
	s := e.personal()
	for _, holder := range holders {
		if holder.fn != nil && key.function() != 0 && *holder.fn(&s) == key.function() {
			*holder.fn(&s) = 0
		} else {
			keys[holder.id] = chord{}
		}
	}
	if n := key.function(); n > 0 && c.fn != nil {
		*c.fn(&s) = n // the same setting as on the Shortcuts page
		delete(keys, c.id)
	} else {
		keys[c.id] = key
	}
	if key.key == 0 && c.fn != nil && c.id != "play.toggle" {
		*c.fn(&s) = 0
	}
	if key == c.key {
		delete(keys, c.id)
	}
	return e.changeShortcuts(formatShortcuts(keys), &s)
}

// resetShortcut gives c its own key back. Whoever took that key loses it.
func (e *studio) resetShortcut(list []command, c *command) string {
	var holders []*command
	if c.key.key != 0 {
		holders = e.keyHolders(list, c, c.key)
	}
	return e.setShortcut(c, c.key, holders...)
}

func (e *studio) changeShortcuts(text string, s *Settings) string {
	if s == nil {
		all := e.personal()
		s = &all
	}
	s.Shortcuts = text
	e.change(*s)
	e.painted = image.Point{}
	if e.prefsFailed {
		return e.prefsMessage
	}
	return ""
}

// validateShortcuts refuses a file with keys that Studio cannot read and a
// function key with two meanings.
func (s Settings) validateShortcuts() error {
	keys, err := parseShortcuts(s.Shortcuts)
	if err != nil {
		return err
	}
	for id, key := range keys {
		if n := key.function(); n > 0 && slices.Contains(s.functionKeysSet(), n) {
			label := id
			if c := findCommand(commandTable, id); c != nil {
				label = c.label
			}
			return fmt.Errorf("F%d is the shortcut of “%s”", n, label)
		}
	}
	return nil
}

func (s Settings) functionKeysSet() []int {
	keys := s.functionKeys()
	return slices.DeleteFunc(keys[:], func(n int) bool { return n == 0 })
}

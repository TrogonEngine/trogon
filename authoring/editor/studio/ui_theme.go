package studio

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/gameui"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// The project's own colours and text styles, see gameui.Theme. A change goes
// to its file at once and shows on the open screen.

func (e *studio) theme() (gameui.Theme, error) { return gameui.ReadTheme(os.DirFS(e.root)) }

// setTheme changes the theme and shows the open screen with it.
func (e *studio) setTheme(change func(t *gameui.Theme)) error {
	t, err := e.theme()
	if err != nil {
		return err // never write over a file with a mistake in it
	}
	if t.Colors == nil {
		t.Colors = map[string]string{}
	}
	if t.Texts == nil {
		t.Texts = map[string]gameui.TextStyle{}
	}
	change(&t)
	if err := t.Save(e.root); err != nil {
		return err
	}
	look, err := gameui.Look(os.DirFS(e.root))
	if err != nil {
		return err
	}
	if s := e.design.s; s != nil {
		*s.Options().Look = *look // the open screens share it
		s.Refresh()
		e.design.touched()
	}
	e.redraw()
	return nil
}

func (e *studio) themeUses() gameui.Uses {
	var u gameui.Uses
	names, err := e.projectFiles(screen.Ext)
	if err != nil {
		e.fail(err)
	}
	e.eachScreen(names, func(_ string, f *screen.File) { u.Count(f) })
	return u
}

func usedNote(n int) string {
	switch n {
	case 0:
		return "Not used"
	case 1:
		return "Used once"
	}
	return fmt.Sprintf("Used %d times", n)
}

func (e *studio) openTheme() {
	uses := e.themeUses()
	remove := func(name string, used int, what string, drop func(*gameui.Theme)) *popupItem {
		return &popupItem{action{icon: "trash", label: "Delete"}, func() {
			t, err := e.theme()
			if err == nil && used > 0 {
				err = fmt.Errorf("%s is in use: choose another %s where it is used first", name, what)
			}
			if err == nil && what == "colour" {
				for style, s := range t.Texts {
					if s.Color == name {
						err = fmt.Errorf("the text style %s uses %s", style, name)
					}
				}
			}
			if err == nil {
				err = e.setTheme(drop)
			}
			if err != nil {
				e.sheet.problem = sentence(err)
			}
		}}
	}
	e.showSheet(&sheet{name: "theme", title: "Colours and text styles", note: "For all screens of the project. A change is saved at once",
		foot: []popupItem{
			{action{label: "Done", key: "Esc"}, e.closeSheet},
			{action{icon: "add", label: "Add a colour"}, func() { e.askThemeName(false) }},
			{action{icon: "add", label: "Add a text style"}, func() { e.askThemeName(true) }}},
		rows: func(string) []sheetRow {
			t, err := e.theme()
			if err != nil {
				return []sheetRow{{label: gameui.ThemeFile, off: err.Error()}}
			}
			rows := []sheetRow{{label: "Colours", heading: true}}
			look, _ := gameui.Look(os.DirFS(e.root))
			for _, name := range slices.Sorted(maps.Keys(t.Colors)) {
				rows = append(rows, sheetRow{label: name, id: "colour/" + name, note: usedNote(uses.Colors[name]) + "    " + t.Colors[name], swatch: true, ink: inkOf(look.Colors[name]),
					do: func() { e.askThemeColour(name) }, side: remove(name, uses.Colors[name], "colour", func(t *gameui.Theme) { delete(t.Colors, name) })})
			}
			if len(t.Colors) == 0 {
				rows = append(rows, sheetRow{icon: "add", label: "Name your first colour", note: "Such as gold or enemyRed", do: func() { e.askThemeName(false) }})
			}
			rows = append(rows, sheetRow{label: "Text styles", heading: true})
			for _, name := range slices.Sorted(maps.Keys(t.Texts)) {
				rows = append(rows, sheetRow{icon: "text", label: name, id: "text/" + name, note: usedNote(uses.Texts[name]) + "    " + styleNote(t.Texts[name]),
					do: func() { e.openTextStyle(name) }, side: remove(name, uses.Texts[name], "text style", func(t *gameui.Theme) { delete(t.Texts, name) })})
			}
			if len(t.Texts) == 0 {
				rows = append(rows, sheetRow{icon: "add", label: "Name your first text style", note: "Such as damage or shopTitle", do: func() { e.askThemeName(true) }})
			}
			return append(rows, sheetRow{label: "Buttons and other controls keep the colours they are drawn with", dim: true})
		}})
}

func styleNote(s gameui.TextStyle) string {
	words := []string{sizeText(s.Size)}
	if s.Bold {
		words = append(words, "bold")
	}
	if s.Italic {
		words = append(words, "italic")
	}
	if s.Color != "" {
		words = append(words, s.Color)
	}
	return strings.Join(words, " ")
}

func sizeText(x float32) string { return strconv.FormatFloat(float64(x), 'f', -1, 32) }

// askThemeName starts a new colour or text style.
func (e *studio) askThemeName(text bool) {
	s := &sheet{name: "themename", title: "New colour", note: "Screens use the name, so you can change the colour later in one place", ask: "Name, such as gold", done: "Next", back: e.openTheme,
		foot: []popupItem{{action{label: "Back", key: "Esc"}, e.openTheme}}}
	if text {
		s.title, s.note, s.ask = "New text style", "Screens use the name, so you can change the style later in one place", "Name, such as damage"
	}
	s.enter = func(name string) error {
		if err := gameui.CheckName(name); err != nil {
			return err
		}
		t, err := e.theme()
		if err != nil {
			return err
		}
		if _, ok := t.Colors[name]; ok && !text {
			return fmt.Errorf("%s exists already", name)
		}
		if _, ok := t.Texts[name]; ok && text {
			return fmt.Errorf("%s exists already", name)
		}
		if !text {
			e.askThemeColour(name)
			return nil
		}
		if err := e.setTheme(func(t *gameui.Theme) { t.Texts[name] = gameui.TextStyle{Size: 24} }); err != nil {
			return err
		}
		e.openTextStyle(name)
		return nil
	}
	e.showSheet(s)
}

// readyColours are a start for people who do not think in numbers.
var readyColours = []struct{ name, hex string }{
	{"White", "#FFFFFF"}, {"Light grey", "#C4CAD0"}, {"Grey", "#7C858E"}, {"Dark grey", "#30363C"}, {"Black", "#000000"},
	{"Red", "#E5484D"}, {"Orange", "#F2872B"}, {"Yellow", "#FFC83D"}, {"Green", "#46A758"}, {"Teal", "#12A594"},
	{"Blue", "#3E82F7"}, {"Purple", "#8E4EC6"}, {"Pink", "#E54AA0"}, {"Brown", "#946A4A"},
}

func readHex(text string) (string, bool) {
	text = strings.TrimPrefix(strings.TrimSpace(text), "#")
	if len(text) == 3 {
		text = string([]byte{text[0], text[0], text[1], text[1], text[2], text[2]})
	}
	if _, err := strconv.ParseUint(text, 16, 64); err != nil || len(text) != 6 && len(text) != 8 {
		return "", false
	}
	return "#" + strings.ToUpper(text), true
}

func hexInk(hex string) uint32 {
	n, _ := strconv.ParseUint(hex[1:7], 16, 32)
	return uint32(n)
}

func (e *studio) askThemeColour(name string) {
	t, err := e.theme()
	if err != nil {
		e.fail(err)
		return
	}
	set := func(hex string) error {
		if err := e.setTheme(func(t *gameui.Theme) { t.Colors[name] = hex }); err != nil {
			return err
		}
		e.openTheme()
		e.status = "Colour " + name + "    /    " + hex
		return nil
	}
	use := func(hex string) func() {
		return func() {
			if err := set(hex); err != nil {
				e.sheet.problem = sentence(err)
			}
		}
	}
	note := "Choose one, or type its number, such as #FFC83D. Two more digits make it see-through"
	if now := t.Colors[name]; now != "" {
		note = "It is " + now + " now. " + note
	}
	e.showSheet(&sheet{name: "themecolour", title: "Colour " + name, note: note, ask: "#RRGGBB, or the name of a colour", back: e.openTheme,
		foot: []popupItem{{action{label: "Back", key: "Esc"}, e.openTheme}},
		rows: func(text string) []sheetRow {
			if hex, ok := readHex(text); ok {
				return []sheetRow{{label: "Use " + hex, swatch: true, ink: hexInk(hex), do: use(hex)}}
			}
			var rows []sheetRow
			for _, c := range readyColours {
				if strings.Contains(strings.ToLower(c.name), strings.ToLower(strings.TrimSpace(text))) {
					rows = append(rows, sheetRow{label: c.name, note: c.hex, mark: c.hex == t.Colors[name], swatch: true, ink: hexInk(c.hex), do: use(c.hex)})
				}
			}
			if len(rows) == 0 {
				rows = append(rows, sheetRow{label: "Type six digits, for example #FFC83D", off: "0 to 9 and A to F"})
			}
			return rows
		}})
}

func (e *studio) openTextStyle(name string) {
	set := func(change func(*gameui.TextStyle)) {
		err := e.setTheme(func(t *gameui.Theme) {
			s := t.Texts[name]
			change(&s)
			t.Texts[name] = s
		})
		if err != nil {
			e.sheet.problem = sentence(err)
		}
	}
	e.showSheet(&sheet{name: "textstyle", title: "Text style " + name, note: "Choose it as the style of a text", back: e.openTheme,
		foot: []popupItem{{action{label: "Back", key: "Esc"}, e.openTheme}},
		rows: func(string) []sheetRow {
			t, err := e.theme()
			if err != nil {
				return []sheetRow{{label: gameui.ThemeFile, off: err.Error()}}
			}
			s := t.Texts[name]
			onOff := map[bool]string{true: "On", false: "Off"}
			colour := s.Color
			if colour == "" {
				colour = "As normal text"
			}
			return []sheetRow{
				{icon: "text", label: "Size", note: sizeText(s.Size), do: func() { e.askTextSize(name, s.Size) }},
				{icon: "text", label: "Bold", note: onOff[s.Bold], mark: s.Bold, do: func() { set(func(s *gameui.TextStyle) { s.Bold = !s.Bold }) }},
				{icon: "text", label: "Italic", note: onOff[s.Italic], mark: s.Italic, do: func() { set(func(s *gameui.TextStyle) { s.Italic = !s.Italic }) }},
				{icon: "shaded-cube", label: "Colour", note: colour, do: func() { e.askStyleColour(name, s.Color) }},
			}
		}})
}

func (e *studio) askTextSize(name string, now float32) {
	back := func() { e.openTextStyle(name) }
	e.showSheet(&sheet{name: "textsize", title: "Size of " + name, note: fmt.Sprintf("From %d to %d. Normal text has 16", gameui.MinTextSize, gameui.MaxTextSize), ask: "Size", text: sizeText(now), done: "Use", back: back,
		foot: []popupItem{{action{label: "Back", key: "Esc"}, back}},
		enter: func(text string) error {
			n, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", "."), 32)
			if err != nil || !(n >= gameui.MinTextSize && n <= gameui.MaxTextSize) {
				return fmt.Errorf("type a number from %d to %d", gameui.MinTextSize, gameui.MaxTextSize)
			}
			if err := e.setTheme(func(t *gameui.Theme) { s := t.Texts[name]; s.Size = float32(n); t.Texts[name] = s }); err != nil {
				return err
			}
			back()
			return nil
		}})
}

func (e *studio) askStyleColour(name, now string) {
	back := func() { e.openTextStyle(name) }
	e.showSheet(&sheet{name: "stylecolour", title: "Colour of " + name, note: "Your own colours come first", back: back,
		foot: []popupItem{{action{label: "Back", key: "Esc"}, back}},
		rows: func(string) []sheetRow {
			t, _ := e.theme()
			look, _ := gameui.Look(os.DirFS(e.root))
			names := slices.Sorted(maps.Keys(t.Colors))
			for _, n := range slices.Sorted(maps.Keys(look.Colors)) {
				if _, own := t.Colors[n]; !own {
					names = append(names, n)
				}
			}
			pick := func(c string) func() {
				return func() {
					if err := e.setTheme(func(t *gameui.Theme) { s := t.Texts[name]; s.Color = c; t.Texts[name] = s }); err != nil {
						e.sheet.problem = sentence(err)
						return
					}
					back()
				}
			}
			rows := []sheetRow{{icon: "text", label: "As normal text", mark: now == "", do: pick("")}}
			for _, n := range names {
				rows = append(rows, sheetRow{label: n, note: t.Colors[n], mark: now == n, swatch: true, ink: inkOf(look.Colors[n]), do: pick(n)})
			}
			return rows
		}})
}

package studio

import (
	"fmt"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// A chord is one key with the modifiers that are held. The zero chord is no
// key at all.
type chord struct {
	key              platform.Key
	ctrl, shift, alt bool
}

// keyAsk stands for the ? character. It sits on a different key in every
// keyboard layout, so Studio takes it from the typed text.
const keyAsk platform.Key = 0xfff0

// keyNames are the names in menus and in the settings file. They name the
// position on a US keyboard, like the rest of Studio.
var keyNames = func() map[platform.Key]string {
	m := map[platform.Key]string{
		keyAsk: "?", platform.KeyEnter: "Enter", platform.KeyBackspace: "Backspace", platform.KeyTab: "Tab", platform.KeySpace: "Space",
		platform.KeyMinus: "−", platform.KeyEqual: "+", platform.KeyLeftBracket: "[", platform.KeyRightBracket: "]", platform.KeyBackslash: "\\",
		platform.KeySemicolon: ";", platform.KeyApostrophe: "'", platform.KeyGrave: "`", platform.KeyComma: ",", platform.KeyPeriod: ".", platform.KeySlash: "/",
		platform.KeyInsert: "Ins", platform.KeyDelete: "Del", platform.KeyHome: "Home", platform.KeyEnd: "End", platform.KeyPageUp: "PgUp", platform.KeyPageDown: "PgDn",
		platform.KeyLeft: "Left", platform.KeyRight: "Right", platform.KeyUp: "Up", platform.KeyDown: "Down", platform.Key0: "0", platform.KeyEscape: "Esc",
	}
	for i := range platform.Key(26) {
		m[platform.KeyA+i] = string(rune('A' + i))
	}
	for i := range platform.Key(9) {
		m[platform.Key1+i] = string(rune('1' + i))
	}
	for i := range platform.Key(12) {
		m[platform.KeyF1+i] = fmt.Sprintf("F%d", i+1)
	}
	return m
}()

func (c chord) String() string {
	if c.key == 0 {
		return ""
	}
	s := ""
	if c.ctrl {
		s = "Ctrl+"
	}
	if c.alt {
		s += "Alt+"
	}
	if c.shift {
		s += "Shift+"
	}
	return s + keyNames[c.key]
}

// parseChord reads what String writes. An empty text is no key.
func parseChord(s string) (chord, error) {
	var c chord
	if s == "" {
		return c, nil
	}
	rest := s
	for _, mod := range []struct {
		name string
		on   *bool
	}{{"Ctrl+", &c.ctrl}, {"Alt+", &c.alt}, {"Shift+", &c.shift}} {
		if after, ok := strings.CutPrefix(rest, mod.name); ok {
			*mod.on, rest = true, after
		}
	}
	for key, name := range keyNames {
		if name == rest {
			c.key = key
			return c, nil
		}
	}
	return chord{}, fmt.Errorf("unknown shortcut %q", s)
}

// function is the number of a function key without modifiers, or 0.
func (c chord) function() int {
	if c.key < platform.KeyF1 || c.key > platform.KeyF12 || c.ctrl || c.shift || c.alt {
		return 0
	}
	return int(c.key-platform.KeyF1) + 1
}

// free says why c cannot be a shortcut, or nil.
func (c chord) free() error {
	if _, known := keyNames[c.key]; !known {
		return fmt.Errorf("that key has no name here. Try another one")
	}
	switch c.key {
	case platform.KeyEscape:
		return fmt.Errorf("Esc always cancels")
	case platform.KeyEnter:
		if c.ctrl {
			return fmt.Errorf("%s always walks through the controls", c)
		}
	}
	return nil
}

// The changed shortcuts are one text in the settings, "id key | id key":
// settings are compared as a whole, so they hold no maps. An entry without a
// key switches the shortcut off.
func parseShortcuts(s string) (map[string]chord, error) {
	m := map[string]chord{}
	if s == "" {
		return m, nil
	}
	for entry := range strings.SplitSeq(s, " | ") {
		id, name, _ := strings.Cut(entry, " ")
		c, err := parseChord(name)
		if err != nil || id == "" || strings.Contains(id, "|") {
			return nil, fmt.Errorf("invalid shortcut %q", entry)
		}
		m[id] = c
	}
	return m, nil
}

func formatShortcuts(m map[string]chord) string {
	var out []string
	for id, c := range m {
		out = append(out, strings.TrimRight(id+" "+c.String(), " "))
	}
	slices.Sort(out)
	return strings.Join(out, " | ")
}

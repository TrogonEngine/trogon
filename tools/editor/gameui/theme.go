// Package gameui shows the screens of a project the way Studio does: with the
// project's own colours and text styles, and with the actions that Studio
// offers for buttons. Studio and the games that are made in it share it.
package gameui

import (
	"cmp"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// ThemeFile has the colours and text styles of a project, at its root.
const ThemeFile = "ui.theme.json"

// Theme is what a project gives names to. Screens use the names, so that a
// change here is a change in all of them. A name of the engine's own look,
// such as "title", replaces that one.
type Theme struct {
	Colors map[string]string    `json:"colors,omitempty"` // "#rrggbb" or "#rrggbbaa"
	Texts  map[string]TextStyle `json:"texts,omitempty"`
}

// TextStyle is a named text style.
type TextStyle struct {
	Size   float32 `json:"size"`
	Bold   bool    `json:"bold,omitempty"`
	Italic bool    `json:"italic,omitempty"`
	Color  string  `json:"color,omitempty"` // "#rrggbb" or the name of a colour
}

// The range of text sizes, in points.
const (
	MinTextSize = 6
	MaxTextSize = 200
)

var themeName = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)

// words that mean something else where a name of the theme could stand.
var words = []string{"true", "false", "fill", "hug", "none"}

// CheckName reports why a colour or a style cannot have a name.
func CheckName(name string) error {
	if !themeName.MatchString(name) || slices.Contains(words, name) {
		return errors.New("start with a small letter and use letters and digits, for example enemyRed")
	}
	return nil
}

// ReadTheme reads the theme of a project. Without a file there is an empty one.
func ReadTheme(files fs.FS) (Theme, error) {
	data, err := fs.ReadFile(files, ThemeFile)
	if errors.Is(err, fs.ErrNotExist) {
		return Theme{}, nil
	}
	if err != nil {
		return Theme{}, err
	}
	var t Theme
	if err := json.Unmarshal(data, &t, json.RejectUnknownMembers(true)); err != nil {
		return Theme{}, fmt.Errorf("%s: %w", ThemeFile, err)
	}
	if err := t.Check(); err != nil {
		return Theme{}, fmt.Errorf("%s: %w", ThemeFile, err)
	}
	return t, nil
}

// Check reports the first mistake of a theme.
func (t Theme) Check() error {
	look := game.Look()
	for _, name := range slices.Sorted(maps.Keys(t.Colors)) {
		if err := CheckName(name); err != nil {
			return fmt.Errorf("%q: %w", name, err)
		}
		if v := t.Colors[name]; v == "" || v[0] != '#' {
			return fmt.Errorf("the colour %s is no #rrggbb", name)
		} else if _, ok := look.Color(screen.StringValue(v)); !ok {
			return fmt.Errorf("the colour %s is no #rrggbb", name)
		}
	}
	t.applyColors(look)
	for _, name := range slices.Sorted(maps.Keys(t.Texts)) {
		if err := CheckName(name); err != nil {
			return fmt.Errorf("%q: %w", name, err)
		}
		s := t.Texts[name]
		if !(s.Size >= MinTextSize && s.Size <= MaxTextSize) {
			return fmt.Errorf("the text style %s needs a size from %d to %d", name, MinTextSize, MaxTextSize)
		}
		if _, ok := themeColor(look, s.Color); s.Color != "" && !ok {
			return fmt.Errorf("the text style %s uses the colour %s, which does not exist", name, s.Color)
		}
	}
	return nil
}

func themeColor(l *screen.Look, text string) (widget.Color, bool) {
	if text == "" {
		return widget.Color{}, false
	}
	if text[0] == '#' {
		return l.Color(screen.StringValue(text))
	}
	return l.Color(screen.NameValue(text))
}

func (t Theme) applyColors(l *screen.Look) {
	for name, v := range t.Colors {
		if c, ok := themeColor(l, v); ok {
			l.Colors[name] = c
		}
	}
}

// Apply gives a look the names of the theme. Buttons and other controls keep
// the colours that they are drawn with.
func (t Theme) Apply(l *screen.Look) {
	t.applyColors(l)
	for name, s := range t.Texts {
		was := l.Text[name]
		c, ok := themeColor(l, s.Color)
		if !ok {
			c = cmp.Or(was.Color, l.Text["body"].Color)
		}
		l.Text[name] = screen.TextStyle{Size: s.Size, Bold: s.Bold, Italic: s.Italic, Font: was.Font, LineHeight: was.LineHeight, Color: c}
	}
}

// Save writes the theme of the project in root.
func (t Theme) Save(root string) error {
	if err := t.Check(); err != nil {
		return err
	}
	data, err := json.Marshal(t, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return err
	}
	return core.WriteProjectFile(filepath.Join(root, ThemeFile), append(data, '\n'), nil)
}

// Look is the engine's look with the theme of a project. With a mistake in
// the theme it is the engine's look and an error.
func Look(files fs.FS) (*screen.Look, error) {
	l := game.Look()
	t, err := ReadTheme(files)
	if err != nil {
		return l, err
	}
	t.Apply(l)
	return l, nil
}

// Uses counts how often screens name a colour or a text style of a theme.
type Uses struct{ Colors, Texts map[string]int }

// Count adds the uses in one screen file.
func (u *Uses) Count(f *screen.File) {
	if u.Colors == nil {
		u.Colors, u.Texts = map[string]int{}, map[string]int{}
	}
	var value func(prop string, v screen.Value)
	value = func(prop string, v screen.Value) {
		switch v.Kind {
		case screen.List:
			for _, e := range v.List {
				value(prop, e)
			}
		case screen.Name:
			if prop == "style" {
				u.Texts[v.Text]++
			} else {
				u.Colors[v.Text]++
			}
		}
	}
	f.Root.Walk(func(n *screen.Node) bool {
		for _, it := range n.Items {
			switch {
			case it.When != nil:
				for _, w := range it.When.Values.Items {
					value(w.Name, w.Value)
				}
			case it.Child == nil:
				value(it.Name, it.Value)
			}
		}
		return true
	})
}

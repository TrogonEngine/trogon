package uiscreen

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/text"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
)

// LocaleDir is where a project keeps its catalogues.
const LocaleDir = "locale"

// Locale translates the text keys of a screen.
type Locale struct {
	Name string
	Text func(key string) (string, bool)
}

// Locales reads the catalogues of a folder: English (en.json), then a
// pseudo-locale, which brackets every English text and makes it about 40%
// longer, then the others in name order. Without en.json there are none.
func Locales(files fs.FS) ([]Locale, error) {
	english, err := fs.ReadFile(files, "en.json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, err
	}
	var all []Locale
	load := func(files fs.FS, name string, pseudo bool) error {
		quiet := slog.New(slog.DiscardHandler)
		plain, err := text.Load(files, name, false, quiet)
		shown := plain
		if pseudo && err == nil {
			shown, err = text.Load(files, name, true, quiet)
			name = "pseudo"
		}
		if err != nil {
			return fmt.Errorf("locale %s: %w", name, err)
		}
		all = append(all, Locale{name, func(key string) (string, bool) {
			return shown.Format(key, 0, nil), plain.Format(key, 0, nil) != key
		}})
		return nil
	}
	only := fstest.MapFS{"en.json": {Data: english}}
	err = errors.Join(load(only, "en", false), load(only, "en", true))
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".json"); ok && !e.IsDir() && name != "en" {
			err = errors.Join(err, load(files, name, false))
		}
	}
	return all, err
}

// shapes are the windows that [Session.Check] tries besides the chosen one.
var shapes = []geometry.Size{geometry.Sz(1280, 720), geometry.Sz(1680, 720), geometry.Sz(960, 720)}

// Check lists the widgets that do not fit, at the size that the editor
// shows and at 16:9, 21:9 and 4:3, in every language. A widget is there once,
// with the first place that is too small for it.
func (s *Session) Check(locales []Locale) []string {
	if len(locales) == 0 {
		locales = []Locale{{}}
	}
	var found []string
	seen := map[screen.Pos]bool{}
	for i, size := range append([]geometry.Size{s.Size()}, shapes...) {
		if i > 0 && size == s.Size() {
			continue
		}
		for _, l := range locales {
			o := s.Options()
			if l.Text != nil {
				o.Data.Text = l.Text
			}
			ed := designer.NewEditor(s.Name(), s.Text(), o)
			if ed.Err() != nil {
				return nil // the editor says so already
			}
			ed.SetSize(size)
			for _, p := range ed.Problems() {
				if seen[p.Node.Pos] {
					continue
				}
				seen[p.Node.Pos] = true
				where := fmt.Sprintf("%.0f × %.0f", size.Width, size.Height)
				if l.Name != "" {
					where += ", " + l.Name
				}
				name := p.Node.Type
				if id := p.Node.Get("id").Text; id != "" {
					name += " " + id
				}
				found = append(found, fmt.Sprintf("%s %s    /    %s", name, p.Text, where))
			}
		}
	}
	return found
}

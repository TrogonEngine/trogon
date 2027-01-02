package studio

import (
	"encoding/json"
	"errors"
	"image"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// These lists live next to personal preferences. No project or plugin
// supplies filenames, and reading a project creates no user files.
const maxPresetBytes = 64 << 10

func readPersonalFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular settings file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPresetBytes+1))
	if len(b) > maxPresetBytes {
		return nil, errors.New("settings file exceeds 64 KiB")
	}
	return b, err
}

type projectFilters struct {
	favorites, modified bool
}

func (e *studio) filtered() bool {
	return e.draft != nil && (e.draft.favorites || e.draft.modified)
}

func (e *studio) loadFavorites() error {
	if e.userDir == "" {
		return nil
	}
	data, err := readPersonalFile(filepath.Join(e.userDir, "project-favorites.json"))
	if errors.Is(err, fs.ErrNotExist) {
		e.starred = nil
		return nil
	}
	if err != nil {
		return err
	}
	var ids []string
	if err = json.Unmarshal(data, &ids); err != nil || ids == nil {
		return errors.New("invalid Studio favourites file")
	}
	e.starred = ids
	return nil
}

func (e *studio) toggleFavorite(id string) error {
	// Include other projects' latest changes. Preserve IDs for absent plugins.
	if err := e.loadFavorites(); err != nil {
		return err
	}
	next := slices.Clone(e.starred)
	if i := slices.Index(next, id); i < 0 {
		next = append(next, id)
		slices.Sort(next)
	} else {
		next = slices.Delete(next, i, i+1)
	}
	if e.userDir != "" {
		if err := os.MkdirAll(e.userDir, 0700); err != nil {
			return err
		}
		data, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return err
		}
		if len(data) >= maxPresetBytes {
			return errors.New("favourites list exceeds 64 KiB")
		}
		if err = core.WriteFileAtomic(filepath.Join(e.userDir, "project-favorites.json"), append(data, '\n')); err != nil {
			return err
		}
	}
	e.starred = next
	return nil
}

func (c *projectControl) modified() bool {
	switch {
	case c.text != nil:
		return *c.text != ""
	case c.number != nil:
		return *c.number != c.initial
	default:
		return c.index != 0
	}
}

func (e *studio) projectMatches(pages []settingsSection) []setting {
	rows := e.matchingSettings(pages, e.query)
	if !e.filtered() {
		return rows
	}
	d := e.draft
	return slices.DeleteFunc(rows, func(row setting) bool {
		return d.favorites && !slices.Contains(e.starred, row.id) || d.modified && !row.control.modified() && (d.input == nil || row.control.text != d.input)
	})
}

func (e *studio) paintFavorite(p painter, row setting, left, cy int) {
	box := image.Rect(left-6, cy-17, left+22, cy+17)
	color := uint32(theme.Quiet)
	if p.over(box) {
		p.box(box, 5, theme.Raised, theme.Raised)
		color = theme.Bright
	}
	starred := slices.Contains(e.starred, row.id)
	if starred {
		color = theme.Jade
	}
	p.icon("favorite", left+8, cy, 16, color)
	p.register(box, button{name: "Favourite " + row.label, selected: starred, field: "project/favorite/" + row.id, do: func() {
		if err := e.toggleFavorite(row.id); err != nil {
			e.draft.info("Cannot save favourite. "+err.Error(), true)
			return
		}
		e.draft.info("", false)
	}})
}

func (e *studio) paintFilters(p painter, left, y int) {
	d := e.draft
	toggle := func(label, icon, id string, x, w int, active *bool) {
		p.button(image.Rect(left+x, y+17, left+x+w, y+51), action{label: label, icon: icon, primary: *active}, button{name: "Show " + id, selected: *active, field: "project/filter/" + id, do: func() {
			*active = !*active
			e.resultPage = 0
		}})
	}
	toggle("", "favorite", "favourites", 166, 34, &d.favorites)
	toggle("Modified", "", "modified", 206, 90, &d.modified)
}

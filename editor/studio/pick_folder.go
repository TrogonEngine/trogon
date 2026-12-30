package studio

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// pickFolder walks the disk to a folder that something new goes into.
func (e *studio) pickFolder(title, dir string, back func(), use func(dir string)) {
	s := &sheet{name: "pick", title: title, note: shortPath(dir), ask: "Find a folder here", back: back}
	s.foot = []popupItem{
		{action{label: "Use this folder", primary: true}, func() { use(dir) }},
		{action{label: "Back", key: "Esc"}, back},
	}
	var rows []sheetRow
	if up := filepath.Dir(dir); up != dir {
		rows = append(rows, sheetRow{id: "..", icon: "undo", label: "One folder up", note: shortPath(up), do: func() { e.pickFolder(title, up, back, use) }})
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.problem = sentence(err)
	}
	for _, f := range entries {
		path := filepath.Join(dir, f.Name())
		if strings.HasPrefix(f.Name(), ".") || !f.IsDir() && (f.Type()&os.ModeSymlink == 0 || !isDir(path)) {
			continue
		}
		rows = append(rows, sheetRow{icon: "assets", raw: true, label: f.Name(), do: func() { e.pickFolder(title, path, back, use) }})
	}
	s.rows = func(query string) []sheetRow {
		if query == "" {
			return rows
		}
		return slices.DeleteFunc(slices.Clone(rows), func(r sheetRow) bool { return !matches(query, r.label) })
	}
	e.showSheet(s)
}

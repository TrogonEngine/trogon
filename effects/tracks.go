package effects

import (
	"errors"
	"path"
	"slices"
	"strings"
)

// Nest imports an independent copy including its emitter templates.
func (g *Graph) Nest(folder string, source Graph) error {
	if folder == "." || !validFolder(folder) || folder == "" {
		return errors.New("choose a folder name")
	}
	data, err := source.Save()
	if err != nil {
		return err
	}
	dup, err := LoadGraph(data)
	if err != nil {
		return err
	}
	merged := Graph{Emitters: slices.Clone(g.Emitters), Clips: slices.Clone(g.Clips)}
	for _, c := range dup.Clips {
		c.Folder = path.Join(folder, c.Folder)
		c.Template += len(g.Emitters)
		merged.Clips = append(merged.Clips, c)
	}
	merged.Emitters = append(merged.Emitters, dup.Emitters...)
	if err = merged.Validate(); err != nil {
		return err
	}
	*g = merged
	return nil
}

func validFolder(s string) bool {
	return s == "" || len(s) <= 128 && path.Clean(s) == s && s != ".." && !strings.HasPrefix(s, "../") && !strings.HasPrefix(s, "/")
}

// Preview selects tracks without mutating either asset or game playback.
func (g Graph) Preview(muted map[string]bool, solo string) Graph {
	clips := make([]Clip, 0, len(g.Clips))
	for _, c := range g.Clips {
		if solo != "" && c.Folder != solo && !strings.HasPrefix(c.Folder, solo+"/") {
			continue
		}
		skip := false
		for folder := range muted {
			if muted[folder] && (folder == c.Folder || strings.HasPrefix(c.Folder, folder+"/")) {
				skip = true
				break
			}
		}
		if !skip {
			clips = append(clips, c)
		}
	}
	g.Clips = clips
	return g
}

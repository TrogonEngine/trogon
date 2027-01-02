package gotool

import (
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// EmbedIndex is an immutable set of package-relative file filters keyed by
// absolute package directory. A file may be embedded by several ancestors.
type EmbedIndex map[string]Embeds

type Embeds struct {
	known    map[string]bool
	patterns []string
}

func (p *Package) Embeds() Embeds {
	var e Embeds
	for _, pattern := range p.EmbedPatterns {
		glob, _ := strings.CutPrefix(pattern, "all:")
		if _, err := path.Match(glob, ""); err == nil && glob != "." && fs.ValidPath(glob) {
			e.patterns = append(e.patterns, pattern)
		}
	}
	if len(p.EmbedFiles) != 0 {
		e.known = make(map[string]bool, len(p.EmbedFiles))
		for _, file := range p.EmbedFiles {
			// A directory rename may produce one event for the whole subtree.
			for name := filepath.ToSlash(file); name != "." && !e.known[name]; name = path.Dir(name) {
				e.known[name] = true
			}
		}
	}
	return e
}

func (e Embeds) Equal(other Embeds) bool {
	return slices.Equal(e.patterns, other.patterns) && maps.Equal(e.known, other.known)
}

func (index EmbedIndex) Equal(other EmbedIndex) bool {
	return maps.EqualFunc(index, other, Embeds.Equal)
}

// These names are excluded by Go even for an explicit all: directive.
func validEmbedPath(name string) bool {
	if name == "." || !fs.ValidPath(name) {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		switch part {
		case ".git", ".hg", ".svn", ".bzr":
			return false
		}
	}
	return true
}

// Match reports events worth asking Go to resolve again. EmbedFiles covers
// existing files and removals. Patterns find additions and restorations,
// even if the last build failed because a glob matched nothing.
func (e Embeds) Match(name string) bool {
	return (len(e.patterns) != 0 || len(e.known) != 0) && validEmbedPath(name) && e.match(name)
}

func (e Embeds) match(name string) bool {
	if e.known[name] {
		return true
	}
	for _, pattern := range e.patterns {
		glob, all := strings.CutPrefix(pattern, "all:")
		for part := name; part != "."; part = path.Dir(part) {
			if matched, _ := path.Match(glob, part); matched {
				return true
			}
			// A glob can explicitly match an underscored name, but when
			// descending through a matched directory Go skips hidden entries.
			base := path.Base(part)
			if !all && (strings.HasPrefix(base, "_") || strings.HasPrefix(base, ".")) {
				break
			}
		}
	}
	return false
}

// MightContain reports whether dir is included recursively or matches
// the leading components of a pattern. A missing hidden directory needs
// a watch as soon as it appears, before there are any matching files.
func (e Embeds) MightContain(dir string) bool {
	if dir == "." {
		return len(e.patterns) != 0 || len(e.known) != 0
	}
	if !validEmbedPath(dir) {
		return false
	}
	if e.match(dir) {
		return true
	}
patterns:
	for _, pattern := range e.patterns {
		glob, _ := strings.CutPrefix(pattern, "all:")
		for part := range strings.SplitSeq(dir, "/") {
			prefix, rest, more := strings.Cut(glob, "/")
			if !more {
				continue patterns
			}
			if matched, _ := path.Match(prefix, part); !matched {
				continue patterns
			}
			glob = rest
		}
		return true
	}
	return false
}

func (index EmbedIndex) Matches(file string) bool {
	return index.match(file, false)
}

func (index EmbedIndex) MightContain(dir string) bool {
	return index.match(dir, true)
}

func (index EmbedIndex) match(file string, isDir bool) bool {
	if len(index) == 0 {
		return false
	}
	dir := filepath.Dir(file)
	if isDir {
		dir = file
	}
	for ; ; dir = filepath.Dir(dir) {
		if e, ok := index[dir]; ok {
			if rel, err := filepath.Rel(dir, file); err == nil {
				name := filepath.ToSlash(rel)
				if isDir && e.MightContain(name) || !isDir && e.Match(name) {
					return true
				}
			}
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// IncludeIgnored returns the exceptions to an asset watcher's normal
// exclusions for a source tree. The index must stay immutable.
func (index EmbedIndex) IncludeIgnored(root string) func(string, bool) bool {
	if len(index) == 0 {
		return nil
	}
	// Include ancestors of explicitly imported packages even if a hidden
	// directory lies between the watch root and a package root.
	parents := map[string]bool{}
	for dir := range index {
		if rel, err := filepath.Rel(root, dir); err == nil && filepath.IsLocal(rel) {
			for name := filepath.ToSlash(rel); name != "." && !parents[name]; name = path.Dir(name) {
				parents[name] = true
			}
		}
	}
	return func(name string, isDir bool) bool {
		return validEmbedPath(name) && (isDir && parents[name] || index.match(filepath.Join(root, name), isDir))
	}
}

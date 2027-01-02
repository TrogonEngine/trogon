package browser

import (
	"errors"
	"net/url"
	"path"
	"path/filepath"
	"strings"
)

// ImportPaths reads pasted text: paths, or file:// URLs as file managers
// copy them, one per line or separated by the list separator.
func ImportPaths(text string) []string {
	var out []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if u, err := url.Parse(line); err == nil && u.Scheme == "file" {
			out = append(out, filepath.FromSlash(u.Path))
			continue
		}
		for _, p := range filepath.SplitList(line) {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// MoveTarget checks a proposed move inside the project. A name without
// an extension inherits the original asset extension.
func MoveTarget(from, text string) (string, error) {
	to := path.Clean(filepath.ToSlash(strings.TrimSpace(text)))
	if to == "." || !filepath.IsLocal(to) || strings.Contains(to, "\\") {
		return "", errors.New("enter a path inside the project")
	}
	if path.Ext(to) == "" {
		to += path.Ext(from)
	}
	if !strings.EqualFold(path.Ext(from), path.Ext(to)) || strings.ContainsAny(to, "#\x00\r\n:") {
		return "", errors.New("keep the original file extension and use a valid path")
	}
	if to == from {
		return to, errors.New("type a new path")
	}
	return to, nil
}

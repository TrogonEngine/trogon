// Package studioext builds standalone Studio executables with a reviewed
// set of native Go plugins. Reading a source description never runs Go.
package studioext

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Source identifies one plugin. A local module is rebuilt from Dir. A remote
// module uses exactly Version. Module is also the import path of the plugin.
type Source struct {
	Module  string `json:"module"`
	Dir     string `json:"dir,omitempty"`
	Version string `json:"version,omitempty"`
}

// Local reads a go.mod without following the caller's Go workspace.
func Local(dir string) (Source, error) {
	if dir == "" {
		return Source{}, errors.New("choose a Go module folder")
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return Source{}, err
	}
	data, err := os.ReadFile(filepath.Join(path, "go.mod"))
	if err != nil {
		return Source{}, err
	}
	name := modfile.ModulePath(data)
	if err := module.CheckPath(name); err != nil {
		return Source{}, err
	}
	return Source{Module: name, Dir: path}, nil
}

// Pinned requires a canonical GitHub module version, including the patch number.
func Pinned(input string) (Source, error) {
	name, v, ok := strings.Cut(input, "@")
	parts := strings.Split(name, "/")
	if !ok || len(parts) < 3 || parts[0] != "github.com" || !semver.IsValid(v) || module.CanonicalVersion(v) != v {
		return Source{}, errors.New("use a GitHub module pinned to a full Go version, such as github.com/team/tool@v1.2.3")
	}
	if err := module.Check(name, v); err != nil {
		return Source{}, err
	}
	return Source{Module: name, Version: v}, nil
}

// Check verifies the list without accessing disk or the network. This lets
// users remove or repair local plugins whose directories no longer exist.
func Check(sources []Source) error {
	seen := map[string]bool{}
	for _, s := range sources {
		if seen[s.Module] {
			return fmt.Errorf("duplicate plugin module %s", s.Module)
		}
		seen[s.Module] = true
		if s.Dir != "" {
			if s.Version != "" || !filepath.IsAbs(s.Dir) || filepath.Clean(s.Dir) != s.Dir || strings.ContainsAny(s.Dir, "\x00\r\n") {
				return fmt.Errorf("invalid local plugin source for %s", s.Module)
			}
			if err := module.CheckPath(s.Module); err != nil {
				return err
			}
		} else if _, err := Pinned(s.Module + "@" + s.Version); err != nil {
			return err
		}
	}
	return nil
}

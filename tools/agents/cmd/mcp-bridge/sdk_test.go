package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestSDKTopicsExist: the package, the symbol and the files that a topic
// names are in this checkout. harbor is a game of its own.
func TestSDKTopicsExist(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	path := regexp.MustCompile(`[\w.-]*(?:/[\w-]+)+(?:\.[a-z]+)?`)
	for _, r := range sdk {
		dir := filepath.Join(root, filepath.FromSlash(r.Package))
		if r.Symbol == "" {
			if _, err := os.Stat(dir); err != nil {
				t.Errorf("%s: %v", r.Feature, err)
			}
		} else if !declares(t, dir, r.Symbol) {
			t.Errorf("%s: %s has no %s", r.Feature, r.Package, r.Symbol)
		}
		for _, name := range path.FindAllString(r.Build, -1) {
			if strings.HasPrefix(name, "harbor/") || strings.HasPrefix(name, "example.com/") || strings.HasPrefix(name, "../") {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(name))); err != nil {
				t.Errorf("%s: %v", r.Feature, err)
			}
		}
	}
}

// declares reports whether the package in dir has the top-level name.
func declares(t *testing.T, dir, name string) bool {
	t.Helper()
	files, err := fs.Glob(os.DirFS(dir), "*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, file), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == name {
					return true
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if s, ok := s.(*ast.TypeSpec); ok && s.Name.Name == name {
						return true
					}
				}
			}
		}
	}
	return false
}

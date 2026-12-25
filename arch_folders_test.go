package trogon_test

// The engine folders were modules of their own once, and a module could
// import only what its go.mod named. This table keeps that: a folder may
// import the folders and the forks listed for it and nothing else of ours.
// The rules hold for test files and for files behind build tags too.

import (
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const orgPath = "github.com/trogonengine/"

// folderImports names what each engine folder may import. Adding an entry is
// a decision about the design, so it belongs in a reviewed change.
var folderImports = map[string][]string{
	"agents":      {"core", "editor", "playtest", "procedural", "render"},
	"ai":          {"core", "navigation"},
	"animation":   {"core"},
	"assets":      {"core", "mods"},
	"audio3d":     {},
	"characters":  {"animation", "core", "physics"},
	"core":        {},
	"diagnostics": {"core"},
	"editor": {"animation", "assets", "characters", "core", "effects", "mixer", "physics", "procedural", "render", "text", "worlds",
		orgPath + "canvas", orgPath + "gpu", orgPath + "ui"},
	"effects":    {"core"},
	"gameui":     {orgPath + "ui/style"},
	"mixer":      {"audio3d", "core", orgPath + "audio"},
	"mods":       {"core", "navigation"},
	"navigation": {"core"},
	"netcode":    {"core"},
	"physics":    {"core"},
	"playtest":   {},
	"procedural": {},
	"render":     {"core", orgPath + "gpu", orgPath + "platform", orgPath + "shader"},
	"text":       {"core", orgPath + "canvas"},
	"worlds":     {"core", "physics", "playtest", "procedural"},
}

func TestFolderImports(t *testing.T) {
	used := map[string]bool{}
	for _, folder := range slices.Sorted(maps.Keys(folderImports)) {
		files := 0
		err := walkModuleGoFiles(folder, func(name string) error {
			files++
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, spec := range f.Imports {
				imp, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				entry, ok := folderImport(folder, imp)
				if !ok {
					t.Errorf("%s: %s may not import %s", filepath.ToSlash(name), folder, imp)
				}
				used[folder+" "+entry] = true
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if files == 0 {
			t.Errorf("%s has no Go files", folder)
		}
		for _, entry := range folderImports[folder] {
			if !used[folder+" "+entry] {
				t.Errorf("%s no longer imports %s; remove the entry", folder, entry)
			}
		}
	}
}

// folderImport reports whether a file in folder may import path, and which
// entry allows it. It allows what is not ours.
func folderImport(folder, path string) (entry string, ok bool) {
	if !under(path, strings.TrimSuffix(orgPath, "/")) {
		return "", true
	}
	if under(path, modulePath+"/"+folder) {
		return "", true
	}
	for _, entry := range folderImports[folder] {
		full := entry
		if !strings.HasPrefix(entry, orgPath) {
			full = modulePath + "/" + entry
		}
		if under(path, full) {
			return entry, true
		}
	}
	return "", false
}

func TestFolderImportRules(t *testing.T) {
	for _, tt := range []struct {
		folder, path string
		want         bool
	}{
		{"core", "fmt", true},
		{"core", "github.com/go-gl/mathgl/mgl32", true},
		{"core", modulePath + "/core/vec", true},
		{"core", modulePath + "/render", false},
		{"core", modulePath, false},
		{"render", modulePath + "/internal/renderflags", false},
		{"render", modulePath + "/render/internal/shadertest", true},
		{"editor", modulePath + "/cmd/newgame", false},
		{"mixer", modulePath + "/audio3d/binaural", true},
		{"mixer", orgPath + "audio", true},
		{"gameui", orgPath + "ui/style", true},
		{"gameui", orgPath + "ui/widget", false},
		{"playtest", orgPath + "waterworks/game", false},
	} {
		if _, got := folderImport(tt.folder, tt.path); got != tt.want {
			t.Errorf("%s importing %s: got %t, want %t", tt.folder, tt.path, got, tt.want)
		}
	}
}

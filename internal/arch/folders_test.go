package arch_test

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
	"characters":  {"animation", "core", "physics"},
	"core":        {},
	"diagnostics": {"core"},
	"editor": {"animation", "assets", "characters", "core", "diagnostics", "effects", "mixer", "mods", "motion", "navigation", "physics", "playtest", "procedural", "render", "text", "ui", "worlds",
		orgPath + "canvas", orgPath + "gpu", orgPath + "trogon/agents/attach", orgPath + "trogon/agents/mcpstdio"},
	"effects": {"core"},
	// Headless composes a game and may use the SDK entry point itself.
	"headless":   {modulePath, "agents/agentapi", "assets", "core", "internal/audiofile", "internal/procmem", "internal/renderflags", "physics", "playtest", "render"},
	"mixer":      {"core"},
	"mods":       {"core", "navigation"},
	"motion":     {"core"},
	"navigation": {"core"},
	"netcode":    {"core"},
	"physics":    {"core"},
	"playtest":   {},
	"plugin":     {"assets", "core", "editor/preview/control", "editor/preview/gotool", "internal/procmem", "navigation", "procedural"},
	"posegraph":  {"animation", "core/contracts/gfx", "render"},
	"procedural": {},
	"render":     {"core", orgPath + "gpu", orgPath + "platform", orgPath + "shader"},
	"scene3d":    {"animation", "assets/bake", "core", "render", "text/shape", orgPath + "canvas/text"},
	"steam":      {"core", "mods/manager", "mods/scripting", "netcode"},
	"text":       {"core", orgPath + "canvas"},
	"trogontest": {"core"},
	"ui":         {"text/fonts", "text/locale", orgPath + "canvas", orgPath + "gpu", orgPath + "platform"},
	"worlds":     {"core", "physics", "playtest", "procedural"},
}

// Each exception belongs to one integration test, never a whole folder.
type testImport struct{ file, path string }

var integrationImports = []testImport{
	{"render/motion_surface_test.go", modulePath + "/motion"},
	{"plugin/process_test.go", modulePath},
	{"trogontest/frames_test.go", modulePath + "/assets"},
	{"trogontest/frames_test.go", modulePath + "/render/shapes"},
}

func TestFolderImports(t *testing.T) {
	used := map[string]bool{}
	unused := make(map[testImport]bool)
	for _, ex := range integrationImports {
		unused[ex] = true
	}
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
				if ex := (testImport{filepath.ToSlash(name), imp}); !ok && strings.HasSuffix(name, "_test.go") && slices.Contains(integrationImports, ex) {
					delete(unused, ex)
					continue
				}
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
	for ex := range unused {
		t.Errorf("%s no longer needs the test-only import of %s", ex.file, ex.path)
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
		// A grant for the SDK entry point must never include its subpackages.
		if path == full || (full != modulePath && under(path, full)) {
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
		{"headless", modulePath, true},
		{"headless", modulePath + "/editor", false},
		{"headless", modulePath + "/internal/unrelated", false},
		{"plugin", modulePath, false},
		{"plugin", modulePath + "/editor/studio", false},
		{"scene3d", modulePath + "/assets/bake", true},
		{"scene3d", modulePath + "/editor", false},
		{"steam", modulePath + "/netcode", true},
		{"netcode", modulePath + "/steam", false},
		{"posegraph", modulePath + "/render", true},
		{"animation", modulePath + "/render", false},
		{"trogontest", modulePath + "/assets", false},
		{"ui", modulePath + "/text/locale", true},
		{"ui", modulePath + "/text/shape", false},
		{"core", "fmt", true},
		{"core", "github.com/go-gl/mathgl/mgl32", true},
		{"core", modulePath + "/core/vec", true},
		{"core", modulePath + "/render", false},
		{"core", modulePath, false},
		{"render", modulePath + "/internal/renderflags", false},
		{"render", modulePath + "/render/internal/shadertest", true},
		{"editor", modulePath + "/cmd/newgame", false},
		{"editor", modulePath + "/motion", true},
		{"motion", modulePath + "/core/contracts/gfx", true},
		{"motion", modulePath + "/editor", false},
		{"motion", modulePath + "/render", false},
		{"render", modulePath + "/motion", false},
		{"mixer", modulePath + "/mixer/audio3d/binaural", true},
		{"mixer", modulePath + "/mixer/drivers", true},
		{"mixer", orgPath + "audio", false},
		{"editor", modulePath + "/ui/widget", true},
		{"editor", orgPath + "ui/widget", false},
		{"ui", modulePath + "/editor", false},
		{"ui", modulePath + "/core", false},
		{"playtest", orgPath + "waterworks/game", false},
	} {
		if _, got := folderImport(tt.folder, tt.path); got != tt.want {
			t.Errorf("%s importing %s: got %t, want %t", tt.folder, tt.path, got, tt.want)
		}
	}
}

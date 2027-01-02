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
	"actors/animation":  {"foundation/core"},
	"actors/characters": {"actors/animation", "foundation/core", "simulation/physics"},
	"actors/posegraph":  {"actors/animation", "foundation/core/contracts/gfx", "graphics/render"},
	"audio/audio3d":     {},
	"audio/drivers":     {},
	"audio/mixer":       {"audio/audio3d", "audio/drivers", "foundation/core"},
	"authoring/agents":  {"authoring/editor", "environment/procedural", "foundation/core", "graphics/render", "testing/playtest"},
	"authoring/editor": {
		"actors/animation", "actors/characters", "audio/mixer",
		"content/assets", "content/mods", "environment/procedural",
		"environment/worlds", "foundation/core", "foundation/diagnostics",
		"graphics/effects", "graphics/render", "presentation/motion",
		"presentation/text", "presentation/ui", "simulation/navigation",
		"simulation/physics", "testing/playtest", orgPath + "canvas",
		orgPath + "gpu", orgPath + "trogon/authoring/agents/attach", orgPath + "trogon/authoring/agents/mcpstdio",
	},
	"content/assets": {"content/mods", "foundation/core"},
	"content/mods":   {"foundation/core", "simulation/navigation"},
	"content/plugin": {
		"authoring/editor/preview/control", "authoring/editor/preview/gotool", "content/assets",
		"environment/procedural", "foundation/core", "internal/procmem",
		"simulation/navigation",
	},
	"environment/procedural": {},
	"environment/worlds":     {"environment/procedural", "foundation/core", "simulation/physics", "testing/playtest"},
	"foundation/core":        {},
	"foundation/diagnostics": {"foundation/core"},
	"graphics/effects":       {"foundation/core"},
	"graphics/render":        {"foundation/core", orgPath + "gpu", orgPath + "platform", orgPath + "shader"},
	"graphics/scene3d": {
		"actors/animation", "content/assets/bake", "foundation/core",
		"graphics/render", "presentation/text/shape", orgPath + "canvas/text",
	},
	"network/netcode":       {"foundation/core"},
	"network/steam":         {"content/mods/manager", "content/mods/scripting", "foundation/core", "network/netcode"},
	"presentation/motion":   {"foundation/core"},
	"presentation/text":     {"foundation/core", orgPath + "canvas"},
	"presentation/ui":       {"presentation/text/fonts", "presentation/text/locale", orgPath + "canvas", orgPath + "gpu", orgPath + "platform"},
	"simulation/ai":         {"foundation/core", "simulation/navigation"},
	"simulation/navigation": {"foundation/core"},
	"simulation/physics":    {"foundation/core"},
	// Headless composes a game and may use the SDK entry point itself.
	"testing/headless": {
		"authoring/agents/agentapi", "content/assets", "foundation/core",
		"graphics/render", "internal/audiofile", "internal/procmem",
		"internal/renderflags", "simulation/physics", "testing/playtest",
		modulePath,
	},
	"testing/playtest":   {},
	"testing/trogontest": {"foundation/core"},
}

// Each exception belongs to one integration test, never a whole folder.
type testImport struct{ file, path string }

var integrationImports = []testImport{
	{"graphics/render/motion_surface_test.go", modulePath + "/presentation/motion"},
	{"content/plugin/process_test.go", modulePath},
	{"testing/trogontest/frames_test.go", modulePath + "/content/assets"},
	{"testing/trogontest/frames_test.go", modulePath + "/graphics/render/scene/shapes"},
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
		{"testing/headless", modulePath, true},
		{"testing/headless", modulePath + "/authoring/editor", false},
		{"testing/headless", modulePath + "/internal/unrelated", false},
		{"content/plugin", modulePath, false},
		{"content/plugin", modulePath + "/authoring/editor/studio", false},
		{"graphics/scene3d", modulePath + "/content/assets/bake", true},
		{"graphics/scene3d", modulePath + "/authoring/editor", false},
		{"network/steam", modulePath + "/network/netcode", true},
		{"network/netcode", modulePath + "/network/steam", false},
		{"actors/posegraph", modulePath + "/graphics/render", true},
		{"actors/animation", modulePath + "/graphics/render", false},
		{"testing/trogontest", modulePath + "/content/assets", false},
		{"presentation/ui", modulePath + "/presentation/text/locale", true},
		{"presentation/ui", modulePath + "/presentation/text/shape", false},
		{"foundation/core", "fmt", true},
		{"foundation/core", "github.com/go-gl/mathgl/mgl32", true},
		{"foundation/core", modulePath + "/foundation/core/vec", true},
		{"foundation/core", modulePath + "/graphics/render", false},
		{"foundation/core", modulePath, false},
		{"graphics/render", modulePath + "/internal/renderflags", false},
		{"graphics/render", modulePath + "/graphics/render/internal/shadertest", true},
		{"authoring/editor", modulePath + "/cmd/newgame", false},
		{"authoring/editor", modulePath + "/presentation/motion", true},
		{"presentation/motion", modulePath + "/foundation/core/contracts/gfx", true},
		{"presentation/motion", modulePath + "/authoring/editor", false},
		{"presentation/motion", modulePath + "/graphics/render", false},
		{"graphics/render", modulePath + "/presentation/motion", false},
		{"audio/mixer", modulePath + "/audio/audio3d/binaural", true},
		{"audio/mixer", modulePath + "/audio/drivers", true},
		{"audio/mixer", orgPath + "audio", false},
		{"authoring/editor", modulePath + "/presentation/ui/widget", true},
		{"authoring/editor", orgPath + "ui/widget", false},
		{"presentation/ui", modulePath + "/authoring/editor", false},
		{"presentation/ui", modulePath + "/foundation/core", false},
		{"testing/playtest", orgPath + "waterworks/game", false},
	} {
		if _, got := folderImport(tt.folder, tt.path); got != tt.want {
			t.Errorf("%s importing %s: got %t, want %t", tt.folder, tt.path, got, tt.want)
		}
	}
}

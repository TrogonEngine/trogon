package arch_test

// Architecture governance for the dependency DAG in
// docs/blueprint/02-dependency-dag-plugins.md:
//
//   - core/ imports the standard library only (plus its own subpackages);
//   - contracts/ imports no third-party module except github.com/go-gl/mathgl,
//     and no module package outside core/ and contracts/;
//   - no package under plugins/ imports another package under plugins/,
//     except packages in its own subtree;
//   - no package in the module imports "C";
//   - only the packages on unsafeAllowlist import "unsafe", and only the
//     Tier 2 plugins on ffiAllowlist import an FFI module (ffiModules);
//   - an init function outside cmd/ needs a file-specific entry in
//     initAllowlist. Engine plugins are listed in the composition root.
//
// The rules cover every Go file, test files included, under every build
// configuration: `go list` classifies the files for the host, and the files it
// excludes by build constraint (other GOOS/GOARCH, tags, cgo) are parsed
// directly, so a violation behind a build tag is still caught.
//
// The other files here hold the rest of the governance tests:
// the dependency graph of the cmd/ binaries (cgo, denylist, -tags rust),
// licences, the static headless build, kernel bounds checks and iterator
// allocation gates.

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	modulePath   = "github.com/trogonengine/trogon"
	mathglPath   = "github.com/go-gl/mathgl"
	cgoPseudoPkg = "C"
	audioDrivers = modulePath + "/plugins/audio/drivers"
	nativeAudio  = audioDrivers + "/internal/"
)

// unsafeAllowlist names the packages that may import "unsafe", with the
// reason. The blueprint names the candidates (core/vec, pak views, GPU
// buffer casts); a package joins the list when it first needs unsafe, in a
// reviewed change.
var unsafeAllowlist = map[string]string{
	nativeAudio + "pulse":                           "exchanges buffers and session data with PulseAudio",
	nativeAudio + "aaudio":                          "passes audio buffers and callback handles to AAudio",
	nativeAudio + "coreaudio":                       "passes audio queue buffers to Core Audio",
	nativeAudio + "wasapi":                          "calls WASAPI COM methods",
	modulePath + "/presentation/ui/internal/render": "identifies backing storage for the font and icon caches",
	modulePath + "/plugins/render":                  "borrows read-only bytes for GPU uploads and checking unchanged light records",
	modulePath + "/plugins/window":                  "wraps texture views and command encoders in gpucontext handles",
	modulePath + "/editor/studio":                   "wraps the viewport texture in a gpucontext handle",
	modulePath + "/plugins/particles":               "compares the identity of a storm's flow and height functions to keep its weather cache",
	steamLibrary:                                    "passes memory to and from the Steam library, which has a C interface",
}

// ffiModules includes the fork's built-in native package and external FFI providers.
var ffiModules = []string{"runtime/native", "github.com/trogonengine/goffi", "github.com/go-webgpu/goffi", "github.com/ebitengine/purego"}

// ffiAllowlist names the packages that may import an FFI module, with the
// reason. Only Tier 2 platform plugins (under plugins/) and the Steam library
// may be listed: gogpu and wgpu do it for the window and render plugins.
var ffiAllowlist = map[string]string{
	nativeAudio + "pulse":     "calls libpulse",
	nativeAudio + "aaudio":    "calls the Android audio service",
	nativeAudio + "coreaudio": "calls Audio Queue Services",
	steamLibrary:              "calls the Steam library, which only games on Steam load",
}

// steamLibrary holds all foreign calls of the optional Steam integration.
const steamLibrary = modulePath + "/network/steam/internal/steamlib"

// initAllowlist names the files outside cmd/ that may declare an init
// function. UI defaults are local to the toolkit and never load engine plugins.
var initAllowlist = map[string]string{
	modulePath + "/presentation/ui/logger.go":                     "sets the default silent logger",
	modulePath + "/presentation/ui/app/scene_recorder.go":         "connects widget scene recording to the canvas implementation",
	modulePath + "/presentation/ui/desktop/sound.go":              "connects widget sound events to the platform player",
	modulePath + "/presentation/ui/drawing/glass/backdrop.go":     "builds the colour conversion tables",
	modulePath + "/presentation/ui/drawing/icon/registry.go":      "populates the built-in icon set",
	modulePath + "/presentation/ui/internal/dirty/collector.go":   "reads the collector debug option",
	modulePath + "/presentation/ui/layout/flex.go":                "registers the flex layout",
	modulePath + "/presentation/ui/layout/grid.go":                "registers the grid layout",
	modulePath + "/presentation/ui/layout/stack.go":               "registers the stack layout",
	modulePath + "/presentation/ui/drawing/textfx/looks/looks.go": "sorts the built-in looks by name",
	modulePath + "/presentation/ui/theme/registry.go":             "registers light and dark themes",
	modulePath + "/editor/starter/starter.go":                     "locks the main thread for the window before main starts",
	modulePath + "/examples/render/scene2d/main.go":               "locks the main thread for the window before main starts",
	modulePath + "/editor/studio/commands.go":                     "fills the command table, whose commands refer back to it",
	modulePath + "/editor/studio/lang.go":                         "collects untranslated texts when TROGON_STUDIO_MISSING is set",
}

// archPackage is one package of the module and every import of every file in
// its directory.
type archPackage struct {
	Path    string   // import path
	Imports []string // sorted, deduplicated, test files included
	CgoUses []string // names of files in the package directory that import "C"
	Inits   []string // names of files in the package directory that declare func init
	GoFiles []string // production files selected by go list
}

// Only the Core branch with the packed asset copier needs this entry.
// Select it by source file so a new unsafe import in the pinned Core
// still fails, and a stale entry in the workspace still fails.
func unsafePackages(pkgs []archPackage) map[string]string {
	const assets = modulePath + "/contracts/assets"
	for _, p := range pkgs {
		if p.Path == assets && slices.Contains(p.GoFiles, "bulk.go") {
			allowed := maps.Clone(unsafeAllowlist)
			allowed[assets] = "copies packed numeric asset blocks through temporary byte views on little-endian hosts"
			return allowed
		}
	}
	return unsafeAllowlist
}

// The tests name files and packages from the root of the repository.
func TestMain(m *testing.M) {
	if err := os.Chdir("../.."); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func TestArchitecture(t *testing.T) {
	pkgs := loadModulePackages(t)

	// Sanity check: the loader must see the packages the rules exist for, or
	// the test would pass vacuously.
	for _, want := range []string{modulePath + "/core", modulePath + "/contracts"} {
		if !slices.ContainsFunc(pkgs, func(p archPackage) bool { return p.Path == want }) {
			t.Fatalf("package %s not found by the loader; found %d packages", want, len(pkgs))
		}
	}

	// The init rule must see cmd/window's init (it locks the OS thread), or
	// the loader no longer finds init functions.
	if i := slices.IndexFunc(pkgs, func(p archPackage) bool { return p.Path == modulePath+"/cmd/window" }); i < 0 ||
		!slices.Contains(pkgs[i].Inits, "main.go") {
		t.Fatal("the loader did not find cmd/window's func init")
	}

	for _, v := range checkArchitecture(pkgs) {
		t.Error(v)
	}
	for _, v := range checkFenceLists(pkgs) {
		t.Error(v)
	}
}

// checkFenceLists keeps the unsafe and FFI allowlists exact: every entry
// gives a reason and names a package that still needs it, and FFI entries
// are Tier 2 plugins or the Steam library.
func checkFenceLists(pkgs []archPackage) []string {
	var out []string
	imports := func(path string, match func(string) bool) bool {
		i := slices.IndexFunc(pkgs, func(p archPackage) bool { return p.Path == path })
		return i >= 0 && slices.ContainsFunc(pkgs[i].Imports, match)
	}
	for path, why := range unsafePackages(pkgs) {
		if why == "" {
			out = append(out, "unsafeAllowlist: "+path+" has no reason")
		}
		if !imports(path, func(s string) bool { return s == "unsafe" }) {
			out = append(out, "unsafeAllowlist: "+path+` does not import "unsafe"; remove the entry`)
		}
	}
	for file, why := range initAllowlist {
		if why == "" {
			out = append(out, "initAllowlist: "+file+" has no reason")
		}
		if !slices.ContainsFunc(pkgs, func(p archPackage) bool {
			name, ok := strings.CutPrefix(file, p.Path+"/")
			return ok && slices.Contains(p.Inits, name)
		}) {
			out = append(out, "initAllowlist: "+file+" declares no init function; remove the entry")
		}
	}
	for path, why := range ffiAllowlist {
		if why == "" {
			out = append(out, "ffiAllowlist: "+path+" has no reason")
		}
		if !under(path, modulePath+"/plugins") && path != steamLibrary {
			out = append(out, "ffiAllowlist: "+path+" is not a Tier 2 plugin under plugins/")
		}
		if !imports(path, func(s string) bool {
			return slices.ContainsFunc(ffiModules, func(m string) bool { return under(s, m) })
		}) {
			out = append(out, "ffiAllowlist: "+path+" imports no FFI module; remove the entry")
		}
	}
	return out
}

// TestArchitectureRulesCatchViolations proves each rule fires, using
// synthetic packages, so a rule that silently stops matching is noticed.
func TestArchitectureRulesCatchViolations(t *testing.T) {
	m := func(rel string) string { return modulePath + "/" + rel }
	tests := []struct {
		name string
		pkg  archPackage
		want string // substring of the single expected violation; "" for none
	}{
		{"engine imports the reference game", archPackage{Path: m("editor"), Imports: []string{"github.com/trogonengine/waterworks/game/rooms"}}, "imports Waterworks"},
		{"core imports stdlib", archPackage{Path: m("core"), Imports: []string{"errors", "fmt"}}, ""},
		{"core imports own subpackage", archPackage{Path: m("core"), Imports: []string{m("core/vec")}}, ""},
		{"kernel cannot import gameplay", archPackage{Path: m("core"), Imports: []string{m("game/gameplay")}}, "core/ may import only"},
		{"graph uses contracts", archPackage{Path: m("game/gameplay"), Imports: []string{m("contracts/gfx"), m("core/exact")}}, ""},
		{"graph cannot select a store", archPackage{Path: m("game/gameplay"), Imports: []string{m("plugins/world")}}, "gameplay may import only"},
		{"scene tools instantiate the store", archPackage{Path: m("game/gameplay/code"), Imports: []string{m("plugins/world")}}, ""},
		{"scene tools cannot select renderer", archPackage{Path: m("game/gameplay/code"), Imports: []string{m("plugins/render")}}, "gameplay may import only"},
		{"backend fixture stays test-only", archPackage{Path: m("plugins/scenerender"), Imports: []string{m("testscene/testdevice")}}, "test fixture"},
		{"shader checks stay test-only", archPackage{Path: m("plugins/render/dynamicgi"), Imports: []string{m("plugins/render/internal/shadertest")}}, "test fixture"},
		{"core imports third party", archPackage{Path: m("core"), Imports: []string{mathglPath + "/mgl32"}},
			"core/ may import only the standard library"},
		{"core imports contracts", archPackage{Path: m("core/vec"), Imports: []string{m("contracts")}},
			"core/ may import only the standard library"},
		{"core prefix is a path element", archPackage{Path: m("coreutil"), Imports: []string{"example.com/x"}}, ""},
		{"game imports toolkit", archPackage{Path: m("game/menu"), Imports: []string{m("presentation/ui/widget")}}, "game/ may not import gogpu"},
		{"game imports audio drivers", archPackage{Path: m("game/audio"), Imports: []string{audioDrivers}}, "game/ may not import gogpu"},
		{"game imports forked UI", archPackage{Path: m("game/ui"), Imports: []string{"github.com/trogonengine/ui/widget"}}, "game/ may not import gogpu"},
		{"game imports UI", archPackage{Path: m("game/ui"), Imports: []string{"github.com/gogpu/ui/widget"}}, "game/ may not import gogpu"},
		{"contracts imports UI", archPackage{Path: m("contracts/ui"), Imports: []string{"github.com/gogpu/ui"}}, "contracts/ may import only"},
		{"contracts imports mathgl", archPackage{Path: m("contracts/gfx"), Imports: []string{mathglPath + "/mgl32", m("core"), m("contracts/asset")}}, ""},
		{"contracts imports third party", archPackage{Path: m("contracts/gfx"), Imports: []string{"github.com/x/y"}},
			"contracts/ may import only"},
		{"contracts imports a mathgl look-alike", archPackage{Path: m("contracts"), Imports: []string{mathglPath + "x/mgl32"}},
			"contracts/ may import only"},
		{"contracts imports a plugin", archPackage{Path: m("contracts/gfx"), Imports: []string{m("plugins/render")}},
			"contracts/ may import only"},
		{"GPU feature policy imports types", archPackage{Path: m("internal/gpupolicy"), Imports: []string{"github.com/gogpu/gputypes"}}, ""},
		{"GPU feature policy imports contract", archPackage{Path: m("internal/gpupolicy"), Imports: []string{m("contracts/gfx")}}, "GPU feature policy may import only"},
		{"GPU limits translate types", archPackage{Path: m("internal/gpulimits"), Imports: []string{"fmt", "github.com/gogpu/gputypes", m("contracts/gfx")}}, ""},
		{"GPU limits import driver", archPackage{Path: m("internal/gpulimits"), Imports: []string{"github.com/trogonengine/gpu"}}, "GPU limits may import only"},
		{"shader imports backend", archPackage{Path: m("internal/builtinshader"), Imports: []string{m("plugins/render/backend/wgpu")}}, "shader compiler may import only"},
		{"GPU feature policy imports a plugin", archPackage{Path: m("internal/gpupolicy"), Imports: []string{m("plugins/window")}}, "GPU feature policy may import only"},
		{"GPU feature policy imports a driver", archPackage{Path: m("internal/gpupolicy"), Imports: []string{"github.com/gogpu/wgpu"}}, "GPU feature policy may import only"},
		{"editor UI measures shaped text", archPackage{Path: m("plugins/ui"), Imports: []string{m("plugins/text/shape")}}, ""},
		{"editor UI imports text plugin", archPackage{Path: m("plugins/ui"), Imports: []string{m("plugins/text")}}, "plugins never import other plugins"},
		{"collider conversion uses navigation solids", archPackage{Path: m("plugins/nav/colliders"), Imports: []string{m("plugins/nav")}}, ""},
		{"collider conversion cannot import siblings", archPackage{Path: m("plugins/nav/colliders"), Imports: []string{m("plugins/nav/paths")}}, "plugins never import other plugins"},
		{"collider conversion cannot import physics plugin", archPackage{Path: m("plugins/nav/colliders"), Imports: []string{m("plugins/physics")}}, "plugins never import other plugins"},
		{"retarget uses animation types", archPackage{Path: m("plugins/anim/retarget"), Imports: []string{m("plugins/anim")}}, ""},
		{"retarget imports sibling", archPackage{Path: m("plugins/anim/retarget"), Imports: []string{m("plugins/anim/ik")}}, "plugins never import other plugins"},
		{"scene uploads use the renderer", archPackage{Path: m("plugins/scenerender"), Imports: []string{m("plugins/render"), m("plugins/render/resources/geometrypages"), m("plugins/render/resources/virtualtexture")}}, ""},
		{"scene uploads cannot select a backend", archPackage{Path: m("plugins/scenerender"), Imports: []string{m("plugins/render/backend/wgpu")}}, "plugins never import other plugins"},
		{"scene uploads cannot use the null test backend", archPackage{Path: m("plugins/scenerender"), Imports: []string{m("plugins/render/backend/null")}}, "plugins never import other plugins"},
		{"geometry uses incremental mesh uploads", archPackage{Path: m("plugins/render/resources/geometrypages"), Imports: []string{m("plugins/render")}}, ""},
		{"geometry cannot select a backend", archPackage{Path: m("plugins/render/resources/geometrypages"), Imports: []string{m("plugins/render/backend/wgpu")}}, "plugins never import other plugins"},
		{"virtual textures decode blocks", archPackage{Path: m("plugins/render/resources/virtualtexture"), Imports: []string{m("plugins/render/media/bc")}}, ""},
		{"virtual textures decode neural blocks", archPackage{Path: m("plugins/render/resources/virtualtexture"), Imports: []string{m("plugins/render/resources/neuraltexture")}}, ""},
		{"virtual textures cannot import renderer", archPackage{Path: m("plugins/render/resources/virtualtexture"), Imports: []string{m("plugins/render")}}, "plugins never import other plugins"},
		{"plugin imports contracts", archPackage{Path: m("plugins/render/backend/wgpu"), Imports: []string{m("contracts/gfx"), m("core")}}, ""},
		{"plugin's external test imports the plugin", archPackage{Path: m("plugins/render"), Imports: []string{m("plugins/render")}}, ""},
		{"plugin imports own subpackage", archPackage{Path: m("plugins/render/backend/wgpu"), Imports: []string{m("plugins/render/backend/wgpu/shaders")}}, ""},
		{"physics implementation imports world", archPackage{Path: m("plugins/physics"), Imports: []string{m("plugins/world")}}, "plugins never import other plugins"},
		{"overlay implementation imports backend", archPackage{Path: m("plugins/render/scene2d"), Imports: []string{m("plugins/render/backend/wgpu")}}, "plugins never import other plugins"},
		{"plugin imports another plugin", archPackage{Path: m("plugins/render/backend/wgpu"), Imports: []string{m("plugins/window")}},
			"plugins never import other plugins"},
		{"plugin imports a sibling", archPackage{Path: m("plugins/render/backend/wgpu"), Imports: []string{m("plugins/render/backend/null")}},
			"plugins never import other plugins"},
		{"plugin imports its parent", archPackage{Path: m("plugins/render/backend/wgpu"), Imports: []string{m("plugins/render")}},
			"plugins never import other plugins"},
		{"cgo anywhere", archPackage{Path: m("cmd/game"), Imports: []string{cgoPseudoPkg}, CgoUses: []string{"x.go"}},
			`imports "C"`},
		{"GPU buffer casts", archPackage{Path: m("plugins/render"), Imports: []string{"unsafe"}}, ""},
		{"packed asset copies", archPackage{Path: m("contracts/assets"), GoFiles: []string{"bulk.go"}, Imports: []string{"unsafe"}}, ""},
		{"assets without packed copies", archPackage{Path: m("contracts/assets"), Imports: []string{"unsafe"}}, `imports "unsafe"`},
		{"unsafe in a render subpackage", archPackage{Path: m("plugins/render/scene2d"), Imports: []string{"unsafe"}},
			`imports "unsafe"`},
		{"unsafe in cmd", archPackage{Path: m("cmd/game"), Imports: []string{"unsafe"}},
			`imports "unsafe"`},
		{"runtime native off the allowlist", archPackage{Path: m("plugins/window"), Imports: []string{"runtime/native/types"}}, "may import an FFI module"},
		{"forked FFI off the allowlist", archPackage{Path: m("plugins/window"), Imports: []string{"github.com/trogonengine/goffi/ffi"}}, "may import an FFI module"},
		{"FFI module off the allowlist", archPackage{Path: m("plugins/window"), Imports: []string{"github.com/go-webgpu/goffi/ffi"}},
			"may import an FFI module"},
		{"purego off the allowlist", archPackage{Path: m("plugins/audio"), Imports: []string{"github.com/ebitengine/purego"}},
			"may import an FFI module"},
		{"FFI look-alike", archPackage{Path: m("plugins/window"), Imports: []string{"github.com/go-webgpu/goffix"}}, ""},
		{"init in a plugin", archPackage{Path: m("plugins/render"), Inits: []string{"register.go"}},
			"declares func init"},
		{"init in core", archPackage{Path: m("core"), Inits: []string{"x.go"}},
			"declares func init"},
		{"init in contracts", archPackage{Path: m("contracts/gfx"), Inits: []string{"x_test.go"}},
			"declares func init"},
		{"init in a composition root", archPackage{Path: m("cmd/window"), Inits: []string{"main.go"}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := checkArchitecture([]archPackage{tt.pkg})
			switch {
			case tt.want == "" && len(got) != 0:
				t.Errorf("unexpected violations: %q", got)
			case tt.want != "" && (len(got) != 1 || !strings.Contains(got[0], tt.want)):
				t.Errorf("violations = %q, want one containing %q", got, tt.want)
			}
		})
	}
}

// TestFenceListsCatchStaleEntries proves the allowlist checks fire.
func TestFenceListsCatchStaleEntries(t *testing.T) {
	saveUnsafe, saveFFI, saveInit := unsafeAllowlist, ffiAllowlist, initAllowlist
	t.Cleanup(func() { unsafeAllowlist, ffiAllowlist, initAllowlist = saveUnsafe, saveFFI, saveInit })

	pkgs := []archPackage{
		{Path: modulePath + "/core/vec", Imports: []string{"unsafe"}},
		{Path: modulePath + "/plugins/window", Imports: []string{"github.com/go-webgpu/goffi/ffi"}},
		{Path: modulePath + "/plugins/render", Inits: []string{"lock.go"}},
	}
	initAllowlist = map[string]string{modulePath + "/plugins/render/lock.go": "locks the thread"}
	unsafeAllowlist = map[string]string{modulePath + "/core/vec": "kernels"}
	ffiAllowlist = map[string]string{modulePath + "/plugins/window": "window system calls"}
	if v := checkFenceLists(pkgs); len(v) != 0 {
		t.Fatalf("exact lists: unexpected violations %q", v)
	}
	if v := checkArchitecture(pkgs); len(v) != 0 {
		t.Fatalf("listed packages: unexpected violations %q", v)
	}
	withBulk := append(pkgs, archPackage{Path: modulePath + "/contracts/assets", GoFiles: []string{"bulk.go"}})
	if v := checkFenceLists(withBulk); len(v) != 1 || !strings.Contains(v[0], `contracts/assets does not import "unsafe"`) {
		t.Fatalf("expected a stale packed asset copy entry, got %q", v)
	}

	unsafeAllowlist = map[string]string{modulePath + "/plugins/render": "buffer casts", modulePath + "/core/vec": ""}
	ffiAllowlist = map[string]string{modulePath + "/core": "x"}
	initAllowlist = map[string]string{modulePath + "/plugins/render/gone.go": ""}
	got := strings.Join(checkFenceLists(pkgs), "\n")
	for _, want := range []string{
		`plugins/render does not import "unsafe"`,
		"core/vec has no reason",
		"core is not a Tier 2 plugin",
		"core imports no FFI module",
		"render/gone.go has no reason",
		"render/gone.go declares no init function",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("violations %q do not mention %q", got, want)
		}
	}
}

// checkArchitecture returns one message per broken rule.
func checkArchitecture(pkgs []archPackage) []string {
	var out []string
	allowedUnsafe := unsafePackages(pkgs)
	for _, p := range pkgs {
		rel, ok := strings.CutPrefix(p.Path, modulePath+"/")
		if !ok {
			rel = "" // the module root package
		}
		for _, f := range p.CgoUses {
			out = append(out, p.Path+": "+f+` imports "C"; the module builds with CGO_ENABLED=0`)
		}
		if !under(rel, "cmd") {
			for _, f := range p.Inits {
				if initAllowlist[p.Path+"/"+f] != "" {
					continue
				}
				out = append(out, p.Path+": "+f+" declares func init; no registration in init(): "+
					"list plugins in the cmd/ composition root instead")
			}
		}
		for _, imp := range p.Imports {
			if under(imp, "github.com/trogonengine/waterworks") {
				out = append(out, p.Path+" imports Waterworks: "+imp)
			}
			if imp == cgoPseudoPkg {
				if len(p.CgoUses) == 0 {
					out = append(out, p.Path+` imports "C"; the module builds with CGO_ENABLED=0`)
				}
				continue
			}
			if imp == "unsafe" {
				if _, ok := allowedUnsafe[p.Path]; !ok {
					out = append(out, p.Path+`: imports "unsafe"; only the packages on unsafeAllowlist may`)
				}
				continue
			}
			if slices.ContainsFunc(ffiModules, func(m string) bool { return under(imp, m) }) {
				if _, ok := ffiAllowlist[p.Path]; !ok {
					out = append(out, p.Path+": imports "+imp+"; only the Tier 2 platform plugins on ffiAllowlist may import an FFI module")
				}
				continue
			}
			switch {
			case imp == modulePath+"/testscene/testdevice" || imp == modulePath+"/plugins/render/internal/shadertest":
				out = append(out, p.Path+": imports test fixture "+imp+" outside its integration suite")
			case rel == "internal/gpupolicy":
				if imp != "github.com/gogpu/gputypes" {
					out = append(out, p.Path+": imports "+imp+"; GPU feature policy may import only github.com/gogpu/gputypes")
				}
			case rel == "internal/gpulimits":
				if imp != "github.com/gogpu/gputypes" && imp != modulePath+"/contracts/gfx" && imp != "fmt" {
					out = append(out, p.Path+": imports "+imp+"; GPU limits may import only gputypes, contracts/gfx and fmt")
				}
			case rel == "internal/builtinshader":
				if !isStdlib(imp) && imp != modulePath+"/contracts/gfx" && !under(imp, "github.com/trogonengine/shader") {
					out = append(out, p.Path+": imports "+imp+"; shader compiler may import only the standard library, contracts/gfx and shader")
				}
			case under(rel, "core"):
				if !isStdlib(imp) && !under(imp, modulePath+"/core") {
					out = append(out, p.Path+": imports "+imp+"; core/ may import only the standard library")
				}
			case under(rel, "game/gameplay"):
				// Only the scene authoring package constructs a concrete store.
				if !isStdlib(imp) && !under(imp, mathglPath) && !under(imp, modulePath+"/core") &&
					!under(imp, modulePath+"/contracts") && !under(imp, modulePath+"/game/gameplay") &&
					!(rel == "game/gameplay/code" && imp == modulePath+"/plugins/world") {
					out = append(out, p.Path+": imports "+imp+"; gameplay may import only core, contracts, mathgl and its own packages")
				}
			case under(rel, "game"):
				if under(imp, modulePath+"/presentation/ui") || under(imp, audioDrivers) || under(imp, "github.com/gogpu") || slices.ContainsFunc(graphicsForks, func(m string) bool { return under(imp, m) }) {
					out = append(out, p.Path+": imports "+imp+"; game/ may not import gogpu directly")
				}
			case under(rel, "contracts"):
				if !isStdlib(imp) && !under(imp, mathglPath) &&
					!under(imp, modulePath+"/core") && !under(imp, modulePath+"/contracts") {
					out = append(out, p.Path+": imports "+imp+
						"; contracts/ may import only the standard library, core/, contracts/ and "+mathglPath)
				}
			case under(rel, "plugins"):
				// Host callbacks and the mixer adapter use the public device API.
				if imp == audioDrivers && (rel == "plugins/audio/gogpu" || rel == "plugins/audio/drivers/host") {
					continue
				}
				// A package's external tests (package x_test) import x itself,
				// which counts as its own subtree.
				// Studio measures shaped text. The retarget helper works on
				// skeletons and clips defined in its parent package.
				// The collider adapter returns nav.Solid from its parent.
				if rel == "plugins/ui" && imp == modulePath+"/plugins/text/shape" ||
					rel == "plugins/anim/retarget" && imp == modulePath+"/plugins/anim" ||
					rel == "plugins/nav/colliders" && imp == modulePath+"/plugins/nav" {
					continue
				}
				// Scene extraction selects paging policies. Geometry pages use
				// incremental mesh uploads and textures decode only visible blocks.
				// Backend selection belongs to the application.
				if streamingImport(rel, imp) {
					continue
				}
				if under(imp, modulePath+"/plugins") && !under(imp, p.Path) {
					out = append(out, p.Path+": imports "+imp+"; plugins never import other plugins")
				}
			}
		}
	}
	return out
}

func streamingImport(rel, imp string) bool {
	const renderer = modulePath + "/plugins/render"
	switch rel {
	case "plugins/scenerender":
		return imp == renderer || imp == renderer+"/resources/geometrypages" || imp == renderer+"/resources/virtualtexture"
	case "plugins/render/resources/geometrypages":
		return imp == renderer
	case "plugins/render/resources/virtualtexture":
		return imp == renderer+"/media/bc" || imp == renderer+"/resources/neuraltexture"
	}
	return false
}

// under reports whether path is dir or inside it, by whole path elements.
func under(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+"/")
}

// isStdlib reports whether path names a standard-library package, using the
// go command's own rule: the first path element contains no dot.
func isStdlib(path string) bool {
	if path == cgoPseudoPkg {
		return false
	}
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

// listedPackage holds the fields of `go list -json` this test reads.
type listedPackage struct {
	ImportPath     string
	Dir            string
	Imports        []string
	TestImports    []string
	XTestImports   []string
	GoFiles        []string
	CgoFiles       []string
	TestGoFiles    []string
	XTestGoFiles   []string
	IgnoredGoFiles []string
	Error          *struct{ Err string }
}

// Integration tests need the real world store or renderer. Permit only
// these package pairs in the corresponding test suite. Production imports
// and files excluded by build tags always follow the regular plugin rules.
func integrationTestImport(pkg, imp string, external bool) bool {
	switch pkg {
	// These tests construct GPU handles or inspect private cache state.
	// Production files still need an explicit unsafeAllowlist entry.
	case modulePath + "/presentation/ui/app", modulePath + "/presentation/ui/drawing/compositor", modulePath + "/presentation/ui/core/gpuview",
		modulePath + "/presentation/ui/desktop", modulePath + "/presentation/ui/internal/gputest", modulePath + "/presentation/ui/internal/rastercache",
		modulePath + "/presentation/ui/internal/rastertest", modulePath + "/presentation/ui/drawing/primitives":
		return imp == "unsafe"
	case "github.com/trogonengine/trogon/content/assets/link":
		return external && imp == "github.com/trogonengine/trogon/content/assets/bake"
	case "github.com/trogonengine/trogon/actors/animation/entity", "github.com/trogonengine/trogon/simulation/physics", "github.com/trogonengine/trogon/foundation/core/gameplay", "github.com/trogonengine/trogon/foundation/core/gameplay/scenario":
		return external && imp == "github.com/trogonengine/trogon/foundation/core/store"
	case "github.com/trogonengine/trogon/graphics/render":
		return !external && imp == "github.com/trogonengine/trogon/graphics/render/internal/shadertest"
	case "github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi":
		return !external && (imp == "github.com/trogonengine/trogon/graphics/render/backend/wgpu" || imp == "github.com/trogonengine/trogon/graphics/render/internal/shadertest")
	case "github.com/trogonengine/trogon/graphics/render/resources/geometrypages":
		return !external && (imp == "github.com/trogonengine/trogon/graphics/render/backend/wgpu" || imp == "github.com/trogonengine/trogon/graphics/render/backend/null")
	case "github.com/trogonengine/trogon/graphics/render/scene/scenerender":
		return !external && (imp == "github.com/trogonengine/trogon/graphics/render/backend/null" || imp == "github.com/trogonengine/trogon/graphics/render/testscene/testdevice")
	case "github.com/trogonengine/trogon/graphics/render/resources/virtualtexture":
		return !external && imp == "github.com/trogonengine/trogon/graphics/render/testscene/testdevice"
	case "github.com/trogonengine/trogon/graphics/render/scene/scene2d", "github.com/trogonengine/trogon/graphics/render/scene/worldui":
		return !external && (imp == "github.com/trogonengine/trogon/graphics/render" || imp == "github.com/trogonengine/trogon/graphics/render/backend/wgpu")
	}
	return false
}

func TestIntegrationTestImports(t *testing.T) {
	const org = modulePath + "/"
	for _, tt := range []struct {
		pkg, imp       string
		external, want bool
	}{
		{"presentation/ui/desktop", "authoring/editor", true, false},
		{"content/assets/link", "content/assets/bake", true, true},
		{"content/assets/link", "content/assets/bake", false, false},
		{"actors/animation/entity", "foundation/core/store", true, true},
		{"actors/animation/entity", "foundation/core/store", false, false},
		{"actors/animation/entity", "graphics/render", true, false},
		{"simulation/physics", "foundation/core/store", true, true},
		{"simulation/physics", "foundation/core/store", false, false},
		{"simulation/physics", "graphics/render", true, false},
		{"foundation/core/gameplay", "foundation/core/store", true, true},
		{"foundation/core/gameplay", "foundation/core/store", false, false},
		{"graphics/render/lighting/dynamicgi", "graphics/render/internal/shadertest", false, true},
		{"graphics/render/lighting/dynamicgi", "graphics/render/internal/shadertest", true, false},
		{"graphics/render/scene/scenerender", "graphics/render/testscene/testdevice", false, true},
		{"graphics/render/resources/virtualtexture", "graphics/render/testscene/testdevice", false, true},
		{"graphics/render/resources/virtualtexture", "graphics/render/backend/wgpu", false, false},
		{"graphics/render/lighting/dynamicgi", "graphics/render/backend/wgpu", false, true},
		{"graphics/render/lighting/dynamicgi", "graphics/render/backend/wgpu", true, false},
		{"graphics/render/resources/geometrypages", "graphics/render/backend/null", false, true},
		{"graphics/render/resources/geometrypages", "graphics/render/backend/wgpu", false, true},
		{"graphics/render/resources/geometrypages", "graphics/render/backend/wgpu/internal", false, false},
		{"graphics/render/scene/scenerender", "graphics/render/backend/null", false, true},
		{"graphics/render/scene/scenerender", "graphics/render/backend/wgpu", false, false},
		{"graphics/render/scene/scene2d", "graphics/render", false, true},
		{"graphics/render/scene/worldui", "graphics/render/backend/wgpu", false, true},
		{"graphics/render/scene/worldui", "graphics/render/backend/wgpu/internal", false, false},
		{"graphics/render/scene/worldui", "graphics/render/backend/null", false, false},
	} {
		if got := integrationTestImport(org+tt.pkg, org+tt.imp, tt.external); got != tt.want {
			t.Errorf("%s importing %s (external=%t): got %t, want %t", tt.pkg, tt.imp, tt.external, got, tt.want)
		}
	}
}

// loadModulePackages lists every package in the module with `go list` and
// adds the imports of files excluded by build constraints.
func loadModulePackages(t *testing.T) []archPackage {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("go command not found: %v", err)
	}
	cmd := exec.Command(goTool, append([]string{"list", "-e",
		"-json=ImportPath,Dir,Imports,TestImports,XTestImports,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles,IgnoredGoFiles,Error"}, "./...")...)
	// With cgo enabled, go list reports cgo files as CgoFiles instead of
	// ignoring them; ignored files are parsed below either way.
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.Bytes())
	}

	var pkgs []archPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var lp listedPackage
		if err := dec.Decode(&lp); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("decoding go list output: %v", err)
		}
		// A package whose files are all excluded by build constraints is
		// still checked through its ignored files; any other error is fatal.
		if lp.Error != nil && len(lp.IgnoredGoFiles) == 0 {
			t.Fatalf("go list: package %s: %s", lp.ImportPath, lp.Error.Err)
		}

		p := archPackage{Path: architecturePath(lp.ImportPath), CgoUses: slices.Clone(lp.CgoFiles), GoFiles: lp.GoFiles}
		imports := slices.Clone(lp.Imports)
		addTests := func(paths []string, external bool) {
			for _, path := range paths {
				if !integrationTestImport(lp.ImportPath, path, external) {
					imports = append(imports, path)
				}
			}
		}
		addTests(lp.TestImports, false)
		// The external null-device suite is a mixer integration test. Check
		// its imports at the mixer root. Implementation files, internal
		// tests and excluded files keep the stricter device boundary.
		if lp.ImportPath == "github.com/trogonengine/trogon/audio/mixer/null" {
			suite := archPackage{Path: architecturePath("github.com/trogonengine/trogon/audio/mixer")}
			for _, path := range lp.XTestImports {
				suite.Imports = append(suite.Imports, architecturePath(path))
			}
			pkgs = append(pkgs, suite)
		} else {
			addTests(lp.XTestImports, true)
		}
		for _, f := range slices.Concat(lp.GoFiles, lp.CgoFiles, lp.TestGoFiles, lp.XTestGoFiles, lp.IgnoredGoFiles) {
			name := filepath.Join(lp.Dir, f)
			imps, hasInit, err := scanFile(name)
			if err != nil {
				t.Fatalf("parsing %s: %v", name, err)
			}
			if hasInit {
				p.Inits = append(p.Inits, f)
			}
			if !slices.Contains(lp.IgnoredGoFiles, f) {
				continue // go list reported its imports
			}
			if slices.Contains(imps, cgoPseudoPkg) {
				p.CgoUses = append(p.CgoUses, f)
			}
			imports = append(imports, imps...)
		}
		for i, imp := range imports {
			imports[i] = architecturePath(imp)
		}
		slices.Sort(imports)
		p.Imports = slices.Compact(imports)
		pkgs = append(pkgs, p)
	}
	return pkgs
}

// scanFile returns the import paths of one Go file and whether it declares
// a package-level func init.
func scanFile(name string) (imports []string, hasInit bool, err error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, false, err
	}
	for _, spec := range f.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, false, err
		}
		imports = append(imports, p)
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == "init" {
			hasInit = true
		}
	}
	return imports, hasInit, nil
}

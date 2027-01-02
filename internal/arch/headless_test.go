package arch_test

// The headless binary built with null backends links none of the windowed
// client's runtime libraries (docs/blueprint/01-vision-scope-constraints.md,
// "Runtime dependencies are not zero"; 15-edge-cases.md, section 15.16).
//
// cmd/headless built with -tags nullbackend has only the null render
// backend (there is no audio plugin yet, so no audio backend to null). The
// windowed client reaches the C library loader, the GPU driver and the
// window system through gogpu and its FFI layer, so:
//
//   - on every cross-build target its dependency graph holds no package of
//     gogpu or of an FFI module;
//   - on Linux the binary is fully static: no ELF interpreter and no
//     DT_NEEDED library. (Every Windows and macOS Go binary links the
//     system's own kernel32 or libSystem, so the graph rule is the check
//     there.)

import (
	"debug/elf"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	headlessPkg = modulePath + "/cmd/headless"
	nullTag     = "nullbackend"
)

// graphicsForks are the TrogonEngine forks of the gogpu modules. They share
// the organization prefix with the engine modules, so they are listed.
var graphicsForks = []string{
	"github.com/trogonengine/platform", "github.com/trogonengine/gpu", "github.com/trogonengine/shader",
	"github.com/trogonengine/canvas", "github.com/trogonengine/ui", "github.com/trogonengine/audio",
}

// runtimeLibraryModules are the modules through which the windowed client
// loads system libraries at run time: gogpu's window and GPU stack, and the
// FFI modules.
var runtimeLibraryModules = slices.Concat([]string{"github.com/gogpu", "github.com/go-webgpu"}, graphicsForks, ffiModules)

func TestHeadlessNullGraph(t *testing.T) {
	for _, target := range crossTargets {
		pkgs := listDeps(t, target, false, []string{"-tags=" + nullTag}, headlessPkg)
		if !slices.ContainsFunc(pkgs, func(p depPackage) bool {
			return p.ImportPath == "github.com/trogonengine/trogon/graphics/render/backend/null"
		}) {
			t.Fatalf("%s: the null build of cmd/headless does not include plugins/render/null", target)
		}
		for _, v := range checkRuntimeLibraries(pkgs) {
			t.Errorf("%s: cmd/headless -tags %s: %s", target, nullTag, v)
		}
	}
}

func TestHeadlessNullBuildIsStatic(t *testing.T) {
	if testing.Short() {
		t.Skip("links cmd/headless twice; -short skips it")
	}
	dir := t.TempDir()
	build := func(name string, tags ...string) string {
		out := filepath.Join(dir, name)
		args := []string{"build", "-o", out}
		if len(tags) > 0 {
			args = append(args, "-tags="+strings.Join(tags, ","))
		}
		goCommandCombined(t, []string{"GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0"}, append(args, headlessPkg)...)
		return out
	}

	libs, err := dynamicLinks(build("headless-null", nullTag))
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 0 {
		t.Errorf("cmd/headless -tags %s links %q; it must be fully static", nullTag, libs)
	}

	// The default build loads the GPU driver through runtime/native, which links
	// the C library dynamically: the check must see that, or it proves
	// nothing about the null build.
	libs, err = dynamicLinks(build("headless"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(libs, func(s string) bool { return strings.HasPrefix(s, "libc.so") }) {
		t.Errorf("the default cmd/headless build links %q; expected libc.so through runtime/native. "+
			"If gogpu no longer links libc dynamically, this control needs a new witness", libs)
	}
}

// TestRuntimeLibraryRuleCatchesViolations proves the graph rule fires.
func TestRuntimeLibraryRuleCatchesViolations(t *testing.T) {
	mod := func(p string) *struct{ Path, Version string } {
		return &struct{ Path, Version string }{Path: p, Version: "v1.0.0"}
	}
	pkgs := []depPackage{
		{ImportPath: "fmt", Standard: true},
		{ImportPath: "github.com/trogonengine/trogon/graphics/render/backend/null", Module: mod(modulePath)},
		{ImportPath: "github.com/go-gl/mathgl/mgl32", Module: mod("github.com/go-gl/mathgl")},
		{ImportPath: "golang.org/x/sys/unix", Module: mod("golang.org/x/sys")},
	}
	if v := checkRuntimeLibraries(pkgs); len(v) != 0 {
		t.Errorf("clean graph: unexpected violations %q", v)
	}
	if v := checkRuntimeLibraries([]depPackage{{ImportPath: "runtime/native", Standard: true}}); len(v) != 1 {
		t.Errorf("runtime/native: violations = %q, want one", v)
	}
	for _, pkg := range []string{modulePath + "/presentation/ui/widget", modulePath + "/audio/drivers/host"} {
		if v := checkRuntimeLibraries([]depPackage{{ImportPath: pkg, Module: mod(modulePath)}}); len(v) != 1 {
			t.Errorf("%s: violations = %q, want one", pkg, v)
		}
	}
	for _, bad := range slices.Concat(graphicsForks, []string{"github.com/gogpu/wgpu", "github.com/go-webgpu/goffi", "github.com/trogonengine/goffi", "github.com/ebitengine/purego"}) {
		v := checkRuntimeLibraries(append(slices.Clone(pkgs), depPackage{ImportPath: bad + "/x", Module: mod(bad)}))
		if len(v) != 1 || !strings.Contains(v[0], bad) {
			t.Errorf("%s: violations = %q, want one naming it", bad, v)
		}
	}
}

// checkRuntimeLibraries reports every package from a module that loads
// system libraries at run time.
func checkRuntimeLibraries(pkgs []depPackage) []string {
	var out []string
	for _, p := range pkgs {
		if under(p.ImportPath, "runtime/native") || under(p.ImportPath, modulePath+"/presentation/ui") || under(p.ImportPath, modulePath+"/audio/drivers") {
			out = append(out, p.ImportPath+" is a native runtime dependency")
			continue
		}
		if p.Module == nil {
			continue
		}
		for _, m := range runtimeLibraryModules {
			if under(p.Module.Path, m) {
				out = append(out, p.ImportPath+" (module "+p.Module.Path+") loads system libraries at run time")
				break
			}
		}
	}
	return out
}

// dynamicLinks returns what an ELF binary needs from the dynamic linker:
// its interpreter, if any, and its DT_NEEDED libraries.
func dynamicLinks(name string) ([]string, error) {
	f, err := elf.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			out = append(out, "interpreter")
		}
	}
	libs, err := f.ImportedLibraries()
	if err != nil {
		return nil, err
	}
	return append(out, libs...), nil
}

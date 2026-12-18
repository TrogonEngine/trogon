// Command check exercises the combined Studio/Render/SDK workspace. Run it
// from the directory containing go.work. JSON goes to stdout, logs to stderr.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	editorModule = "github.com/trogonengine/editor"
	renderModule = "github.com/trogonengine/render"
	sdkModule    = "github.com/trogonengine/trogon"
)

// A released dependency can satisfy an import even when a workspace
// member is missing. Only accept the three local main modules.
func checkMembers() error {
	for _, mod := range []string{editorModule, renderModule, sdkModule} {
		cmd := exec.Command("go", "list", "-m", "-f", "{{.Main}}", mod)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("checking workspace member %s: %w", mod, err)
		}
		if strings.TrimSpace(string(out)) != "true" {
			return fmt.Errorf("%s must be a workspace member", mod)
		}
	}
	return nil
}

type result struct {
	Name     string
	Passed   bool
	Required []string `json:",omitempty"`
	Missing  []string `json:",omitempty"`
	Error    string   `json:",omitempty"`
	Seconds  float64
}

type report struct {
	Host, GoVersion string
	Results         []result
	Passed          bool
}

// Go can exit successfully if a named test is skipped, renamed or removed.
// Require explicit pass events for every gate, including subtest failures.
func missing(out []byte, required []string) ([]string, error) {
	left := slices.Clone(required)
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(make([]byte, 65536), 8<<20)
	for scanner.Scan() {
		var event struct{ Action, Test string }
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			return left, err
		}
		if event.Action == "pass" && event.Test != "" {
			if i := slices.Index(left, event.Test); i >= 0 {
				left = slices.Delete(left, i, i+1)
			}
		}
	}
	return left, scanner.Err()
}

func (r *report) run(name string, env, required []string, args ...string) {
	fmt.Fprintln(os.Stderr, "Checking", name)
	start := time.Now()
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	item := result{Name: name, Required: required, Seconds: time.Since(start).Seconds()}
	if len(required) > 0 {
		var parseErr error
		item.Missing, parseErr = missing(out, required)
		if err == nil {
			err = parseErr
		}
	}
	if err != nil {
		item.Error = err.Error()
	}
	item.Passed = err == nil && len(item.Missing) == 0
	if !item.Passed {
		r.Passed = false
		fmt.Fprintf(os.Stderr, "%s failed (%v), missing passes %v\n%s\n", name, err, item.Missing, out)
	}
	r.Results = append(r.Results, item)
}

func (r *report) tests(label, pkg string, names ...string) {
	r.run(label, nil, names, "test", "-json", "-count=1", "-run", "^("+strings.Join(names, "|")+")$", pkg)
}

func main() {
	matrix := flag.Bool("matrix", false, "cross-build Studio, the multiplayer example and the window command")
	buildsOnly := flag.Bool("builds-only", false, "run just the cross-build matrix")
	vulkan := flag.Bool("vulkan", false, "require Vulkan shader parity and allocation checks")
	dx12 := flag.Bool("dx12", false, "require Direct3D 12 shader parity on a Windows adapter")
	metal := flag.Bool("metal", false, "require Metal shader parity on a macOS adapter")
	arm64 := flag.Bool("arm64", false, "require ARM64 replay checks on this host or with TROGON_QEMU_AARCH64")
	udp := flag.Bool("udp", false, "run a two-process loopback UDP session")
	atspi := flag.Bool("atspi", false, "require the private Linux AT-SPI registry and native client test")
	flag.Parse()
	if *buildsOnly && (*vulkan || *udp || *atspi || *dx12 || *metal || *arm64) {
		fmt.Fprintln(os.Stderr, "-builds-only excludes runtime checks")
		os.Exit(2)
	}
	qemu := os.Getenv("TROGON_QEMU_AARCH64")
	if *arm64 && qemu == "" && runtime.GOARCH != "arm64" {
		fmt.Fprintln(os.Stderr, "-arm64 needs an ARM64 host or TROGON_QEMU_AARCH64")
		os.Exit(2)
	}
	work, err := filepath.Abs("go.work")
	if err != nil {
		panic(err)
	}
	if _, err = os.Stat(work); err != nil {
		fmt.Fprintln(os.Stderr, "Run from the combined workspace directory")
		os.Exit(2)
	}
	os.Setenv("GOWORK", work)
	os.Setenv("CGO_ENABLED", "0")
	os.Setenv("GOD3_GFX_BACKEND", "software")
	if err := checkMembers(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	r := report{Host: runtime.GOOS + "/" + runtime.GOARCH, GoVersion: runtime.Version(), Passed: true}
	if !*buildsOnly {
		r.tests("Studio extensions", editorModule+"/studio", "TestExtensionCommands")
		r.tests("distribute example", editorModule+"/examples/distribute", "TestDistributeFromAnotherDirectory", "TestDistributeIsAnEditorCommand")
		r.tests("SDK platforms example", sdkModule+"/examples/platforms", "TestPlatformMovesAndReports", "TestRenderedFrameChanges")
		r.tests("SDK plugin host", sdkModule+"/plugin", "TestServe", "TestLifecycle")
		r.tests("SDK physics queries", sdkModule+"/cmd/internal/integration", "TestPhysicsMeshTriggerAndQueries")
		r.tests("Studio", editorModule+"/studio", "TestMapPass", "TestRouteInspector", "TestRecordRoute", "TestMeshCharacter", "TestDialogueEdit", "TestDialogueSound", "TestAccessControls", "TestAccessModalAndEntry", "TestAccessViewsAndSettings")
		r.tests("shared renderer modules", renderModule, "TestBuiltinModuleReuse", "TestSharedModuleReload", "TestConcurrentBuiltinModules", "TestRetryBuiltinModule", "TestCloseDuringBuiltinCompile")
		r.tests("HLSL and MSL output", renderModule, "TestBuiltinShaderTargets")
		r.tests("shader backend selection", renderModule+"/wgpu", "TestNativeBuiltinSelection", "TestCrossBitCount", "TestGrantedLimitsFallback")
		r.tests("window device limits", renderModule+"/window", "TestWindowDevicePreflight")
		r.tests("dynamic resolution", renderModule, "TestDynamicResolution", "TestDynamicResolutionPolicy", "TestDynamicResolutionLimits", "TestDynamicResolutionErrors", "TestDynamicResolutionImage")
		r.tests("post-process volumes", renderModule, "TestPostProcessVolumes", "TestPostProcessSettings", "TestPostProcessPrewarm", "TestDeviceLossRecovery", "TestPostProcessImage", "TestPostProcessEdges")
		r.tests("rig slots and base pose", editorModule+"/character", "TestRigSlots", "TestRigJointOffset", "TestRigAudition")
		r.tests("rig controls", editorModule+"/studio", "TestRigEditor", "TestRigSlotControls", "TestRigActions")
		r.tests("joint key edits", editorModule+"/character", "TestJointKeys")
		r.tests("pose timeline", editorModule+"/studio", "TestPoseEditor", "TestPoseTimeline", "TestPoseActions")
		r.tests("transparent meshes", editorModule+"/studio", "TestMeshBlend", "TestMeshBlendCrossing", "TestMeshBlendLimit")
		r.tests("screen designer accessibility", editorModule+"/studio", "TestDesignerAccessibility", "TestDesignerAccessibilityPrivacy")
		r.tests("accessible actions", editorModule+"/studio", "TestAccessibilityActions", "TestAccessibilityActionsModal", "TestAccessibilityActionsCancel")
		r.tests("map projection isolation", editorModule+"/map2d", "TestProjectionIsolation")
		r.tests("mixed layout routes", editorModule+"/layout", "TestProjectionsVisitSameCheckpoints", "TestLockedRoomSurvivesRegeneration")
		r.tests("layout views in Studio", editorModule+"/studio", "TestLayoutIn2DAnd3D")
		r.tests("one-way platforms", editorModule+"/map2d", "TestOneWayPlatform", "TestOneWayGoal", "TestOneWayDocument")
		r.tests("platform inspector and replay", editorModule+"/studio", "TestPlatformSwitch", "TestLedgeExample")
		r.tests("rigid body simulation", editorModule+"/map2d", "TestBodyPersistence", "TestBodyPlay", "TestBodyReplay", "TestBodyValidation", "TestBodyLayersAndOneWay", "TestBodyFallBoundary", "TestBodyLiveEdits", "TestBodyPushLimit", "TestBodyAllocs")
		polygons := []string{"TestPolygonProjection", "TestPolygonPersistence", "TestPolygonValidation", "TestPolygonPlay", "TestPolygonBodyReplay", "TestPolygonOneWay", "TestPolygonAllocs", "TestPolygonSpin"}
		r.tests("convex colliders", editorModule+"/map2d", polygons...)
		r.tests("polygon inspector and picking", editorModule+"/studio", "TestPolygonInspector", "TestPolygonPick", "TestSlopeExample", "TestPolygonLimits")
		if *arm64 {
			const pkg = editorModule + "/map2d"
			names := append(slices.Clone(polygons), "TestBodyReplay")
			if qemu == "" {
				r.tests("ARM64 host replay", pkg, names...)
			} else {
				r.run("emulated Linux ARM64 replay", []string{"GOOS=linux", "GOARCH=arm64"}, names, "test", "-json", "-count=1", "-exec", qemu, "-run", "^("+strings.Join(names, "|")+")$", pkg)
			}
		}
		r.tests("project startup scene", editorModule+"/cmd/editor", "TestProjectFirstScene")
		r.tests("rigid body inspector", editorModule+"/studio", "TestBodyInspector", "TestCrateExample", "TestBodyColliderConstraints")
		r.tests("facial animation", editorModule+"/studio", "TestFaceSpeech", "TestFaceExpression", "TestFaceGazeBlink")
		r.tests("preview lighting", editorModule+"/studio", "TestMeshLighting", "TestMeshLightingMaterials", "TestMeshLightingDirection", "TestLightPanel")
		r.tests("imported motion keys", editorModule+"/character", "TestClipKeys", "TestClipKeyInterpolation", "TestClipKeyRefused")
		r.tests("imported motion timeline", editorModule+"/studio", "TestPoseClipKeys", "TestPoseClipActions", "TestPoseClipTiming")
		r.tests("motion import", editorModule+"/character", "TestImportClip", "TestClipStepAndGLB", "TestClipRefused")
		r.tests("character preview", editorModule+"/studio", "TestClipPicker", "TestMeshTexture", "TestMeshTextureSampler", "TestMeshTextureLimits")
		r.tests("multiplayer consumer", sdkModule+"/examples/multiplayer", "TestReplayAfterReconnect")
		if *udp {
			label := "loopback UDP"
			if os.Getenv("TROGON_QEMU_AARCH64") != "" {
				label += " with emulated ARM64 guest"
			}
			r.tests(label, sdkModule+"/examples/multiplayer", "TestUDPProcesses")
		}
		if *atspi {
			names := []string{"TestTree", "TestReadOnlyControls", "TestDesignerReadOnly", "TestNoBus", "TestPrivateBus"}
			r.run("Linux AT-SPI registry and libatspi client", []string{"TROGON_ATSPI_TEST=1", "TROGON_ATSPI_CLIENT=1"}, names, "test", "-json", "-count=1", "-run", "^("+strings.Join(names, "|")+")$", editorModule+"/internal/atspi")
		}
		r.tests("rollback", sdkModule+"/netcode/rollback", "TestSameForEveryone")
		r.tests("network allocations", sdkModule+"/netcode", "TestRunningAllocatesNothing")
		r.tests("replay and reconnect", sdkModule+"/cmd/internal/together", "TestRecorded", "TestTogether")
		r.tests("software allocation budgets", sdkModule+"/cmd/internal/integration", "TestGPUAllocationOwner", "TestPhysicsStepAllocatesNothing", "TestThirdPartyFrameBytes")
		if runtime.GOOS == "linux" {
			r.tests("child process frame budget", sdkModule+"/headless/child", "TestRunawayBuildKilled")
			names := []string{"TestRunawayBuildKilled", "TestPassingChild", "TestGroupKilled", "TestCancel", "TestSignaled"}
			r.run("single Go processor", nil, names, "test", "-json", "-cpu=1", "-count=1", "-run", "^("+strings.Join(names, "|")+")$", sdkModule+"/headless/child")
		}
		if *dx12 {
			os.Setenv("GOD3_GFX_BACKEND", "dx12")
			r.tests("Direct3D 12 shaders", renderModule, "TestDX12BuiltinParity", "TestPostProcessImage", "TestPostProcessEdges", "TestDynamicResolutionImage")
			r.tests("Direct3D 12 morph indexing", renderModule+"/wgpu", "TestDX12CrossBitCount")
		}
		if *metal {
			os.Setenv("GOD3_GFX_BACKEND", "metal")
			r.tests("Metal shaders", renderModule, "TestMetalBuiltinParity", "TestPostProcessImage", "TestPostProcessEdges", "TestDynamicResolutionImage")
			r.tests("Metal morph indexing", renderModule+"/wgpu", "TestMetalCrossBitCount")
		}
		if *vulkan {
			os.Setenv("GOD3_GFX_BACKEND", "vulkan")
			r.tests("Vulkan 2D map", editorModule+"/studio", "TestMapPass")
			r.tests("Vulkan shaders", renderModule, "TestVulkanBuiltinParity", "TestPostProcessImage", "TestPostProcessEdges", "TestDynamicResolutionImage")
			r.tests("Vulkan morph indexing", renderModule+"/wgpu", "TestVulkanCrossBitCount")
			r.tests("Vulkan allocation budget", sdkModule+"/cmd/internal/integration", "TestThirdPartyFrameBytes")
		}
	}
	if *matrix || *buildsOnly {
		for _, target := range strings.Fields("linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 js/wasm") {
			system, arch, _ := strings.Cut(target, "/")
			r.run(target, []string{"GOOS=" + system, "GOARCH=" + arch}, nil, "build", "-p", "6", "-o", os.DevNull, sdkModule+"/cmd/window", sdkModule+"/examples/multiplayer", editorModule+"/cmd/editor", renderModule+"/cmd/looks")
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if enc.Encode(r) != nil || !r.Passed {
		os.Exit(1)
	}
}

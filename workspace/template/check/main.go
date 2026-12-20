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
// member is missing. Require local copies of the entry points and the agent API.
func checkMembers() error {
	for _, mod := range []string{editorModule, renderModule, sdkModule, "github.com/trogonengine/agents"} {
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
		r.tests("spatial graph and replay", "github.com/trogonengine/procedural",
			"TestSharedNodesAreSeededPerLayout", "TestCompileLayoutNamesNodes", "TestTraceSharedLayouts",
			"TestTraceFirstMove", "TestTraceDuplicatesAndUnknown", "TestCellEditBoundaries",
			"TestCellsMatchTheWholeRunInAnySchedule", "TestCancelledUpdateKeepsThePreviousResult")
		r.tests("atomic graph rerun", editorModule+"/procgraph", "TestTraceAndAtomicRerun")
		r.tests("text metrics and fallback", "github.com/trogonengine/text/shape",
			"TestEmojiDiscovery", "TestHostShaperIsolation", "TestAdvancesFollowFractionalSizes",
			"TestMixedDirection", "TestCombiningMarks", "TestLineBreaks", "TestGraphemes")
		r.tests("Studio graph", editorModule+"/studio", "TestGraphFirstInvalidEdge", "TestGraphRerunBranch",
			"TestGraphHandEditsSurviveRerun", "TestGraphBakeOneUndo", "TestGraphTraceSelection")
		r.tests("prefab document", editorModule+"/document", "TestPrefabPromotion", "TestPrefabRecoveryAndVariant", "TestPrefabStaleReview", "TestPrefabMissing", "TestPrefabInterruptedSave", "TestPrefabInterruptedUndo", "TestPrefabMatchingOverride", "TestPrefabWorkspaceSource")
		r.tests("Studio prefab inspector", editorModule+"/studio", "TestPrefabInspector")
		r.tests("Studio extensions", editorModule+"/studio", "TestExtensionCommands")
		r.tests("distribute example", editorModule+"/examples/distribute", "TestDistributeFromAnotherDirectory", "TestDistributeIsAnEditorCommand")
		r.tests("SDK platforms example", sdkModule+"/examples/platforms", "TestPlatformMovesAndReports", "TestRenderedFrameChanges")
		r.tests("Procedural trail and navigation", sdkModule+"/plugin/trail", "TestForest", "TestCrossing", "TestRejectedTrail")
		r.tests("Courier simulation", sdkModule+"/examples/expedition/game", "TestCourier", "TestViewport")
		r.run("Headless agent modes", nil, []string{"TestAgentLite", "TestAgentLiteFlags"}, "test", "-json", "-count=1", "-tags=agentapi,nullbackend", "-run", "^TestAgentLite", sdkModule+"/headless")
		cleanup := []string{"TestExpireAdjacentWorkspaces", "TestSchedulerForgetsClosedSessions", "TestRetireUnderQueuePressure", "TestIdleNoticesBoundedAndReleased", "TestDuplicateForkKeepsOriginal", "TestIdleWorkspaceExpires", "TestResumeOnceWithinGrace"}
		r.run("Agent session cleanup", nil, cleanup, "test", "-json", "-count=1", "-tags=agentapi", "-run", "^("+strings.Join(cleanup, "|")+")$", "github.com/trogonengine/agents/agentapi")
		r.run("Shared agent draw limit", nil, []string{"TestSharedCaptureInterval", "TestThrottledCaptureWork"}, "test", "-json", "-count=1", "-tags=agentapi", "-run", "^(TestSharedCaptureInterval|TestThrottledCaptureWork)$", "github.com/trogonengine/agents/agentapi")
		r.tests("On-demand scene extraction", sdkModule+"/headless", "TestOnDemand")
		r.tests("Screen UI targets and layers", renderModule, "TestLayers", "TestObjects")
		r.tests("Screen UI validation", renderModule+"/screenui", "TestMistakes", "TestLevel")
		r.tests("SDK plugin host", sdkModule+"/plugin", "TestServe", "TestLifecycle", "TestSiblingIsolation", "TestIsolatedCorePlugin", "TestOptionalStartup", "TestLiveReload")
		if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
			r.tests("Configured swapchain dimensions", "github.com/trogonengine/gpu/internal/core", "TestSurfaceConfiguredExtent")
			r.tests("Window resolve dimensions", "github.com/trogonengine/platform", "TestRenderTargetConfiguredExtent", "TestPrepareFrameResizeFailure")
			r.tests("Linux Vulkan loader policy", "github.com/trogonengine/gpu/internal/hal/vulkan", "TestDriverTLSName")
			r.tests("plugin memory ceilings", sdkModule+"/plugin", "TestPluginMemoryCeiling", "TestPluginResidentBudget", "TestOptionalResidentStartup")
		}
		r.tests("Go preview frames", editorModule+"/internal/framepipe", "TestFrameBounds", "TestWorkerCommands", "TestWorkerReportBounds")
		r.tests("Go preview live build", editorModule+"/internal/gamepreview", "TestLiveBuild", "TestWorkerRouting")
		r.tests("Studio live plugin panel", editorModule+"/studio", "TestGameWorkerPanel")
		r.tests("atomic asset reload", "github.com/trogonengine/assets", "TestAtomicHotReload", "TestReloadReplacesDependency", "TestReloadSupersededAndReleased", "TestHotReloadPair", "TestWatcherQueuedPair", "TestWatcherLateNotification", "TestWatcherBetweenPolls", "TestWatcherRestartAndShutdown")
		r.tests("asset import diagnostics", "github.com/trogonengine/assets/bake", "TestGLTFSupportMatrix", "TestReloadRejectsInvalidMeta")
		r.tests("SDK delivery profiles", sdkModule+"/cmd/assetbake", "TestDeliveryProfile", "TestInvalidProfile", "TestAudioProfile")
		r.tests("SDK physics queries", sdkModule+"/cmd/internal/integration", "TestPhysicsMeshTriggerAndQueries", "TestPhysicsStationaryStore")
		r.tests("instance effects and atmosphere", renderModule, "TestMorphAndFade", "TestAtmosphereSampleTargets", "TestCoverageVariants", "TestCloudShadowUniform", "TestSunRange", "TestAOEdgePolicy")
		r.tests("multisample shader bindings", renderModule+"/wgsl", "TestMultisampledBindings")
		r.tests("asset preflight", sdkModule+"/internal/assetcheck", "TestMoveAndBrokenReferences", "TestCaseCollisionReachesScene", "TestSubassetsAndPrefabOverrides")
		r.tests("cancelled material bake", "github.com/trogonengine/assets/bake", "TestCancelledMaterialBake")
		r.tests("asset link review", editorModule+"/browser", "TestProjectLinks", "TestMoveReview", "TestMoveRollback", "TestMovePaths", "TestLinkProblems", "TestLinkSourceIdentity", "TestLinkSubasset")
		r.tests("Studio asset links", editorModule+"/studio", "TestAssetPanel")
		r.tests("Studio offline move", editorModule+"/cmd/editor", "TestAssetCommand")
		r.tests("material replacement", editorModule+"/browser", "TestMaterialReimport", "TestMaterialReimportConflict", "TestMaterialSphere")
		r.tests("Studio material command", editorModule+"/cmd/editor", "TestReimportCommand")
		r.tests("pak preflight", sdkModule+"/cmd/assetbake", "TestPakPreflightDoesNotWrite", "TestBakePak", "TestPakCachedWarning", "TestScenePackage")
		r.tests("incremental asset cache", "github.com/trogonengine/assets/bake", "TestPackRecoversFromDamagedCache",
			"TestChangedInputRebakesOnlyDependants", "TestBakeProfileInputs", "TestRemovedPackInputs", "TestManifestChecksBeforePublish")
		r.tests("Studio", editorModule+"/studio", "TestMapPass", "TestRouteInspector", "TestRouteComparison", "TestRecordRoute", "TestMovementInspector", "TestMovementRecording", "TestMeshCharacter", "TestDialogueEdit", "TestDialogueSound", "TestAccessControls", "TestAccessModalAndEntry", "TestAccessViewsAndSettings")
		r.tests("shared renderer modules", renderModule, "TestBuiltinModuleReuse", "TestSharedModuleReload", "TestConcurrentBuiltinModules", "TestRetryBuiltinModule", "TestCloseDuringBuiltinCompile")
		r.tests("HLSL and MSL output", renderModule, "TestBuiltinShaderTargets")
		r.tests("shader backend selection", renderModule+"/wgpu", "TestNativeBuiltinSelection", "TestCrossBitCount", "TestGrantedLimitsFallback")
		r.tests("window device limits", renderModule+"/window", "TestWindowDevicePreflight")
		r.tests("dynamic resolution", renderModule, "TestDynamicResolution", "TestDynamicResolutionPolicy", "TestDynamicResolutionLimits", "TestDynamicResolutionErrors", "TestDynamicResolutionImage")
		r.tests("post-process volumes", renderModule, "TestPostProcessVolumes", "TestPostProcessSettings", "TestPostProcessPrewarm", "TestDeviceLossRecovery", "TestPostProcessImage", "TestPostProcessEdges")
		r.tests("incompatible head diagnostics", editorModule+"/character", "TestHeadDiagnostics")
		r.tests("character reuse", editorModule+"/studio", "TestCharacterReuse")
		r.tests("character reimport", editorModule+"/character", "TestCharacterReimport", "TestReimportJoint", "TestReimportClip", "TestReimportValidation")
		r.tests("character reimport controls", editorModule+"/studio", "TestReimportPanel")
		r.tests("skeleton editing", editorModule+"/character", "TestSkeletonOperations", "TestSkeletonBind")
		r.tests("skeleton inspector and vertex positions", editorModule+"/studio", "TestSkeletonInspector", "TestSkeletonRestVertices")
		r.tests("rig slots and base pose", editorModule+"/character", "TestRigSlots", "TestRigJointOffset", "TestRigAudition")
		r.tests("rig controls", editorModule+"/studio", "TestRigEditor", "TestRigSlotControls", "TestRigActions")
		r.tests("joint key edits", editorModule+"/character", "TestJointKeys")
		r.tests("pose timeline", editorModule+"/studio", "TestPoseEditor", "TestPoseTimeline", "TestPoseActions")
		r.tests("transparent meshes", editorModule+"/studio", "TestMeshBlend", "TestMeshBlendCrossing", "TestMeshBlendLimit")
		r.tests("Studio assistive actions", editorModule+"/studio", "TestAssistReturnFocus", "TestAssistNestedFocus", "TestAssistBlockedSave", "TestAssistSwitchProject", "TestAssistTextPrivacy", "TestAccessibilityActions", "TestAccessibilityActionsModal", "TestAccessibilityActionsCancel")
		r.tests("screen designer accessibility", editorModule+"/studio", "TestDesignerAccessibility", "TestDesignerAccessibilityPrivacy", "TestAccessSceneTree", "TestAccessCanvasTree", "TestCompactToolbarNames", "TestAccessCanvasDesignerMove", "TestAccessTreeScopes")
		r.tests("scene leaf deletion", editorModule+"/document", "TestDeleteLeaf")
		r.tests("accessible actions", editorModule+"/studio", "TestAccessibilityActions", "TestAccessibilityActionsModal", "TestAccessibilityActionsCancel")
		r.tests("finite terrain decks", "github.com/trogonengine/physics", "TestGroundDecks", "TestGroundDeckBody", "TestGroundDeckHash")
		r.tests("overlapping navigation", "github.com/trogonengine/navigation", "TestLevelBridge", "TestLevelFrontier", "TestLevelStep", "TestLevelLimits")
		r.tests("streamed crossings", "github.com/trogonengine/worlds/terrain", "TestStreamedCrossings", "TestDrawnCrossings", "TestCrossingValidation", "TestCrossingRefusal", "TestCrossingRoads")
		r.tests("terrain sample reuse", "github.com/trogonengine/worlds", "TestWindowSharing", "TestPatchSeamsMatchAtEveryLevel", "TestPatchTrianglesTileTheSquare")
		r.tests("terrain request budgets", "github.com/trogonengine/worlds/terrain", "TestStreamRequests", "TestStreamOrder", "TestStreamCapacity", "TestStreamSharing", "TestGroundLoaded", "TestGroundsAfterRestore", "TestGroundsAreDeterministic", "TestIdleTickAllocates", "TestDrawingLeavesTheStateAlone")
		r.tests("terrain authoring", editorModule+"/studio", "TestTerrain", "TestTerrainOfTheGame")
		r.tests("resident routes and gate changes", "github.com/trogonengine/worlds/life", "TestWalkCacheOwnership", "TestWalkCacheRewind", "TestRoadDetourAndRestore", "TestRoamingFallsBackWhenGoalCloses", "TestScheduleInterruptionAndMidnight", "TestOffscreenMovementAndDelivery")
		r.tests("interior passages", "github.com/trogonengine/worlds/life", "TestPassageRetry", "TestStreamedPassage", "TestInteriorProjectionAndCheckpoint", "TestInteriorIsolationAndRestart", "TestInteriorErrand")
		r.tests("edited world regeneration", "github.com/trogonengine/worlds", "TestWorldEdits", "TestWorldEditConflicts", "TestWorldEditValidation", "TestRoadEditRemovesSource")
		r.tests("edited prop residency", "github.com/trogonengine/worlds/terrain", "TestStreamedEdits", "TestProps")
		r.tests("landmark tour", sdkModule+"/cmd/internal/tour", "TestTour", "TestTourStreaming", "TestEditedTour", "TestCrossingTour")
		r.tests("character imports and performance", "github.com/trogonengine/characters", "TestImportGLTF", "TestImportGLTFRejects", "TestReplayIsBitIdentical", "TestSeekAndPauseKeepLipTiming", "TestPerformerLeavesBodyUnchanged")
		r.tests("character assembly and skinning", "github.com/trogonengine/characters/presence", "TestSkinsReachThePacket", "TestJointsPoseTheSkin", "TestWeightsAtKnownTicks", "TestReplay", "TestRefused")
		r.tests("single-file passages", "github.com/trogonengine/navigation", "TestSingleFile", "TestPassageValidation", "TestPassagePriority", "TestVerticalPassages", "TestPassageAllocs", "TestSameOnEveryProcessor")
		r.tests("landmark arrivals", sdkModule+"/cmd/internal/crowd", "TestRetryDestination", "TestLandmarkTraffic")
		r.tests("foot support", sdkModule+"/cmd/internal/crowd", "TestStepSupport", "TestFeet", "TestSameOnEveryProcessor")
		r.tests("voice pause and timing", sdkModule+"/cmd/internal/crowd/speech", "TestVoiceHolds", "TestVoicePause", "TestVoiceKeepsTime")
		r.tests("speech in the crowd", sdkModule+"/cmd/internal/crowd", "TestPausedSpeech", "TestSpeechInTheGame")
		r.tests("map projection isolation", editorModule+"/map2d", "TestProjectionIsolation")
		r.tests("mixed layout routes", editorModule+"/layout", "TestProjectionsVisitSameCheckpoints", "TestLockedRoomSurvivesRegeneration", "TestLockedKeyPublication")
		r.tests("Viewport resize and instance IDs", renderModule, "TestPropVisibilityAndPicking", "TestPanelResizeAndCollapse", "TestSurfaceResizeBuckets")
		r.tests("Journal field presence", editorModule+"/document", "TestSparseFieldHistory", "TestEditorRoomRoundTrip", "TestEditorJournal", "TestArrayJournal", "TestJournalRotation")
		r.tests("Studio component fields", editorModule+"/studio", "TestComponentFieldGesture", "TestComponentFieldKeys", "TestComponentReferences", "TestComponentFieldLimits", "TestComponentFieldGroup", "TestComponentFieldReopen")
		r.tests("Studio viewport picking", editorModule+"/studio", "TestPixelPickPanel", "TestPixelPickGesture", "TestPixelPickInvalidation", "TestPixelPickDepth", "TestNearestBox")
		r.tests("Studio panel layout", editorModule+"/studio", "TestDockPersistence", "TestDockCancel", "TestDockScaleAndReset", "TestDockProjectOverride", "TestStudioSettingsCatalog", "TestStudioSettingsSearchAndReset", "TestProjectControlCatalog")
		r.tests("layout views in Studio", editorModule+"/studio", "TestLayoutIn2DAnd3D")
		r.tests("movement profiles", editorModule+"/map2d", "TestMovementProfile", "TestMovementValidation", "TestMovementPerCharacter")
		r.tests("one-way platforms", editorModule+"/map2d", "TestOneWayPlatform", "TestOneWayGoal", "TestOneWayDocument")
		r.tests("platform inspector and replay", editorModule+"/studio", "TestPlatformSwitch", "TestLedgeExample")
		r.tests("rigid body simulation", editorModule+"/map2d", "TestBodyPersistence", "TestBodyPlay", "TestBodyReplay", "TestBodyValidation", "TestBodyLayersAndOneWay", "TestBodyFallBoundary", "TestBodyLiveEdits", "TestBodyPushLimit", "TestBodyAllocs", "TestComparison")
		polygons := []string{"TestPolygonProjection", "TestPolygonPersistence", "TestPolygonValidation", "TestPolygonPlay", "TestPolygonBodyReplay", "TestPolygonOneWay", "TestPolygonAllocs", "TestPolygonSpin"}
		r.tests("convex colliders", editorModule+"/map2d", polygons...)
		r.tests("polygon inspector and picking", editorModule+"/studio", "TestPolygonInspector", "TestPolygonPick", "TestPolygonDrag", "TestSlopeExample", "TestPolygonLimits")
		r.tests("Studio map and import", editorModule+"/studio", "TestAuthor2DMap", "TestModelsFromTheAssetsFolder")
		r.tests("3D selection transforms", editorModule+"/studio", "TestTransformHierarchy", "TestTransformPlaneAndPivot", "TestTransformRotationAndScale", "TestTransformProjection", "TestTransformInvalidParent", "TestTransformDirectGroup", "TestTransformStaleAndLocked", "TestTransformEdgeOn")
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
		r.tests("character inspection", editorModule+"/studio", "TestMeshCamera", "TestMeshCameraFallback", "TestMeshGeometryLimits", "TestMeshImageLimits", "TestMeshFrameLimits", "TestMeshSourceLimit", "TestUIPaths")
		r.tests("preview lighting", editorModule+"/studio", "TestMeshLighting", "TestMeshLightingMaterials", "TestMeshLightingDirection", "TestLightPanel")
		r.tests("imported motion keys", editorModule+"/character", "TestClipKeys", "TestClipKeyInterpolation", "TestClipKeyRefused", "TestClipRotation", "TestClipRotationDegrees")
		r.tests("imported motion timeline", editorModule+"/studio", "TestPoseClipKeys", "TestPoseClipActions", "TestPoseClipTiming", "TestPoseRotation")
		r.tests("animation transitions", "github.com/trogonengine/animation", "TestInstantCuts", "TestLandingCheckpoint", "TestTransitionTicks", "TestConflictsOnlyWhenCertain", "TestCheckRejectsForeignState")
		r.tests("Studio animation graph", editorModule+"/studio", "TestMachinePreview", "TestMachineDraft")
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
			names := []string{"TestTree", "TestObjectTree", "TestReadOnlyControls", "TestDesignerReadOnly", "TestNoBus", "TestAssistPrivateCache", "TestPrivateBus"}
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

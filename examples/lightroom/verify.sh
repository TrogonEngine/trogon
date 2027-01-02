#!/usr/bin/env bash
# Run the graphics checks on one physical Vulkan device.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cd "$here/../.."
case "${1:-}" in
 amd) extra='RayCoveragePixels'; sdk='' ;;
 intel) extra='MobileTexturesDrawLikeRGBA8'; sdk='|KTX2ParticleAtlas' ;;
 nvidia) extra='NativeRay(Deformation|SharedStream|ShadowPixels|Reflection|Playback|CoveragePixels)|NativeReflectedLightPixels|NativeHybridReflectionPixels'; sdk='' ;;
 *) echo 'Usage: verify.sh intel|amd|nvidia [output-directory]' >&2; exit 2 ;;
esac
out=${2:-$(mktemp -d)}
mkdir -p "$out"
export CGO_ENABLED=0 GOD3_GFX_BACKEND=vulkan
source "$here/device.sh"
select_vulkan_device "$1"
vulkaninfo --summary 2>/dev/null | sed -n '/UUID/d; /^Devices:/,$p' > "$out/$1.info"
grep -E 'PHYSICAL_DEVICE_TYPE_(DISCRETE|INTEGRATED)_GPU' "$out/$1.info"
grep 'deviceName' "$out/$1.info"
run_suite(){
 local log="$out/$2-$1.log"
 shift 2
 go test -tags trogon_rayquery -count=1 -v -timeout 15m -p 1 "$@" >"$log" 2>&1 || { tail -50 "$log"; return 1; }
 if grep -E -- '--- SKIP|^--- FAIL' "$log"; then return 1; fi
 echo "$log"
 grep -c '^--- PASS' "$log"
}
TROGON_EXR_TEST="$(cd "$out" && pwd)/$1.exr" run_suite "$1" film -run "^TestVulkanBatch$" ./graphics/render/media/film
run_suite "$1" studio -run "^TestVulkan(MaterialPreview|EffectsPanel|CameraPanel|PixelInspector)$" ./authoring/editor/studio
run_suite "$1" sdk -run "^TestVulkan(CharacterTravel|AreaLightRoom|ParticleDepth|StreamedGLTF${sdk})$" ./cmd/internal/integration
run_suite "$1" renderer -run "^Test(PlatformDelivery|Vulkan.*|HybridReflectionPixels|ReflectedLightPixels|ProbePriorityFairness|ProbeMovedInstance|RayTileBudget|AreaLightShadow.*|RayCoveragePixels|UV1.*|VertexColorPixels|VertexAlphaCutout|ExtraAnimatedRayShadow|ParticleTextureLevel|AutomaticGISettleAndUnload|TemporalImage|GlassAndCoatPixels|ParticlesAcrossGlass|TransparentLayers|RenderIfChangedTemporal|ShadowCachePosePixels|TemporalHUD|MotionDeformation|MotionWindHistory|Penumbra|ShadowCacheLayers|ShadowCacheMutableCasters|ShadowCachePoses|ShadowCacheCapture|PageArchive.*|BackgroundPageChange|Partition.*|RenderedSiblingSwap|StreamingAndEviction|GeometryHeadroom|RayPoseAdaptiveBudget|RankSpanParity|GPUFrameProfile|ShaderDisk|MotionGlass|MotionParticles|TemporalReconstruction|TemporalReactiveEdge|TemporalCamera|TemporalTargets|DynamicResolutionImage|SceneWindowScheduler|PosePlaybackScheduler|IncrementalPublication|RenderIfChangedIdle|ResidentShadowTables|RayResidentInstanceWrites|CoverageStorageLimit|${extra})$" ./graphics/render ./graphics/render/lighting/dynamicgi ./examples/render/room ./graphics/render/internal/builtinshader ./graphics/render/backend/wgpu ./graphics/render/resources/geometrypages

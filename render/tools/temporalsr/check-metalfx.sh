#!/usr/bin/env bash
# Run from a checkout or a kit containing render.test and film.test.
set -euo pipefail
if [[ $(uname -s) != Darwin ]]; then
    echo 'MetalFX checks require macOS and a physical Metal device.' >&2
    exit 1
fi
here=$(cd "$(dirname "$0")" && pwd)
build=$(mktemp -d "${TMPDIR:-/tmp}/trogon-metalfx.XXXXXXXX")
build=$(cd "$build" && pwd)
echo "Writing the bridge and test log to $build"
exec > >(tee "$build/check.log") 2>&1
sw_vers
xcrun --sdk macosx clang++ -std=c++17 -fobjc-arc -mmacosx-version-min=13.0 \
    -dynamiclib -fvisibility=hidden "$here/metalfx.mm" \
    -framework Foundation -framework Metal -framework MetalFX \
    -o "$build/libtrogon_metalfx.dylib"

if [[ -f "$here/../../../go.mod" && -f "$here/../../native_upscale_test.go" ]]; then
    cd "$here/../.."
    CGO_ENABLED=0 go test -c -o "$build/render.test" .
    CGO_ENABLED=0 go test -c -o "$build/film.test" ../film
    tests="$build"
else
    tests="$here"
fi
export GOD3_GFX_BACKEND=metal TROGON_METALFX="$build/libtrogon_metalfx.dylib"
checks=(TestGaussianTwoViews TestSpectralReference TestSpectralPrism TestReferenceGlassAbsorption TestReferenceGlassShadows TestReferenceGlassFresnel
    TestReferenceCausticFocus TestReferenceCausticEnergy TestReferenceCausticWindow
    TestReferenceSinglePassDenoise TestReferenceDenoisePasses
    TestNeuralGPUDecode TestNeuralGPUMaterial TestResidentNeuralPixels TestResidentNeuralFiltering TestResidentNeuralCoverage TestResidentNeuralVisibility)
pattern=$(IFS='|'; echo "${checks[*]}")
# Restrict the provider subtest so unrelated SDKs are never loaded.
"$tests/render.test" -test.v -test.run '^TestNativeSuperResolution$/^METALFX$' | tee "$build/provider.log"
"$tests/render.test" -test.v -test.run "^($pattern)$" | tee "$build/renderer.log"
"$tests/film.test" -test.v -test.run '^Test(MetalBatch|DenoisedEXR)$' | tee "$build/film.log"
for name in TestNativeSuperResolution/METALFX "${checks[@]}" TestMetalBatch TestDenoisedEXR; do
    if ! grep -Fq -- "--- PASS: $name (" "$build/provider.log" "$build/renderer.log" "$build/film.log"; then
        echo "Missing or skipped check $name" >&2
        exit 1
    fi
done
echo "MetalFX, renderer and film checks passed. Log saved to $build/check.log"

---
name: trogon-release
description: Build, export, package and verify Trogon games locally for desktop, Web, Android or iOS. Use for release.json, desktop archives and installers, staged assets, content patches or Steam depot preparation.
---

# Trogon builds and exports

Identify the game root `GAME`, SDK module `SDK` and the main package directory `MAIN`. For `cmd/newgame`, `MAIN="$GAME"`. A Studio starter can put main in `"$GAME/game"`. Confirm with `go list -f '{{.Name}}' .` in the candidate directory. Check `go env GOWORK` and `go list -m -f '{{.Dir}}' github.com/trogonengine/trogon` from the game.

In the shared workspace set `GO="$PWD/forks/trogon-go/trogon/go"` at the parent of `trogon/`. For standalone use set `GO` to the selected Go executable. Packaging scripts invoke `go` through PATH. Use a subshell with the selected executable's directory first and verify the version. Keep previous products in `output/` intact.

## Local desktop build

For a quick local executable run `CGO_ENABLED=0 "$GO" -C "$MAIN" build -trimpath -o "$OUT/mygame" .` with a new output directory. A temporary project without usable Git metadata can use `-buildvcs=false` for that smoke build. Check the project's required external content and run its headless smoke option. Remove development tags such as `agentapi` and `trogonruntime` for shipping tests.

For a verified local archive from the active workspace use `packaging/desktop.py`. Example for Linux x86-64 with an embedded level, using absolute paths.

```sh
OUT=$(mktemp -d)
(
  set -e
  export PATH="$(dirname "$GO"):$PATH"
  go version
  cd "$SDK"
  python3 -B packaging/desktop.py build "$MAIN" "$OUT/mygame.zip" --name mygame --target linux-amd64 --profile release
  python3 -B packaging/desktop.py verify "$OUT/mygame.zip"
)
```

The other targets are `windows-amd64` and `darwin-arm64`. For symbols and easier stepping use `--profile debug`. Keep each ZIP path new. Supply `--assets DIR` for staged files or `--content SPEC` for selected roots and required paths. Put output outside those roots. Inspect `build.json` for target, profile, dependency origins, binary and file digests. Test a trusted build unpacked into a fresh directory with a different working directory. Verification alone checks structure and contents without executing the game.

## Reproducible distribution

Read `packaging/README.md` for prerequisites. Check `release.json` name, title, public maintainer, optional icon, main package, staged content and a windowless `check`. Use real project metadata. `game.py` snapshots the Git project and forces standalone dependencies. A local workspace build can pass while published modules are missing. Test `GOWORK=off "$GO" -C "$GAME" test ./...` and resolve local replacements or uncommitted input before a distribution build.

From the SDK with the selected Go on PATH, substitute an actual version and fresh destination.

```sh
python3 -B packaging/game.py build "$GAME" "$OUT/dist" --version "$VERSION"
python3 -B packaging/game.py check "$GAME" "$OUT/dist"
```

This Linux workflow produces Linux and Windows archives, a Debian package, Windows installer and checksums. `check` can execute the host build. For asset-only updates see `desktop.py repack` and `packaging/patch.py`. Apply to a fresh destination and verify the result. For Steam use `packaging/steam.py` with the game's own SDK and depot settings. It stages content and a VDF locally. Signing, uploading, tagging and publishing are separate actions requiring the corresponding user request.

## Studio exports

From **Build game** use a new destination outside the project. Follow `docs/guides/studio-tools.md` for exact prerequisites. **Project engine** can change the game's `go.work`.

- **Web** requires a cgo-free `js/wasm` main, the matching Go runtime and read-only browser assets. Serve the exported folder locally with `python3 -m http.server 8000 --bind 127.0.0.1`. Test loading, canvas, input and sound after a gesture. The Studio 3D starter uses WebGPU. The compact `scene3d` viewer uses WebGL 2.
- **Android** uses the resolved platform module's debug APK helper, Java, Android SDK and NDK. Check `ANDROID_HOME`, `ANDROID_NDK_HOME` and the arm64 target.
- **iOS** requires macOS and Xcode. Verify simulator and device targets separately. A device needs the project's app ID, identity and profile.

Report the artifact path, target, verification result, actual runtime checks and any missing device coverage.

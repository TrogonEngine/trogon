# Release a game for Linux and Windows

Put a `release.json` at the root of the game's Git repository.

```json
{
  "name": "mygame",
  "title": "My Game",
  "maintainer": "Your Name <you@example.com>",
  "icon": "icon.png",
  "check": ["-h"]
}
```

| Field | Meaning |
| --- | --- |
| `name` | File name of the program and the Debian package. Keep it after the first release |
| `title` | Name in the menus, at most 76 characters. It is also a Windows file name, so it cannot contain `< > : " / \ \| ? *` or end with a period |
| `maintainer` | Contact in the Debian package. It is public |
| `icon` | Optional PNG of 256 × 256 pixels |
| `package` | Optional directory of the Go main package. The default is the root |
| `assets`, `content` | Optional external files, as in [External assets](#external-assets) and [Select content for a build](#select-content-for-a-build) |
| `check` | Optional arguments that make the game exit with status 0 without opening a window |

Commit the game, then build on Linux with Git, `dpkg-deb`, Python 3.11 and the pinned Go toolchain. Run this from the SDK checkout.

```sh
python3 -B packaging/game.py build ../mygame ../mygame-dist --version v0.1.0
python3 -B packaging/game.py check ../mygame ../mygame-dist
```

The new directory holds a ZIP for each system, a `.deb`, a Windows `setup.exe` and `SHA256SUMS`. The Windows program carries the icon and DPI settings. The build uses the committed files and the published modules in `go.mod`, without any `go.work`. It stops on uncommitted changes or local module replacements. Files in Git LFS have to be downloaded: it refuses their pointers. Pass `--allow-modified` to try out uncommitted changes. `check` verifies the files and starts the archive for the current system.

To publish from GitHub, add this workflow to the game as `.github/workflows/release.yml`.

```yaml
name: Release
on:
  push:
    tags: ["v*"]
  workflow_dispatch:
permissions:
  contents: write
jobs:
  game:
    uses: TrogonEngine/trogon/.github/workflows/game.yml@main
```

Push a tag such as `v0.1.0`. The [workflow](../.github/workflows/game.yml) builds the files, starts them on Linux and Windows, and attaches them to the GitHub release of the tag. Tags with a suffix, such as `v0.1.0-beta.1`, become pre-releases. The release stays a draft until all files are up. If the workflow fails, run it again. A draft you wrote yourself for the tag gets the files and stays a draft. Run it by hand to get the files as a build artifact without publishing.

The [release.json](../release.json) of this repository packages Studio in the same way. Its [workflow](../.github/workflows/studio.yml) starts after each release. If it fails, run it again on the tag.

The files are unsigned, so Windows SmartScreen warns on first start. See [Desktop installers and launchers](#desktop-installers-and-launchers) for signing.

# Desktop game archives

Run from the SDK checkout with Python 3.11 or newer and the [pinned Trogon Go compiler](../TROGON_GO_VERSION). Supply the directory of a Go main package. Choose an existing output directory and a new archive name.

```sh
python3 packaging/desktop.py build cmd/window demo.zip --name trogon-demo --target linux-amd64 --profile release
python3 packaging/desktop.py verify demo.zip
python3 -B -m unittest discover -s packaging
```

Choose `linux-amd64`, `windows-amd64` or `darwin-arm64`. The `release` and `steam` profiles strip debug information. The `debug` profile disables optimizations and inlining. Each selects its own Go build tag, `trogon_build_release`, `trogon_build_steam` or `trogon_build_debug`. The CLI disables cgo, trims paths and omits VCS metadata. These flags are independent of Studio's rendering profiles.

Each ZIP contains the executable and `build.json` with its SHA-256 digest, target, package, toolchain, profile and dependencies. A workspace replacement appears as local. Verification reads the executable's build information without running it. Compare the archive digest against one obtained through a trusted channel. Use identical sources, dependencies, Go and Python toolchains for repeatable builds.

The packager leaves existing archives in place. It requires a filesystem that supports hard links in the output directory. Add `--windowed` for a Windows application that runs without a console.

### Run the Screen Play sample on a native host

Use the ZIP for the current host and its independently trusted SHA-256 digest. Replace the example filename and digest below. Verification uses the installed Go toolchain offline and checks the target, package identity and HUD asset before launching anything.

```sh
python3 -B packaging/smoke.py screen-play-linux-amd64.zip --sha256 TRUSTED_DIGEST
python3 -B packaging/smoke.py screen-play-linux-amd64.zip --sha256 TRUSTED_DIGEST --execute
```

The first command only verifies. The second starts the verified copy from an empty working directory and checks the exact result of using one item within 30 seconds. A successful run returns JSON with `status` set to `passed`. Repeat on Windows x86-64 and macOS Apple silicon with their own archives. This checks the portable game and packaged HUD. Installers and interactive graphics require separate testing.

### External assets

Pass `--assets path/to/staged-content` to include a prepared directory as `assets/` beside the executable. The packager records a digest for every file. It copies every regular file in the tree, so stage only material intended for distribution. Hidden names, symlinks, names that collide on case-insensitive systems and paths unsafe on Windows are rejected. Place the archive outside the staged directory. The limit is 200,000 files totaling 128 GiB, with a 64 MiB manifest limit. Staging, verification and offline patches share the same limits. The archive uses ZIP64 for large entries and reads assets in 1 MiB chunks. Allow space for both the previous build and the replacement when applying a patch.

### Select content for a build

Use `--content content.json` in place of `--assets` to combine staged directories. This example ships the HUD, its translations and the first map. Save the JSON beside the `interface` and `maps` directories.

```json
{
  "roots": [
    {
      "path": "interface",
      "include": ["screens/hud.screen", "locale/*.json"],
      "exclude": ["**/*.preview.json"]
    },
    {"path": "maps", "prefix": "scenes", "include": ["start.scene"]}
  ],
  "required": ["screens/hud.screen", "locale/en.json", "scenes/start.scene"]
}
```

Each `path` names a subdirectory relative to the spec file. The optional `prefix` adds a directory under `assets/`. Patterns match case-sensitive paths relative to each root. A single `*` stays within one component, `?` matches one character, and a whole `**` component matches zero or more directories. The default includes everything. Exclusions win. Each source tree passes the same safety and size checks as `--assets` before filtering. The combined selection must fit the limits and contain no duplicate or conflicting names.

List required files by their final path relative to `assets/`. An excluded or missing required file stops the build. The ZIP packager checks these explicit names. To include dependencies referenced by a map, first [bake a map bundle](../docs/guides/asset-checks.md#build-a-map-bundle), then select the resulting `.pak` file.

### Rebuild content and distribute a patch

Use `repack` when only external assets changed. It verifies the base ZIP and keeps its exact executable, target and profile. Supply the complete new asset selection. Files omitted from that selection disappear from the new ZIP. Use `build` for changes to code or embedded data.

```sh
python3 -B packaging/desktop.py build cmd/window first.zip --name trogon-demo --target linux-amd64 --content content.json
# Edit the staged files, then rebuild without recompiling.
python3 -B packaging/desktop.py repack first.zip next.zip --content content.json
python3 -B packaging/patch.py create first.zip next.zip update.zip
python3 -B packaging/patch.py apply first.zip update.zip restored.zip
cmp next.zip restored.zip
```

Patch creation also accepts two clean builds with the same game name, Go package, target and profile. The patch contains changed files, including the executable if changed, the new build manifest, and a list of removals with the base and target ZIP digests. Creation tests reconstruction before publishing. Application requires the exact base archive and writes a new verified ZIP. Use the same Python and zlib versions to reproduce compressed bytes. Neither command modifies an installed game.

Patches are unsigned. Verify the patch and expected target digest through a trusted channel before installing or running the result.

### Desktop installers and launchers

Run `python3 -B packaging/demo.py packages` from the SDK checkout on Linux with `dpkg-deb` installed to build all six unsigned files and a checksum list together. The destination must be new. The sample uses local-only metadata.

The following commands use the SDK demo. Replace the artwork and metadata with your own for a game. Each tool checks the source ZIP before unpacking it into a private build directory.

```sh
python3 packaging/desktop.py build cmd/window linux.zip --name trogon-demo --target linux-amd64
python3 packaging/debian.py linux.zip demo.deb --title 'Trogon Demo' --version '0.1.0~local' --maintainer 'Local Build <build@example.invalid>' --icon docs/brand/trogon-icon.png
dpkg-deb --info demo.deb
dpkg-deb --extract demo.deb local-check

python3 packaging/desktop.py build cmd/window mac.zip --name trogon-demo --target darwin-arm64
python3 packaging/macos.py mac.zip demo-app.zip --title 'Trogon Demo' --identifier org.trogonengine.demo --version 0.1.0 --icon docs/brand/trogon-icon.png

python3 packaging/desktop.py build cmd/window windows.zip --name trogon-demo --target windows-amd64 --windowed
python3 packaging/windows.py windows.zip setup.exe --title 'Trogon Demo' --icon docs/brand/trogon.ico
```

The Debian builder uses `dpkg-deb`. When available, `desktop-file-validate` checks the menu entry. For a game with external assets, the launcher sets the working directory to the installed game directory. Other games start in the player's current directory, so file arguments such as `-save river.json` are found there. Save games and preferences belong in per-user storage.

On Windows, setup prompts before installing in the current user's Programs directory. It uses Windows PowerShell and WScript.Shell to create a Start menu shortcut. Run the same installer again to remove the installation. It keeps modified and user-created files. Installing again uses the folder they are in: they stay, and one in the way of a game file gets a name ending in `.old`. The compressed installer payload is limited to 1 GiB. To sign the game and installer on Windows, add the Windows SDK SignTool directory to PATH and supply `--certificate` with the thumbprint of an authorized certificate in the user's store. The tool verifies both signatures and omits timestamping.

On macOS the application keeps the binary in `Contents/MacOS` and assets in `Contents/Resources/assets`. Pass `--sign-identity` on a Mac for local code signing. To also build a signed installer, pass `--installer-identity` and an output ending in `.pkg`. This offline path omits trusted timestamps and notarization.

### Upload a game to Steam

For a game that keeps art in external packs on Steam, implement the player under the `trogon_build_steam` tag and exclude the corresponding `go:embed` declarations from that build. Pass the prepared packs to the desktop builder. Each pack should cover one level or feature and use stable asset IDs. Trogon's [pak writer](../content/assets/pak/pak.go) orders entries by GUID and preserves the GPU texture data.

```sh
python3 -B packaging/desktop.py build ../mygame mygame-linux.zip --name mygame --target linux-amd64 --profile steam --assets ../packs
python3 -B packaging/desktop.py build ../mygame mygame-windows.zip --name mygame --target windows-amd64 --profile steam --assets ../packs --windowed
```

`steam.py` verifies and unpacks the ZIPs locally. SteamPipe receives the player and individual files under `assets/`. Keep the packs directly readable so [SteamPipe](https://partner.steamgames.com/doc/sdk/uploading) can compress downloads and reconstruct the files during installation. The player can open them beside the executable on every launch.

For a game using [the Steam package](../network/steam/README.md), supply the library from your own Steamworks SDK. The library belongs to Valve, so keep it out of the repository and out of public archives. For a game that uses Steam only for distribution, replace `--sdk ../steamworks/sdk` with `--no-steam-api`.

```sh
python3 -B packaging/steam.py mygame-linux.zip mygame-windows.zip upload \
  --sdk ../steamworks/sdk --app 1000 --depot linux-amd64=1001 --depot windows-amd64=1002 --description v1.2.0
```

Use the IDs from your app's settings. The new directory has the files of each depot in `content` and the build script `app_build.vdf`. The tool checks that any supplied library is the 64-bit one and refuses a `steam_appid.txt`. It uploads nothing.

Upload with `steamcmd` from the SDK or your package manager. It asks for the password itself, so never write it into a script.

```sh
steamcmd +login YOUR_ACCOUNT +run_app_build "$PWD/upload/app_build.vdf" +quit
```

The build is not live yet. Set it live on a private branch in the app's settings, test it, then move it to the default branch. The settings also need the launch options, `mygame` for Linux and `mygame.exe` for Windows. The tool and its script have not been tried with a real upload.

### Release checks and detached signatures

Prepare the list from explicit filenames in one directory. Review the list before signing. These tools do not upload any files.

```sh
python3 packaging/release.py prepare . demo.deb demo-app.zip setup.exe
python3 packaging/release.py status .
```

The status command validates file digests and prints a dry-run report without key paths or values. In an authorized release environment with OpenSSL, set `TROGON_SIGNING_KEY` to the path of an unencrypted PEM signing key outside the release directory. Have the release system supply it for the signing step only. Never include this private key in an archive or source control. Use a separately trusted public key for verification.

```sh
python3 packaging/release.py sign . --public-key /trusted/release-public.pem
python3 packaging/release.py verify . --public-key /trusted/release-public.pem
```

Signing verifies the generated signature before writing `SHA256SUMS.sig`. Verification checks all listed files and the signature over `SHA256SUMS`. The signature covers only the listed names. Platform signing and developer identity checks remain separate.

# Linux SDK tools

Build `assetbake` and `scenefmt` from a clean SDK checkout on Linux amd64. Use the [pinned Trogon Go compiler](../TROGON_GO_VERSION), Git, Bash and GNU coreutils.

```sh
store="$HOME/.local/share/trogon/tools"
id=$(bash packaging/sdk-tools.sh stage "$store") || exit 1
bash packaging/sdk-tools.sh verify "$store" "$id"
bash packaging/sdk-tools.sh use "$store" "$id"
```

Keep the checksum ID somewhere trusted. It detects corruption but cannot authenticate the publisher. Only `use` and `rollback` switch `current`. Pass an earlier ID to `use`, or run `rollback` to return to the bundle that was active before. Each switch remembers the old bundle as `previous`, so a second `rollback` switches back.

Run `bash packaging/test-sdk-tools.sh` for an isolated build, provenance, rollback and corruption test. Its restore phase runs under `unshare -rn` without network access when user namespaces are available.

## Content, patches and verification

- Select staged content from multiple roots, rebuild external assets without recompiling, and create or apply verified desktop ZIP patches.
- Bake map bundles with repeatable `assetbake pak -entry` arguments and inspect the selected sources in the JSON report.
- Verify a Screen Play ZIP against a trusted digest and optionally run the HUD on a matching desktop host with `packaging/smoke.py`.

## Provenance

Each bundle carries `toolcheck`, which reads the Go build information embedded in the three executables without running them. It requires one clean Git revision of this module, the matrix's Go toolchain, a static linux/amd64 build with cgo off and `-trimpath`, and the pinned versions and fork replacements from `versions.json`. `build-info.txt` must match the embedded data exactly. `verify` checks the checksums first and only then runs the bundle's own `toolcheck`. Pass `-revision` to require a specific commit.

```sh
"$store/$id/toolcheck" -revision "$(git rev-parse v0.1.0-alpha.12^{commit})" "$store/$id"
```

Each bundle includes `versions.json` in its checksum. Run `go run ./cmd/sdkmatrix` in `tools/lint` for the same data from a checkout. See [versions and releases](../docs/guides/versions.md) for update and rollback instructions.

## Another machine

`export` writes a reproducible tar archive of a verified bundle. `import` accepts only the bundle's own file names, verifies the extracted copy against the ID and only then adds it to the store. Neither command needs Go, Git or the network.

```sh
bash packaging/sdk-tools.sh export "$store" "$id" "trogon-tools-$id.tar"
bash packaging/sdk-tools.sh import "$other_store" "trogon-tools-$id.tar" "$id"
```

`bash packaging/clean-machine.sh [IMAGE]` repeats this in a fresh Podman container (default `debian:stable-slim`) with no Go toolchain, running as `nobody` with `--network=none`. It carries the bundles for HEAD and a later commit, verifies provenance, runs both tools on SDK test data, rolls back and forward, and refuses a corrupted archive and a corrupted previous bundle. CI does not run it.

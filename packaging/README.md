# Desktop game archives

Run from the SDK checkout with Python 3.11 or newer and the Go toolchain pinned in [go.mod](../go.mod). Supply the directory of a Go main package. Choose an existing output directory and a new archive name.

```sh
python3 packaging/desktop.py build cmd/window demo.zip --name trogon-demo --target linux-amd64 --profile release
python3 packaging/desktop.py verify demo.zip
python3 -B -m unittest discover -s packaging
```

Choose `linux-amd64`, `windows-amd64` or `darwin-arm64`. Release builds strip debug information. Debug builds disable optimizations and inlining. Both profiles use a matching `trogon_build_release` or `trogon_build_debug` tag, disable cgo, trim paths and omit VCS metadata. These flags are independent of Studio's rendering profiles.

Each ZIP contains the executable and `build.json` with its SHA-256 digest, target, package, toolchain, profile and dependencies. A workspace replacement appears as local. Verification reads the executable's build information without running it. Compare the archive digest against one obtained through a trusted channel. Use identical sources, dependencies, Go and Python toolchains for repeatable builds.

The packager leaves existing archives in place. It requires a filesystem that supports hard links in the output directory. Add `--windowed` for a Windows application that runs without a console.

### External assets

Pass `--assets path/to/staged-content` to include a prepared directory as `assets/` beside the executable. The packager records a digest for every file. It copies every regular file in the tree, so stage only material intended for distribution. Hidden names, symlinks, names that collide on case-insensitive systems and paths unsafe on Windows are rejected. Place the archive outside the staged directory. The limit is 50,000 files totaling 4 GiB, with a 16 MiB manifest limit.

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

The Debian builder uses `dpkg-deb`. When available, `desktop-file-validate` checks the menu entry. The launcher sets the working directory to the installed game directory. Save games and preferences belong in per-user storage.

On Windows, setup prompts before installing in the current user's Programs directory. It uses Windows PowerShell and WScript.Shell to create a Start menu shortcut. Run the same installer again to remove the installation. It keeps modified and user-created files. The compressed installer payload is limited to 1 GiB. To sign the game and installer on Windows, add the Windows SDK SignTool directory to PATH and supply `--certificate` with the thumbprint of an authorized certificate in the user's store. The tool verifies both signatures and omits timestamping.

On macOS the application keeps the binary in `Contents/MacOS` and assets in `Contents/Resources/assets`. Pass `--sign-identity` on a Mac for local code signing. To also build a signed installer, pass `--installer-identity` and an output ending in `.pkg`. This offline path omits trusted timestamps and notarization.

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

Build `assetbake` and `scenefmt` from a clean SDK checkout on Linux amd64. Use [the pinned Go toolchain](../go.mod), Git, Bash and GNU coreutils.

```sh
store="$HOME/.local/share/trogon/tools"
id=$(bash packaging/sdk-tools.sh stage "$store") || exit 1
bash packaging/sdk-tools.sh verify "$store" "$id"
bash packaging/sdk-tools.sh use "$store" "$id"
```

Keep the checksum ID somewhere trusted. It detects corruption but cannot authenticate the publisher. Only `use` and `rollback` switch `current`. Pass an earlier ID to `use`, or run `rollback` to return to the bundle that was active before. Each switch remembers the old bundle as `previous`, so a second `rollback` switches back.

Run `bash packaging/test-sdk-tools.sh` for an isolated build, provenance, rollback and corruption test. Its restore phase runs under `unshare -rn` without network access when user namespaces are available.

## Provenance

Each bundle carries `toolcheck`, which reads the Go build information embedded in the three executables without running them. It requires one clean Git revision of this module, the matrix's Go toolchain, a static linux/amd64 build with cgo off and `-trimpath`, and the pinned versions and fork replacements from `versions.json`. `build-info.txt` must match the embedded data exactly. `verify` checks the checksums first and only then runs the bundle's own `toolcheck`. Pass `-revision` to require a specific commit.

```sh
"$store/$id/toolcheck" -revision "$(git rev-parse v0.1.0-alpha.12^{commit})" "$store/$id"
```

Each bundle includes `versions.json` in its checksum. Run `bash packaging/plugins.sh matrix` for the same data from a checkout. See the [independent plugin release policy](../docs/versions.md) for update and rollback instructions.

## Another machine

`export` writes a reproducible tar archive of a verified bundle. `import` accepts only the bundle's own file names, verifies the extracted copy against the ID and only then adds it to the store. Neither command needs Go, Git or the network.

```sh
bash packaging/sdk-tools.sh export "$store" "$id" "trogon-tools-$id.tar"
bash packaging/sdk-tools.sh import "$other_store" "trogon-tools-$id.tar" "$id"
```

`bash packaging/clean-machine.sh [IMAGE]` repeats this in a fresh Podman container (default `debian:stable-slim`) with no Go toolchain, running as `nobody` with `--network=none`. It carries the bundles for HEAD and a later commit, verifies provenance, runs both tools on SDK test data, rolls back and forward, and refuses a corrupted archive and a corrupted previous bundle. CI does not run it.

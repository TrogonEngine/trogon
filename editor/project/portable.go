package project

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/trogonengine/trogon/editor/preview/gotool"
)

//go:embed launcher.html
var launcher []byte

//go:embed present.js
var presenter []byte

//go:embed webfs.js
var webfs []byte

func (b Build) portable(ctx context.Context, tmp string, files []string) error {
	if b.Target.OS == "js" {
		b.step("Packaging browser runtime", 0, 0)
		cmd := exec.CommandContext(ctx, gotool.Path(), "env", "GOROOT")
		cmd.Dir = b.Program
		output, err := cmd.Output()
		if err != nil {
			return err
		}
		lib := filepath.Join(strings.TrimSpace(string(output)), "lib", "wasm", "wasm_exec.js")
		js, err := os.ReadFile(lib)
		if err != nil {
			return err
		}
		list, err := json.Marshal(append([]string{}, files...))
		if err != nil {
			return err
		}
		for name, data := range map[string][]byte{"wasm_exec.js": js, "index.html": launcher, "webfs.js": webfs, "present.js": presenter, "files.json": list} {
			if err = os.WriteFile(filepath.Join(tmp, name), data, 0644); err != nil {
				return err
			}
		}
		return nil
	}
	// Use the NativeActivity and UIKit launchers shipped with the exact
	// platform module used by this game, including local replacements.
	ext, script := ".apk", "build-apk.sh"
	if b.Target.OS == "ios" {
		if runtime.GOOS != "darwin" {
			return errors.New("iOS builds need macOS and Xcode")
		}
		ext, script = ".app", "build-app.sh"
	} else if os.Getenv("ANDROID_HOME") == "" || os.Getenv("ANDROID_NDK_HOME") == "" {
		return errors.New("set ANDROID_HOME and ANDROID_NDK_HOME to the installed SDK and NDK")
	}
	module := exec.CommandContext(ctx, gotool.Path(), "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", "github.com/trogonengine/platform")
	module.Dir = b.Program
	raw, err := module.Output()
	if err != nil {
		return fmt.Errorf("locating the game's platform module: %w", err)
	}
	dir := strings.TrimSpace(string(raw))
	if !filepath.IsAbs(dir) {
		return errors.New("the platform module must be downloaded before export")
	}
	output := filepath.Join(tmp, fileName(b.Name)+ext)
	build := exec.CommandContext(ctx, "sh", filepath.Join(dir, "examples", b.Target.OS, script), ".", output)
	build.Dir = b.Program
	flags := "-tags=trogon_build_release"
	if pgo, err := gotool.PGO(b.PGO); err != nil {
		return err
	} else if pgo != "" {
		// GOFLAGS splits on whitespace and supports whole-argument quotes.
		switch {
		case !strings.Contains(pgo, `"`):
			flags += ` "` + pgo + `"`
		case !strings.Contains(pgo, "'"):
			flags += " '" + pgo + "'"
		default:
			return errors.New("mobile PGO path contains both kinds of quote")
		}
	}
	build.Env = append(build.Environ(), "ASSETS="+filepath.Join(tmp, "data"), "GOFLAGS="+flags)
	if b.Target.OS == "ios" {
		sdk := "iphoneos"
		if b.Target.ID == "ios-simulator" {
			sdk = "iphonesimulator"
		}
		build.Env = append(build.Env, "SDK="+sdk, "APP_NAME="+fileName(b.Name))
	}
	b.step("Building mobile application", 0, 0)
	build.Stdout, build.Stderr = b.Log, b.Log
	if err := build.Run(); err != nil {
		return fmt.Errorf("mobile build failed, check the SDK and build log: %w", err)
	}
	if _, err := os.Stat(output); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(tmp, "data"))
}

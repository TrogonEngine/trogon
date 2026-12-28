package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Use a local platform module with a recording build script. Exercise
// module resolution, staged assets, argument boundaries and final layout
// without a phone SDK, network, compiler or signing credentials.
func TestAndroidPackaging(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("mobile helper needs sh")
	}
	root, out, platform := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("ANDROID_HOME", t.TempDir())
	t.Setenv("ANDROID_NDK_HOME", t.TempDir())
	t.Setenv("GOWORK", "off")
	const mod = "github.com/trogonengine/platform"
	writeFiles(t, root, map[string]string{
		"go.mod":                  "module example.com/test\n\ngo 1.27.0\nrequire " + mod + " v0.0.0\nreplace " + mod + " => \"" + filepath.ToSlash(platform) + "\"\n",
		"main.go":                 "package main\nfunc main(){}",
		"assets/file with spaces": "packaged",
		".author/motion.json":     "private",
	})
	writeFiles(t, platform, map[string]string{
		"go.mod": "module " + mod + "\ngo 1.27.0\n",
		"examples/android/build-apk.sh": `set -eu
test "$1" = "."
test ! -e "$ASSETS/.author"
test ! -e "$ASSETS/main.go"
cat "$ASSETS/assets/file with spaces" > "$2"
`,
	})
	dir, err := (Build{Root: root, Program: root, Name: "First Game", Out: out, Target: Target{"android-arm64", "Android", "android", "arm64"}}).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadDir(dir)
	if err != nil || len(contents) != 1 || contents[0].Name() != "First-Game.apk" {
		t.Fatal(contents, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, contents[0].Name()))
	if err != nil || string(data) != "packaged" {
		t.Fatal(string(data), err)
	}
}

package project

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebExport(t *testing.T) {
	t.Setenv("GOWORK", "off")
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"go.mod": "module demo.local/game\n\ngo 1.27\n", "main.go": "package main\nimport \"os\"\nfunc main(){b,e:=os.ReadFile(\"assets/a b.txt\");if e!=nil||string(b)!=\"ready\"{panic(\"missing file\")};println(\"web-ready\")}", "assets/a b.txt": "ready", ".engine/private": "hidden"})
	folder, err := (Build{Root: root, Program: root, Target: Target{"web", "Web", "js", "wasm"}, Out: t.TempDir()}).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"index.html", "wasm_exec.js", "webfs.js", "present.js", "game.wasm", "files.json", "data/assets/a b.txt"} {
		b, e := os.ReadFile(filepath.Join(folder, f))
		if e != nil || len(b) == 0 {
			t.Fatal(f, e)
		}
		if f == "files.json" && strings.TrimSpace(string(b)) != "[\"assets/a b.txt\"]" {
			t.Fatal(string(b))
		}
	}
}

func TestPresentationCopy(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("browser presenter tests need Node.js")
	}
	test, err := os.ReadFile("testdata/present.cjs")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), node, "-")
	cmd.Stdin = bytes.NewReader(bytes.Join([][]byte{presenter, test}, []byte("\n")))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestMobileMissingSDK(t *testing.T) {
	t.Setenv("ANDROID_HOME", "")
	root, out := t.TempDir(), t.TempDir()
	_, err := (Build{Root: root, Program: root, Out: out, Target: Target{"android-arm64", "Android", "android", "arm64"}}).Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "ANDROID_HOME") {
		t.Fatal(err)
	}
	if f, _ := os.ReadDir(out); len(f) != 0 {
		t.Fatal(f)
	}
}

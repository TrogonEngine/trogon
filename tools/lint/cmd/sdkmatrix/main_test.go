package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const sdkMod = `module github.com/trogonengine/trogon

go 1.27

toolchain go1.27.1

require (
	github.com/trogonengine/ui v0.1.0
	github.com/trogonengine/gpu v0.0.0-20261213010916-26ec47ad9a0d // indirect
	github.com/gogpu/audio v0.1.0 // indirect
)

replace github.com/gogpu/audio v0.1.0 => github.com/trogonengine/audio v0.1.1-0.20261213010211-7a941c2696e0
`

const sdkVersion = "v0.1.0-alpha.1"

func fixture(t *testing.T, version, mod string) string {
	t.Helper()
	root := t.TempDir()
	for name, data := range map[string]string{"VERSION": version, "go.mod": mod, "TROGON_GO_VERSION": "go1.27.5-trogon13\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestMatrix(t *testing.T) {
	var output bytes.Buffer
	if err := run([]string{"-root", fixture(t, sdkVersion+"\n", sdkMod)}, &output); err != nil {
		t.Fatal(err)
	}
	var got matrix
	if err := json.Unmarshal(output.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.SDK != sdkVersion || got.Go != "1.27" || got.Toolchain != "go1.27.5-trogon13" {
		t.Fatalf("invalid SDK identity: %+v", got)
	}
	want := []pin{
		{org + "gpu", "v0.0.0-20261213010916-26ec47ad9a0d", true},
		{org + "ui", "v0.1.0", false},
	}
	fork := replacement{"github.com/gogpu/audio", "v0.1.0", org + "audio", "v0.1.1-0.20261213010211-7a941c2696e0"}
	if !slices.Equal(got.Modules, want) || !slices.Equal(got.Replacements, []replacement{fork}) {
		t.Fatalf("unexpected matrix: %s", output.String())
	}
}

func TestInvalid(t *testing.T) {
	for _, v := range []string{"", "1.0.0", "v0.1", "v0.1.0+build", "v0.0.0-20261213010916-26ec47ad9a0d"} {
		if err := run([]string{"-root", fixture(t, v, sdkMod)}, io.Discard); err == nil {
			t.Errorf("accepted VERSION %q", v)
		}
	}
	for _, edit := range []struct{ from, to string }{
		{"ui v0.1.0", "ui v0.1"},
		{"ui v0.1.0", "ui v0.1.0+build"},
		{"toolchain go1.27.1", ""},
		{"module " + org + "trogon", "module " + org + "ui"},
		{"github.com/gogpu/audio v0.1.0 =>", "github.com/gogpu/audio =>"},
		{org + "audio v0.1.1-0.20261213010211-7a941c2696e0", "../audio"},
	} {
		mod := strings.Replace(sdkMod, edit.from, edit.to, 1)
		if mod == sdkMod {
			t.Fatalf("edit %q matches nothing", edit.from)
		}
		if err := run([]string{"-root", fixture(t, sdkVersion, mod)}, io.Discard); err == nil {
			t.Errorf("accepted %q -> %q", edit.from, edit.to)
		}
	}
}

func TestRejectWrongCompiler(t *testing.T) {
	root := fixture(t, sdkVersion, sdkMod)
	for _, pin := range []string{"", "go1.27.1", "go1.26.5-trogon13", "go1.27.5-trogon", "go1.27.5-trogondev"} {
		if err := os.WriteFile(filepath.Join(root, "TROGON_GO_VERSION"), []byte(pin), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := run([]string{"-root", root}, io.Discard); err == nil {
			t.Errorf("accepted compiler %q", pin)
		}
	}
}

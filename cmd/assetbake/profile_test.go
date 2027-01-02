package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
)

func writeProfile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDeliveryProfile(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	writePakTree(t, root)
	cube := glbtest.Cube()
	end := 20 + int(binary.LittleEndian.Uint32(cube[12:16]))
	writeModel := func(ext string) {
		t.Helper()
		doc := bytes.Replace(cube[20:end], []byte("{"), []byte("{"+ext), 1)
		if err := os.WriteFile(filepath.Join(root, "cube.glb"), glbtest.GLB(doc, cube[end+8:]), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dst, profilePath := filepath.Join(out, "game.pak"), filepath.Join(out, "release.json")
	args := []string{"pak", "-root", root, "-out", dst, "-cache", filepath.Join(out, "cache"), "-profile", profilePath, "-json"}
	check := func(code, severity string, publish bool) {
		t.Helper()
		var previous string
		for i := range 2 {
			var report pakReport
			var stdout bytes.Buffer
			err := run(args, &stdout)
			if (err == nil) != publish {
				t.Fatal(err, stdout.String())
			}
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			if report.Published != publish || report.Target != "desktop" || len(report.Diagnostics) != 1 {
				t.Fatal(report)
			}
			row := report.Diagnostics[0]
			if row.Path != "cube.glb" || row.Importer != "gltf" || row.Code != code || row.Severity != severity || row.Element != "EXT_fixture" || row.Action == "" || row.Reason == "" {
				t.Fatal(row)
			}
			if i == 1 && stdout.String() != previous {
				t.Fatal("delivery report changed", stdout.String(), previous)
			}
			previous = stdout.String()
		}
		t.Log(previous)
	}
	optional := `"extensionsUsed":["EXT_fixture"],`
	writeModel(optional)
	allow := `{"target":"desktop","warnings":"report","fail_on":["texture.settings"]}`
	writeProfile(t, profilePath, allow)
	check(bake.OptionalExtension, "warning", true)
	published, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	// Same target and cache, stricter policy.
	writeProfile(t, profilePath, `{"target":"desktop","warnings":"report","fail_on":["gltf.optional_extension"]}`)
	check(bake.OptionalExtension, "error", false)
	writeModel(optional + `"extensionsRequired":["EXT_fixture"],`)
	writeProfile(t, profilePath, allow)
	check("gltf.required_extension", "error", false)
	after, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(after, published) {
		t.Fatal("previous pack changed", err)
	}
}

func TestInvalidProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	for _, body := range []string{
		`{"target":"desktop","warnings":"ignore"}`,
		`{"target":"desktop","fail_on":["gltf.unknown"]}`,
		`{"target":"desktop","warnings":"report","fail_om":[]}`,
		`{"target":"desktop","target":"desktop"}`,
		`{"target":"mobile"}`,
		`{"target":"desktop","audio":{"music":{"target_lufs":-20,"tolerance_lu":-1}}}`,
		`{"target":"desktop","audio":{"music":{"target_lufs":-20}}}`,
	} {
		writeProfile(t, path, body)
		if _, err := loadProfile(path, "desktop"); err == nil {
			t.Fatal(body)
		}
	}
	if err := run([]string{"-bus", "music", "-target-lufs", "-21", "-tolerance-lu", "NaN", "a.wav"}, io.Discard); err == nil {
		t.Fatal("nonfinite tolerance")
	}
}

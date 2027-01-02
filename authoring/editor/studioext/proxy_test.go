package studioext

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

// Exercise normal version resolution without fetching someone's plugin.
func TestFetchPlugin(t *testing.T) {
	const name = "github.com/example/workshop"
	const version = "v1.0.1"
	root := t.TempDir()
	dir := filepath.Join(root, "workspace")
	proxy := filepath.Join(root, "proxy")
	cache := filepath.Join(root, "cache")
	at := filepath.Join(proxy, name, "@v")
	if err := os.MkdirAll(at, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := project.WriteNamedModule(dir, "studiohost"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mod := "module " + name + "\n\ngo 1.27.0\n"
	for file, data := range map[string]string{"go.mod": mod, "plugin.go": "package workshop\nconst Identity = 1\n"} {
		f, err := zw.Create(name + "@" + version + "/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	for file, data := range map[string]string{version + ".mod": mod, version + ".zip": buf.String(), version + ".info": `{"Version":"v1.0.1","Time":"2026-01-01T00:00:00Z"}`, "list": version + "\n"} {
		if err := os.WriteFile(filepath.Join(at, file), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(proxy))
	t.Setenv("GONOPROXY", "none")
	t.Setenv("GONOSUMDB", name)
	t.Setenv("GOMODCACHE", cache)
	t.Setenv("GOFLAGS", "-modcacherw")
	var out bytes.Buffer
	err := fetchPlugin(t.Context(), dir, Source{Module: name, Version: version}, &out)
	if err != nil {
		t.Fatal(err, out.String())
	}
	if _, err := os.Stat(filepath.Join(cache, name+"@"+version, "plugin.go")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || !bytes.Contains(data, []byte(name+" "+version)) {
		t.Fatal(err, string(data))
	}
}

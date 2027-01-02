package studioupdate

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestReleaseClassification(t *testing.T) {
	moduleSource := func(version, code, theme, dependency string) source {
		t.Helper()
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		prefix := module + "@" + version + "/"
		for name, text := range map[string]string{
			"authoring/editor/cmd/studio/main.go": code, "authoring/editor/studio/live.json": theme,
			"go.mod": dependency, "CHANGELOG.md": "notes for " + version, "VERSION": version,
		} {
			f, err := w.Create(prefix + name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write([]byte(text)); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if err != nil {
			t.Fatal(err)
		}
		s, err := inspect(z, prefix)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	prev := moduleSource("v0.1.0-alpha.7", "app", "{}", "pins")
	pack := `{"theme":{"panel":"#123456"}}`
	next := moduleSource("v0.1.0-alpha.8", "app", pack, "pins")
	if string(liveOnly(prev, next)) != pack {
		t.Fatal("unnecessary restart")
	}
	for _, full := range []source{
		moduleSource("v0.1.0-alpha.8", "new app", pack, "pins"),
		moduleSource("v0.1.0-alpha.8", "app", pack, "changed dependencies"),
	} {
		if liveOnly(prev, full) != nil {
			t.Fatal("applied only part of a compiled release")
		}
	}
	delete(next.files, "authoring/editor/cmd/studio/main.go")
	if liveOnly(prev, next) != nil {
		t.Fatal("source deletion treated as a live change")
	}
}

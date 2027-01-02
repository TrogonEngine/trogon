package studio

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestReimportPanel(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	s := a.s
	ed := s.char.ed
	fail := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	capture := func(name string) {
		if folder := os.Getenv("TROGON_REIMPORT_OUT"); folder != "" {
			f, err := os.Create(filepath.Join(folder, name+".png"))
			fail(err)
			defer f.Close()
			fail(png.Encode(f, s.layer))
		}
	}
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(s.root, path))
		fail(err)
		return b
	}
	a.key(platform.KeyI, false, 1)
	a.key(platform.KeyEnter, false, 1)
	a.key(platform.KeyS, true, 1)
	original := read("mesh.character")
	file := "mesh/guide.gltf"
	changed := bytes.ReplaceAll(read(file), []byte(`"Helmet"`), []byte(`"Cap"`))
	changed = bytes.ReplaceAll(changed, []byte(`"viseme.aa"`), []byte(`"mouth.a"`))
	fail(os.WriteFile(filepath.Join(s.root, file), changed, 0600))
	n := ed.Records()
	review := func() {
		a.nudge("reimport/open", 0, 1)
		v := s.char.reimport
		if v == nil || !s.busy() {
			t.Fatal("did not open review", s.status)
		}
		capture("missing")
		a.nudge("reimport/simulate", 0, 1)
		if v.preview != nil || v.note == "" {
			t.Fatal("simulated missing refs")
		}
		for i, want := range []string{"mesh/guide.gltf#Cap", "mouth.a"} {
			item := v.items[i]
			count := slices.Index(item.Choices, want) + 1
			if count == 0 || !item.Missing {
				t.Fatal(item)
			}
			if i != 0 {
				a.key(platform.KeyDown, false, 1)
			}
			a.nudge("reimport/replacement", 1, count)
		}
		a.nudge("reimport/simulate", 0, 1)
		if v.preview == nil || v.sample == nil || v.mesh.img == nil {
			t.Fatal("no shaded preview", v.note)
		}
		a.nudge("reimport/time", 1, 2)
		if v.sample.Cursor() == 0 {
			t.Fatal("preview did not step")
		}
		capture("simulated")
		if ed.Records() != n || ed.Dirty() || !bytes.Equal(read("mesh.character"), original) {
			t.Fatal("simulation committed")
		}
		a.nudge("reimport/line", 1, 1)
		if v.sample.Line().ID != "farewell" {
			t.Fatal(v.note)
		}
	}
	review()
	a.nudge("reimport/cancel", 0, 1)
	if s.char.reimport != nil || !bytes.Equal(read("mesh.character"), original) || ed.Records() != n || !bytes.Equal(read(file), changed) {
		t.Fatal("cancel wrote files")
	}
	review()
	a.nudge("reimport/confirm", 0, 1)
	if ed.Problem() != nil || ed.Dirty() || ed.Records() != n+1 || s.char.reimport != nil || !bytes.Contains(read("mesh.character"), []byte("mouth.a")) || !bytes.Equal(read(file), changed) {
		t.Fatal("apply", s.status, ed.Problem())
	}
	a.key(keyPlay, false, 1)
	if s.char.aud == nil || s.char.aud.Line().Clip == nil {
		t.Fatal("no audition", s.status)
	}
	a.key(platform.KeyEscape, false, 1)
	a.key(platform.KeyZ, true, 1)
	if ed.Problem() == nil {
		t.Fatal("missing old unresolved asset after undo")
	}
	a.key(platform.KeyY, true, 1)
	if ed.Problem() != nil || ed.Dirty() {
		t.Fatal("redo", ed.Problem())
	}
}

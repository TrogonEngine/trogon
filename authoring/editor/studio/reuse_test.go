package studio

import (
	"bytes"
	"crypto/sha256"
	"image"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestCharacterReuse(t *testing.T) {
	root := t.TempDir()
	check := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(t, os.CopyFS(root, os.DirFS("../panels/character/testdata")))
	head, err := os.ReadFile(filepath.Join(root, "parts/head.gltf"))
	check(t, err)
	alternate := bytes.ReplaceAll(head, []byte(`"Head"`), []byte(`"TravelHead"`))
	check(t, os.WriteFile(filepath.Join(root, "parts/travel.gltf"), alternate, 0600))
	sources := func(t *testing.T) map[string][32]byte {
		all := map[string][32]byte{}
		for _, dir := range []string{"parts", "animations", "audio"} {
			maps.Copy(all, digests(t, filepath.Join(root, dir)))
		}
		return all
	}
	hashes := sources(t)
	open := func(t *testing.T) author {
		app := core.NewApp(store.NewPlugin(), previewTypes{})
		check(t, app.Start())
		t.Cleanup(func() { check(t, app.Shutdown()) })
		s := &studio{root: root, path: "level.scene", charPath: "guide.character"}
		check(t, s.Init(app))
		a := author{t: t, s: s, size: image.Pt(960, 600)}
		a.key(keyCharacter, false, 1)
		return a
	}
	var saved []byte
	var expected sample
	t.Run("save", func(t *testing.T) {
		a := open(t)
		ed := a.s.char.ed
		check(t, ed.SetWeight("smile", .48))
		check(t, ed.SetJointOffset("head", character.JointOffset{Pitch: .24}))
		choices, err := ed.Clips()
		check(t, err)
		check(t, ed.SetClip("greet", &choices[0]))
		a.key(platform.KeyS, true, 1)
		if ed.Dirty() {
			t.Fatal(a.s.status)
		}
		saved, err = ed.Snapshot()
		check(t, err)
		aud, err := ed.Audition("greet")
		check(t, err)
		aud.Seek(200 * time.Millisecond)
		expected = sampled(aud)
	})
	t.Run("reopen", func(t *testing.T) {
		a := open(t)
		c := &a.s.char
		ed := c.ed
		assertSaved := func() {
			got, err := ed.Snapshot()
			check(t, err)
			if ed.Dirty() || !bytes.Equal(saved, got) || ed.Problem() != nil || !maps.Equal(hashes, sources(t)) {
				t.Fatal("preset or sources changed", ed.Problem())
			}
		}
		assertSaved()
		audition := func() []float32 {
			a.key(keyPlay, false, 1)
			if c.aud == nil {
				t.Fatal(a.s.status)
			}
			d := &speechOutput{}
			c.startSpeech(root, d)
			if d.render == nil {
				t.Fatal(a.s.auditionStatus())
			}
			samples := make([]float32, 24000)
			d.render(samples)
			if !slices.ContainsFunc(samples, func(x float32) bool { return x != 0 }) {
				t.Fatal("silent dialogue")
			}
			c.aud.Seek(200 * time.Millisecond)
			if !reflect.DeepEqual(sampled(c.aud), expected) {
				t.Fatal("changed expression, gaze or body")
			}
			a.key(keyPlay, false, 1)
			return samples
		}
		speech := audition()
		a.nudge("slot/head", 0, 1)
		n := ed.Records()
		a.nudge("part/parts/travel.gltf#TravelHead", 0, 1)
		if part, ok := ed.Assembly().Slot("head"); !ok || part.ID != "parts/travel.gltf#TravelHead" || ed.Records() != n+1 {
			t.Fatal("head swap", part, a.s.status)
		}
		a.key(platform.KeyZ, true, 1)
		assertSaved()
		if !slices.Equal(speech, audition()) {
			t.Fatal("dialogue changed after undo")
		}
		assertSaved()
		t.Logf("restored preset %x and %d source digests, identical %d stereo frames", sha256.Sum256(saved), len(hashes), len(speech)/2)
	})
}

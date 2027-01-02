package character

import (
	"bytes"
	"crypto/sha256"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// project copies testdata into a fresh project root.
func project(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	must(t, os.CopyFS(root, os.DirFS("testdata")))
	return root
}

// Hashes digests every file under dir, by path.
func Hashes(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	must(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		out[p] = sha256.Sum256(data)
		return err
	}))
	return out
}

func open(t *testing.T, root string) *Editor {
	t.Helper()
	a := core.NewApp(store.NewPlugin())
	must(t, a.Start())
	t.Cleanup(func() { _ = a.Shutdown() })
	e, err := Open(a, root, "guide.character", document.Recovery{})
	must(t, err)
	t.Cleanup(func() { _ = e.Close() })
	return e
}

func partIDs(a *Assembly) []string {
	var out []string
	for _, p := range a.Parts {
		out = append(out, p.ID)
	}
	return out
}

func snapshot(t *testing.T, e *Editor) []byte {
	t.Helper()
	data, err := e.Snapshot()
	must(t, err)
	return data
}

func fileForm(t *testing.T, e *Editor) []byte {
	t.Helper()
	data, err := e.Preset().Marshal()
	must(t, err)
	return data
}

// TestAssembleSwapSaveReopen assembles the fixture from imported glTF
// parts, swaps hair A for B as one undo step whose undo restores the exact
// preset bytes, rejects a part with another bind pose and one without its
// head attachment with the characters module's diagnostics, toggles an
// attachment, and saves. A fresh app reopens the same digest and the same
// character. No source file changes at any point.
func TestAssembleSwapSaveReopen(t *testing.T) {
	root := project(t)
	sources := Hashes(t, filepath.Join(root, "parts"))
	e := open(t, root)
	if e.Problem() != nil {
		t.Fatal(e.Problem())
	}
	asm := e.Assembly()
	want := []string{"parts/body.gltf#Body", "parts/head.gltf#Head", "parts/hair_a.gltf#HairA", "parts/clothing.gltf#Shirt"}
	if got := partIDs(asm); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	controls := asm.Controls()
	if got := []characters.Weight{{Morph: "blink", Value: 0}, {Morph: "brow_up", Value: 0}, {Morph: "hair_volume", Value: 0.5}, {Morph: "smile", Value: 0.2}, {Morph: "viseme.aa", Value: 0}, {Morph: "viseme.mm", Value: 0}, {Morph: "viseme.oh", Value: 0}}; !reflect.DeepEqual(controls, got) {
		t.Fatal(controls)
	}
	if part, _ := asm.Slot("hair"); part.Source != "parts/hair_a.gltf" || part.Rights != "CC0-1.0 (Trogon test fixture)" || !slices.Equal(part.Morphs, []string{"hair_volume"}) {
		t.Fatal(part)
	}
	cands, err := e.Candidates("hair")
	must(t, err)
	var ids []string
	for _, c := range cands {
		ids = append(ids, c.ID)
	}
	if !slices.Equal(ids, []string{"", "parts/hair_a.gltf#HairA", "parts/hair_b.gltf#HairB", "parts/hair_loose.gltf#HairLoose", "parts/hair_tall.gltf#HairTall"}) {
		t.Fatal(ids)
	}

	// Swap hair A for B: one record, and its morph's weight goes with it.
	before, beforeFile, records := snapshot(t, e), fileForm(t, e), e.Records()
	dropped, err := e.Swap("hair", "parts/hair_b.gltf#HairB")
	must(t, err)
	if !slices.Equal(dropped, []string{"hair_volume"}) || e.Records() != records+1 {
		t.Fatal(dropped, e.Records())
	}
	if part, _ := e.Assembly().Slot("hair"); part.ID != "parts/hair_b.gltf#HairB" {
		t.Fatal(part)
	}
	swapped := snapshot(t, e)
	must(t, e.Undo())
	if !bytes.Equal(snapshot(t, e), before) || !bytes.Equal(fileForm(t, e), beforeFile) {
		t.Fatal("one undo must restore the exact preset bytes")
	}
	if !reflect.DeepEqual(e.Assembly().Controls(), controls) {
		t.Fatal("undo must restore the character")
	}
	must(t, e.Redo())
	if !bytes.Equal(snapshot(t, e), swapped) {
		t.Fatal("redo")
	}

	// Incompatible parts: the module's diagnostic, and nothing changes.
	for id, diag := range map[string]string{
		"parts/hair_tall.gltf#HairTall":   "is incompatible with rig",
		"parts/hair_loose.gltf#HairLoose": `missing required attachment to joint "head"`,
		"parts/clothing.gltf#Jacket":      `is for slot "clothing"`,
	} {
		held, n := snapshot(t, e), e.Records()
		_, err := e.Swap("hair", id)
		if err == nil || !strings.Contains(err.Error(), diag) {
			t.Fatalf("%s: %v", id, err)
		}
		if !bytes.Equal(snapshot(t, e), held) || e.Records() != n {
			t.Fatal(id, "a rejected swap changed the preset")
		}
	}
	if _, err := e.Swap("head", ""); err == nil || !strings.Contains(err.Error(), `missing part for slot "head"`) {
		t.Fatal(err)
	}

	// Attachment choice: put the glasses on, then a jacket, and a morph.
	_, err = e.Swap("glasses", "parts/glasses.gltf#Glasses")
	must(t, err)
	_, err = e.Swap("clothing", "parts/clothing.gltf#Jacket")
	must(t, err)
	must(t, e.SetWeight("brow_up", 0.35000001))
	if got := e.Preset().Weights["brow_up"]; got != 0.35 {
		t.Fatal(got)
	}
	want = []string{"parts/body.gltf#Body", "parts/head.gltf#Head", "parts/hair_b.gltf#HairB", "parts/clothing.gltf#Jacket", "parts/glasses.gltf#Glasses"}
	if got := partIDs(e.Assembly()); !slices.Equal(got, want) || !slices.Equal(e.Preset().Parts, want) {
		t.Fatal(got)
	}

	// Save, then reopen in a fresh app.
	must(t, e.Save())
	saved, err := os.ReadFile(filepath.Join(root, "guide.character"))
	must(t, err)
	digest, err := e.Preset().Digest()
	must(t, err)
	if sha256.Sum256(saved) != digest || e.Dirty() {
		t.Fatal("save")
	}
	r := open(t, root)
	again, err := r.Preset().Digest()
	must(t, err)
	if again != digest || !bytes.Equal(snapshot(t, r), snapshot(t, e)) {
		t.Fatal("reopen changed the preset digest")
	}
	if !reflect.DeepEqual(r.Assembly().Parts, e.Assembly().Parts) || !reflect.DeepEqual(r.Assembly().Controls(), e.Assembly().Controls()) || !maps.Equal(r.Assembly().Sources, e.Assembly().Sources) {
		t.Fatal("reopen assembled another character")
	}
	if !maps.Equal(Hashes(t, filepath.Join(root, "parts")), sources) {
		t.Fatal("a source file changed")
	}
}

// frame is one audition sample, flattened for comparison.
type frame struct {
	cursor time.Duration
	face   []characters.Weight
	eyes   characters.Angles
	head   characters.Angles
	body   Pose
}

func sampleOf(a *Audition) frame {
	return frame{a.Cursor(), slices.Clone(a.Face.Weights), a.Face.Eyes, a.Head(), slices.Clone(a.Body)}
}

// run auditions a line to its end and returns every tick's sample.
func run(t *testing.T, e *Editor, line string) []frame {
	t.Helper()
	a, err := e.Audition(line)
	must(t, err)
	out := []frame{sampleOf(a)}
	for !a.Done() {
		must(t, a.Step())
		out = append(out, sampleOf(a))
	}
	return out
}

// reference samples a line's performance directly at a cursor.
func reference(t *testing.T, e *Editor, line string, at time.Duration) frame {
	t.Helper()
	a, err := e.Audition(line)
	must(t, err)
	a.Seek(at)
	return sampleOf(a)
}

// TestAuditionReplaySeekPause plays each line to the end twice with
// identical pose weights per frame, pauses and seeks with the lips within
// one authored frame of the audio cursor, and changes neither the preset,
// its journal nor a source.
func TestAuditionReplaySeekPause(t *testing.T) {
	root := project(t)
	e := open(t, root)
	all := Hashes(t, root) // sources, preset and journal
	before, records := snapshot(t, e), e.Records()
	for _, line := range []string{"greet", "farewell"} {
		first, second := run(t, e, line), run(t, e, line)
		if !reflect.DeepEqual(first, second) {
			t.Fatal(line, "replay differs")
		}
		l, _ := e.Preset().Line(line)
		if n := len(first); n != int(l.Length*TickRate/time.Second)+1 && n != int(l.Length*TickRate/time.Second)+2 {
			t.Fatal(line, "ticks", n)
		}
		// Face, gaze and body all move during the line.
		moved := func(get func(frame) any) bool {
			return !reflect.DeepEqual(get(first[0]), get(first[len(first)/2]))
		}
		if !moved(func(f frame) any { return f.face }) || !moved(func(f frame) any { return f.eyes }) || !moved(func(f frame) any { return f.body }) {
			t.Fatal(line, "performance does not move")
		}

		// Pause, hold and resume: the cursor holds and the run continues
		// exactly like the uninterrupted one.
		a, err := e.Audition(line)
		must(t, err)
		for range 20 {
			must(t, a.Step())
		}
		a.SetPaused(true)
		held := sampleOf(a)
		for range 45 {
			must(t, a.Step())
			if !reflect.DeepEqual(sampleOf(a), held) {
				t.Fatal(line, "pause moved the face")
			}
		}
		a.SetPaused(false)
		for i := 21; !a.Done(); i++ {
			must(t, a.Step())
			if !reflect.DeepEqual(sampleOf(a), first[i]) {
				t.Fatal(line, "resume differs at tick", i)
			}
		}

		// Seek to off-grid times, then play on: every frame matches the
		// performance at its audio cursor, and each viseme shows within one
		// authored frame of its cue.
		for _, at := range []time.Duration{0, 237 * time.Millisecond, 333333333, l.Length / 2, 3 * l.Length / 4, l.Length} {
			a.Seek(at)
			if got := sampleOf(a); !reflect.DeepEqual(got, reference(t, e, line, at)) || got.cursor != at {
				t.Fatal(line, "seek", at)
			}
			shown := map[time.Duration]time.Duration{} // cue time -> first audio cursor showing it
			for !a.Done() {
				must(t, a.Step())
				cur := a.Cursor()
				if want := reference(t, e, line, cur); !reflect.DeepEqual(sampleOf(a), want) {
					t.Fatal(line, "frame at", cur)
				}
				for _, c := range l.Script.Speech.Cues {
					if _, ok := shown[c.At]; !ok && c.At >= at && cur >= c.At && a.Viseme() == c.Viseme {
						shown[c.At] = cur
					}
				}
			}
			for _, c := range l.Script.Speech.Cues {
				if c.At < at {
					continue
				}
				if got, ok := shown[c.At]; !ok || got-c.At >= a.FrameTime() {
					t.Fatalf("%s after seek to %v: cue %v shown at %v, frame %v", line, at, c.At, got, a.FrameTime())
				}
			}
		}
	}
	if !bytes.Equal(snapshot(t, e), before) || e.Records() != records || e.Dirty() {
		t.Fatal("audition changed the preset")
	}
	if !maps.Equal(Hashes(t, root), all) {
		t.Fatal("audition wrote a file")
	}
}

// TestRejectedSources covers diagnostics that need no Studio.
func TestRejectedSources(t *testing.T) {
	root := project(t)
	e := open(t, root)
	if _, err := e.Swap("hair", "parts/missing.gltf#Hair"); err == nil {
		t.Fatal("missing source")
	}
	if _, err := e.Swap("hair", "../hair.gltf#Hair"); err == nil {
		t.Fatal("source outside the project")
	}
	if _, err := e.Audition("nope"); err == nil {
		t.Fatal("unknown line")
	}
	// A line whose viseme the character lacks does not assemble.
	err := e.Edit("Bad line", func(p *Preset) error {
		p.Lines[0].Script.Speech.Cues[0].Viseme = "viseme.zz"
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), `unknown morph "viseme.zz"`) {
		t.Fatal(err)
	}
	err = e.Edit("Bad body", func(p *Preset) error {
		p.Lines[0].Body[0].Joint = "tail"
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), `joint "tail" is not in the skeleton`) {
		t.Fatal(err)
	}
	// A source without rights metadata offers nothing and does not assemble.
	data, err := os.ReadFile(filepath.Join(root, "parts/hair_b.gltf"))
	must(t, err)
	must(t, os.WriteFile(filepath.Join(root, "parts/hair_c.gltf"), bytes.Replace(data, []byte(`"copyright":"CC0-1.0 (Trogon test fixture)",`), nil, 1), 0o644))
	if _, err := e.Swap("hair", "parts/hair_c.gltf#HairB"); err == nil || !strings.Contains(err.Error(), "copyright") {
		t.Fatal(err)
	}
	if _, err := Parse([]byte(`{"schema_version": 2, "id": "x"}`)); err == nil {
		t.Fatal("schema version")
	}
}

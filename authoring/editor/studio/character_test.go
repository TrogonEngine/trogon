package studio

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"image"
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
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// digests hashes every file under dir.
func digests(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		out[p] = sha256.Sum256(data)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// sample is what the audition shows at a tick.
type sample struct {
	cursor time.Duration
	face   []characters.Weight
	eyes   characters.Angles
	head   characters.Angles
	body   character.Pose
}

func sampled(a *character.Audition) sample {
	return sample{a.Cursor(), slices.Clone(a.Face.Weights), a.Face.Eyes, a.Head(), slices.Clone(a.Body)}
}

// TestDigitalHuman assembles the testdata character in Studio's character
// view, swaps its hair as one undo step whose undo restores the exact
// preset bytes, refuses incompatible hair with the characters module's
// diagnostics, puts glasses on and sets a morph with the inspector. It
// auditions a line on a copy twice with identical pose weights per tick,
// pauses and steps frames with the lips on the audio cursor, and checks
// that the audition changes neither the preset, its journal, the session
// nor a source. A fresh app reopens the saved preset with the same digest
// and the same character. No source file changes at any point.
func TestDigitalHuman(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	app := func() *core.App {
		a := core.NewApp(store.NewPlugin(), previewTypes{})
		must(a.Start())
		t.Cleanup(func() { _ = a.Shutdown() })
		return a
	}
	root := t.TempDir()
	must(os.CopyFS(root, os.DirFS("../panels/character/testdata")))
	parts := filepath.Join(root, "parts")
	sources := digests(t, parts)
	s := &studio{root: root, path: "level.scene", charPath: "guide.character"}
	must(s.Init(app()))
	a := author{t: t, s: s, size: logical(1600, 1000, 1)}
	c := &s.char
	snap := func() []byte {
		t.Helper()
		data, err := c.ed.Snapshot()
		must(err)
		return data
	}
	click := func(field string, step int) {
		t.Helper()
		s.paint(a.size)
		for _, b := range s.buttons {
			if b.field == field && b.step == step {
				s.hit(b.bounds.Min.Add(image.Pt(3, 3)), a.size, false)
				s.paint(a.size)
				return
			}
		}
		t.Fatal("no button", field)
	}
	hair := func() string {
		part, _ := c.ed.Assembly().Slot("hair")
		return part.ID
	}

	a.key(keyCharacter, false, 1)
	if !c.on || !strings.Contains(s.status, "Character") {
		t.Fatal("character view", s.status)
	}
	var ids []string
	for _, p := range c.ed.Assembly().Parts {
		ids = append(ids, p.ID)
	}
	if !slices.Equal(ids, []string{"parts/body.gltf#Body", "parts/head.gltf#Head", "parts/hair_a.gltf#HairA", "parts/clothing.gltf#Shirt"}) {
		t.Fatal(ids)
	}

	// ] on the hair slot swaps hair A for B as one undo step.
	click("slot/hair", 0)
	if c.slotID() != "hair" {
		t.Fatal("slot", c.slot)
	}
	original, records := snap(), c.ed.Records()
	file, err := c.ed.Preset().Marshal()
	must(err)
	a.key(platform.KeyRightBracket, false, 1)
	if hair() != "parts/hair_b.gltf#HairB" || c.ed.Records() != records+1 || !strings.Contains(s.status, "dropped hair_volume") {
		t.Fatal("swap", hair(), s.status)
	}
	swapped := snap()
	a.key(platform.KeyZ, true, 1)
	undone, err := c.ed.Preset().Marshal()
	must(err)
	if !bytes.Equal(snap(), original) || !bytes.Equal(undone, file) || hair() != "parts/hair_a.gltf#HairA" {
		t.Fatal("one undo must restore the exact preset bytes")
	}
	a.key(platform.KeyY, true, 1)
	if !bytes.Equal(snap(), swapped) {
		t.Fatal("redo")
	}

	// The next two hair parts are refused with the module's diagnostics;
	// the preset and its journal stay as they were.
	for _, want := range []string{`missing required attachment to joint "head"`, "is incompatible with rig"} {
		held, n := snap(), c.ed.Records()
		a.key(platform.KeyRightBracket, false, 1)
		if !strings.Contains(s.status, "swap refused") || !strings.Contains(c.problem, want) || !bytes.Equal(snap(), held) || c.ed.Records() != n || hair() != "parts/hair_b.gltf#HairB" {
			t.Fatal("refusal", want, s.status)
		}
	}
	// Clicking a part in the list swaps it too; Del empties the slot.
	click("part/parts/hair_a.gltf#HairA", 0)
	if hair() != "parts/hair_a.gltf#HairA" || c.problem != "" {
		t.Fatal("click part", s.status)
	}
	a.key(platform.KeyDelete, false, 1)
	if hair() != "" {
		t.Fatal("Del", s.status)
	}
	a.key(platform.KeyZ, true, 1)
	click("part/parts/hair_b.gltf#HairB", 0)

	// Attachment choice: glasses on the head joint. A required slot
	// cannot be emptied.
	click("slot/glasses", 0)
	a.key(platform.KeyRightBracket, false, 1)
	if part, ok := c.ed.Assembly().Slot("glasses"); !ok || part.ID != "parts/glasses.gltf#Glasses" {
		t.Fatal("glasses", s.status)
	}
	click("slot/head", 0)
	held := snap()
	a.key(platform.KeyDelete, false, 1)
	if !strings.Contains(s.status, `missing part for slot "head"`) || !bytes.Equal(snap(), held) {
		t.Fatal("required slot", s.status)
	}

	// The inspector's + raises the smile by one step, one undo step each.
	for range 2 {
		click("morph/smile", 1)
	}
	if got := c.ed.Preset().Weights["smile"]; got != 0.3 {
		t.Fatal("smile", got, s.status)
	}

	// Keys: M picks the smile, = and - step it (two undo steps that
	// cancel out), Up and Tab move between slots, L between lines.
	c.morph = 0
	a.key(platform.KeyM, false, 2)
	a.key(platform.KeyEqual, false, 1)
	if got := c.ed.Preset().Weights["smile"]; got != 0.35 || !strings.Contains(s.status, "smile") {
		t.Fatal("= on the smile", got, s.status)
	}
	a.key(platform.KeyMinus, false, 1)
	a.key(platform.KeyUp, false, 1)
	a.key(platform.KeyTab, false, 1)
	a.key(platform.KeyL, false, 1)
	if c.slotID() != "head" || c.ed.Preset().Lines[c.line].ID != "farewell" {
		t.Fatal("keys", c.slotID(), c.line)
	}
	a.key(platform.KeyL, false, 1)

	// Audition: F5 plays the line on a copy. Ctrl commands wait.
	edited, records := snap(), c.ed.Records()
	journal := journalFiles(t, root)
	session, _ := os.ReadFile(project.SessionPath(s.root, s.path))
	before := digests(t, root)
	audition := func() []sample {
		t.Helper()
		a.key(keyPlay, false, 1)
		if s.play == nil || c.aud == nil || c.aud.Line().ID != "greet" {
			t.Fatal("audition did not start", s.status)
		}
		out := []sample{sampled(c.aud)}
		for !c.aud.Done() {
			s.advance(1)
			out = append(out, sampled(c.aud))
		}
		if !strings.Contains(s.status, "Line done greet") {
			t.Fatal(s.status)
		}
		a.key(keyPlay, false, 1)
		if s.play != nil || c.aud != nil {
			t.Fatal("stop")
		}
		return out
	}
	first := audition()
	if second := audition(); !reflect.DeepEqual(first, second) {
		t.Fatal("replay differs")
	}
	if l, _ := c.ed.Preset().Line("greet"); len(first) < int(l.Length*60/time.Second) {
		t.Fatal("ticks", len(first))
	}
	// The swapped character performs: the smile from the preset under the
	// expression track, and the mouth moves.
	moved := false
	for _, f := range first {
		for _, w := range f.face {
			moved = moved || w.Morph == "viseme.aa" && w.Value == 1
		}
	}
	if !moved {
		t.Fatal("no viseme reached its weight")
	}

	a.key(keyPlay, false, 1)
	s.advance(20)
	for _, k := range []platform.Key{platform.KeyZ, platform.KeyS, platform.KeyY} {
		a.key(k, true, 1)
		if !strings.Contains(s.status, "stop the audition") {
			t.Fatal("Ctrl during audition", s.status)
		}
	}
	// Space pauses: the cursor and the face hold.
	a.key(platform.KeySpace, false, 1)
	pause := sampled(c.aud)
	if !reflect.DeepEqual(pause, first[20]) {
		t.Fatal("paused frame differs from the continuous run")
	}
	s.advance(30)
	if !reflect.DeepEqual(sampled(c.aud), pause) {
		t.Fatal("pause moved the face")
	}
	// Right and Left step one authored frame; each frame is the
	// continuous performance at the audio cursor, and the viseme shown is
	// the cue active there.
	frame := c.aud.FrameTime()
	for _, k := range []platform.Key{platform.KeyRight, platform.KeyRight, platform.KeyRight, platform.KeyLeft} {
		at := c.aud.Cursor()
		a.key(k, false, 1)
		want := at + frame
		if k == platform.KeyLeft {
			want = at - frame
		}
		if c.aud.Cursor() != want {
			t.Fatal("frame step", c.aud.Cursor(), want)
		}
		ref, err := c.ed.Audition("greet")
		must(err)
		ref.Seek(want)
		if !reflect.DeepEqual(sampled(c.aud), sampled(ref)) || c.aud.Viseme() != c.aud.Line().Viseme(want) {
			t.Fatal("frame at", want)
		}
	}
	// Resume, play on and check every viseme cue shows within one
	// authored frame of its time.
	a.key(platform.KeySpace, false, 1)
	from := c.aud.Cursor()
	shown := map[time.Duration]time.Duration{}
	for !c.aud.Done() {
		s.advance(1)
		cur := c.aud.Cursor()
		for _, cue := range c.aud.Line().Script.Speech.Cues {
			if _, ok := shown[cue.At]; !ok && cue.At >= from && cur >= cue.At && c.aud.Viseme() == cue.Viseme {
				shown[cue.At] = cur
			}
		}
	}
	for _, cue := range c.aud.Line().Script.Speech.Cues {
		if got, ok := shown[cue.At]; cue.At >= from && (!ok || got-cue.At >= frame) {
			t.Fatal("cue", cue.At, "shown at", got)
		}
	}
	// C cannot leave during an audition; Esc stops it.
	a.key(keyCharacter, false, 1)
	if !c.on || !strings.Contains(s.status, "stop the audition") {
		t.Fatal("C during audition", s.status)
	}
	a.key(platform.KeyHome, false, 1)
	if c.aud.Cursor() != 0 {
		t.Fatal("Home")
	}
	a.key(platform.KeyEscape, false, 1)
	if s.play != nil || c.aud != nil {
		t.Fatal("Esc", s.status)
	}

	// A copy that fails ends the audition like a failing Play step.
	a.key(keyPlay, false, 1)
	must(s.play.Stop())
	s.advance(1)
	if s.play != nil || c.aud != nil || !strings.Contains(s.status, "Play failed") {
		t.Fatal("failure", s.status)
	}

	sessionAfter, _ := os.ReadFile(project.SessionPath(s.root, s.path))
	if !bytes.Equal(snap(), edited) || c.ed.Records() != records || !maps.Equal(journal, journalFiles(t, root)) || !bytes.Equal(session, sessionAfter) || !maps.Equal(digests(t, root), before) {
		t.Fatal("the audition changed the preset, its journal, the session or a file")
	}

	// Save and reopen in a fresh app.
	a.key(platform.KeyS, true, 1)
	saved, err := os.ReadFile(filepath.Join(root, "guide.character"))
	must(err)
	digest, err := c.ed.Preset().Digest()
	must(err)
	if sha256.Sum256(saved) != digest || c.ed.Dirty() || !strings.Contains(s.status, "Saved") {
		t.Fatal("save", s.status)
	}
	r := &studio{root: root, path: "level.scene", charPath: "guide.character"}
	must(r.Init(app()))
	again, err := r.char.ed.Preset().Digest()
	must(err)
	reopened, err := r.char.ed.Snapshot()
	must(err)
	if again != digest || !bytes.Equal(reopened, snap()) {
		t.Fatal("reopen changed the preset digest")
	}
	x, y := r.char.ed.Assembly(), c.ed.Assembly()
	if !reflect.DeepEqual(x.Parts, y.Parts) || !reflect.DeepEqual(x.Controls(), y.Controls()) {
		t.Fatal("reopen assembled another character")
	}
	// The reopened character auditions the same pose weights per tick.
	b := author{t: t, s: r, size: a.size}
	b.key(keyCharacter, false, 1)
	b.key(keyPlay, false, 1)
	replay := []sample{sampled(r.char.aud)}
	for !r.char.aud.Done() {
		r.advance(1)
		replay = append(replay, sampled(r.char.aud))
	}
	if !reflect.DeepEqual(replay, first) {
		t.Fatal("the reopened audition differs")
	}
	b.key(keyPlay, false, 1)
	b.key(keyCharacter, false, 1)
	if r.char.on || r.status != "3D view" {
		t.Fatal("C leaves the character view", r.status)
	}

	if !maps.Equal(digests(t, parts), sources) {
		t.Fatal("a source file changed")
	}
}

// A character with a missing part file opens, and refuses other parts with
// the reason.
func TestSwapWithoutAssembly(t *testing.T) {
	a := openCharacterForTest(t, "guide.character")
	c := &a.s.char
	if err := errors.Join(os.Remove(filepath.Join(a.s.root, "parts/body.gltf")), c.ed.Close(), a.s.openCharacter(a.s.view.w.App())); err != nil {
		t.Fatal(err)
	}
	c.on = true
	a.key(platform.KeyDown, false, 1)
	if c.ed.Assembly() != nil || c.slotID() != "head" {
		t.Fatal("setup", c.slotID(), c.ed.Problem())
	}
	for _, key := range []platform.Key{platform.KeyRightBracket, platform.KeyLeftBracket} {
		a.key(key, false, 1)
		if !strings.Contains(a.s.status, "swap refused") || !strings.Contains(c.problem, "body.gltf") || c.ed.Dirty() {
			t.Fatal(a.s.status, c.problem)
		}
	}
}

// Cycling the parts of a slot goes on from the part that is worn, also after
// an undo, a redo or a removal.
func TestCycleAfterUndo(t *testing.T) {
	a := openCharacterForTest(t, "guide.character")
	c := &a.s.char
	c.slot = slices.IndexFunc(c.ed.Preset().Rig.Slots, func(s characters.Slot) bool { return s.ID == "clothing" })
	press := func(key platform.Key, ctrl bool, want string) {
		t.Helper()
		a.key(key, ctrl, 1)
		part, _ := c.ed.Assembly().Slot("clothing")
		if _, name, _ := strings.Cut(part.ID, "#"); name != want {
			t.Fatalf("wears %q, want %q (%s)", name, want, a.s.status)
		}
	}
	press(platform.KeyLeftBracket, false, "Jacket")
	press(platform.KeyZ, true, "Shirt")
	press(platform.KeyLeftBracket, false, "Jacket")
	press(platform.KeyLeftBracket, false, "")
	press(platform.KeyZ, true, "Jacket")
	press(platform.KeyRightBracket, false, "Shirt")
	press(platform.KeyDelete, false, "")
	press(platform.KeyRightBracket, false, "Jacket")
}

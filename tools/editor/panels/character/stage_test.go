package character

import (
	"bytes"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/qmuntal/gltf"
)

func sampleCast(t *testing.T) (string, *Cast) {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../examples/cast")); err != nil {
		t.Fatal(err)
	}
	c, err := LoadCast(root, "characters/ana.character")
	if err != nil {
		t.Fatal(err)
	}
	return root, c
}

func TestRoster(t *testing.T) {
	root, _ := sampleCast(t)
	if err := os.WriteFile(filepath.Join(root, "broken.character"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := Roster(root)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]Entry{}
	for _, e := range list {
		seen[e.Path] = e
	}
	if v := seen["characters/ana_v2.character"]; v.ID != "ana" || v.Version != 2 || v.Group != GroupMain || v.Problem != nil {
		t.Fatal(v)
	}
	if seen["characters/hana.character"].Group != GroupMinor || seen["broken.character"].Problem == nil || len(list) != 8 {
		t.Fatal(list)
	}
}

func TestLooks(t *testing.T) {
	_, c := sampleCast(t)
	p := c.Preset
	if g := p.LookGroups(); !slices.Equal(g, []string{"Eyes", "Outfit"}) {
		t.Fatal(g)
	}
	if got := p.LookColors(map[string]string{"Eyes": "Ivory", "Outfit": "gone"}); !maps.Equal(got, map[string]uint32{"Iris": 0xc89a4a, "Eyeball": 0xf1dfb6}) {
		t.Fatal(got)
	}
	for _, l := range []Look{{Group: "Eyes", Name: "Ivory", Colors: map[string]string{"Iris": "#000000"}}, {Group: "a", Name: "b"}, {Group: "a", Name: "b", Colors: map[string]string{"Iris": "red"}}} {
		q := p.Clone()
		q.Looks = append(q.Looks, l)
		if q.check() == nil {
			t.Fatal("accepted", l)
		}
	}
}

func clipNamed(t *testing.T, c *Cast, name string) *BodyClip {
	t.Helper()
	list, err := c.Clips()
	if err != nil {
		t.Fatal(err)
	}
	for _, choice := range list {
		if choice.Name == name {
			clip, err := c.Clip(&choice)
			if err != nil {
				t.Fatal(err)
			}
			return clip
		}
	}
	t.Fatal("no clip ", name)
	return nil
}

func TestMotionLoops(t *testing.T) {
	_, c := sampleCast(t)
	clip := clipNamed(t, c, "Walk")
	a, err := c.Perform("", clip)
	if err != nil {
		t.Fatal(err)
	}
	if n := a.Line().Length; n < time.Minute || n%clip.Duration() != 0 {
		t.Fatal("not whole periods", n, clip.Duration())
	}
	bind := c.Assembly.Skeletons["parts/ana.glb"].Nodes[0].Bind
	thigh := func(at time.Duration) [16]float32 { a.Seek(at); return a.JointTransform("thigh.l", bind) }
	at := 200 * time.Millisecond
	first := thigh(at)
	if thigh(at+7*clip.Duration()) != first || thigh(at+clip.Duration()/2) == first {
		t.Fatal("the walk does not repeat")
	}
	a, err = c.Perform("ana-hello", clip)
	if err != nil {
		t.Fatal(err)
	}
	l, _ := c.Preset.Line("ana-hello")
	if a.Line().Length != l.Length || c.Preset.Lines[0].Clip != nil {
		t.Fatal("a line keeps its own length, and the preset its line")
	}
}

func TestClipKinds(t *testing.T) {
	for name, want := range map[string]string{"Walk": KindMove, "Sprint run": KindMove, "walk_cycle": KindMove, "Weight shift idle": KindIdle, "Wave": KindGesture, "Brunch": KindGesture} {
		if got := (ClipChoice{Name: name}).Kind(); got != want {
			t.Error(name, got)
		}
	}
}

// An export is a part source again: it assembles, holds every motion and line,
// and moves as the original does.
func TestExport(t *testing.T) {
	root, c := sampleCast(t)
	var b bytes.Buffer
	report, err := c.Export(&b, ExportOptions{Colors: map[string]uint32{"Top": 0xff0000}})
	if err != nil {
		t.Fatal(err)
	}
	clips, _ := c.Clips()
	if report.Parts != 4 || len(report.Skipped) != 0 || report.Animations != len(clips)+len(c.Preset.Lines) {
		t.Fatalf("%+v", report)
	}
	if err := os.WriteFile(filepath.Join(root, "parts/whole.glb"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := decodePart(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(doc.Materials, func(m *gltf.Material) bool { return m.Name == "Top" })
	if f := doc.Materials[i].PBRMetallicRoughness.BaseColorFactorOrDefault(); f != [4]float64{1, 0, 0, 1} {
		t.Fatal("the look is not in the export", f)
	}
	p := c.Preset.Clone()
	p.Parts = nil
	for _, slot := range []string{"Body", "Head", "Eyes", "Hair"} {
		p.Parts = append(p.Parts, "parts/whole.glb#"+slot)
	}
	asm, err := Assemble(os.DirFS(root), p)
	if err != nil {
		t.Fatal(err)
	}
	again := &Cast{root: root, Preset: p, Assembly: asm}
	one, err := c.Perform("", clipNamed(t, c, "Run"))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	doc2, sum, err := loadMotion(dir, "parts/whole.glb")
	if err != nil {
		t.Fatal(err)
	}
	var run *BodyClip
	for i, a := range doc2.Animations {
		if a.Name == "Run" {
			if run, err = again.Clip(&ClipChoice{Source: "parts/whole.glb", Name: "Run", Index: i, digest: sum}); err != nil {
				t.Fatal(err)
			}
		}
	}
	two, err := again.Perform("", run)
	if err != nil {
		t.Fatal(err)
	}
	bind := c.Assembly.Skeletons["parts/ana.glb"]
	for _, at := range []time.Duration{0, 333 * time.Millisecond, 500 * time.Millisecond} {
		one.Seek(at)
		two.Seek(at)
		for _, n := range bind.Nodes {
			if !n.Joint {
				continue
			}
			x, y := one.JointTransform(n.Name, n.Bind), two.JointTransform(n.Name, n.Bind)
			for k := range x {
				if math.Abs(float64(x[k]-y[k])) > .02 {
					t.Fatal(n.Name, at, x, y)
				}
			}
		}
	}
}

func TestPresetName(t *testing.T) {
	for id, want := range map[string]string{"ana_maria": "Ana maria", "ângela": "Ângela", "élan-vital": "Élan vital", "": ""} {
		if got := (&Preset{ID: id}).Name(); got != want {
			t.Errorf("%q: %q, want %q", id, got, want)
		}
	}
	if got := (&Preset{ID: "ana", Title: "Ana V"}).Name(); got != "Ana V" {
		t.Error(got)
	}
}

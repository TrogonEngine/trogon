package character

import (
	"bytes"
	"maps"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
)

func TestClipRotation(t *testing.T) {
	root := project(t)
	sources := Hashes(t, filepath.Join(root, "animations"))
	var saved []byte
	sample := func(e *Editor) []mgl32.Mat4 {
		a, err := e.Audition("greet")
		must(t, err)
		var poses []mgl32.Mat4
		for _, tick := range []float32{0, 3.125, 7.5, 11.875, 15} {
			a.Seek((ClipKey{Tick: tick}).Time())
			poses = append(poses, a.ClipTransform("hips", mgl32.Ident4()))
		}
		return poses
	}
	var before []mgl32.Mat4
	t.Run("edit", func(t *testing.T) {
		e := openHop(t, root)
		initial := snapshot(t, e)
		rest := sample(e)
		must(t, e.AddClipChannel("greet", "hips", "rotation"))
		if got := sample(e); !equalMatrices(got, rest) {
			t.Fatal("new channel changed the bind pose")
		}
		must(t, e.Undo())
		if !bytes.Equal(initial, snapshot(t, e)) {
			t.Fatal("create undo")
		}
		must(t, e.Redo())
		for _, path := range []string{"translation", "scale"} {
			must(t, e.AddClipChannel("greet", "head", path))
			keys := e.Preset().Lines[0].ClipKeys("head", path)
			want := [4]float32{}
			if path == "scale" {
				want = [4]float32{1, 1, 1, 0}
			}
			if len(keys) != 1 || keys[0] != (ClipKey{Value: want}) {
				t.Fatal("missing rest key", keys)
			}
		}
		first := ClipRotation(179, 0, 0)
		for i := range first {
			first[i] *= 3
		}
		must(t, e.SetClipKey("greet", "hips", "rotation", ClipKey{Value: first}))
		must(t, e.SetClipKey("greet", "hips", "rotation", ClipKey{Tick: 15, Value: ClipRotation(-179, 0, 0)}))
		l := e.Preset().Lines[0]
		keys := l.ClipKeys("hips", "rotation")
		a, b := quaternion(keys[0].Value), quaternion(keys[1].Value)
		if len(keys) != 2 || a.Dot(b) < .999 || math.Abs(float64(a.Len())-1) > 1e-6 {
			t.Fatalf("wrong sign or normalization %v", keys)
		}
		mid := l.ClipValue("hips", "rotation", 7.5)
		if math.Abs(float64(mid[1])) < .99999 || math.Abs(float64(mid[3])) > 1e-5 {
			t.Fatal("long arc", mid)
		}
		before = sample(e)
		if before[2].Col(2).Vec3().Normalize()[2] > -.99999 {
			t.Fatal("playback diverged from key editor", before[2])
		}
		t.Logf("adjacent dot %.8f, midpoint %v, sampled forward %v", a.Dot(b), mid, before[2].Col(2).Vec3().Normalize())
		must(t, e.SetClipKey("greet", "hips", "rotation", ClipKey{Tick: 7.5, Value: xyzw(quaternion(mid).Scale(-1))}))
		must(t, e.MoveClipKey("greet", "hips", "rotation", 7.5, 7.25))
		if e.Preset().Lines[0].ClipKeys("hips", "rotation")[1].Tick != 7.25 {
			t.Fatal("retime")
		}
		must(t, e.DeleteClipKey("greet", "hips", "rotation", 7.25))
		if !equalMatrices(before, sample(e)) {
			t.Fatal("removing intermediate key changed playback")
		}
		saved = snapshot(t, e)
		n := e.Records()
		for i, err := range []error{
			e.AddClipChannel("greet", "hips", "rotation"), e.AddClipChannel("farewell", "head", "rotation"),
			e.AddClipChannel("greet", "missing", "rotation"), e.AddClipChannel("greet", "hips", "weights"),
			e.SetClipKey("greet", "hips", "rotation", ClipKey{}),
			e.SetClipKey("greet", "hips", "rotation", ClipKey{Value: [4]float32{float32(math.NaN())}}),
		} {
			if err == nil {
				t.Fatalf("accepted invalid change %d", i)
			}
		}
		if e.Records() != n || !bytes.Equal(saved, snapshot(t, e)) {
			t.Fatal("rejected edit touched preset")
		}
		must(t, e.Save())
	})
	t.Run("reopen", func(t *testing.T) {
		e := open(t, root)
		if !bytes.Equal(saved, snapshot(t, e)) || !equalMatrices(before, sample(e)) {
			t.Fatal("keys or poses changed")
		}
		if !maps.Equal(sources, Hashes(t, filepath.Join(root, "animations"))) {
			t.Fatal("modified glTF")
		}
	})
}

func equalMatrices(a, b []mgl32.Mat4) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].ApproxEqualThreshold(b[i], 1e-6) {
			return false
		}
	}
	return true
}

func TestClipRotationDegrees(t *testing.T) {
	for _, angles := range [][3]float64{{22, 32, -66}, {0, 89.9, 136}, {53, 90, 86}, {-65, -90, -96}, {179, 156, 43}, {12, 0, -180}} {
		k := ClipKey{Value: ClipRotation(angles[0], angles[1], angles[2])}
		yaw, pitch, roll := k.RotationDegrees()
		got := quaternion(ClipRotation(yaw, pitch, roll)).Mat4()
		rad := func(d float64) float32 { return float32(d * math.Pi / 180) }
		want := (JointOffset{Yaw: rad(angles[0]), Pitch: rad(angles[1]), Roll: rad(angles[2])}).Apply(mgl32.Ident4())
		// Compare absolute matrix entries, including zeros at the poles.
		for i, x := range got {
			if !(math.Abs(float64(x-want[i])) < 1e-6) {
				t.Fatal(angles, yaw, pitch, roll, got, want)
			}
		}
	}
	e := openHop(t, project(t))
	must(t, e.Edit("hold rotation", func(p *Preset) error {
		ch := &p.Lines[0].Clip.Channels[2]
		ch.Step = true
		ch.Keys = []ClipKey{{Value: ClipRotation(15, 0, 0)}, {Tick: 60, Value: ClipRotation(90, 0, 0)}}
		return nil
	}))
	l := e.Preset().Lines[0]
	if l.ClipValue("head", "rotation", ClipTick(999*time.Millisecond)) != l.ClipKeys("head", "rotation")[0].Value {
		t.Fatal("lost step")
	}
}

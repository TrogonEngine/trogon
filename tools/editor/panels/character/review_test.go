package character

import (
	"testing"
	"time"
)

func TestMotionRecipe(t *testing.T) {
	ch := ClipChannel{Path: "translation", Keys: []ClipKey{{Tick: 0}, {Tick: 60, Value: [4]float32{1}}}}
	r, err := ch.AnalyzeLoop(LoopCheck{})
	if err != nil || r.Gap != 1 || r.Passed || r.VelocityGap != 0 {
		t.Fatal(r, err)
	}
	if err := ch.Recipe(false, .1); err != nil || ch.Keys[1].Value[0] <= 1 || len(ch.Keys) != 3 {
		t.Fatal(ch, err)
	}
}

func TestReviewPinsCues(t *testing.T) {
	e := openHop(t, project(t))
	must(t, e.ReviewEdit("greet", "hips", "translation", "Save loop check"))
	l, _ := e.Preset().Line("greet")
	base := l.clipChannel("hips", "translation").Check
	r, err := e.SampleReview("greet", "hips", base)
	if err != nil || r.CueMismatch || r.MinimumY > 5 {
		t.Fatal(err, r)
	}
	if len(base.Cues) == 0 {
		t.Fatal("missing cues")
	}
	base.Cues[0].At += time.Second
	r, err = e.SampleReview("greet", "hips", base)
	if err != nil || !r.CueMismatch || r.CueDrift != time.Second {
		t.Fatal(err, r)
	}
}

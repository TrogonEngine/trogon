package character

import (
	"errors"
	"math"
	"time"

	"github.com/go-gl/mathgl/mgl32"
)

// SampleReview measures the origin of the chosen joint in model space,
// including parent animation and additive edits. Zero is the ground plane.
type SampleReview struct {
	MinimumY    float32
	At          time.Duration
	CueDrift    time.Duration
	CueMismatch bool
}

func (e *Editor) SampleReview(line, joint string, baseline *LoopCheck) (SampleReview, error) {
	a, err := e.Audition(line)
	if err != nil {
		return SampleReview{}, err
	}
	r := SampleReview{MinimumY: math.MaxFloat32}
	l := a.Line()
	if baseline != nil {
		cues := l.Script.Speech.Cues
		r.CueMismatch = len(cues) != len(baseline.Cues)
		for i := range min(len(cues), len(baseline.Cues)) {
			r.CueDrift = max(r.CueDrift, (cues[i].At - baseline.Cues[i].At).Abs())
			if cues[i].Viseme != baseline.Cues[i].Viseme {
				r.CueMismatch = true
			}
		}
		if r.CueDrift > a.FrameTime() {
			r.CueMismatch = true
		}
	}
	// Use one stable skeleton when more than one part shares the joint.
	var sk *Skeleton
	var file string
	for name, s := range e.asm.Skeletons {
		if _, ok := s.Joint(joint); ok && (sk == nil || name < file) {
			sk, file = s, name
		}
	}
	if sk == nil {
		return r, errors.New("joint missing from assembled skeleton")
	}
	chain := []RigNode{}
	for i := sk.index[joint]; i >= 0; i = sk.Nodes[i].Parent {
		chain = append(chain, sk.Nodes[i])
	}
	step := max(a.FrameTime(), l.Length/3600)
	for at := time.Duration(0); ; at = min(l.Length, at+step) {
		a.Seek(at)
		m := mgl32.Ident4()
		for i := len(chain) - 1; i >= 0; i-- {
			n := chain[i]
			m = m.Mul4(a.JointTransform(n.Name, n.Bind))
		}
		if m[13] < r.MinimumY {
			r.MinimumY, r.At = m[13], at
		}
		if at == l.Length {
			break
		}
	}
	return r, nil
}

package character

import (
	"errors"
	"math"
	"slices"

	"github.com/trogonengine/trogon/actors/characters"
)

// LoopCheck uses channel units and units per second. Rotations use radians.
type LoopCheck struct {
	Position, Velocity float64
	Cues               []characters.Cue
}

type LoopResult struct {
	Gap, VelocityGap float64
	Passed           bool
}

func (ch ClipChannel) AnalyzeLoop(limit LoopCheck) (LoopResult, error) {
	k := ch.Keys
	n := len(k)
	if n < 2 || !(limit.Position >= 0 && limit.Velocity >= 0) {
		return LoopResult{}, errors.New("choose a channel with two or more keys and nonnegative tolerances")
	}
	slope := func(a, b ClipKey) (v [4]float64) {
		if ch.Step {
			return
		}
		sign := 1.
		if ch.Path == "rotation" && quaternion(a.Value).Dot(quaternion(b.Value)) < 0 {
			sign = -1
		}
		for j := range v {
			v[j] = (sign*float64(b.Value[j]) - float64(a.Value[j])) * 60 / float64(b.Tick-a.Tick)
		}
		return
	}
	for i := 1; i < n; i++ {
		if !(k[i].Tick > k[i-1].Tick) {
			return LoopResult{}, errors.New("keys must be in time order")
		}
	}
	a, b := k[0], k[n-1]
	l, r := slope(a, k[1]), slope(k[n-2], b)
	sign := 1.
	if ch.Path == "rotation" && quaternion(a.Value).Dot(quaternion(b.Value)) < 0 {
		sign = -1
	}
	var out LoopResult
	for j := range a.Value {
		out.Gap = math.Hypot(out.Gap, float64(a.Value[j])-sign*float64(b.Value[j]))
		out.VelocityGap = math.Hypot(out.VelocityGap, l[j]-sign*r[j])
	}
	if ch.Path == "rotation" {
		out.Gap = 4 * math.Asin(min(1, out.Gap/2))
		out.VelocityGap *= 2
	}
	out.Passed = out.Gap <= limit.Position && out.VelocityGap <= limit.Velocity
	return out, nil
}

// Recipe inserts a key within the first or last segment. The artist retains
// the two original keys and can freely move or remove the extra one.
func (ch *ClipChannel) Recipe(anticipate bool, amount float32) error {
	if ch.Step || len(ch.Keys) < 2 || len(ch.Keys) >= maxClipKeys || !(amount > 0 && amount <= 1) {
		return errors.New("choose a linear channel with two keys and a strength in (0,1]")
	}
	i := len(ch.Keys) - 2
	t, f := float32(.75), 1+amount
	if anticipate {
		i = 0
		t = .25
		f = -amount
	}
	a, b := ch.Keys[i], ch.Keys[i+1]
	extra := ClipKey{Tick: a.Tick + t*(b.Tick-a.Tick)}
	if extra.Tick <= a.Tick || extra.Tick >= b.Tick {
		return errors.New("key interval too short")
	}
	sign := float32(1)
	if ch.Path == "rotation" && quaternion(a.Value).Dot(quaternion(b.Value)) < 0 {
		sign = -1
	}
	for j, x := range a.Value {
		extra.Value[j] = x + f*(sign*b.Value[j]-x)
	}
	if ch.Path == "rotation" {
		q := quaternion(extra.Value)
		if q.Len() < 1e-8 {
			return errors.New("invalid rotation")
		}
		extra.Value = xyzw(q.Normalize())
	}
	ch.Keys = slices.Insert(ch.Keys, i+1, extra)
	return nil
}

func (e *Editor) ReviewEdit(line, joint, path, op string) error {
	return e.Edit(op, func(p *Preset) error {
		l, ok := p.Line(line)
		if !ok {
			return errors.New("missing line")
		}
		ch := l.clipChannel(joint, path)
		if ch == nil {
			return errors.New("choose an imported channel")
		}
		switch op {
		case "Save loop check":
			ch.Check = &LoopCheck{Position: .001, Velocity: .01, Cues: slices.Clone(l.Script.Speech.Cues)}
		case "Remove loop check":
			ch.Check = nil
		case "Anticipation", "Overshoot":
			return ch.Recipe(op == "Anticipation", .1)
		default:
			return errors.New("unknown motion recipe")
		}
		return nil
	})
}

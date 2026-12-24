package retarget

import (
	"fmt"
	"slices"
	"strings"
)

// Pair drives a target joint from a source joint.
type Pair struct {
	Bone           Bone
	Source, Target int
}

// Mapping pairs the joints of two skeletons. Each target joint appears once.
// Each bone appears once, except that Spine, Neck and None may repeat; a source
// joint may repeat only in None pairs.
//
// Target joints without a pair follow their parent, with two exceptions. Those
// on the way between two torso pairs share the bend. Those on the way along
// an arm or leg share the twist.
type Mapping []Pair

// Missing is a bone that one or both skeletons lack.
type Missing struct {
	Bone           Bone
	Source, Target bool // the side that lacks it
}

// Report explains the result of [Auto].
type Report struct {
	Source, Target Match
	Missing        []Missing
	names          [2][]string
}

// Auto pairs the bones that [Identify] finds in both skeletons. Spines and
// necks of different length pair end to end. Use it with no further checks
// only if the report's Err is nil.
func Auto(source, target Skeleton) (Mapping, Report, error) {
	if err := source.Validate(); err != nil {
		return nil, Report{}, fmt.Errorf("source: %w", err)
	}
	if err := target.Validate(); err != nil {
		return nil, Report{}, fmt.Errorf("target: %w", err)
	}
	r := Report{Source: Identify(source), Target: Identify(target), names: [2][]string{source.Names, target.Names}}
	var m Mapping
	for b := Root; b < boneCount; b++ {
		s, t := r.Source.joints[b], r.Target.joints[b]
		if n := min(len(s), len(t)); n == 1 {
			// The top spine carries the shoulders, so a lone one pairs with it.
			m = append(m, Pair{b, s[len(s)-1], t[len(t)-1]})
		} else if n > 1 {
			at := func(i, of int) int { return (2*i*(of-1) + n - 1) / (2 * (n - 1)) }
			for i := range n {
				m = append(m, Pair{b, s[at(i, len(s))], t[at(i, len(t))]})
			}
		}
		miss := Missing{b, r.Source.lacks(b), r.Target.lacks(b)}
		if b != Root && (miss.Source != miss.Target || miss.Source && b.core()) {
			r.Missing = append(r.Missing, miss)
		}
	}
	return m, r, nil
}

func (m *Match) lacks(b Bone) bool {
	return len(m.joints[b]) == 0 && !slices.ContainsFunc(m.Ambiguous, func(a Ambiguity) bool { return a.Bone == b })
}

// Err is nil if no bone is ambiguous and the hips and both legs are paired.
func (r Report) Err() error {
	var bad []string
	for side, m := range []Match{r.Source, r.Target} {
		where := [2]string{"source", "target"}[side]
		for _, a := range m.Ambiguous {
			var names []string
			for _, j := range a.Joints {
				names = append(names, Skeleton{Names: r.names[side]}.label(j))
			}
			bad = append(bad, fmt.Sprintf("%s joints %s all claim %s", where, strings.Join(names, ", "), a.Bone))
		}
		for _, x := range r.Missing {
			if x.Bone.required() && [2]bool{x.Source, x.Target}[side] {
				bad = append(bad, fmt.Sprintf("%s has no %s", where, x.Bone))
			}
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("automatic mapping: %s", strings.Join(bad, "; "))
	}
	return nil
}

func (m Mapping) validate(source, target Skeleton) error {
	if len(m) == 0 {
		return fmt.Errorf("empty mapping")
	}
	byTarget := make([]int, len(target.Joints)) // pair index + 1
	bySource := map[int]int{}
	byBone := [boneCount]int{}
	for i, p := range m {
		if p.Bone >= boneCount {
			return fmt.Errorf("pair %d has unknown bone %d", i, p.Bone)
		}
		if p.Source < 0 || p.Source >= len(source.Joints) {
			return fmt.Errorf("pair %d (%s) has source joint %d of %d", i, p.Bone, p.Source, len(source.Joints))
		}
		if p.Target < 0 || p.Target >= len(target.Joints) {
			return fmt.Errorf("pair %d (%s) has target joint %d of %d", i, p.Bone, p.Target, len(target.Joints))
		}
		if k := byTarget[p.Target]; k > 0 {
			return fmt.Errorf("target joint %s is both %s and %s", target.label(p.Target), m[k-1].Bone, p.Bone)
		}
		byTarget[p.Target] = i + 1
		if p.Bone != None {
			if k := bySource[p.Source]; k > 0 {
				return fmt.Errorf("source joint %s is both %s and %s", source.label(p.Source), m[k-1].Bone, p.Bone)
			}
			bySource[p.Source] = i + 1
		}
		if k := byBone[p.Bone]; k > 0 && !p.Bone.repeat() {
			return fmt.Errorf("%s is paired with target joints %s and %s", p.Bone, target.label(m[k-1].Target), target.label(p.Target))
		}
		byBone[p.Bone] = i + 1
	}
	order := func(a, b int) error {
		if a == 0 || b == 0 {
			return nil
		}
		p, q := m[a-1], m[b-1]
		if !source.above(p.Source, q.Source) {
			return fmt.Errorf("source %s joint %s is not below %s joint %s", q.Bone, source.label(q.Source), p.Bone, source.label(p.Source))
		}
		if !target.above(p.Target, q.Target) {
			return fmt.Errorf("target %s joint %s is not below %s joint %s", q.Bone, target.label(q.Target), p.Bone, target.label(p.Target))
		}
		return nil
	}
	if err := order(byBone[Root], byBone[Hips]); err != nil {
		return err
	}
	for b := LeftEye; b < boneCount; b++ {
		for n := b.next(); n != None; n = n.next() {
			if err := order(byBone[b], byBone[n]); err != nil {
				return err
			}
		}
	}
	for _, p := range m {
		for a := target.Joints[p.Target].Parent; a >= 0; a = target.Joints[a].Parent {
			if k := byTarget[a]; k > 0 {
				if q := m[k-1]; source.above(p.Source, q.Source) {
					return fmt.Errorf("target joint %s is below %s, but source joint %s is above %s",
						target.label(p.Target), target.label(q.Target), source.label(p.Source), source.label(q.Source))
				}
				break
			}
		}
	}
	return nil
}

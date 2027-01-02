package retarget

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Match is what [Identify] found in one skeleton.
type Match struct {
	Ambiguous []Ambiguity
	Inferred  []Bone // assigned from the hierarchy because the name says otherwise
	Unused    []int  // joints without a role: twist, helper, IK and prop joints
	joints    [boneCount][]int
}

// Ambiguity lists joints that claim the same bone. None of them is used.
type Ambiguity struct {
	Bone   Bone
	Joints []int
}

// Joints returns the joints that play b, hips to head. Only Spine and Neck
// can have more than one.
func (m *Match) Joints(b Bone) []int {
	if b >= boneCount {
		return nil
	}
	return m.joints[b]
}

var center = map[string]Bone{
	"root": Root, "hips": Hips, "hip": Hips, "pelvis": Hips, "neck": Neck, "head": Head, "jaw": Jaw,
	"spine": Spine, "chest": Spine, "upperchest": Spine, "torso": Spine, "abdomen": Spine, "waist": Spine,
}

var sided = map[string]Bone{
	"eye": LeftEye, "shoulder": LeftShoulder, "clavicle": LeftShoulder, "collar": LeftShoulder,
	"arm": LeftUpperArm, "uparm": LeftUpperArm, "upperarm": LeftUpperArm,
	"forearm": LeftLowerArm, "lowerarm": LeftLowerArm, "elbow": LeftLowerArm,
	"hand": LeftHand, "wrist": LeftHand,
	"hip": LeftUpperLeg, "upleg": LeftUpperLeg, "upperleg": LeftUpperLeg, "thigh": LeftUpperLeg,
	"leg": LeftLowerLeg, "lowerleg": LeftLowerLeg, "calf": LeftLowerLeg, "shin": LeftLowerLeg, "knee": LeftLowerLeg,
	"foot": LeftFoot, "ankle": LeftFoot, "toe": LeftToes, "toes": LeftToes, "ball": LeftToes,
}

var fingers = map[string]Bone{
	"thumb": LeftThumb1, "index": LeftIndex1, "middle": LeftMiddle1, "ring": LeftRing1, "little": LeftLittle1, "pinky": LeftLittle1,
}

// Tokens that say nothing about the bone, and tokens of joints that are not
// bones.
var (
	noise  = []string{"mixamorig", "def", "bip", "j", "jnt", "joint", "bone", "bind", "cc", "base", "c", "f"}
	helper = []string{"ik", "fk", "pole", "ctrl", "control", "org", "mch", "wgt", "sec", "adj", "twist", "roll", "end", "nub", "tip", "tweak", "target", "socket", "helper"}
)

// tokens splits a name at separators, case changes and digits, in lower case.
func tokens(name string) []string {
	if i := strings.LastIndexAny(name, ":|/"); i >= 0 {
		name = name[i+1:]
	}
	var out []string
	r := []rune(name)
	start := 0
	cut := func(i int) {
		if i > start {
			out = append(out, strings.ToLower(string(r[start:i])))
		}
		start = i
	}
	for i, c := range r {
		switch {
		case !unicode.IsLetter(c) && !unicode.IsDigit(c):
			cut(i)
			start = i + 1
		case i == start:
		case unicode.IsDigit(c) != unicode.IsDigit(r[i-1]),
			unicode.IsUpper(c) && (!unicode.IsUpper(r[i-1]) || i+1 < len(r) && unicode.IsLower(r[i+1])):
			cut(i)
		}
	}
	cut(len(r))
	return out
}

// parse returns the bone a name claims, always on the left for sided bones
// with side 'r' marking the other, and its number or -1.
func parse(name string) (b Bone, side byte, number int, ok bool) {
	number = -1
	stem, drop := "", false
	for _, t := range tokens(name) {
		if n, err := strconv.Atoi(t); err == nil {
			if drop { // Bip01, mixamorig1
				drop = false
				continue
			}
			if number >= 0 {
				return None, 0, -1, false
			}
			number = n
			continue
		}
		drop = false
		switch {
		case slices.Contains(helper, t):
			return None, 0, -1, false
		case slices.Contains(noise, t):
			drop = t == "bip" || t == "mixamorig"
		case t == "l" || t == "left" || t == "r" || t == "right":
			if side != 0 {
				return None, 0, -1, false
			}
			side = t[0]
		default:
			stem += t
		}
	}
	if side != 0 {
		b, ok = limbBone(stem, &number)
		return b, side, number, ok
	}
	if b, ok = center[stem]; ok {
		return b, 0, number, true
	}
	for _, s := range []string{"left", "right"} { // lefthand, handleft
		for _, rest := range []string{strings.TrimPrefix(stem, s), strings.TrimSuffix(stem, s)} {
			if rest != stem {
				if b, ok = limbBone(rest, &number); ok {
					return b, s[0], number, true
				}
			}
		}
	}
	return None, 0, -1, false
}

// limbBone clears number when it was part of a finger's name.
func limbBone(stem string, number *int) (Bone, bool) {
	if b, ok := sided[stem]; ok {
		return b, true
	}
	stem = strings.TrimPrefix(stem, "hand")
	if b, ok := fingers[stem]; ok {
		n := *number
		*number = -1
		return b + Bone(max(n, 1)-1), n >= 1 && n <= 3
	}
	for i, s := range []string{"proximal", "intermediate", "distal"} {
		if f, ok := strings.CutSuffix(stem, s); ok {
			b, ok := fingers[f]
			return b + Bone(i), ok
		}
	}
	return LeftThumb1, stem == "thumbmetacarpal"
}

// serials drops the node number that some exporters append to every name
// ("Hips_01", "Spine_02"), recognised by being everywhere and never repeated.
func serials(names []string) []string {
	out := slices.Clone(names)
	seen := map[string]bool{}
	named := 0
	for i, n := range names {
		if n != "" {
			named++
		}
		k := strings.LastIndexByte(n, '_')
		if k <= 0 || k+1 == len(n) || strings.Trim(n[k+1:], "0123456789") != "" {
			continue
		}
		if seen[n[k+1:]] {
			return names
		}
		seen[n[k+1:]] = true
		out[i] = n[:k]
	}
	if len(seen) < 8 || 10*len(seen) < 8*named {
		return names
	}
	return out
}

// Identify assigns humanoid bones from joint names: Mixamo, Unreal mannequin,
// Blender and Rigify, VRM and VRoid, and the plain names common in glTF files.
// When deform joints (DEF-) exist, only they count. It never chooses between
// two joints that claim the same bone. s must be valid.
func Identify(s Skeleton) Match {
	var m Match
	names := serials(s.Names)
	deform := func(n string) bool { t := tokens(n); return len(t) > 1 && t[0] == "def" }
	only := slices.ContainsFunc(names, deform)
	palm := [2]bool{} // the thumb counts from its metacarpal (VRM 1.0)
	for pass := range 2 {
		for i, n := range names {
			if only && !deform(n) {
				continue
			}
			b, side, number, ok := parse(n)
			if !ok || number >= 0 && !b.repeat() {
				continue
			}
			hand := 0
			if side == 'r' {
				hand = 1
			}
			t := strings.Join(tokens(n), "")
			if pass == 0 {
				palm[hand] = palm[hand] || strings.Contains(t, "thumbmetacarpal")
				continue
			}
			if palm[hand] && strings.Contains(t, "thumbproximal") {
				b++
			}
			b += Bone(hand) * sideBones
			m.joints[b] = append(m.joints[b], i)
		}
	}
	m.settle(s)
	used := make([]bool, len(names))
	for _, js := range m.joints {
		for _, j := range js {
			used[j] = true
		}
	}
	for i := range used {
		if !used[i] {
			m.Unused = append(m.Unused, i)
		}
	}
	return m
}

// settle drops contested bones and reads the hierarchy where conventions
// reuse a name.
func (m *Match) settle(s Skeleton) {
	for b := Root; b < boneCount; b++ {
		js := m.joints[b]
		clash := len(js) > 1 && !b.repeat()
		for i := 1; i < len(js); i++ {
			clash = clash || !s.above(js[i-1], js[i])
		}
		if clash {
			m.Ambiguous = append(m.Ambiguous, Ambiguity{b, js})
			m.joints[b] = nil
		}
	}
	contested := func(b Bone) bool {
		return slices.ContainsFunc(m.Ambiguous, func(a Ambiguity) bool { return a.Bone == b })
	}
	free := func(b Bone) bool { return len(m.joints[b]) == 0 && !contested(b) }
	// Shoulder, elbow, wrist: the shoulder is the upper arm.
	for _, side := range []Bone{0, sideBones} {
		a, b, c := LeftShoulder+side, LeftUpperArm+side, LeftLowerArm+side
		if free(b) && len(m.joints[a]) == 1 && len(m.joints[c]) == 1 && s.above(m.joints[a][0], m.joints[c][0]) {
			m.joints[a], m.joints[b] = nil, m.joints[a]
			m.Inferred = append(m.Inferred, b)
		}
	}
	// Rigify numbers one spine chain from the hips to the head.
	over := func(j int, l, r Bone) bool {
		return len(m.joints[l]) == 1 && len(m.joints[r]) == 1 && s.above(j, m.joints[l][0]) && s.above(j, m.joints[r][0])
	}
	if sp := m.joints[Spine]; free(Hips) && len(sp) > 1 && over(sp[0], LeftUpperLeg, RightUpperLeg) {
		m.joints[Hips], sp = sp[:1:1], sp[1:]
		m.Inferred = append(m.Inferred, Hips)
		top := len(sp)
		for top > 0 && !over(sp[top-1], LeftUpperArm, RightUpperArm) {
			top--
		}
		if rest := sp[top:]; top > 0 && len(rest) > 0 && free(Head) && free(Neck) {
			sp = sp[:top:top]
			m.joints[Head] = rest[len(rest)-1:]
			m.Inferred = append(m.Inferred, Head)
			if n := len(rest) - 1; n > 0 {
				m.joints[Neck] = rest[:n:n]
				m.Inferred = append(m.Inferred, Neck)
			}
		}
		m.joints[Spine] = sp
	}
	if r, h := m.joints[Root], m.joints[Hips]; len(r) > 0 && (len(h) == 0 || !s.above(r[0], h[0])) {
		m.joints[Root] = nil
	}
}

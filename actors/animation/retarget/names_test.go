package retarget_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/animation/retarget"
)

// tree reads a hierarchy from lines indented with tabs. A line with a choice
// such as {L|R} repeats for both sides, along with everything below it.
func tree(t *testing.T, text string) retarget.Skeleton {
	t.Helper()
	var s retarget.Skeleton
	var stack []int
	add := func(depth int, name string) {
		parent := -1
		if depth > 0 {
			parent = stack[depth-1]
		}
		stack = append(stack[:depth], len(s.Names))
		l := anim.Identity()
		l.Position = mgl32.Vec3{0, 1, 0}
		s.Names = append(s.Names, name)
		s.Joints = append(s.Joints, anim.Joint{Parent: parent, Bind: l, InverseBind: mgl32.Ident4()})
	}
	lines := strings.Split(strings.Trim(text, "\n"), "\n")
	depth := func(l string) int { return len(l) - len(strings.TrimLeft(l, "\t")) }
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if !strings.Contains(l, "{") {
			add(depth(l), strings.TrimSpace(l))
			continue
		}
		end := i + 1
		for end < len(lines) && depth(lines[end]) > depth(l) {
			end++
		}
		for side := range 2 {
			for _, x := range lines[i:end] {
				name := strings.TrimSpace(x)
				if a, rest, ok := strings.Cut(name, "{"); ok {
					choice, tail, _ := strings.Cut(rest, "}")
					name = a + strings.Split(choice, "|")[side] + tail
				}
				add(depth(x), name)
			}
		}
		i = end - 1
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	return s
}

const mixamo = `
Armature
	mixamorig:Hips
		mixamorig:Spine
			mixamorig:Spine1
				mixamorig:Spine2
					mixamorig:Neck
						mixamorig:Head
							mixamorig:HeadTop_End
					mixamorig:{Left|Right}Shoulder
						mixamorig:{Left|Right}Arm
							mixamorig:{Left|Right}ForeArm
								mixamorig:{Left|Right}Hand
									mixamorig:{Left|Right}HandThumb1
										mixamorig:{Left|Right}HandThumb2
											mixamorig:{Left|Right}HandThumb3
												mixamorig:{Left|Right}HandThumb4
									mixamorig:{Left|Right}HandPinky1
		mixamorig:{Left|Right}UpLeg
			mixamorig:{Left|Right}Leg
				mixamorig:{Left|Right}Foot
					mixamorig:{Left|Right}ToeBase
						mixamorig:{Left|Right}Toe_End
`

const unreal = `
root
	pelvis
		spine_01
			spine_02
				spine_03
					neck_01
						neck_02
							head
					clavicle_{l|r}
						upperarm_{l|r}
							upperarm_twist_01_{l|r}
							lowerarm_{l|r}
								lowerarm_twist_01_{l|r}
								hand_{l|r}
									index_metacarpal_{l|r}
										index_01_{l|r}
											index_02_{l|r}
												index_03_{l|r}
									thumb_01_{l|r}
									weapon_{l|r}
		thigh_{l|r}
			thigh_twist_01_{l|r}
			calf_{l|r}
				calf_twist_01_{l|r}
				foot_{l|r}
					ball_{l|r}
	ik_foot_root
		ik_foot_{l|r}
	ik_hand_root
		ik_hand_{l|r}
	center_of_mass
`

const rigify = `
rig
	root
		torso
			ORG-spine
				DEF-spine
					DEF-spine.001
						DEF-spine.002
							DEF-spine.003
								DEF-spine.004
									DEF-spine.005
										DEF-spine.006
								DEF-shoulder.{L|R}
									DEF-upper_arm.{L|R}
										DEF-upper_arm.{L|R}.001
											DEF-forearm.{L|R}
												DEF-forearm.{L|R}.001
													DEF-hand.{L|R}
														DEF-f_index.01.{L|R}
															DEF-f_index.02.{L|R}
														DEF-thumb.01.{L|R}
					DEF-thigh.{L|R}
						DEF-thigh.{L|R}.001
							DEF-shin.{L|R}
								DEF-shin.{L|R}.001
									DEF-foot.{L|R}
										DEF-toe.{L|R}
			MCH-hand.L
			upper_arm_fk.L
			hand_ik.L
			foot.L
			hips
`

const metarig = `
spine
	spine.001
		spine.002
			spine.003
				spine.004
					spine.005
						spine.006
							face
				shoulder.{L|R}
					upper_arm.{L|R}
						forearm.{L|R}
							hand.{L|R}
								palm.01.{L|R}
	thigh.{L|R}
		shin.{L|R}
			foot.{L|R}
				toe.{L|R}
				heel.02.{L|R}
`

const vrm = `
hips
	spine
		chest
			upperChest
				neck
					head
						jaw
						{left|right}Eye
				{left|right}Shoulder
					{left|right}UpperArm
						{left|right}LowerArm
							{left|right}Hand
								{left|right}ThumbMetacarpal
									{left|right}ThumbProximal
										{left|right}ThumbDistal
								{left|right}IndexProximal
									{left|right}IndexIntermediate
										{left|right}IndexDistal
								{left|right}LittleProximal
	{left|right}UpperLeg
		{left|right}LowerLeg
			{left|right}Foot
				{left|right}Toes
`

const vroid = `
Root
	J_Bip_C_Hips
		J_Bip_C_Spine
			J_Bip_C_Chest
				J_Bip_C_UpperChest
					J_Bip_C_Neck
						J_Bip_C_Head
							J_Adj_L_FaceEye
							J_Sec_Hair1_01
					J_Bip_{L|R}_Shoulder
						J_Bip_{L|R}_UpperArm
							J_Bip_{L|R}_LowerArm
								J_Bip_{L|R}_Hand
									J_Bip_{L|R}_Index1
									J_Bip_{L|R}_Thumb1
		J_Bip_{L|R}_UpperLeg
			J_Bip_{L|R}_LowerLeg
				J_Bip_{L|R}_Foot
					J_Bip_{L|R}_ToeBase
`

const plain = `
Root
	Hips
		Abdomen
			Torso
				Neck
					Head
				UpperArm{L|R}
					LowerArm{L|R}
						Wrist{L|R}
		UpperLeg{L|R}
			LowerLeg{L|R}
				Foot{L|R}
`

const jointed = `
pelvis
	spine
		neck
			head
		{left|right}_shoulder
			{left|right}_elbow
				{left|right}_wrist
	{left|right}_hip
		{left|right}_knee
			{left|right}_ankle
`

const biped = `
Bip01
	Bip01 Pelvis
		Bip01 Spine
			Bip01 Spine1
				Bip01 Neck
					Bip01 Head
					Bip01 {L|R} Clavicle
						Bip01 {L|R} UpperArm
							Bip01 {L|R} Forearm
								Bip01 {L|R} Hand
		Bip01 {L|R} Thigh
			Bip01 {L|R} Calf
				Bip01 {L|R} Foot
					Bip01 {L|R} Toe0
`

func TestNamingConventions(t *testing.T) {
	// Each row: bone, then the joints expected for it. Sided rows give the left
	// name and are checked on the right too.
	type want map[retarget.Bone]string
	cases := []struct {
		name, text string
		swap       [2]string // left and right marks
		want       want
		inferred   []retarget.Bone
		unused     []string
	}{
		{"mixamo", mixamo, [2]string{"Left", "Right"}, want{
			retarget.Hips: "mixamorig:Hips", retarget.Spine: "mixamorig:Spine mixamorig:Spine1 mixamorig:Spine2", retarget.Neck: "mixamorig:Neck", retarget.Head: "mixamorig:Head",
			retarget.LeftShoulder: "mixamorig:LeftShoulder", retarget.LeftUpperArm: "mixamorig:LeftArm", retarget.LeftLowerArm: "mixamorig:LeftForeArm", retarget.LeftHand: "mixamorig:LeftHand",
			retarget.LeftThumb1: "mixamorig:LeftHandThumb1", retarget.LeftThumb3: "mixamorig:LeftHandThumb3", retarget.LeftLittle1: "mixamorig:LeftHandPinky1",
			retarget.LeftUpperLeg: "mixamorig:LeftUpLeg", retarget.LeftLowerLeg: "mixamorig:LeftLeg", retarget.LeftFoot: "mixamorig:LeftFoot", retarget.LeftToes: "mixamorig:LeftToeBase",
		}, nil, []string{"Armature", "mixamorig:HeadTop_End", "mixamorig:LeftHandThumb4", "mixamorig:RightHandThumb4", "mixamorig:LeftToe_End", "mixamorig:RightToe_End"}},
		{"unreal", unreal, [2]string{"_l", "_r"}, want{
			retarget.Root: "root", retarget.Hips: "pelvis", retarget.Spine: "spine_01 spine_02 spine_03", retarget.Neck: "neck_01 neck_02", retarget.Head: "head",
			retarget.LeftShoulder: "clavicle_l", retarget.LeftUpperArm: "upperarm_l", retarget.LeftLowerArm: "lowerarm_l", retarget.LeftHand: "hand_l",
			retarget.LeftIndex1: "index_01_l", retarget.LeftIndex3: "index_03_l", retarget.LeftThumb1: "thumb_01_l",
			retarget.LeftUpperLeg: "thigh_l", retarget.LeftLowerLeg: "calf_l", retarget.LeftFoot: "foot_l", retarget.LeftToes: "ball_l",
		}, nil, []string{
			"upperarm_twist_01_l", "lowerarm_twist_01_l", "index_metacarpal_l", "weapon_l", "upperarm_twist_01_r", "lowerarm_twist_01_r", "index_metacarpal_r", "weapon_r",
			"thigh_twist_01_l", "calf_twist_01_l", "thigh_twist_01_r", "calf_twist_01_r", "ik_foot_root", "ik_foot_l", "ik_foot_r", "ik_hand_root", "ik_hand_l", "ik_hand_r", "center_of_mass"}},
		{"rigify", rigify, [2]string{".L", ".R"}, want{
			retarget.Hips: "DEF-spine", retarget.Spine: "DEF-spine.001 DEF-spine.002 DEF-spine.003", retarget.Neck: "DEF-spine.004 DEF-spine.005", retarget.Head: "DEF-spine.006",
			retarget.LeftShoulder: "DEF-shoulder.L", retarget.LeftUpperArm: "DEF-upper_arm.L", retarget.LeftLowerArm: "DEF-forearm.L", retarget.LeftHand: "DEF-hand.L",
			retarget.LeftIndex2: "DEF-f_index.02.L", retarget.LeftThumb1: "DEF-thumb.01.L",
			retarget.LeftUpperLeg: "DEF-thigh.L", retarget.LeftLowerLeg: "DEF-shin.L", retarget.LeftFoot: "DEF-foot.L", retarget.LeftToes: "DEF-toe.L",
		}, []retarget.Bone{retarget.Hips, retarget.Head, retarget.Neck}, nil},
		{"metarig", metarig, [2]string{".L", ".R"}, want{
			retarget.Hips: "spine", retarget.Spine: "spine.001 spine.002 spine.003", retarget.Neck: "spine.004 spine.005", retarget.Head: "spine.006",
			retarget.LeftUpperArm: "upper_arm.L", retarget.LeftLowerLeg: "shin.L", retarget.LeftToes: "toe.L",
		}, []retarget.Bone{retarget.Hips, retarget.Head, retarget.Neck}, []string{"face", "palm.01.L", "palm.01.R", "heel.02.L", "heel.02.R"}},
		{"vrm", vrm, [2]string{"left", "right"}, want{
			retarget.Hips: "hips", retarget.Spine: "spine chest upperChest", retarget.Neck: "neck", retarget.Head: "head", retarget.Jaw: "jaw", retarget.LeftEye: "leftEye",
			retarget.LeftShoulder: "leftShoulder", retarget.LeftUpperArm: "leftUpperArm", retarget.LeftLowerArm: "leftLowerArm", retarget.LeftHand: "leftHand",
			retarget.LeftThumb1: "leftThumbMetacarpal", retarget.LeftThumb2: "leftThumbProximal", retarget.LeftThumb3: "leftThumbDistal",
			retarget.LeftIndex1: "leftIndexProximal", retarget.LeftIndex2: "leftIndexIntermediate", retarget.LeftIndex3: "leftIndexDistal", retarget.LeftLittle1: "leftLittleProximal",
			retarget.LeftUpperLeg: "leftUpperLeg", retarget.LeftLowerLeg: "leftLowerLeg", retarget.LeftFoot: "leftFoot", retarget.LeftToes: "leftToes",
		}, nil, []string{}},
		{"vroid", vroid, [2]string{"_L_", "_R_"}, want{
			retarget.Root: "Root", retarget.Hips: "J_Bip_C_Hips", retarget.Spine: "J_Bip_C_Spine J_Bip_C_Chest J_Bip_C_UpperChest", retarget.Neck: "J_Bip_C_Neck", retarget.Head: "J_Bip_C_Head", retarget.LeftEye: "",
			retarget.LeftUpperArm: "J_Bip_L_UpperArm", retarget.LeftIndex1: "J_Bip_L_Index1", retarget.LeftThumb1: "J_Bip_L_Thumb1", retarget.LeftToes: "J_Bip_L_ToeBase",
		}, nil, []string{"J_Adj_L_FaceEye", "J_Sec_Hair1_01"}},
		{"plain", plain, [2]string{"L", "R"}, want{
			retarget.Root: "Root", retarget.Hips: "Hips", retarget.Spine: "Abdomen Torso", retarget.LeftShoulder: "",
			retarget.LeftUpperArm: "UpperArmL", retarget.LeftHand: "WristL", retarget.LeftUpperLeg: "UpperLegL", retarget.LeftFoot: "FootL",
		}, nil, []string{}},
		{"jointed", jointed, [2]string{"left_", "right_"}, want{
			retarget.Hips: "pelvis", retarget.LeftShoulder: "", retarget.LeftUpperArm: "left_shoulder", retarget.LeftLowerArm: "left_elbow", retarget.LeftHand: "left_wrist",
			retarget.LeftUpperLeg: "left_hip", retarget.LeftLowerLeg: "left_knee", retarget.LeftFoot: "left_ankle",
		}, []retarget.Bone{retarget.LeftUpperArm, retarget.RightUpperArm}, []string{}},
		{"biped", biped, [2]string{" L ", " R "}, want{
			retarget.Hips: "Bip01 Pelvis", retarget.Spine: "Bip01 Spine Bip01 Spine1", retarget.LeftShoulder: "Bip01 L Clavicle", retarget.LeftUpperLeg: "Bip01 L Thigh",
		}, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := tree(t, c.text)
			m := retarget.Identify(s)
			names := func(js []int) []string {
				var out []string
				for _, j := range js {
					out = append(out, s.Names[j])
				}
				return out
			}
			if len(m.Ambiguous) > 0 {
				t.Errorf("ambiguous: %v", m.Ambiguous)
			}
			for b, w := range c.want {
				if got := strings.Join(names(m.Joints(b)), " "); got != w {
					t.Errorf("%s is %q, want %q", b, got, w)
				}
				if b >= retarget.LeftEye {
					if i := strings.LastIndex(w, c.swap[0]); i >= 0 {
						w = w[:i] + c.swap[1] + w[i+len(c.swap[0]):]
					}
					b += retarget.RightEye - retarget.LeftEye
					if got := strings.Join(names(m.Joints(b)), " "); got != w {
						t.Errorf("%s is %q, want %q", b, got, w)
					}
				}
			}
			if !slices.Equal(m.Inferred, c.inferred) {
				t.Errorf("inferred %v, want %v", m.Inferred, c.inferred)
			}
			if c.unused != nil && !slices.Equal(names(m.Unused), append([]string(nil), c.unused...)) {
				t.Errorf("unused %q, want %q", names(m.Unused), c.unused)
			}
		})
	}
}

// Every pair of conventions maps onto the other completely.
func TestAutoAcrossConventions(t *testing.T) {
	all := map[string]string{"mixamo": mixamo, "unreal": unreal, "rigify": rigify, "metarig": metarig, "vrm": vrm, "vroid": vroid, "plain": plain, "jointed": jointed, "biped": biped}
	for a, x := range all {
		for b, y := range all {
			m, report, err := retarget.Auto(tree(t, x), tree(t, y))
			if err != nil {
				t.Fatal(err)
			}
			if err := report.Err(); err != nil {
				t.Errorf("%s to %s: %v", a, b, err)
			}
			seen := map[retarget.Bone]bool{}
			for _, p := range m {
				seen[p.Bone] = true
			}
			for _, w := range []retarget.Bone{retarget.Hips, retarget.Spine, retarget.Neck, retarget.Head, retarget.LeftHand, retarget.RightHand, retarget.LeftFoot, retarget.RightFoot} {
				if !seen[w] {
					t.Errorf("%s to %s: no %s", a, b, w)
				}
			}
		}
	}
}

func TestOddNames(t *testing.T) {
	// One sided joint each; hips and the rest are missing on purpose.
	for name, want := range map[string]retarget.Bone{
		"LThigh": retarget.LeftUpperLeg, "rThigh": retarget.RightUpperLeg, "lefthand": retarget.LeftHand, "handRight": retarget.RightHand, "HAND_R": retarget.RightHand,
		"Character1_LeftFoot": retarget.None, "rig|Foot.R": retarget.RightFoot, "mixamorig1_RightLeg": retarget.RightLowerLeg, "mixamorig9:LeftArm": retarget.LeftUpperArm, "mixamorigRightArm": retarget.RightUpperArm,
		"CC_Base_L_Calf": retarget.LeftLowerLeg, "jnt_l_knee": retarget.LeftLowerLeg, "Left_Right_Hand": retarget.None, "hand": retarget.None, "leftover": retarget.None, "Highlight": retarget.None,
		"hand_l_2": retarget.None, "index_00_l": retarget.None, "index_04_l": retarget.None, "index_01_02_l": retarget.None, "hip": retarget.Hips, "hip.l": retarget.LeftUpperLeg, "": retarget.None, "_._": retarget.None, "é_l": retarget.None,
		"RingFinger": retarget.None, "thumb.R": retarget.None, "99999999999999999999_l": retarget.None,
	} {
		l := anim.Identity()
		s := retarget.Skeleton{Names: []string{name}, Joints: []anim.Joint{{Parent: -1, Bind: l, InverseBind: mgl32.Ident4()}}}
		m := retarget.Identify(s)
		got := retarget.None
		for b := retarget.Root; b <= retarget.RightLittle3; b++ {
			if len(m.Joints(b)) > 0 {
				got = b
			}
		}
		if got != want {
			t.Errorf("%q is %s, want %s", name, got, want)
		}
	}
}

// Some exporters number every node.
func TestNumberedNodes(t *testing.T) {
	s := tree(t, mixamo)
	for i := range s.Names {
		s.Names[i] += fmt.Sprintf("_%02d", i)
	}
	m := retarget.Identify(s)
	if len(m.Joints(retarget.Spine)) != 3 || len(m.Joints(retarget.LeftThumb2)) != 1 || len(m.Joints(retarget.RightToes)) != 1 {
		t.Fatalf("%+v", m)
	}
}

func TestAutoReports(t *testing.T) {
	src := tree(t, mixamo)
	edit := func(text, old, new string) retarget.Skeleton {
		if !strings.Contains(text, old) {
			t.Fatalf("no %q", old)
		}
		return tree(t, strings.ReplaceAll(text, old, new))
	}
	missing := func(r retarget.Report, b retarget.Bone) (x retarget.Missing, ok bool) {
		i := slices.IndexFunc(r.Missing, func(m retarget.Missing) bool { return m.Bone == b })
		if i < 0 {
			return x, false
		}
		return r.Missing[i], true
	}
	paired := func(m retarget.Mapping, b retarget.Bone) bool {
		return slices.ContainsFunc(m, func(p retarget.Pair) bool { return p.Bone == b })
	}

	// Two joints claim the left hand.
	two := tree(t, unreal)
	two.Names[slices.Index(two.Names, "weapon_l")] = "wrist_l"
	m, r, err := retarget.Auto(src, two)
	if err != nil {
		t.Fatal(err)
	}
	if paired(m, retarget.LeftHand) || !paired(m, retarget.RightHand) {
		t.Error("guessed between two left hands")
	}
	if a := r.Target.Ambiguous; len(a) != 1 || a[0].Bone != retarget.LeftHand || len(a[0].Joints) != 2 {
		t.Errorf("ambiguous: %+v", a)
	}
	if _, ok := missing(r, retarget.LeftHand); ok {
		t.Error("an ambiguous bone is not missing")
	}
	wantErr(t, r.Err(), "target", `"hand_l"`, `"wrist_l"`, "LeftHand")

	// Two characters in one file contest everything.
	m, r, err = retarget.Auto(tree(t, mixamo+strings.TrimPrefix(mixamo, "\n")), src)
	if err != nil || len(m) != 0 || r.Err() == nil {
		t.Errorf("%v %v %v", m, r.Err(), err)
	}

	// A spine that is not one chain.
	m, r, _ = retarget.Auto(src, edit(plain, "\t\tAbdomen\n\t\t\tTorso", "\t\tAbdomen\n\t\tTail\n\t\t\tTorso"))
	if paired(m, retarget.Spine) || len(r.Target.Ambiguous) != 1 || r.Target.Ambiguous[0].Bone != retarget.Spine {
		t.Errorf("forked spine: %+v", r.Target.Ambiguous)
	}

	// A lost foot blocks; a lost finger is only reported.
	_, r, _ = retarget.Auto(src, edit(vrm, "{left|right}Foot", "{left|right}Boot"))
	if x, ok := missing(r, retarget.LeftFoot); !ok || x.Source || !x.Target {
		t.Errorf("foot: %+v", r.Missing)
	}
	wantErr(t, r.Err(), "target has no LeftFoot", "target has no RightFoot")
	_, r, _ = retarget.Auto(src, tree(t, plain))
	if x, ok := missing(r, retarget.RightThumb2); !ok || !x.Target || r.Err() != nil {
		t.Errorf("%+v %v", r.Missing, r.Err())
	}
	if _, ok := missing(r, retarget.LeftRing1); ok {
		t.Error("reported a finger that neither has")
	}
	if _, ok := missing(r, retarget.Root); ok {
		t.Error("reported a root, which is optional")
	}

	// Bad skeletons are named by side.
	_, _, err = retarget.Auto(retarget.Skeleton{}, src)
	wantErr(t, err, "source")
	_, _, err = retarget.Auto(src, retarget.Skeleton{})
	wantErr(t, err, "target")
}

func TestUnevenSpinesPairEndToEnd(t *testing.T) {
	spine := func(n int) string {
		text := "hips\n"
		for i := range n {
			text += strings.Repeat("\t", i+1) + fmt.Sprintf("spine_%02d\n", i+1)
		}
		return text
	}
	for _, c := range []struct {
		a, b int
		want string
	}{{3, 3, "1-1 2-2 3-3"}, {5, 3, "1-1 3-2 5-3"}, {2, 4, "1-1 2-4"}, {1, 3, "1-3"}, {4, 1, "4-1"}, {3, 4, "1-1 2-3 3-4"}} {
		m, _, err := retarget.Auto(tree(t, spine(c.a)), tree(t, spine(c.b)))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range m {
			if p.Bone == retarget.Spine {
				got = append(got, fmt.Sprintf("%d-%d", p.Source, p.Target))
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%d to %d: %s, want %s", c.a, c.b, s, c.want)
		}
	}
}

func TestFindAndBoneNames(t *testing.T) {
	s := retarget.Skeleton{Names: []string{"a", "b", "a"}}
	if i, err := s.Find("b"); i != 1 || err != nil {
		t.Error(i, err)
	}
	_, err := s.Find("a")
	wantErr(t, err, "0 and 2", `"a"`)
	_, err = s.Find("c")
	wantErr(t, err, `"c"`)
	for b, w := range map[retarget.Bone]string{retarget.None: "None", retarget.Jaw: "Jaw", retarget.LeftEye: "LeftEye", retarget.LeftLittle3: "LeftLittle3", retarget.RightEye: "RightEye", retarget.RightThumb1: "RightThumb1", retarget.RightLittle3: "RightLittle3", 200: "Bone(200)"} {
		if b.String() != w {
			t.Errorf("%d is %s, want %s", uint8(b), b, w)
		}
	}
	if m := (retarget.Match{}); m.Joints(200) != nil {
		t.Error("unknown bone has joints")
	}
}

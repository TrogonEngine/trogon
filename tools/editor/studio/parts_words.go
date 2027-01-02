package studio

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// The inspector takes its words from the component schemas. Those are
// written for programmers, so the most used ones have plainer words here.
// Components of games need no entry.
var partNames = map[string]string{
	"gfx.mesh_instance": "Mesh", "gfx.light": "Light", "gfx.morph_weights": "Morphs", "gfx.lens": "Camera lens",
	"physics.body": "Rigid body", "physics.character": "Character body", "physics.compound": "Collider parts",
	"world.transform": "Transform", "map2d.body": "2D body", "map2d.movement": "2D movement", "map2d.platform": "2D platform",
	"map2d.polygon": "2D polygon", "map2d.projection": "2D projection", "gameplay.graph": "Gameplay",
	"gameplay.script": "Entity script (.tmod)",
}

var partTips = map[string]string{
	"gfx.mesh_instance":    "Draws a model at this object's place.",
	"gfx.light":            "Lights the scene from this object: a lamp, a spot or a glowing panel.",
	"gfx.sun":              "Light from very far away, in the direction this object points. A scene has one sun.",
	"gfx.camera":           "A view of the scene from this object. A game shows the first camera it finds, so this one can replace the game's own.",
	"gfx.lens":             "Camera effects such as focus, exposure and motion blur.",
	"gfx.fog":              "Fills the scene with fog. A scene has one fog.",
	"gfx.decal":            "Projects a material onto the surfaces in a box, such as dirt or a sign.",
	"gfx.impostor":         "Draws a flat picture instead of the mesh when it is far away, which is faster.",
	"gfx.morph_weights":    "How far each shape of the mesh is blended in.",
	"physics.collider":     "The shape that other things bump into.",
	"physics.body":         "Lets the object fall, roll and be pushed. It needs a collider.",
	"physics.character":    "A capsule that walks, climbs steps and slides along walls.",
	"physics.joint":        "Ties the object to another one, like a hinge or a rope.",
	"physics.ragdoll":      "Lets a character fall like a doll.",
	"world.transform":      "Where the object is, how it is turned and how large it is.",
	"characters.character": "Shows a character and plays its face and motion.",
}

var fieldLabels = map[string]string{
	"gfx.light/intensity": "Strength", "gfx.light/inner": "Inner angle", "gfx.light/outer": "Outer angle",
	"gfx.light/two_sided": "Both sides", "gfx.light/volumetric": "Glow in fog",
	"gfx.camera/fov_y": "View angle", "gfx.camera/clear": "Background", "gfx.sun/ambient": "Ambient light",
	"gfx.lens/min_ev": "Min exposure", "gfx.lens/max_ev": "Max exposure", "gfx.lens/f_stop": "Aperture", "gfx.lens/max_motion_pixels": "Blur limit",
	"physics.collider/half_extents": "Half size", "physics.collider/center": "Centre", "physics.body/restitution": "Bounce",
}

var fieldTips = map[string]string{
	"gfx.mesh_instance/mesh":        "The model to draw.",
	"gfx.mesh_instance/material":    "How the surface looks. None uses the material of the model.",
	"gfx.mesh_instance/color":       "Tints the material. White leaves it as it is.",
	"gfx.light/type":                "A point shines all around, a spot in a cone, a rectangle or disc from a glowing area.",
	"gfx.light/color":               "The colour of the light.",
	"gfx.light/intensity":           "How bright the light is. It gets weaker with distance.",
	"gfx.light/range":               "How far the light reaches.",
	"gfx.light/inner":               "Spot lights: full brightness inside this angle, measured from the middle.",
	"gfx.light/outer":               "Spot lights: no light outside this angle, measured from the middle.",
	"gfx.light/shadows":             "Whether things cast shadows in this light. Shadows cost time to draw.",
	"gfx.light/width":               "The width of a rectangle light, or across a disc.",
	"gfx.light/height":              "The height of a rectangle light.",
	"gfx.light/pattern":             "Spot lights: a mask of 4 by 4 squares, as a number.",
	"gfx.lens/min_ev":               "The darkest exposure that auto exposure may choose.",
	"gfx.lens/max_ev":               "The brightest exposure that auto exposure may choose.",
	"gfx.lens/speed_up":             "How fast the picture gets used to brighter light.",
	"gfx.lens/speed_down":           "How fast the picture gets used to darker light.",
	"gfx.lens/grain":                "Film grain over the picture.",
	"gfx.lens/motion_blur":          "Blurs what moves fast.",
	"gfx.lens/contrast":             "More or less difference between dark and bright.",
	"gfx.lens/vibrance":             "Makes pale colours stronger, or weaker below zero.",
	"physics.collider/shape":        "The form of the collider.",
	"physics.collider/half_extents": "A box from its middle to each side.",
	"physics.collider/radius":       "The radius of a sphere or a capsule.",
	"physics.collider/motion":       "Static never moves. Kinematic is moved by code and pushes others.",
	"physics.body/mass":             "How heavy the object is.",
	"physics.body/linear_damping":   "Slows down movement, like air.",
	"physics.body/angular_damping":  "Slows down turning, like air.",
	"physics.body/restitution":      "How much it bounces: 0 not at all, 1 back to where it fell from.",
	"world.transform/position":      "Where the object is. For a child, from its parent.",
	"world.transform/rotation":      "How the object is turned around each axis.",
	"world.transform/scale":         "How large it is along each axis. 1 is its own size.",
}

func partName(component string) string {
	if s := partNames[component]; s != "" {
		return s
	}
	return humanize(component[strings.LastIndexByte(component, '.')+1:])
}

func partTip(s *core.ComponentSchema) string {
	text := partTips[s.Name]
	if text == "" {
		text = plainDoc(s.Doc, "", "")
	}
	return partName(s.Name) + "\n" + text
}

// partIcon picks an icon by the name's words.
func partIcon(component string) string {
	switch {
	case component == "gfx.light", component == "gfx.sun":
		return "light"
	case strings.HasPrefix(component, "gfx.camera"), component == "gfx.lens":
		return "camera"
	case component == "gfx.mesh_instance":
		return "cube"
	case strings.HasPrefix(component, "physics."):
		return "selection"
	case strings.HasPrefix(component, "characters."):
		return "person"
	}
	return "settings"
}

// partOwner says which part of the engine or game a component is from.
func partOwner(component string) string {
	owner, _, _ := strings.Cut(component, ".")
	switch owner {
	case "gfx":
		return "Picture"
	case "map2d":
		return "2D"
	}
	return humanize(owner)
}

func fieldLabel(component string, f *core.FieldSchema) string {
	if s := fieldLabels[component+"/"+f.Name]; s != "" {
		return s
	}
	if f.Name == "color" {
		return "Colour"
	}
	return humanize(f.Name)
}

func choiceLabel(s string) string {
	if s == "rect" {
		return "Rectangle"
	}
	return humanize(s)
}

// fieldTip says what a field does, in which unit, and its limits.
func fieldTip(component string, f *core.FieldSchema) string {
	label := fieldLabel(component, f)
	text := fieldTips[component+"/"+f.Name]
	if text == "" {
		text = plainDoc(f.Doc, f.Name, label)
	}
	var facts []string
	if u := unitWord(f); u != "" {
		facts = append(facts, "In "+u+".")
	}
	if f.Kind != core.KindQuat && !f.Colour && f.Enum == "" && f.Flags == "" {
		k := unitScale(f)
		lo, hi := shortNumber(f.Min*k), shortNumber(f.Max*k)
		switch {
		case f.HasMin && f.HasMax:
			facts = append(facts, fmt.Sprintf("From %s to %s.", lo, hi))
		case f.HasMin:
			facts = append(facts, fmt.Sprintf("At least %s.", lo))
		case f.HasMax:
			facts = append(facts, fmt.Sprintf("At most %s.", hi))
		}
	}
	text = strings.TrimSpace(text + " " + strings.Join(facts, " "))
	if text == "" {
		text = map[core.ValueKind]string{core.KindBool: "Click to switch it on or off.", core.KindText: "Click to type."}[f.Kind]
		if text == "" {
			text = "Click to change it."
		}
	}
	return label + "\n" + text
}

// plainDoc makes a sentence for people out of a schema's doc: it drops the
// brackets of code links, calls the field by its label, and ends where the
// last whole sentence does, since a schema keeps only the first line.
func plainDoc(doc, field, label string) string {
	doc = strings.NewReplacer("[", "", "]", "").Replace(strings.TrimSpace(doc))
	if first, rest, ok := strings.Cut(doc, " "); ok && field != "" && strings.EqualFold(first, strings.ReplaceAll(field, "_", "")) {
		doc = label + " " + rest
	}
	if doc == "" || strings.HasSuffix(doc, ".") {
		return doc
	}
	if i := max(strings.LastIndex(doc, ". "), strings.LastIndex(doc, "; ")); i > 0 {
		return doc[:i] + "."
	}
	return doc + "…"
}

// Angles are stored in radians and shown in degrees.
func unitScale(f *core.FieldSchema) float64 {
	if f.Unit == "rad" {
		return 180 / math.Pi
	}
	return 1
}

func unitSign(f *core.FieldSchema) string {
	if f.Unit == "rad" || f.Kind == core.KindQuat {
		return "°"
	}
	return f.Unit
}

func unitWord(f *core.FieldSchema) string {
	switch u := unitSign(f); u {
	case "°":
		return "degrees"
	case "m":
		return "metres"
	case "s":
		return "seconds"
	case "kg":
		return "kilograms"
	case "m/s":
		return "metres a second"
	case "Hz":
		return "times a second"
	default:
		return u
	}
}

// shortNumber writes a value for people. The stored value stays exact.
func shortNumber(v float64) string {
	r := math.Round(v*1000) / 1000
	if r == 0 && v != 0 || math.Abs(v) >= 1e9 {
		return strconv.FormatFloat(v, 'g', 3, 64)
	}
	if r == 0 {
		r = 0 // not -0
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

// slideRange is the reach of a field's slider, in the stored unit. Typing
// can go beyond a range that is only a usual one. curve bends the slider so
// that small values, where a change shows most, get more of it.
type slideRange struct{ lo, hi, curve float64 }

var usualRanges = map[string]slideRange{
	"gfx.light/intensity": {0, 100, 2}, "gfx.light/range": {0, 100, 2}, "gfx.light/width": {0, 10, 1}, "gfx.light/height": {0, 10, 1},
	"gfx.light/volumetric": {0, 16, 2}, "gfx.sun/ambient": {0, 2, 1}, "gfx.sun/shadow_distance": {0, 200, 1},
	"gfx.fog/density": {0, 1, 3}, "gfx.fog/falloff": {0, 1, 2}, "gfx.camera/fov_y": {.17, 2.1, 1},
}

func sliderFor(component string, f *core.FieldSchema) (slideRange, bool) {
	if s, ok := usualRanges[component+"/"+f.Name]; ok {
		return s, true
	}
	switch f.Kind {
	case core.KindFloat32, core.KindFloat64:
	case core.KindUint, core.KindInt:
		if f.Enum != "" || f.Flags != "" || f.Max-f.Min > 1000 {
			return slideRange{}, false
		}
	default:
		return slideRange{}, false
	}
	if !f.HasMin && f.Kind != core.KindUint || !f.HasMax || f.Max <= f.Min {
		return slideRange{}, false
	}
	return slideRange{f.Min, f.Max, 1}, true
}

// at is the value at a share of the slider, and share the way back.
func (s slideRange) at(share float64) float64 {
	return s.lo + (s.hi-s.lo)*math.Pow(max(0, min(1, share)), s.curve)
}

func (s slideRange) share(v float64) float64 {
	return math.Pow(max(0, min(1, (v-s.lo)/(s.hi-s.lo))), 1/s.curve)
}

// round leaves two or three digits, as many as the slider can aim at.
func (s slideRange) round(v, scale float64) float64 {
	v *= scale
	step := math.Pow(10, math.Floor(math.Log10(max(1e-6, math.Abs(v))))-1)
	if scale != 1 {
		step = .5
	} else if v >= 1 && step > 1 {
		step = 1
	}
	// An arrow key moves by a 50th of the slider and must not round back.
	if reach := (s.hi - s.lo) * scale / 50; step > reach {
		step = math.Pow(10, math.Floor(math.Log10(reach)))
	}
	return max(s.lo, min(s.hi, math.Round(v/step)*step/scale))
}

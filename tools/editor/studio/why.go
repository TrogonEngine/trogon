package studio

import (
	"image"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// A control that is off says why, and what turns it on: in its tip, in the
// status bar after a press, and to a screen reader. A button may bring its own
// reason in button.unavailable. For the others the reason comes from here, so
// that one place holds the words.

// explain gives a disabled control its reason.
func (e *studio) explain(b button) button {
	if !b.disabled {
		return b
	}
	why := ""
	if b.unavailable != nil {
		why = b.unavailable.Error()
	} else {
		why = e.whyDisabled(b)
	}
	if why == "" {
		return b
	}
	if !strings.HasSuffix(why, ".") {
		why += "."
	}
	b.unavailable = errorText(why)
	b.tip = b.name + "\n" + sentence(b.unavailable)
	return b
}

// sayWhy answers a press on a control that is off. The tip shows at once,
// because some screens have no status bar.
func (e *studio) sayWhy(b button) bool {
	if b.unavailable == nil {
		return false
	}
	e.fail(b.unavailable)
	t := &e.tips
	t.at, t.shown, t.muted, t.quiet = tipArea{r: b.bounds, text: b.tip, side: inMenu(b)}, true, true, b.bounds
	e.painted = image.Point{}
	return true
}

func inMenu(b button) bool { return strings.HasPrefix(b.field, "menu/") }

// sayWhyRow does it for the row of the open menu that the keyboard is on.
func (e *studio) sayWhyRow(label string) {
	for _, b := range e.buttons {
		if inMenu(b) && b.disabled && b.name == label {
			e.sayWhy(b)
			return
		}
	}
}

// menuTip is the tip of the row under the pointer, if that row is off.
func (e *studio) menuTip() tipArea {
	for _, b := range e.buttons {
		if inMenu(b) && b.unavailable != nil && e.mouse.In(b.bounds) {
			return tipArea{r: b.bounds, text: b.tip, side: true}
		}
	}
	return tipArea{}
}

func because(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// firstOf is the first of the texts that says something.
func firstOf(texts ...string) string {
	for _, s := range texts {
		if s != "" {
			return s
		}
	}
	return ""
}

// whyFields are the reasons that do not depend on the scene.
var whyFields = map[string]string{
	"sheet/foot/Build":      "Choose a Go program before building.",
	"project/apply":         "The settings file cannot be read. Repair it, then open this page again",
	"project/presets":       "The settings file cannot be read. Repair it, then open this page again",
	"project/preset/stage":  "This preset has the values you use now",
	"assets/import-start":   "Choose a file first",
	"assets/progress":       "Wait until the import is done",
	"output/check":          "There are no errors to dismiss",
	"output/trash":          "The log is empty",
	"output/copy":           "There are no lines to copy",
	"movement/reset":        "These are the defaults already",
	"polygon/insert":        "This shape has all the corners it can have",
	"polygon/remove":        "A shape needs three corners",
	"route/insert":          "This route has all the steps it can have",
	"route/remove":          "A route needs one step",
	"route/compare":         "Pin a route first, then change it and compare",
	"platform/one_way":      "Turn off Dynamic body first",
	"rig/attach":            "Choose another joint first",
	"rig/skin":              "This slot needs only the skin already",
	"rig/remove":            "Take the part out of this slot first",
	"rig/reset":             "This joint has its first values",
	"rig/reparent":          "Choose another parent first",
	"reimport/confirm":      "Fix the problem above first",
	"camera/part":           "This slot is empty. Give it a part first",
	"pose/move":             "Go to a key first. Keys cannot pass each other or leave the line",
	"gpu/inspect":           "Wait until the picture is ready",
	"gpu/again":             "Wait until the picture is ready",
	"inspect/again":         "Wait until the picture is ready",
	"gameplay/reload":       "Go is building. Wait a moment",
	"gameplay/pulse":        "Only a graph that starts with Interact has this",
	"gameplay/revert":       "This graph is the same as in the prefab",
	"gameplay/step":         "Pause first",
	"gameplay/add":          "This graph has all the steps it can have",
	"gameplay/delete":       "A graph needs one step",
	"surface/discard":       "There are no changes",
	"surface/connect":       "Add a node first",
	"surface/disconnect":    "Nothing is connected here",
	"surface/inherit":       "This value comes from the master already",
	"surface/instance":      "Add an instance with New first",
	"surface/new":           "This material has all the instances it can have",
	"surface/add":           "This node needs another one first. A graph holds up to 128",
	"machine/play":          "Fix the graph first",
	"machine/step":          "Fix the graph first",
	"machine/capture":       "Fix the graph first",
	"machine/apply":         "Fix the graph first",
	"machine/entry":         "The graph starts here already",
	"machine/clear":         "There is no checkpoint yet",
	"machine/drop-edge":     "There is no transition to remove",
	"machine/new-condition": "Add an input first",
	"machine/drop-input":    "Nothing to remove, or a transition uses this input",
	"axes/views":            "Stop Play first",
}

func (e *studio) whyDisabled(b button) string {
	if b.field == "sheet/foot/Create" && e.sheet != nil && e.sheet.setup != nil {
		return projectNameProblem(strings.TrimSpace(e.sheet.text))
	}
	if s := whyFields[b.field]; s != "" {
		return s
	}
	kind, rest, _ := strings.Cut(b.field, "/")
	switch kind {
	case "sheet":
		return "" // its rows show their reason
	case "menu":
		return e.whyMenu(strings.TrimPrefix(rest, "item/"))
	case "assets":
		return "Wait until the files are ready"
	case "transform":
		return "Drag to move is off. Turn it on in the settings, under Editing"
	case "tabs", "tab":
		return firstOf(because(e.canSwitchScene()), "Stop Play first")
	case "worker":
		return "The plugin is busy, or the value cannot be used"
	case "pose":
		return "This key is after the end of the line"
	case "part":
		return firstOf(because(e.partsBlocked()), "This graph cannot be opened here")
	case "body":
		return e.whyBody()
	case "character", "camera":
		return e.whyCharacter(b.name)
	}
	switch {
	case b.name == "Save":
		return "Everything is saved"
	case strings.HasPrefix(b.name, "Previous"), b.name == "‹", b.name == "Earlier":
		return "This is the first one"
	case strings.HasPrefix(b.name, "Next"), b.name == "›", b.name == "Later":
		return "This is the last one"
	case strings.HasPrefix(b.name, "Decrease"):
		return "This is the lowest value"
	case strings.HasPrefix(b.name, "Increase"):
		return "This is the highest value"
	case strings.HasPrefix(b.name, "Remove"):
		return "There is nothing to remove"
	}
	if e.char.on {
		if s := e.whyCharacter(b.name); s != "" {
			return s
		}
	}
	if b.key != 0 {
		list := e.commandList()
		for i := range list {
			if c := &list[i]; e.applies(c) && c.key == (chord{key: b.key, ctrl: b.ctrl}) {
				return because(e.whyOff(c))
			}
		}
	}
	return ""
}

func (e *studio) whyBody() string {
	n := e.current()
	switch {
	case n.oneWay:
		return "Turn off One-way platform first"
	case n.parent != (uuid.UUID{}):
		return "Move this tile to the top level of the hierarchy first"
	}
	if obj, ok := e.store().Lookup(n.id); ok {
		if c, _ := e.store().Get(obj, physics.ColliderComponentID).(*physics.Collider); c != nil && c.Motion == physics.MotionKinematic {
			return "Something else moves this tile"
		}
	}
	return ""
}

func (e *studio) whyCharacter(name string) string {
	c := &e.char
	switch {
	case c.pose != nil && name == "Add key":
		return "There is a key here already"
	case c.pose != nil && name == "Delete":
		return "Go to a key first. The last key of a clip stays"
	case c.clips != nil && len(c.clips.items) == 0:
		return "Add a glTF or GLB file to the animations folder first"
	case c.clips != nil:
		return "Press Esc to close the motion clips first"
	case strings.HasPrefix(name, "Face "):
		return "Store a face here first with Ctrl+" + strings.TrimPrefix(name, "Face ")
	case name == "Portrait":
		return "The preview has no head to look at yet"
	case c.on:
		return "The character has a problem. Fix it first"
	}
	return ""
}

// whyMenu is the reason of a row of the open menu.
func (e *studio) whyMenu(label string) string {
	list := e.commandList()
	for i := range list {
		// Some rows share a label with a command of another view.
		if c := &list[i]; c.label == label && e.applies(c) {
			if err := e.whyOff(c); err != nil {
				return err.Error()
			}
		}
	}
	if e.design.on {
		switch label {
		case "Paste":
			return "Copy a widget first"
		case "Rename":
			return "Select one widget first"
		case "Duplicate", "Delete":
			return "The screen needs this one"
		case "Lock", "Unlock", "Hide", "Show":
			return "This is the whole screen: select a widget in it"
		case "Make a reusable part":
			return because(e.design.desk.CanPart())
		case "Put in a row", "Put in a column":
			return "An effect stays with its widget"
		case "Bring forward", "Move later":
			return "It is the last one here already"
		case "Send back", "Move earlier":
			return "It is the first one here already"
		}
	}
	if ui := e.assetPanel; ui != nil && e.menu != nil && e.isAssetMenu(e.menu) {
		if ui.busy() {
			return "Wait until the files are ready"
		}
		return "The project has no files of this kind"
	}
	edit, part := because(e.canEditObjects()), because(e.partsBlocked())
	switch label {
	case "Rename":
		return firstOf(because(e.editObjects(true)), "Select one object to rename it")
	case "Replace with", "Colour mark":
		return firstOf(edit, because(e.deletable()))
	case "Duplicate in a row or grid":
		return firstOf(edit, "This works in the 3D view")
	case "Paste only the position", "Paste only the rotation", "Paste only the scale":
		return firstOf(edit, "Copy an object first")
	case "Name this selection":
		if e.none() {
			return "Select an object first"
		}
		return "There is no room for more names. Delete one first"
	case "Player":
		return "The scene has a player already"
	case "Delete":
		return firstOf(because(e.editObjects(true)), because(e.deletable()))
	case "Group":
		return firstOf(edit, because(e.lockedAmong(e.selection())))
	case "Move to the top level":
		return because(e.canHang(e.topmost(e.selection()), (uuid.UUID{})))
	case "Lock", "Unlock":
		return "This object belongs to a prefab"
	case "Put on surface below", "Align and space":
		return firstOf(edit, "These objects cannot be moved")
	case "Paste here":
		return "Copy an object first"
	case "Save this view":
		return "There is no room for more views. Delete one first"
	case "Sun":
		return "The scene has a sun already"
	case "Terrain":
		for _, n := range e.nodes {
			if n.land != nil {
				return "The scene has a terrain already"
			}
		}
		return "This Studio was built without terrain"
	case "Point light", "Spot light", "Camera":
		return "This Studio was built without it"
	case "Reset all":
		return firstOf(part, "This component has no defaults to go back to")
	case "Remove":
		return firstOf(part, "Every object needs its transform")
	case "Copy", "Duplicate", "Cut":
		return firstOf(edit, part, "A gameplay graph cannot be copied")
	}
	switch {
	case strings.HasPrefix(label, "Paste"):
		return firstOf(part, because(e.canPastePart()))
	case strings.HasPrefix(label, "Space evenly"):
		return "Select three objects or more"
	}
	return ""
}

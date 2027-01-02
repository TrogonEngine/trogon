package studio

import (
	"cmp"
	"errors"
	"image"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/graphics/render/pipeline/meshshader"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
)

// One table names every command of Studio. The command search, the list of
// shortcuts, the key labels and the keyboard all read it, so that they cannot
// tell different stories. A test compares it with the keys that execute,
// designKey and characterKey really take.
type command struct {
	id, label, group string
	key              chord // as Studio ships it
	where            views4
	graph            int8 // 1 only in scenes with a graph, -1 only in others
	// run does it. Without one, Studio presses key: execute knows the rest.
	run func(*studio)
	off func(*studio) error  // why it cannot run now
	fn  func(*Settings) *int // the function key that does the same
}

// views4 is a set of the four views.
type views4 uint8

const (
	in3D views4 = 1 << iota
	in2D
	inDesign
	inCharacter
	inScene    = in3D | in2D
	everywhere = inScene | inDesign | inCharacter
)

var viewNames = [...]string{"the 3D view", "the 2D view", "UI Design", "the Character view"}

func (v views4) String() string {
	var names []string
	for i, name := range viewNames {
		if v&(1<<i) != 0 {
			names = append(names, name)
		}
	}
	return strings.Join(names, " or ")
}

// commandTable is filled in init: its functions lead back to it.
var commandTable []command

func init() { commandTable = newCommandTable() }

func newCommandTable() []command {
	k := func(key platform.Key) chord { return chord{key: key} }
	ctrl := func(key platform.Key) chord { return chord{key: key, ctrl: true} }
	shift := func(key platform.Key) chord { return chord{key: key, shift: true} }
	both := func(key platform.Key) chord { return chord{key: key, ctrl: true, shift: true} }
	picked := func(e *studio) error {
		if e.none() {
			return errors.New("select an object first")
		}
		return nil
	}
	stopped := func(e *studio) error {
		if e.play != nil {
			return errors.New("stop Play first")
		}
		return nil
	}
	objects := func(e *studio) error { return e.canEditObjects() }
	edits := func(e *studio) error {
		if e.program != nil {
			return errors.New("this scene comes from code")
		}
		return stopped(e)
	}
	captures := func(e *studio) error {
		if !e.canCaptureFrame() {
			return errors.New("needs the 3D view, drawn by the GPU, outside Play")
		}
		return nil
	}
	poses := func(e *studio) error {
		if !e.editable3D() {
			return errors.New("select an object you can move first")
		}
		return nil
	}
	out := []command{
		{id: "scene.new", label: "New scene", group: "File", key: both(platform.KeyN), where: everywhere, run: (*studio).askNewScene, off: (*studio).canSwitchScene},
		{id: "scene.open", label: "Open scene", group: "File", key: ctrl(platform.KeyO), where: everywhere, run: (*studio).openFiles, off: (*studio).canSwitchScene},
		{id: "scene.close", label: "Close scene", group: "File", key: ctrl(platform.KeyW), where: inScene, run: func(e *studio) { e.closeScene(e.scene.Path) }, off: (*studio).canCloseScene},
		{id: "scene.close.others", label: "Close all other scenes", group: "File", where: inScene, run: func(e *studio) { e.closeOthers(e.scene) }, off: (*studio).hasOtherScene},
		{id: "scene.next", label: "Next scene", group: "File", key: ctrl(platform.KeyTab), where: inScene, off: (*studio).hasOtherScene},
		{id: "scene.previous", label: "Previous scene", group: "File", key: both(platform.KeyTab), where: inScene, run: (*studio).previousScene, off: (*studio).hasOtherScene},
		{id: "design.next", label: "Next screen", group: "File", key: ctrl(platform.KeyTab), where: inDesign},
		{id: "design.previous", label: "Previous screen", group: "File", key: both(platform.KeyTab), where: inDesign},
		{id: "file.save", label: "Save all", group: "File", key: ctrl(platform.KeyS), where: everywhere, off: edits, fn: func(s *Settings) *int { return &s.SaveKey }},
		{id: "project.open", label: "Open another project", group: "File", where: everywhere, run: (*studio).openProjects, off: (*studio).canOpenProject},
		{id: "project.sdk", label: "Project engine", group: "File", where: everywhere, off: edits, run: (*studio).sdkSettings},
		{id: "clip.review", label: "Review animation loop and motion recipes", group: "Character", where: inCharacter, run: (*studio).reviewClip},
		{id: "screen.pin", label: "Pin UI scenario", group: "UI Design", where: inDesign, run: (*studio).scenario},
		{id: "screen.replay", label: "Replay UI scenario", group: "UI Design", where: inDesign, run: (*studio).replayScenario},
		{id: "tools.speech", label: "Synthesize speech", group: "Tools", where: inScene, run: (*studio).speech, off: stopped},
		{id: "tools.motion", label: "Motion graphics", group: "Tools", where: inScene, run: (*studio).motionCanvas, off: edits},
		{id: "tools.terrain", label: "Sculpt mesh terrain", group: "Tools", where: in3D, run: (*studio).sculptTerrain, off: edits},
		{id: "tools.mask", label: "Paint material mask", group: "Tools", where: in3D, run: (*studio).paintModel, off: objects},
		{id: "tools.tmod", label: "Transform tools (.tmod)", group: "Tools", where: in3D, run: (*studio).transformTools, off: objects},
		{id: "script.entity", label: "Entity script (.tmod)", group: "Tools", where: inScene, run: (*studio).entityScripts, off: (*studio).canEntityScript},
		{id: "project.crash", label: "Desktop crash reports", group: "File", where: everywhere, run: (*studio).reportSettings, off: edits},
		{id: "project.settings", label: "Project settings", group: "File", key: ctrl(platform.KeyPeriod), where: everywhere, off: edits},
		{id: "studio.settings", label: "Studio settings", group: "File", key: ctrl(platform.KeyComma), where: everywhere, off: func(e *studio) error {
			if e.apply == nil {
				return errors.New("this Studio cannot store settings")
			}
			return stopped(e)
		}, fn: func(s *Settings) *int { return &s.SettingsKey }},

		{id: "help.commands", label: "Find a command", group: "Help", key: both(platform.KeyP), where: everywhere, run: (*studio).openCommands},
		{id: "help.shortcuts", label: "All shortcuts", group: "Help", key: k(keyAsk), where: everywhere, run: (*studio).openShortcuts},

		{id: "help.presets", label: "Shortcuts like Blender or Unity", group: "Help", where: everywhere, run: (*studio).openKeyPresets},
		{id: "help.docs", label: "Open the manual", group: "Help", where: everywhere, run: func(e *studio) { e.openManual(manualStart) }},
		{id: "help.tour", label: "Show the tour", group: "Help", where: everywhere, run: (*studio).startTour, off: (*studio).canTour},

		{id: "edit.undo", label: "Undo", group: "Edit", key: ctrl(platform.KeyZ), where: everywhere, off: edits, fn: func(s *Settings) *int { return &s.UndoKey }},
		{id: "edit.redo", label: "Redo", group: "Edit", key: ctrl(platform.KeyY), where: everywhere, off: edits, fn: func(s *Settings) *int { return &s.RedoKey }},
		{id: "edit.history", label: "Undo history", group: "Edit", key: both(platform.KeyH), where: everywhere, run: (*studio).openHistory, off: (*studio).canShowHistory},
		{id: "files.history", label: "File history", group: "File", where: everywhere, run: (*studio).showFileHistory, off: (*studio).canShowFiles},
		{id: "edit.copy", label: "Copy", group: "Edit", key: ctrl(platform.KeyC), where: inScene | inDesign},
		{id: "edit.cut", label: "Cut", group: "Edit", key: ctrl(platform.KeyX), where: inScene | inDesign},
		{id: "edit.paste", label: "Paste", group: "Edit", key: ctrl(platform.KeyV), where: inScene | inDesign},
		{id: "edit.duplicate", label: "Duplicate", group: "Edit", key: ctrl(platform.KeyD), where: inScene | inDesign},
		{id: "edit.delete", label: "Delete", group: "Edit", key: k(platform.KeyDelete), where: everywhere},
		{id: "edit.all", label: "Select all", group: "Edit", key: ctrl(platform.KeyA), where: inScene, run: (*studio).selectAll, off: stopped},
		{id: "edit.next", label: "Select the next object", group: "Edit", key: k(platform.KeyTab), where: inScene, off: func(e *studio) error {
			if len(e.nodes) == 0 {
				return errors.New("the scene is empty")
			}
			return nil
		}},
		{id: "edit.find", label: "Find in the hierarchy", group: "Edit", key: ctrl(keyFind), where: inScene},
		{id: "edit.rename", label: "Rename", group: "Edit", key: k(platform.KeyF1 + 1), where: inScene, run: (*studio).beginRename, off: objects},
		{id: "edit.group", label: "Group", group: "Edit", key: ctrl(platform.KeyG), where: in3D, off: objects},
		{id: "edit.ungroup", label: "Ungroup", group: "Edit", key: both(platform.KeyG), where: inScene, off: objects},
		{id: "edit.prefab", label: "Make a prefab", group: "Edit", where: inScene, run: (*studio).askPrefab, off: (*studio).canMakePrefab},
		{id: "edit.drop", label: "Put on the surface below", group: "Edit", key: k(keyDrop), where: in3D, off: objects},
		{id: "edit.fields", label: "Edit values in the inspector", group: "Edit", key: ctrl(platform.KeyI), where: inScene, off: func(e *studio) error {
			if !e.canOpenFields() {
				return errors.New("select an object you can edit first")
			}
			return nil
		}},

		{id: "add.open", label: "Add an object", group: "Add", key: shift(platform.KeyA), where: inScene, run: (*studio).addByKey, off: edits},
		{id: "add.player3d", label: "Add a player to walk with", group: "Add", where: in3D, run: func(e *studio) {
			id, err := e.addPlayer3D(nil)
			e.edited(id, err, e.status)
		}, off: edits},
		{id: "add.marker", label: "Add an empty", group: "Add", key: ctrl(platform.KeyN), where: in3D, off: edits},
		{id: "add.tile", label: "Add a tile", group: "Add", key: ctrl(platform.KeyN), where: in2D, off: edits},
		{id: "add.goal", label: "Add a goal", group: "Add", key: ctrl(platform.KeyG), where: in2D, off: edits},
		{id: "add.tilemap", label: "Add a tile map", group: "Add", key: ctrl(platform.KeyM), where: in2D, off: edits},
		{id: "add.player", label: "Add a player", group: "Add", key: ctrl(platform.KeyP), where: in2D, off: edits},

		{id: "object.solid", label: "Make it solid", group: "Objects", where: in3D, run: (*studio).makeSolid, off: objects},
		{id: "object.fall", label: "Make it fall", group: "Objects", where: in3D, run: (*studio).makeFall, off: objects},
		{id: "object.replace", label: "Replace the selection with", group: "Edit", where: in3D, run: func(e *studio) { e.replaceMenu(e.menuCorner()) }, off: objects},
		{id: "object.array", label: "Duplicate in a row or grid", group: "Edit", where: in3D, run: func(e *studio) { e.arrayMenu(e.menuCorner()) }, off: objects},
		{id: "object.repeat", label: "Repeat the last action", group: "Edit", key: shift(platform.KeyR), where: inScene, run: (*studio).repeatLast, off: (*studio).canRepeat},
		{id: "object.position", label: "Paste only the position", group: "Objects", where: inScene, run: func(e *studio) { e.pastePose("position") }, off: objects},
		{id: "object.rotation", label: "Paste only the rotation", group: "Objects", where: inScene, run: func(e *studio) { e.pastePose("rotation") }, off: objects},
		{id: "object.size", label: "Paste only the scale", group: "Objects", where: inScene, run: func(e *studio) { e.pastePose("scale") }, off: objects},
		{id: "select.same", label: "Select all with the same", group: "Edit", where: inScene, run: func(e *studio) { e.sameMenu(e.menuCorner()) }, off: picked},
		{id: "select.sets", label: "Named selections", group: "Edit", where: inScene, run: func(e *studio) { e.setsMenu(e.menuCorner()) }, off: stopped},
		{id: "object.colour", label: "Colour mark", group: "Edit", where: inScene, run: func(e *studio) { e.colourMenu(e.menuCorner()) }, off: objects},
		{id: "tree.fold", label: "Fold or unfold the whole hierarchy", group: "View", where: inScene, run: (*studio).foldAll},

		{id: "move.left", label: "Move left", group: "Move", key: k(platform.KeyLeft), where: inScene, off: picked},
		{id: "move.right", label: "Move right", group: "Move", key: k(platform.KeyRight), where: inScene, off: picked},
		{id: "move.back", label: "Move back", group: "Move", key: k(platform.KeyUp), where: in3D, off: picked},
		{id: "move.front", label: "Move forward", group: "Move", key: k(platform.KeyDown), where: in3D, off: picked},
		{id: "move.up", label: "Move up", group: "Move", key: k(platform.KeyPageUp), where: in3D, off: picked},
		{id: "move.down", label: "Move down", group: "Move", key: k(platform.KeyPageDown), where: in3D, off: picked},
		{id: "move.up2d", label: "Move up in 2D", group: "Move", key: k(platform.KeyUp), where: in2D, off: picked},
		{id: "move.down2d", label: "Move down in 2D", group: "Move", key: k(platform.KeyDown), where: in2D, off: picked},
		{id: "fields.previous", label: "Previous inspector rows", group: "Move", key: k(platform.KeyPageUp), where: in2D},
		{id: "fields.next", label: "Next inspector rows", group: "Move", key: k(platform.KeyPageDown), where: in2D},

		{id: "tool.move", label: "Move handles", group: "Tools", key: k(platform.KeyG), where: in3D, off: poses},
		{id: "tool.turn", label: "Turn handles", group: "Tools", key: k(platform.KeyR), where: in3D, graph: -1, off: poses},
		{id: "tool.turn.graph", label: "Turn handles, in graph scenes", group: "Tools", key: k(platform.KeyT), where: in3D, graph: 1, off: poses},
		{id: "tool.scale", label: "Scale handles", group: "Tools", key: k(platform.KeyS), where: in3D, off: poses},
		{id: "tool.pivot", label: "World or local axes", group: "Tools", key: k(platform.KeyL), where: in3D, off: poses},

		{id: "tool.x", label: "Change along X by a number", group: "Tools", key: k(platform.KeyX), where: in3D, run: func(e *studio) { e.typeAxis(0) }, off: poses},
		{id: "tool.y", label: "Change along Y by a number", group: "Tools", key: k(platform.KeyY), where: in3D, run: func(e *studio) { e.typeAxis(1) }, off: poses},
		{id: "tool.z", label: "Change along Z by a number", group: "Tools", key: k(platform.KeyZ), where: in3D, run: func(e *studio) { e.typeAxis(2) }, off: poses},
		{id: "tool.ruler", label: "Ruler", group: "Tools", key: k(platform.KeyM), where: in3D, run: (*studio).toggleRuler, off: (*studio).canMeasure},

		{id: "view.flat", label: "2D or 3D view", group: "View", key: k(keyFlat), where: inScene},
		{id: "view.screen", label: "UI Design", group: "View", key: k(keyCanvas), where: inScene | inDesign},
		{id: "view.character", label: "Character view", group: "View", key: k(keyCharacter), where: inScene | inCharacter},
		{id: "view.frame", label: "Frame the selection", group: "View", key: k(platform.KeyF), where: inScene, off: picked},
		{id: "view.all", label: "Frame everything", group: "View", key: k(keyFrameAll), where: inScene},
		{id: "view.all.alt", label: "Frame everything, second key", group: "View", key: shift(platform.KeyF), where: inScene},
		{id: "view.ortho", label: "Perspective on or off", group: "View", key: k(keyOrtho), where: in3D},
		{id: "view.turnleft", label: "Turn the view left", group: "View", key: k(platform.KeyQ), where: inScene},
		{id: "view.turnright", label: "Turn the view right", group: "View", key: k(platform.KeyE), where: inScene},
		{id: "view.out", label: "Zoom out", group: "View", key: k(platform.KeyMinus), where: inScene},
		{id: "view.in", label: "Zoom in", group: "View", key: k(platform.KeyEqual), where: inScene},
		{id: "view.saved", label: "Saved views", group: "View", where: inScene, run: func(e *studio) { e.savedViews(e.viewCorner()) }, off: func(e *studio) error {
			if !e.canMenu() || !e.remembers() {
				return errors.New("stop Play first")
			}
			return nil
		}},
		{id: "view.alone", label: "Show only the selection, or everything", group: "View", key: shift(platform.KeyH), where: inScene, run: (*studio).isolate, off: func(e *studio) error {
			if len(e.alone) > 0 {
				return nil
			}
			return cmp.Or(stopped(e), picked(e))
		}},
		{id: "view.bare", label: "Hide or show the panels", group: "View", key: shift(platform.KeySpace), where: inScene, run: (*studio).toggleBare},
		{id: "view.four", label: "One or four views", group: "View", where: in3D, run: (*studio).toggleQuarters, off: func(e *studio) error {
			if e.graph != nil || e.layout != nil {
				return errors.New("not in scenes with a graph or a room layout")
			}
			return nil
		}},
		{id: "view.shade.lit", label: "Show the scene as in the game", group: "View", where: in3D, run: func(e *studio) { e.setShading(shadeLit) }},
		{id: "view.shade.plain", label: "Show plain colours", group: "View", where: in3D, run: func(e *studio) { e.setShading(shadePlain) }},
		{id: "view.shade.lines", label: "Show the lines of the meshes", group: "View", where: in3D, run: func(e *studio) { e.setShading(shadeLines) }},
		{id: "view.bake-lightmap", label: "Bake selected mesh lightmap", group: "View", where: in3D, run: (*studio).bakeLightmap, off: picked},
		{id: "view.picture", label: "Save a picture of the view", group: "View", where: in3D, run: (*studio).savePicture, off: captures},
		{id: "view.camera", label: "Camera", group: "View", where: in3D, run: (*studio).openCamera, off: captures},
		{id: "view.effects", label: "Effects", group: "View", where: in3D, run: (*studio).openEffects, off: captures},
		{id: "view.passes", label: "GPU passes", group: "View", where: in3D, run: (*studio).captureFrame, off: captures},
		{id: "view.navigation", label: "Navigation mesh", group: "View", where: in3D, off: edits, run: (*studio).openNavigation},
		{id: "view.colliders", label: "Show or hide colliders", group: "View", where: in3D, run: (*studio).toggleColliders},
		{id: "view.profiler", label: "Performance profiler", group: "View", where: inScene, run: (*studio).openProfiler},
		{id: "view.stats", label: "Show or hide frame time", group: "View", where: in3D, run: (*studio).toggleStats},
		{id: "view.problems", label: "Problems", group: "View", key: both(platform.KeyM), where: everywhere, run: func(e *studio) { e.openOutput(problemsTab) }},
		{id: "view.log", label: "Log", group: "View", key: both(platform.KeyJ), where: inScene, run: func(e *studio) { e.openOutput(logTab) }},

		{id: "view.assets", label: "Assets panel", group: "View", key: both(platform.KeyA), where: inScene | inDesign, run: (*studio).toggleAssets, off: stopped},

		{id: "play.toggle", label: "Play or stop", group: "Play", where: everywhere, run: func(e *studio) { e.execute(keyPlay, false) }, fn: func(s *Settings) *int { return &s.PlayKey }},
		{id: "play.pause", label: "Pause or go on", group: "Play", key: k(platform.KeySpace), where: inScene, run: (*studio).togglePause, off: (*studio).canPause},
		{id: "play.step", label: "Step one frame", group: "Play", key: k(platform.KeyPeriod), where: inScene, run: (*studio).stepPlay, off: (*studio).canStep},
		{id: "play.view", label: "Play from this view", group: "Play", where: inScene, run: (*studio).playHere, off: (*studio).canPlayHere},
		{id: "play.over", label: "Play over the scene", group: "Play", where: everywhere, run: (*studio).playOver, off: (*studio).canPlayOver},
		{id: "design.theme", label: "Colours and text styles", group: "File", where: inDesign, run: (*studio).openTheme},
		{id: "play.keep", label: "Keep changes from Play", group: "Play", where: inScene, run: (*studio).changesSheet, off: (*studio).canKeepChanges},

		{id: "layout.next", label: "Make the next room layout", group: "Rooms and graphs", key: ctrl(keyRegenerate), where: inScene, off: edits},
		{id: "layout.lock", label: "Lock or unlock the room", group: "Rooms and graphs", key: ctrl(keyLockRoom), where: inScene, off: picked},
		{id: "graph.bake", label: "Bake the graph into the scene", group: "Rooms and graphs", key: ctrl(platform.KeyB), where: inScene, graph: 1, off: edits},
		{id: "graph.run", label: "Run the graph again", group: "Rooms and graphs", key: k(platform.KeyR), where: inScene, graph: 1, off: stopped},
		{id: "graph.previous", label: "Previous graph node", group: "Rooms and graphs", key: k(platform.KeyLeftBracket), where: inScene, graph: 1},
		{id: "graph.next", label: "Next graph node", group: "Rooms and graphs", key: k(platform.KeyRightBracket), where: inScene, graph: 1},

		{id: "design.language", label: "Next language", group: "UI Design", key: ctrl(platform.KeyL), where: inDesign},

		{id: "character.line", label: "New line", group: "Character", key: ctrl(platform.KeyN), where: inCharacter},
		{id: "character.edit", label: "Edit the line", group: "Character", key: k(platform.KeyEnter), where: inCharacter},
		{id: "character.nextline", label: "Next line", group: "Character", key: k(platform.KeyL), where: inCharacter},
		{id: "character.slot", label: "Next slot", group: "Character", key: k(platform.KeyTab), where: inCharacter},
		{id: "character.slotup", label: "Previous slot", group: "Character", key: k(platform.KeyUp), where: inCharacter},
		{id: "character.partback", label: "Previous part", group: "Character", key: k(platform.KeyLeftBracket), where: inCharacter},
		{id: "character.part", label: "Next part", group: "Character", key: k(platform.KeyRightBracket), where: inCharacter},
		{id: "character.morph", label: "Next morph", group: "Character", key: k(platform.KeyM), where: inCharacter},
		{id: "character.less", label: "Lower the morph, or zoom out", group: "Character", key: k(platform.KeyMinus), where: inCharacter},
		{id: "character.more", label: "Raise the morph, or zoom in", group: "Character", key: k(platform.KeyEqual), where: inCharacter},
		{id: "character.light", label: "Light or morphs", group: "Character", key: k(platform.KeyH), where: inCharacter},
		{id: "character.camera", label: "Preview camera", group: "Character", key: k(platform.KeyO), where: inCharacter},
		{id: "character.graph", label: "Animation graph", group: "Character", key: k(platform.KeyG), where: inCharacter},
		{id: "character.reimport", label: "Review reimport", group: "Character", key: k(platform.KeyJ), where: inCharacter},
		{id: "character.rig", label: "Edit rig", group: "Character", key: k(platform.KeyR), where: inCharacter},
		{id: "character.body", label: "Body keys", group: "Character", key: k(platform.KeyK), where: inCharacter},
		{id: "character.face", label: "Face keys", group: "Character", key: k(platform.KeyF), where: inCharacter},
		{id: "character.clips", label: "Motion clips", group: "Character", key: k(platform.KeyI), where: inCharacter},
	}
	if meshshader.NativeBuild {
		out = append(out,
			command{id: "view.mesh-preview", label: "Export selected mesh preview (Vulkan)", group: "View", where: in3D, run: (*studio).exportMeshPreview, off: picked},
			command{id: "view.scene-preview", label: "Export rigid scene preview (Vulkan)", group: "View", where: in3D, run: (*studio).exportScenePreview},
		)
	}
	out = append(out, flowCommands()...)
	for i := range platform.Key(3) {
		n := string(rune('1' + i))
		out = append(out, command{id: "character.face" + n, label: "Apply face " + n, group: "Character", key: k(platform.Key1 + i), where: inCharacter},
			command{id: "character.store" + n, label: "Store face " + n, group: "Character", key: ctrl(platform.Key1 + i), where: inCharacter})
	}
	return out
}

// fixedKeys are the gestures and keys that belong to one place and cannot
// change. The list of shortcuts shows them too.
var fixedKeys = []struct {
	group string
	rows  [][2]string
}{
	{"Mouse", [][2]string{
		{"Click", "Select"}, {"Ctrl+click", "Add to the selection"}, {"Drag", "Move, or select with a box"}, {"Shift+drag", "Drag a copy"}, {"Alt+drag", "Drag without the grid"},
		{"Right-drag", "Turn the 3D view"}, {"Middle-drag", "Slide the view"}, {"Wheel", "Zoom"}, {"Right-click", "Open the menu"},
		{"Right button + W A S D Q E", "Fly"},
	}},
	{"Keyboard only", [][2]string{
		{"Ctrl+Enter", "Walk through the controls"}, {"Ctrl+Shift+Enter", "Walk through the objects"}, {"Esc", "Cancel, close or leave"}, {"Enter", "Run what is chosen"},
	}},
}

// filesState is what this part of Studio keeps between frames.
type filesState struct {
	sheet      *sheet
	keymapText string
	keymap     map[string]chord
	openOther  func(string) // hands a project to the program that runs Studio
	next       string       // the project to open once this window closed
	start      bool         // no project yet: only the start page shows
	keepTabs   bool         // open the scenes that were open last time
}

// commandList is the table with the commands of the plugins.
func (e *studio) commandList() []command {
	list := commandTable
	if e.commands == nil {
		return list
	}
	for _, c := range e.commands.List() {
		list = append(slices.Clip(list), command{id: "extension/" + c.ID, label: c.Label, group: "Extensions", where: inScene, run: func(e *studio) { e.extend(c) }, off: func(e *studio) error {
			if e.play != nil {
				return errors.New("stop Play first")
			}
			return nil
		}})
	}
	return list
}

func findCommand(list []command, id string) *command {
	if i := slices.IndexFunc(list, func(c command) bool { return c.id == id }); i >= 0 {
		return &list[i]
	}
	return nil
}

// here is the view in front, as a set of one.
func (e *studio) here() views4 { return 1 << e.viewIndex() }

func (e *studio) graphSign() int8 {
	if e.graph != nil {
		return 1
	}
	return -1
}

func (e *studio) applies(c *command) bool {
	return c.where&e.here() != 0 && (c.graph == 0 || c.graph == e.graphSign()) && !e.buildOnly(c)
}

// buildOnly reports whether c changes the character while the stage shows
// it. The stage has keys of its own.
func (e *studio) buildOnly(c *command) bool { return c.group == "Character" && e.stageOn() }

// whyOff says why c cannot run now, or nil.
func (e *studio) whyOff(c *command) error {
	switch {
	case e.conflict != nil:
		return errors.New("answer the question in the status bar first")
	case e.game.host != nil && !strings.HasPrefix(c.id, "play."):
		return errors.New("stop Play first")
	case c.where&e.here() == 0:
		return errors.New("only in " + c.where.String())
	case e.buildOnly(c):
		return errors.New("press E to build the character first")
	case c.graph > 0 && e.graph == nil:
		return errors.New("this scene has no graph")
	case c.graph < 0 && e.graph != nil:
		return errors.New("not in scenes with a graph")
	case c.off != nil:
		return c.off(e)
	}
	return nil
}

// runCommand does c as if its key were pressed.
func (e *studio) runCommand(c *command) {
	switch {
	case c.run == nil:
		if repeats(c) {
			key := c.key
			e.repeatable(c.label, func() { e.pressDefault(key) })
		}
		e.pressDefault(c.key)
		return
	case c.off != nil:
		if err := c.off(e); err != nil {
			e.fail(err)
			e.redraw()
			return
		}
	}
	if repeats(c) {
		e.repeatable(c.label, func() { c.run(e) })
	}
	c.run(e)
	e.painted = image.Point{}
}

func (e *studio) runByID(id string) {
	if c := findCommand(e.commandList(), id); c != nil {
		e.runCommand(c)
	}
}

// pressDefault presses a key of the table, whatever the user holds down.
func (e *studio) pressDefault(c chord) {
	if d := &e.design; d.on {
		held := d.mods
		d.mods = 0
		if c.ctrl {
			d.mods |= event.ModCtrl
		}
		if c.shift {
			d.mods |= event.ModShift
		}
		if !e.designKey(c.key, c.ctrl) {
			d.press(event.KeyPress, c.key)
			d.press(event.KeyRelease, c.key)
		}
		d.mods = held
		return
	}
	held := e.access.shift
	e.access.shift = c.shift
	e.execute(c.key, c.ctrl)
	e.access.shift = held
}

// changedKeys are the shortcuts the user changed, by command.
func (e *studio) changedKeys() map[string]chord {
	s := e.options().Shortcuts
	if s != e.keymapText {
		m, err := parseShortcuts(s)
		if err != nil {
			m = nil
		}
		e.keymapText, e.keymap = s, m
	}
	return e.keymap
}

// keyOf is the key of c now.
func (e *studio) keyOf(c *command) chord {
	if key, changed := e.changedKeys()[c.id]; changed {
		return key
	}
	return c.key
}

// keyLabel is what a list shows for c. A function key from the settings
// stands beside the shortcut, or alone for Play.
func (e *studio) keyLabel(c *command) string {
	label := e.keyOf(c).String()
	if c.fn == nil {
		return label
	}
	s := e.options()
	if n := *c.fn(&s); n > 0 {
		if label != "" {
			label += "  "
		}
		label += functionKey(n)
	}
	return label
}

// keyText turns the key label of a button or a hint, which is the shipped
// one, into the key the user gave that command. Labels inside a panel with
// keys of its own stay as they are.
func (e *studio) keyText(label string) string {
	changed := e.changedKeys()
	if len(changed) == 0 || label == "" || e.closing != nil || e.accessScope() != "" && e.menu == nil {
		return label
	}
	list := e.commandList()
	one := func(label string) string {
		for i := range list {
			c := &list[i]
			if key, ok := changed[c.id]; ok && e.applies(c) && c.key.String() == label {
				return key.String()
			}
		}
		return label
	}
	if !strings.Contains(label, " ") {
		return one(label)
	}
	parts := strings.Split(label, " ")
	for i, part := range parts {
		if part != "" {
			parts[i] = one(part)
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// keysFree reports whether a key press belongs to the commands: nothing is
// open over the view, no text has the focus and no gesture runs.
func (e *studio) keysFree(ctrl bool) bool {
	if e.accessScope() != "" || e.closing != nil || e.quitApproved || e.conflict != nil || e.recording != nil || e.game.host != nil ||
		e.previewDoc != nil || e.surfaceEditor != nil || e.frameReport.open || e.tree.typing || e.parts.search.typing || e.out.typing || e.numbers.edit != nil || e.assetTyping() || e.componentGesture() != nil || e.drag != nil || e.look != nil ||
		e.panelOpen {
		return false
	}
	if (e.access.focus != "" || e.access.browsing) && !ctrl {
		return false
	}
	if d := &e.design; d.on {
		return d.live == nil && !d.button && !d.shown().App.Window().TextInputFocused()
	}
	c := &e.char
	return !c.on || c.rig == nil && c.pose == nil && c.clips == nil && e.play == nil
}

// pressed is key with the modifiers that are held.
func (e *studio) pressed(key platform.Key, ctrl bool) chord {
	if e.design.on {
		return chord{key: key, ctrl: e.design.mods.IsCtrl(), shift: e.design.mods.IsShift(), alt: e.design.mods&event.ModAlt != 0}
	}
	return chord{key: key, ctrl: ctrl, shift: e.access.shift, alt: e.alt}
}

// pressKey gives a key press to the command that has it now. It returns
// false when nothing about the key was changed: then the press goes on to
// execute as it always did.
func (e *studio) pressKey(key platform.Key, ctrl bool) bool {
	e.act()
	c := e.pressed(key, ctrl)
	if !e.keysFree(c.ctrl) {
		return false
	}
	if e.flat && !e.design.on && !e.char.on && c == (chord{key: key}) && e.tileKey(key) {
		e.redraw()
		return true
	}
	list := e.commandList()
	for i := range list {
		if cmd := &list[i]; e.applies(cmd) && e.keyOf(cmd) == c {
			if cmd.run == nil && cmd.key == c {
				if repeats(cmd) {
					e.repeatable(cmd.label, func() { e.execute(key, ctrl) })
				}
				return false
			}
			e.runCommand(cmd)
			return true
		}
	}
	// A key that was taken away does nothing, not even with Shift or Alt
	// held: execute does not look at those for most keys.
	plain := func(c chord) chord { return chord{key: c.key, ctrl: c.ctrl} }
	moved := false
	for i := range list {
		cmd := &list[i]
		if !e.applies(cmd) || cmd.key.key != key {
			continue
		}
		_, changed := e.changedKeys()[cmd.id]
		if changed && cmd.key == c {
			return true
		}
		if changed && plain(cmd.key) == plain(c) {
			moved = true
		} else if !changed && plain(cmd.key) == plain(c) && !cmd.key.shift && cmd.run == nil {
			return false // another command answers to it without the modifier
		}
	}
	return moved
}

// typedKey takes a character that is a shortcut by itself.
func (e *studio) typedKey(r rune) bool { return r == '?' && e.pressAsk() }

func (e *studio) pressAsk() bool {
	if !e.keysFree(false) {
		return false
	}
	list := e.commandList()
	for i := range list {
		if cmd := &list[i]; e.applies(cmd) && e.keyOf(cmd) == (chord{key: keyAsk}) {
			e.runCommand(cmd)
			return true
		}
	}
	return false
}

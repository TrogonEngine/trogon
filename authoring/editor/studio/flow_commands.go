package studio

import "github.com/trogonengine/trogon/foundation/core/contracts/platform"

// flowCommands are the commands on the way from a new project to a finished
// game. None of them has a key of its own unless the row says so.
func flowCommands() []command {
	return append(playViewCommands(), []command{
		{id: "scene.saveas", label: "Save scene as", group: "File", key: chord{key: platform.KeyS, ctrl: true, shift: true}, where: inScene, run: (*studio).askSaveAs, off: (*studio).canCopyScene},
		{id: "scene.duplicate", label: "Duplicate scene", group: "File", where: inScene, run: func(e *studio) { e.duplicateScene(e.scene.Path) }, off: (*studio).canCopyScene},
		{id: "scene.start", label: "Start the game here", group: "File", where: inScene, run: func(e *studio) { e.startHere(e.scene.Path) }, off: (*studio).canStartHere},
		{id: "design.new", label: "New screen", group: "File", where: everywhere, run: func(e *studio) { e.askNewScreen(e.screenFolder()) }, off: (*studio).canNewScreen},
		{id: "code.component", label: "New Go component", group: "File", where: everywhere, run: (*studio).askNewComponent, off: (*studio).canNewComponent},
		{id: "code.rescan", label: "Refresh Go components", group: "File", where: inScene, run: func(e *studio) { e.refreshComponents(true) }, off: (*studio).canNewComponent},
		{id: "code.placement", label: "Go placement tools", group: "File", where: inScene, run: (*studio).placementTools, off: (*studio).canUsePlacements},
		{id: "code.extensions", label: "Manage Go extensions", group: "File", where: inScene, run: (*studio).manageExtensions, off: (*studio).canManageExtensions},
		{id: "code.workspaces", label: "Extension workspaces", group: "File", where: inScene, run: (*studio).chooseWorkspace, off: (*studio).canOpenWorkspace},
		{id: "material.response", label: "Material response", group: "Edit", where: inScene, run: (*studio).editResponse, off: (*studio).canEditResponse},
		{id: "geometry.streaming", label: "Inspect geometry streaming", group: "View", where: inScene, run: (*studio).geometryPanel, off: (*studio).canNewComponent},
		{id: "terrain.layers", label: "Terrain layers", group: "Edit", where: inScene, run: (*studio).editLandscape, off: (*studio).canEditLandscape},
		{id: "snap.vertices", label: "Snap mesh vertices", group: "Edit", where: inScene, run: (*studio).snapVertices, off: (*studio).canSnapVertices},
		{id: "animation.object", label: "Animate object", group: "Edit", where: inScene, run: func(e *studio) {
			if _, err := e.newEntityClip(); err != nil {
				e.fail(err)
			}
		}, off: (*studio).canAnimateObject},
		{id: "game.build", label: "Build game", group: "File", where: everywhere, run: (*studio).openBuild, off: (*studio).canBuildGame},
		{id: "game.sound", label: "Check the sound", group: "File", where: everywhere, run: (*studio).openSoundCheck, off: (*studio).canCheckSound},
	}...)
}

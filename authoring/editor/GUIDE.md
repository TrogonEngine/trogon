# Set up Studio and edit a project

Use Studio to edit 3D scenes, 2D maps, game screens and character presets. **Play** runs a copy so you can try changes without changing the original.

[Documentation](https://trogonengine.github.io/docs/editor/) · [All modules](https://trogonengine.github.io/docs/modules/) · [What is new](docs/whats-new.md) · [Changelog](https://trogonengine.github.io/docs/changelogs/editor/)

## Open the example project

You need a desktop and Go 1.27 or later. Run these commands in a shell to open the [minimal project](examples/minimal) from source.

```sh
git clone https://github.com/TrogonEngine/trogon.git
cd trogon/editor
CGO_ENABLED=0 go run ./cmd/studio -project examples/minimal
```

1. In **3D**, select the marker in **Hierarchy**. Press an arrow key to move it, then **Ctrl+Z** to put it back.
2. Press **U** to open **UI Design**. The **lists.screen** tab shows the Expedition menu.
3. Drag **Pine Ridge** down the **Destination** list. Release when the line appears below **Fox Hollow**. The selected destination moves to fourth place.
4. Press **F5**, choose another destination, then press **Esc**. The preview closes and your design still has **Pine Ridge** selected.
5. Press **Ctrl+S** to save the new order or **Ctrl+Z** to undo the drag.

| What do you want to do? | Where to go |
| --- | --- |
| Build a menu or HUD | [Lists and grids](docs/screens.md#lists-for-game-screens) · [Layout and DPI](docs/screens.md#auto-layout-and-dpi) · [Margin and padding](docs/screens.md#relative-layout-and-spacing) |
| Build a level | [2D maps](docs/2d.md) · [Terrain](#terrain) · [Generated rooms](docs/layout.md) · [Blender models](#models-from-blender) |
| Edit a character | [Open the character example](#characters) |
| Configure Studio | [Install and update](#install-studio-with-automatic-updates) · [Personal settings](#settings) · [Project settings](#project-settings) |
| Get changes back | [Undo and save](#save-your-work) · [Recover a session](#recover) |

## Start a project

Click **New project** on the start page and choose what to start with. **3D first person** also has a small Go program in `game/`, which **Build game** uses. **Examples** copies a finished project to a folder of yours, so you can change it freely. The card in the corner names the next step: add a player, press Play, build the game.

An installed or downloaded Studio writes a `go.mod` that asks for its own engine version. Run `go mod tidy` in the project once before the first build.

### Build the game

Choose **Build game** at the foot of the Studio menu. Pick the system and a folder outside the project. The build runs in the background, and **Open folder** shows the result. A project needs a Go program for this. The build for macOS is a plain program without a signature.

### Check the sound

**Check the sound** in the command list plays a scenario of your game without a sound device and shows what a player could hear. Each event of the game is **Heard** or **Needs attention**: no sound, late by 100 ms or more, too quiet, covered by another sound or dropped. The chart shows the level over time and marks the events.

The game program takes part in this:

- Put scenarios in `.json` files in a folder named `scenarios`. What is in them is up to your game.
- With `-listen <file>`, the program runs that scenario with a [mixer.Recorder](../../audio/mixer/GUIDE.md) and prints the report as JSON.

The [platforms example](../../examples/platforms/listen.go) does both.

## Open your project

### Download Studio

From v0.4.0, each [Trogon release](https://github.com/TrogonEngine/trogon/releases) has Studio for 64-bit Linux and Windows as a ZIP, a `.deb` and a Windows installer. The files are unsigned, so Windows warns on the first start. This copy does not update itself. Building a game from Studio still needs Go.

### Install Studio with automatic updates

Install the standalone `studio` command once. It builds the current main revision. Keep Go on your PATH so Studio can build future releases. [Manage update timing and live reload](#manage-updates).

```sh
CGO_ENABLED=0 go install github.com/trogonengine/trogon/authoring/editor/cmd/studio@main
```

Add the Go executable directory to your PATH if needed. Use `go env GOBIN` to find it. If that prints a blank line, use `$(go env GOPATH)/bin`. Run `studio` to see the start page, or pass your project's path.

The start page lists your recent projects. A project whose folder is gone stays in the list, marked as missing, until you remove it. **Open folder** finds a project on your disk. **New project** makes a folder with one small scene in it.

```sh
studio -project /path/to/project
```

Studio reads the startup files in [Project settings](#project-settings). To choose different files for one launch, specify paths relative to the project root.

```sh
studio -project /path/to/project -scene scenes/a.scene,scenes/b.scene -screen ui/menu.screen
```

| Flag | Effect |
| --- | --- |
| `-project` | Choose the project directory. Without it, Studio opens the start page. With `-scene`, it uses `examples/minimal` under your working directory. |
| `-scene` | Open one or more scenes. Separate paths with commas. |
| `-screen` | Open a [screen](docs/screens.md). The fallback is `screens/hud.screen`. A missing file is created on save. Use `-screen=""` to disable UI Design. |
| `-character` | Open a [character preset](docs/characters.md). Use `-character=""` to disable the Character view. |
| `-profile` | Open and edit an existing named setup. Omit this flag to use the default setup. |
| `-recover` | Request the saved session and replay unsaved edits from the project journals. |

### Run from source

From the checkout in [Open the example project](#open-the-example-project), replace `studio` with `go run ./cmd/studio`. The same flags work in both builds.

```sh
CGO_ENABLED=0 go run ./cmd/studio -project /path/to/project -scene scenes/a.scene,scenes/b.scene
```

Development builds and programs that embed `studio.Run` do not update automatically.

## Work in the editor

The first time you open a scene, a card in the lower right corner of the 3D view shows you around in five steps. Each step ends when you do what it asks. **Skip step** goes on, the cross closes the tour. **Show the tour** in the Studio menu (**...**) starts it again.

A control that is grey says why: rest the pointer on it, or click it. The **?** beside the name of a panel opens the page of this manual about it in your browser. Studio opens an address only when you click.

### Keys

The top bar switches views. The status bar shows shortcuts for the active view when hints are enabled. These are the defaults.

| Action | Shortcut |
| --- | --- |
| Switch from 3D to 2D, UI Design or Character | **V**, **U** or **C**, respectively |
| Turn the 3D view | Drag with the right mouse button, or **Q/E** |
| Pan the view | Drag with the middle mouse button, or **Shift** and the right one. In 2D the right button pans too. |
| Zoom | Mouse wheel, towards the pointer, or **+/−** |
| Fly in 3D | Hold the right mouse button and use **W A S D**. **E** goes up, **Q** goes down, **Shift** goes faster. |
| Show all of the selected object | **F** |
| Show everything | **Home** or **Shift+F** |
| Turn perspective on or off in 3D | **O** |
| Show only the selection, or everything again | **Shift+H** |
| Hide or show all panels | **Shift+Space** |
| Measure between two points | **M** |
| Look from one side | Click an end of the axes. Click it again for the opposite side. |
| Select an object | Click or **Tab** |
| Select the object behind | Click the same place again |
| Add or remove an object from the selection | **Ctrl+click** |
| Select several objects | Drag a box from empty space. Hold **Ctrl** to add to the selection. |
| Select all objects | **Ctrl+A** |
| Select a range of rows | **Shift+click** in the hierarchy |
| Select nothing | Click empty space |
| Find objects in the hierarchy | **Ctrl+F** |
| Add an object | The **+** beside the search of the hierarchy, **Shift+A**, or right-click the place where you want it |
| Show or hide the assets panel | **Ctrl+Shift+A** |
| Rename one or several objects | **F2** |
| Repeat the last action | **Shift+R** |
| Go to an object from its row | Double-click the row |
| Rename, duplicate or delete an object | Right-click it in the view or the hierarchy. **Ctrl+D** duplicates and **Del** deletes. |
| Copy, cut or paste objects | **Ctrl+C**, **Ctrl+X** or **Ctrl+V**. A paste goes under the pointer. |
| Group or ungroup | **Ctrl+G** or **Ctrl+Shift+G**. In 2D, **Ctrl+G** adds a goal, so use **Group** in the right-click menu. |
| Move, rotate or scale with handles | **G**, **R** or **S**, then drag a handle. In a scene with a procedural graph, Rotate is **T** because **R** re-runs the graph. |
| Move freely or snap to the grid | Drag the object. Release to commit one undo step or press **Esc** to cancel. |
| Move a copy | Drag a handle or the object with **Alt** or **Shift**. Some Linux desktops move the window with **Alt**. |
| Move, turn or scale by a number | **X**, **Y** or **Z**, then type it, such as `X`, `2`, **Enter** |
| Turn snapping off or on for one drag | Hold **Ctrl** during the drag |
| Put an object on the surface below | **End** |
| Align or space objects | Select several, right-click one, then choose **Align and space** |
| Move one step | Arrow keys or **Page Up/Down** |
| Change a value | Click a number in the inspector and type it, or a sum such as `1.5*2`. **Tab** goes to the next one and **Shift+Tab** back. Drag a number to change it. |
| Add an empty object in 3D | **Ctrl+N** |
| New or open scene | **Ctrl+Shift+N** or **Ctrl+O** |
| Save the scene under another name | **Ctrl+Shift+S** |
| Close the scene | **Ctrl+W** |
| Next or previous scene, or screen in UI Design | **Ctrl+Tab** or **Ctrl+Shift+Tab** |
| Find a command | **Ctrl+Shift+P** |
| See and change all shortcuts | **?** |
| Undo history | **Ctrl+Shift+H** |
| Play or stop | **F5** |
| Start Play again from the beginning | **Ctrl+Shift+R** |
| Pause Play or go on | **Space** |
| Step one frame while Play is paused | **.** |
| Open or close the problems or the log | **Ctrl+Shift+M** or **Ctrl+Shift+J** |
| Select more widgets in UI Design | **Ctrl+click** or drag a box |
| Edit a text in UI Design | Double-click or **Enter** |
| Select more files, or all files up to one, in the assets panel | **Ctrl+click** or **Shift+click** |
| Undo or redo | **Ctrl+Z** or **Ctrl+Y** |
| Save all open views | **Ctrl+S** |
| Open personal settings or Project settings | **Ctrl+,** or **Ctrl+.** |

### Shortcuts like Blender or Unity

Choose **Presets** in the list of shortcuts (**?**) to use the keys you know:

| Command | Studio | Blender | Unity |
| --- | --- | --- | --- |
| Move, turn, scale handles | G, R, S | G, R, S | W, E, R |
| World or local axes | L | , | X |
| Duplicate | Ctrl+D | Shift+D | Ctrl+D |
| Delete | Del | X | Del |
| Select all | Ctrl+A | A | Ctrl+A |
| Frame the selection | F | . | F |
| Frame everything | Home | Home | A |
| Perspective on or off | O | 5 | O |
| 2D or 3D view | V | V | 2 |
| Turn the view left, right | Q, E | Q, E | Shift+Q, Shift+E |
| Find a command | Ctrl+Shift+P | F3 | Ctrl+K |
| Undo history | Ctrl+Shift+H | Ctrl+Alt+Z | Ctrl+U |
| Redo | Ctrl+Y | Ctrl+Shift+Z | Ctrl+Y |
| New scene | Ctrl+Shift+N | Ctrl+N | Ctrl+N |
| Add an empty, a tile or a line | Ctrl+N | Ctrl+Shift+N | Ctrl+Shift+N |
| Add a player in 2D | Ctrl+P | Ctrl+P | Alt+P |
| Play or stop | F5 | F5 | Ctrl+P or F5 |
| Pause | Space | Space | Ctrl+Shift+P |
| Step one frame | . | Shift+Right | Ctrl+Alt+P |
| Log | Ctrl+Shift+J | Ctrl+Shift+J | Ctrl+Shift+C |
| Run the graph again, turn handles in graph scenes | R, T | T, R | T, E |

Press **?** to search by command or shortcut. Use **Customized** to review your changes or **Unassigned** to find commands without a key. Choose a command and press the new shortcut. If the key is in use, Studio lists the commands that would lose it. Choose **Reassign** or press the same shortcut again to confirm. **Esc** cancels the change and keeps your search. **Backspace** removes a shortcut. **Reset all** restores the defaults. Studio saves your shortcuts across projects.

### Look around the scene

The small cube in the top right corner turns with the camera. Click a face to look from that side. Click the same face again to see the opposite side. Hover over the cube to reveal the other directions and the perspective toggle.

Press **O** to turn perspective off. Things then keep their size at any distance, which helps to line them up. From the front, back, left or right the grid stands upright behind the scene, and dragging an object moves it up, down and sideways. The sun casts no shadows while perspective is off. Press **O** again to go back.

### Tools and icons in the 3D view

Choose **Move** (**G**), **Rotate** (**R**) or **Scale** (**S**) beside **View**. Drag an arrow to move along one axis or a translucent square to move in a plane. Drag a ring to rotate or a solid square to scale. The globe (**L**) switches between the axes of the world and those of the object. The grid turns snapping on or off.

Lights, cameras and empty objects have no shape of their own, so Studio shows an icon where they stand. Click an icon to select the object. Your game does not show the icons. **3D view buttons** in the settings turns off the icons, the tools and the view cube together.

### More ways to see the scene

The **View** menu has a tick beside what is on. **Four views** shows the scene from the top, the front and the right at the same time: work in the main view and click in the others to select. You can also draw plain colours or only the lines of the meshes, hide everything but the selection, and save a picture without the editor's marks.

The menu beside the snapping button sets the distance and the angle of a step. **Snap to corners of objects** joins corners and edges. The ruler (**M**) measures between two points that you click.

### Saved views

Click **View**, then **Saved views**, or right-click empty space, to save the camera position with a name, go to one or delete one. Each scene keeps up to 12. Studio also remembers where you left the camera in each scene. These positions are yours: they are in `.engine/cameras` in the project folder, next to the recovery journal, and never in the scene file. Keep `.engine/` out of Git.

### Numbers

Click any number beside a **−** and a **+** to type it. You can type a value, a value with the unit that is shown, or a sum such as `1.5*2`. **Enter** or a click elsewhere applies it as one undo step, **Tab** goes to the next number, and **Esc** cancels. When a number is out of range, the field stays open and says what it accepts.

### Objects

The **Hierarchy** panel shows every object under its parent. Click the arrow of a parent to fold it. Type in the search field to list only the objects with that name, type or component, such as `light`. Their parents stay in the list, dimmed.

Drag a row onto another one to make it a child of that object. While you drag, a green outline shows where the row will land. A red outline means it cannot go there, and the status bar says why. Drop it on **Move to the top level** to take it out of its parent. The object keeps its place in the world.

Point at a row to see its eye and its lock. The eye hides the object, with everything under it, in the editor only: games still show it. The lock protects an object from clicks in the view, moves and deletion. You can still select it in the hierarchy. Both marks are saved in the scene and do not reach the finished game. Objects of a prefab, and objects that a graph places, cannot be locked. You can hide them until you close Studio.

Drag a row between two others to change the order. **Colour mark** in the right-click menu makes a row easy to find.

**Make it solid** gives the selected objects a collider that fits their mesh. **Make it fall** adds a body too. Add a **Player** and press **F5** to walk through the scene with **W A S D**.

To use objects again, select them, right-click and choose **Make a prefab**. Studio saves them as a `.prefab` file and puts a copy of it in their place. Drag the file from **Assets** into the view to place more. In a copy, the values you change are bold; the arrow beside a value takes it back to the prefab. Links, meshes and materials, and which components there are, change only in the prefab itself.

Write what others should know about an object under **Note** at the end of the inspector. The note is saved in the scene. The finished game does not load it.

**Group** puts the selected objects under a new empty parent. **Ungroup** removes that parent and keeps the objects where they are. It works only on an object that has nothing but a name and a place, and that no other object refers to.

A paste goes under the pointer, or to the middle of the view when the pointer is elsewhere. Objects keep their height over the ground. To copy to another scene, press **Ctrl+C**, switch with **Ctrl+Tab** and press **Ctrl+V**.

**Snap to grid** in the settings also sets steps for turns (15 degrees) and scales (a tenth of the size at the start of the drag).

**Put on surface below** measures the box around each mesh, not its exact shape. On a hill or in a room made of one mesh, check the result.

### Components

Select an object. The inspector shows its position, rotation and scale, and below them every component it has. Click the title of a component to fold it. Click **Add component** and type part of a name to give the object something new, such as a light or a collider. The **…** button on a component copies, pastes, resets or removes it. The small arrow next to a name puts that value back to its default.

Rest the pointer on a name or a field to read what it does. Select several objects to change them together: Studio shows the components that all of them have, and **Mixed** where their values differ. Each change is one undo step.

Click the magnifier at the top of the inspector and type part of a name to see only the values that match. **Esc** closes the search. Click the lock to keep the inspector on its object while you select others.

Values that do nothing with the current settings are hidden. Choose another **Type** for a light, for example, to see its angles or its size. **⋯ → Keep on top** moves a component to the top until you close Studio.

A value that points to an object, a mesh or a material has a pointer button. Click it, then click an object in the view or in the hierarchy. The arrow beside it goes to the object it points to.

### Attach an entity script

Try **New project → Scripted lift**. Press **F5** to see the lift and its cargo move. In your own project, select an object and choose **Add component → Entity script (.tmod) → Create and attach**. Save the scene to keep the link to the new file in `scripts/`.

During Studio Play, select one object and click its script in the Inspector. **Reload this instance** applies a source edit to that object and keeps matching variables. Start Play again to pick up edits on every object. See the [script guide](../../docs/guides/studio-tools.md#move-an-object-during-play) for the Go preview, exports and the separate transform tools.

### Write a component

**Add component → New Go component** creates `components/<name>/` and opens the source file. Select an object and choose the new component in **Add component**. Edit its values in the Inspector and save the scene.

Studio reads tagged Go structs under `components/` without running project code. Save a new field and return to Studio, or run **Refresh Go components**. Keep existing field IDs, names and types stable. If a refresh fails, Studio keeps the last working fields. For defaults, use named fields with literal values in the plugin's `world.Define` call.

For a group of related fields, define a record in the same package. This example needs the engine's `core` package. Pick a free component ID starting at 1000000.

```go
type Move struct {
    Power int32      `god3:"id=1,name=power,class=authored"`
    Times core.Array `god3:"id=2,name=times,class=authored,element=float32,items=8"`
}

//god3:component name=game.combo id=1000031 version=1
type Combo struct {
    Moves [2]Move `god3:"id=100,group=move,stride=10"`
}
```

The two records fold separately in the Inspector. Their field IDs are 101 and 102, then 111 and 112. Leave enough room in each stride for every field. To use one record, write `Move` instead of `[2]Move` and omit `stride`. Use the buttons on a list to add or remove items. Click an item's number to duplicate or move it.

Go preview and **Build game** generate the accessors before compiling. Starters with `game/components_gen.go` include each package's `New()` plugin automatically. A package with data alone can omit `New()` and use exported component types with zero defaults. In a custom host, register the plugin yourself with `starter.Main(mycomponent.New())`. Use Go preview to run your Go rules. For a terminal build, run `go generate ./...` after editing the generated starter's source fields.

### Play

Press **F5** to start a copy of the active scene. Editor preferences for nudging, snapping and navigation do not affect the copy. The inspector works during Play and changes the running copy. Stop before using Ctrl commands.

Press **F5** again to stop. The scene, its journal and the recovery session stay as they were, unless you choose to keep changes.

The buttons beside **Play** change the speed (full, half, quarter) and hide the panels. **Ctrl+Shift+R** starts again. **View → Icons and grid in Play** brings the editor's marks back. **Watch values** in the command search shows up to eight values of the scene while it runs.

The Go preview plays the scenes as they were last saved. The status bar says so when there are unsaved edits. Turn on **Save before Play** to save them first.

In the Go preview the running game has the keyboard. Pause it with the button in the top bar. While it is paused, **Space** and **.** work too. A frame may take as long as it needs, for example to load a level or while the game stands at a breakpoint. After three seconds the status bar says that the game is busy; Stop ends it.

#### Agent playtest

Save the scene, stop Play and open the arrow beside **Play → Agent playtest**. Choose **Run 2D playtest** for a side-view platformer or **Run 3D playtest** for a walking character. The agent runs locally on a copy. **Esc** stops the test and keeps your last completed report.

Select a finding to see the inputs from spawn and whether replay reproduced it. **Open script** takes you to the controller for a script error. Fix it, save and choose **Run again**. The new result replaces the previous playtest entry for this scene in **Problems**. **Copy report** puts JSON on the clipboard. When the agent reaches a 2D goal, click **Goal reached** to see the route.

The agent runs Studio physics, graphs and linked entity scripts. A scene without a player gets an idle test. See [Agent playtest](../../docs/guides/studio-tools.md#agent-playtest) for coverage limits, severity and command-line use.

To share the game you're playing, click **MCP → Share this Play session** beside Pause in a development build. Choose **OpenAI Codex** or **Claude Code**, copy the setup command into your terminal and reopen the client. Ask the agent to inspect the game using `play` with `op: look`, play using `do` and return control with `release`. **Stop sharing** disconnects the clients while keeping the game open. See [Live runtime](../../docs/guides/studio-tools.md#live-runtime) for standalone games and build instructions.

Ask the agent to capture the game view with `{"op":"look","picture":true}` or add `"film":6` to a move for a frame every six ticks. Studio leaves the editor panels out of these images. Open **MCP → Live playtest report** to review recent inputs, falls and script failures. After stopping Play, find the report in **Play → Agent playtest**. Use **Copy report** to keep the JSON before sharing again or closing Studio.

Ask the agent to save a checkpoint with `mark`, retry a move with `back` or compare routes with `try`. Studio restores the same tick after testing the alternatives. [Checkpoint examples](../../docs/guides/studio-tools.md#checkpoints-and-alternate-routes)

To see each action, open **MCP → Agent step history**. Search for an action, outcome or tick. Select a step to check how far the player moved or why a command ended early. After stopping Play, open **Play → Agent playtest → Agent step history**. **Sessions** switches between runs and individual plans. Studio keeps up to eight sessions for this scene in its local cache.

Choose **Replay** to review the recorded game view. Drag the time bar or select **Next issue** to jump to a failure. Choose **Keep pictures** if you want the images available after restarting Studio. For runs recorded from the first tick, stop Play and use **Compare run** to repeat the moves on a private copy of the saved scene. [Replay controls and limits](../../docs/guides/studio-tools.md#replay-and-compare)

Use **Live runtime → Client permissions** before sharing and **MCP → Client activity** to see who is connected. Use **Agent playtest → Standalone game activity** for a separate starter game. Eligible checkpoints survive a restart under **Agent playtest → Saved checkpoints**.

To turn a complete recording into a regression test, stop Play and choose **Replay → Save test**. Keep **Run regression tests** open while fixing the script to see the new result after saving. [Regression tests and command-line use](../../docs/guides/studio-tools.md#regression-tests)

For a separate test, save your scene, switch to the matching 2D or 3D view and open **Agent playtest**. Under **External MCP access**, choose your client beside **Saved scene** and copy the setup command. Run the command in your terminal. The client starts a headless simulation of that saved scene. Studio never launches either client.

Ask the agent to call `trogon_inspect`, try moves and call `trogon_publish`. Reopen **Agent playtest → Open MCP report** for the same scene and view. Use **Run again** to replay the test against your latest saved changes. [See available tools and remote setup](../../docs/guides/studio-tools.md#external-mcp-access).

#### Problems and log

Press **Ctrl+Shift+M** to inspect [entity script errors](../../docs/guides/studio-tools.md#move-an-object-during-play). Select a row to find the object or click **Open script in editor** to open its `.tmod` file. In edit mode, saving a correction clears the error automatically. During Play, use **Reload this instance** in the Inspector to resume a paused script.

The two buttons at the left of the status bar open a panel below the view. **Problems** lists missing assets, references to objects that are gone, rules that do not work, assets that did not convert, and errors of the Go build or a crash of the game. Click a row to select the object, open the asset or open the Go file. A row goes away when its cause is fixed. Errors that happened, such as a failed save, have a button to dismiss them. Only the scene in front is checked. **Log** keeps the last 5000 lines. It follows new lines until you scroll up. In a small window, the graph panel hides while this panel is open.

Search **Problems** by object, file or message. Search **Log** by source or message. Each tab remembers its own search and level. **All**, **Warnings** and **Errors** show counts for the current search. Select **Warnings** to see warnings alone, or **Errors** to see errors alone. The × in the search field clears only the text. If nothing matches, **Clear filters** restores all entries without deleting any messages.

#### Keep changes from Play

Play works on a copy, and Stop throws it away. If something changed, a button in the status bar offers to keep it. The list has what you changed (already chosen), what the game changed, and new and removed objects. **Keep** puts the chosen ones into the scene as one undo step. A change that names a new object, such as the exit of a portal, is chosen together with that object. Closing the scene or saving it as another file drops any remaining changes. Studio asks first if you changed something. Lists inside a component, components that the game added, and changes in the Go preview cannot be kept.

#### Play from this view

The arrow beside Play has **Play from this view**. The first player starts where the view stands; without a player, the first camera does. In the 2D view the player starts in the middle of the view. The scene itself does not change. A room layout always starts at its own player.

#### Performance profiler

Open **Studio menu → Performance profiler** in a 2D or 3D scene, or choose it from the 3D **View** menu. The first column names the object. The list starts with the most referenced data. Click a heading to sort, then click it again to reverse the order. Search by name, ID, component or asset. Select a row to see the breakdown and choose **Show in scene** to select the object. Entities outside the current view and objects without a transform still contribute to memory totals. Selection is disabled for those rows.

The table uses decimal MB with up to six decimal places. One byte appears as 0.000001 MB. The [Trogon Go build](../../tools/forks/go/README.md) also offers **Go blocks** to rank objects by the full allocation slots they reach. **Overview** counts each slot once. A pooled component can share a slot with other objects. See **Studio RSS** for process residency.

**New sample** takes a snapshot and starts a one-second timing window. Repeat it to see **Δ data** for the same scene. The object breakdown compares referenced and exclusive bytes separately. **Overview** shows how much data is shared across the scene, how much is exclusive and how much belongs to new or removed objects. Choose **Resources** to see individual asset sizes and owner counts.

Let Play run during the sample to measure graph and script time per simulation tick. Open an object to see average time per call, call count and the longest individual call. The profiler never starts or unpauses Play. Opening a breakdown or copying the report ends the sample early. A dash means the measurement is unavailable. **Overview** shows the largest memory user, logic costs, heap and garbage collection, plus renderer counters when available. **Copy JSON** copies the whole snapshot, including rows outside the current filter.

**Resources** lists each referenced asset once. Sort by data, upload source size or the number of objects that use it. Select an asset to filter the object list by its ID, including indirect references through materials. You can still search within that list. Use the × beside the asset name to clear the filter. An object's detail shows the full sizes of its shared and exclusive data separately.

Studio includes **Engine diagnosis** in **Overview** and the JSON snapshot by default. Launch with `-diagnose=false` to turn off the in-memory recorder. This reads the last 300 Studio frames, limited to the current scene and mode. It identifies the slowest frame and its longest stage, reports repeated slow frames and memory pressure, and suggests what to inspect next. This history precedes the one-second object sample and includes editor work. For the game alone, run its starter executable with `-diagnose`. See [engine diagnostics](../../foundation/diagnostics/GUIDE.md#diagnose-a-scene-inside-a-running-game) for thresholds and local reports.

Open **Systems** to inspect a snapshot of frame work before the panel opened. The chart shows update and draw time. Orange bars exceeded the dotted budget line. Select a bar for its frame interval, tick count, allocations, GC pauses and most expensive scheduled system. The Studio and starter profilers read exact process allocation counters at frame boundaries by default. This briefly pauses Go execution. For timing comparisons, pass `-exact-allocs=false` and treat allocation counts in those frames as estimates. If multiple frames share a pixel, the chart keeps the slowest of them.

Filter by system, plugin or stage. Click a column to sort by call count, P50, P95, P99, peak or total elapsed time. P95 is the smallest duration that covers at least 95% of sampled values. A system contributes one value per frame where it ran, including all its calls in that frame. Select a row to compare its longest single call with its cost in the slowest frame. Parallel systems overlap and their times can include waits.

For function-level investigation choose **Overview → CPU and heap → Record 10 seconds**. The sheet closes so you can reproduce a problem. Return to **CPU and heap** to inspect the process counters, **Recorded frames** for each visit to a scene, or **Copy folder path** to open the profiles in Go tooling. The local folder is under the user's cache in `trogon/profiles`. Native recording is opt-in. The heap captures run garbage collection, which briefly pauses Studio. See [recording and analyzing profiles](../../foundation/diagnostics/GUIDE.md#record-cpu-and-heap-profiles) for capture options.

For **Simulation time lost**, compare the largest loss with the preceding frame. **Work / time outside stages** separates the update and draw work from the rest of the period. Check the FPS limiter, idle sleep and the interval after drawing before changing scene assets.

**Standalone game activity** shows the current diagnosis from shared game history. **Game startup** lists the original scene, first image and first complete scene separately. A game without a window view shows guidance for checking the camera.

A shared game can report a **Logic sample** requested over MCP. With `-diagnose`, it also takes one automatic sample of 60 ticks when repeated slow frames or lost simulation time point to fixed updates. Compare the time spent in graphs and scripts with the whole tick. Select one of the three highest-cost objects to check its ID, call counts and peaks. The current scene and the measured interval are shown separately from startup. You can filter by object name, ID or scene.

**Memory warning snapshot** shows the scene data at the first warning of that visit. Select an object for its referenced data, uploads, components and triangles. These read-only details describe the running game, which may differ from the open document.

With `-diagnose`, the standalone game logs up to three objects and the largest loaded asset referenced by the scene on its first memory warning. Search for a logged ID to inspect the object or find the users of an asset. A heap warning ranks referenced data. A VRAM warning ranks upload source bytes.

If four objects use the same 20 MB texture, each row references the full 20 MB. The scene counts those bytes once. When only one object still uses the texture, the data becomes exclusive to that object without increasing its referenced total. Other scenes or caches can keep the texture alive even after that object is deleted.

**Compare scenes** appears when several tabs are open. The list includes unsaved edits. Each tab counts its own resources, so avoid adding the totals across tabs. Select a scene to inspect it. Stop Play first to switch to a different scene.

- **Data** is the byte count for component slots, interned text and array elements, and accessible storage in referenced assets. **Exclusive** counts bytes reached by just this object in the current scene. **In common** counts bytes also reached by at least one other object. The sum of the exclusive column plus the scene's shared bytes gives the scene total. Adding the Data column can count the same bytes many times.
- The profiler merges overlapping memory ranges across asset IDs. **Partial** flags resources with opaque storage, such as Go map contents. Unloaded assets, allocator overhead, unused ECS capacity, registry tables, caches and driver memory are outside this count. An object's data size does not determine how much physical memory the OS would reclaim.
- **Upload** counts source mip payloads and the mesh upload fields. Streaming can drop mips or adapt the format. **Device VRAM** comes from the renderer’s separate memory counters. Triangle counts use the source mesh, before visibility tests and level selection.
- **Studio CPU** and **Studio RSS** are Linux process metrics. RSS is read from `/proc/self/smaps_rollup` when available. The Go heap counters are read on demand. One busy core is 100%. The heap is part of the process footprint. The frame rate reflects the sampled viewport, which can be idle while editing.
- **Logic / tick** measures elapsed time inside graph and script handlers. Physics, drawing and unrelated work are outside that timing. For individual draw passes, use **View → GPU passes**.

See [profiling through MCP](../../docs/guides/studio-tools.md#profile-scene-objects) to compare snapshots or fetch one object's allocation details.

#### Colliders and frame time

**Show or hide colliders** in the View menu draws them as lines: green blocks, orange is a trigger, blue is a character. A mesh with more than 6000 edges shows as a box. **Show or hide frame time** shows the time per frame, the CPU time and the draw calls. Studio only draws when something changes, so a view that does not move says "still".

### Gameplay graphs

[Start with Go](docs/gameplay.md#start-with-go) to define the scene, actions and checks together. Run `CGO_ENABLED=0 go run ./cmd/studio -code ./examples/golift` to explore the signal map and see it update when you save [lift.go](examples/golift/lift.go). The `-code` option executes Go, so use it only with trusted packages.

For a file-backed scene, select a marker and open **Inspector → Gameplay**. [Build an interactive lift](docs/gameplay.md), connect nodes, and step through a running copy. To keep a graph edit, make it outside Play and press **Ctrl+S**.

### Screens

Choose **UI Design** or press **U**. Drag **Text**, **Button** or a ready-made menu from **Add** onto the canvas. Double-click a text to change it, and right-click a widget for more. Select a widget on the canvas, in **Structure**, or in the inspector's **Named widgets** list. Press **Ctrl+S** before switching to another screen. [Screens](docs/screens.md#build-a-menu-with-several-screens) explains pictures, actions, shared colours and reusable parts.

| Example tab | Try it |
| --- | --- |
| **lists.screen** | [Reorder destinations and supplies](docs/screens.md#reorder-menu-entries-and-list-items) or [build a list](docs/screens.md#build-a-list). |
| **trail.screen** | Switch **Auto DPI** to **150% DPI** to see the [supply cards reflow](docs/screens.md#auto-layout-and-dpi). |
| **waypoint.screen** | Select **name** in **Structure** to edit [relative placement and spacing](docs/screens.md#relative-layout-and-spacing). |
| **hud.screen** | Inspect a health meter and inventory in a [game HUD](examples/minimal/screens/hud.screen). |

### 2D maps

From the repository root, run `studio -scene scenes/platform.scene` and press **V**. The 2D view shows the XY plane. Add a tile with **Ctrl+N**, a goal with **Ctrl+G** or a player with **Ctrl+P**. Press **Ctrl+M** to add a [tile map](docs/2d.md#tile-maps) and paint it from a tileset image. Edit the collider or character fields in the inspector: click a number to type it, or drag it.

Press **F5** to run a fixed route. The same map produces the same result after save, reload, undo or redo. See [2D maps](docs/2d.md) for the route and current physics limits.

### Characters

Open the example from the repository root, then press **C**.

```sh
studio -project character/testdata -scene level.scene -character guide.character
```

- Select a slot and press `[` or `]` to swap a glTF part. Each swap is one undo step. Studio explains incompatible bind poses and missing attachments.
- Press **M** to select a morph and **−/+** to change its value.
- Press **L** to select a line and **F5** to audition it on a copy. The face, gaze and body follow the speech timing. The preview is silent.

Studio writes the [character preset](docs/characters.md) and leaves the source parts unchanged.

### Models from Blender

1. Put a `.blend`, `.fbx`, `.obj`, `.usd`, `.gltf` or `.glb` file in the project's `assets` folder.
2. Click the model under **Models** to add it to the scene. Studio imports glTF directly and runs your local Blender for files that need conversion.
3. Save in Blender. Studio updates the shape and materials wherever the model is used. To pick up new part positions, add the model again.
4. Commit each asset with the `.meta` file beside it. That file keeps the asset's stable ID.

Studio places point, spot and directional lights from `KHR_lights_punctual` with their parent transforms, including rigs with no mesh. Point and spot lights with no range use a radius based on brightness. The scene can contain one directional light. It takes the place of the preview sun until you remove it. Studio declines the entire placement if it would add a second sun. Undo removes the model and its lights together.

The [assets guide](https://github.com/TrogonEngine/trogon/tree/main/content/assets#work-in-blender-and-other-programs) also covers Inkscape drawings, compressed audio and the Blender add-on for sending changes without saving.

### Impostors

An impostor is a flat picture that replaces a model far from the camera, so a large scene draws faster. In **3D**, select a model part and choose **Make impostor** in the inspector. Studio suggests a distance from the part's size. Change it with **−** and **+**. Move the camera beyond it to see the picture. Undo works, and **Remove impostor** brings the full mesh back at every distance.

Each part with its own mesh needs its own impostor. Characters, morphing meshes and transparent materials always draw in full.

### Assets

Click **Assets** in the title of the Hierarchy panel, or press **Ctrl+Shift+A**, to open the assets panel under the view. It stays open in 3D, 2D and UI Design, and steps aside during Play. Click a folder to open it, and click a part of the path to go back. Type in **Search assets** to find files in the whole project, or choose **All kinds** to show only models, materials, scenes, files that nothing uses or files with broken links. Studio draws the pictures in the background and keeps them in `.engine/thumbs`.

The folders of the project are at the left of the panel. The button beside the path shows or folds them. The button left of **All kinds** changes the view: small pictures, large pictures or a list with kind, size and date. In the list, click a column to sort by it and click again to turn the order around. Studio hides technical files, such as the project settings and the data files of models. **Show technical files** in the same menu shows them.

Click a file with **Ctrl** held to add it to the selection, or with **Shift** held to select all files up to it. Drag the files onto a folder in the panel or in the path above it. To check the destination first, choose **Move to a folder**, search for a folder and select it. Check **Destination**, then click **Move here** or press **Enter**. Studio updates the links to the files. If one file cannot move, none does. Files of `assets/` stay in `assets/`. **Place** puts several models side by side, as one undo step.

Select a model and click **Preview** to look at it from all sides. Drag to turn it and use the wheel to come closer. Click the play mark on a sound to hear it, and click again to stop. Long sounds play their first three minutes.

**Import settings** shows the options for the selected picture, model, sky or sound. A mark beside a setting means its value differs from the default. **Reset to defaults** resets the options shown. **Cancel** leaves the file as it was. Click **Import again** to apply your changes. The settings are saved in the `.meta` file beside the source, so everyone on the project gets them.

Right-click a file and choose **Add to favourites**. **Favourites** and **Recent** are above the folders. They belong to you and are not saved in the project.

Drag a model into the 3D view to place it. The green box shows where it will stand. **Place** puts it into the middle of the view. Select a material and click **Apply** to put it on the selected objects, or drag it onto an object. If that object is part of the selection, the whole selection gets the material. Each of these is one undo step. A scene can only use files in `assets/`.

**Import** copies files into the open folder. Paste one path per line and check the destination. Click **×** beside a name to remove it from the list, or **Clear list** to start over. Click **Import** to copy the remaining files. You can also drop files from your desktop on the window. If you drop models on the 3D view, they are imported and placed there. Files that could not be imported stay listed with the reason until you click **Dismiss**.

**New** creates a folder, material, scene or screen. Check the final path under **Destination** before you click **Create**. Studio leaves existing files intact. Right-click a file or click **⋯** to duplicate, rename, move or delete it. For a rename, review the old and new paths and the files that link to it before clicking **Move it**.

**Delete** checks which files depend on your selection. If any are in use, click the folder icon beside a dependency to find it in the panel. Otherwise, review the list and click the trash button to confirm. **Ctrl+Z** brings the files back if you have made no other edits since. **Undo delete** in the same menu does the same. Moves and import settings are undone the same way.

### Cameras

Choose **Add object → Camera** to add a camera that sees what you see now. While it is selected, a small picture shows its view. Click the picture to look through it. A game shows the first camera it finds. A camera in the scene can therefore take the place of the one that the game makes itself. If the game has its own camera, delete the one in the scene or have the game choose its camera in the `Camera` field of `scenerender.Config`.

### Terrain

Choose **Add object → Terrain**. Generated ground replaces the grid, and new objects and models land on the surface. Adjust the seed, view distance and other settings with the inspector's **−/+** buttons. Each change is one undo step. The inspector explains incompatible settings.

With the terrain selected, open [**Terrain layers**](../../docs/guides/studio-tools.md#terrain-layers) in the inspector. Choose **Draw road**, click a few points on the ground and choose **Back to layers**. Try a river crossing the road, then move the river earlier in the list to put the road on top. **Apply to scene** makes one undo step. Press **Ctrl+S** to save the scene.

Starter games load the saved terrain automatically. Supply the same [terrain plugin configuration](../../environment/worlds/docs/edits.md#landscape-layers) to Studio and your game for custom colors, trees and base layers.

### Generated content

From the repository root, run `studio -scene scenes/grove.scene` to inspect a [procedural graph](design/procgraph). The panel shows the graph's nodes and the first invalid edge, including the node IDs and pin types.

- Click a node or press `[` or `]` to select one. Click an invalid edge to select its receiving node.
- Press **R** to reread the graph and regenerate dependent content. This leaves the scene unchanged.
- Move a generated instance like any object to keep its position. If the graph stops producing it, press **Del** on the orphan to release the edit.
- Stop Play and press **Ctrl+B** to bake the preview into the scene as one undo step.

For an [interior layout](docs/layout.md), press **Ctrl+R** to add rooms or regenerate them with the next seed. Each regeneration is one undo step. Press **Ctrl+L** to lock the selected room's entities before regenerating. The 3D and 2D views share the rooms, keys and objective. **F5** follows the solver's route.

## Save your work

**Ctrl+S** saves edits across all open views, including inactive scenes, the screen, a separate look draft and the character preset. **Ctrl+Z** and **Ctrl+Y** undo and redo scene changes across open scenes. Inside the Project settings panel, **Ctrl+S** applies that panel's draft.

Open **Undo history** in the Studio menu to see the steps of all open scenes. The marked step is where you are. Click another to go there. A new edit removes the steps that were undone. UI Design has its own undo and no list.

In **Settings → Saving & recovery**, choose how often to save. The default is five minutes after the first unsaved change. Autosave waits for a pause in input and skips Play, auditions, gestures, open settings, unresolved conflicts and unfinished look drafts.

**Save on focus loss** and **Save before Play** are independent of the timer and off by default. If saving before Play fails, Studio keeps your edits open.

### Go back to an older version of a file

**File history** in the Studio menu shows every file that was added, edited or deleted in the project, by Studio or by any other program. It is off until you press **Keep file history** there, because it starts with a copy of the project. The list shows the newest 2,000 changes, and a search goes through all that are kept.

- Click a change to see all versions of that file, and a version to compare it with the file as it is now. **Go back to this version** restores only that file.
- The arrow at the end of a row rolls everything back to before that change. Studio first lists the files that go back, come back or are deleted.
- **Undo the rollback** stays until something else changes. A rollback is also listed like any other change, so you can go back past it later.

Save or undo your own edits before you roll back. Open scenes, the screen and the character then show the older version. Reopen the project if you rolled back its settings, a translation or the look of its screens. A file that did not exist at that time has to be closed first.

The versions are in `.engine/history`, and Git ignores that folder. It holds the last 10,000 changes and up to 4 GB; the oldest go first. Files over 256 MB are listed but not kept. Studio adds what changed while it was closed at the next start, as one change per file. To stop, close Studio and delete the folder. It is a safety net beside Git, not a replacement.

### Window controls and unsaved work

Use the buttons at the top right to minimize, maximize, restore or close Studio. Both the close button and your desktop's close command check all open views and the Project settings draft. A clean project closes immediately.

| Choice | Result |
| --- | --- |
| **Save and close** (**Enter**) | Save pending edits. If any save fails, Studio stays open with an error. Earlier successful saves remain on disk. |
| **Cancel** (**Esc**) | Return to the editor to finish an edit or resolve a conflict. |
| **Discard** | Close without saving the remaining edits. Studio archives pending journal records in `.engine/journal/archive` so they won't replay on the next launch. The archive excludes unapplied settings and separate look drafts. |

![Studio asking whether to save a changed scene before closing](docs/images/close.png)

### Recover

Reopen the same project and scene list to restore the active scene, selections and journaled edits. Studio writes the journals and the session in the background, about every 100 ms, so a crash can lose the last fraction of a second of edits and the latest selection change. If the disk refuses a write, Studio keeps the edits in memory, retries every second and says so in the status bar. Saving, closing and restarting for an update wait for every write. Choosing a different scene list with `-scene` normally takes precedence. To request the saved session even with automatic restore off, run this command with the original project path.

```sh
studio -project /path/to/project -recover
```

If a file has also changed on disk, check which kind of file Studio reports.

| File | What to do |
| --- | --- |
| Scene | Choose **1** for your value or **2** for the disk value. Hold **Ctrl** to choose for all fields. Saving resumes after the last choice. **Esc** postpones the decision. |
| Screen | Review the disk change. A second manual **Ctrl+S** confirms replacement. Autosave never confirms it. |
| Character preset | Studio stops the save and preserves both versions. Keep a copy of the disk version before reconciling changes. |

## Settings

Press **Ctrl+,** or click the **gear** to change your personal preferences across projects. Use [Project settings](#project-settings) to share values with a team.

Press **Ctrl+F** and type a term such as `zoom`. Use the arrows beside the results count to change pages. **Esc** clears the search, then closes the panel. **Reset section** restores the current group. **Reset all settings** restores all ten groups.

| Section | Controls |
| --- | --- |
| Appearance | Language (English or Portuguese), Studio, Midnight, Graphite or Contrast theme, accent colour, 80–200% interface scale, status hints and button shortcuts |
| Workspace | Hierarchy and inspector widths, project-relative paths, models and extension commands |
| Startup | Opening view, window dimensions, initial 3D camera distance and project folder in the title. Studio falls back to 3D if a view needs a file you haven't opened. |
| Viewport | Floor, 2D grid and axes, selection highlight and editor camera field of view |
| Navigation | Orbit speed and direction, zoom step, mouse wheel zoom and its direction |
| Editing | Snapping, grid spacing, movement step, drag editing and automatic framing. By default the grid follows the 25 cm move step. |
| Shortcuts | Assign F1–F12 to Play or Stop, Save All, Undo, Redo and Settings. Each function key serves one action. Standard Ctrl shortcuts stay available. |
| Saving & recovery | [Autosave](#save-your-work) every 15 seconds to 30 minutes, restore sessions, save on focus loss or before Play |
| Studio updates | [Release checks, idle restarts and live reload](#manage-updates) |
| Performance | Vertical sync, frame limit, preferred GPU, anti-aliasing and preview shadows. GPU selection depends on the hardware. |

In the 3D view the selection highlight is a line around the object, which stays faintly visible behind other objects. In a multiple selection the current object has the brighter line. Objects keep their own colours. Boxes that stand for entities without a mesh also turn green.

In **UI Design**, the names and tips of widgets stay in English in every language. So do messages of Go and of the graphics driver.

Most changes apply immediately. Startup and performance changes take effect on the next launch, except for preview shadows. Small windows reserve room for the viewport and adjust interface scale to keep the settings panel accessible.

Studio saves personal preferences in `Trogon/Studio/settings.json` under the operating system's user configuration directory. If a change cannot be saved, the previous preferences stay active.

### Manage updates

Open **Settings → Studio updates** to change the switches and timers. Installed copies follow [Studio releases](https://github.com/TrogonEngine/editor/releases) in their current major version independently of the SDK. Stable installations skip previews. Alpha installations can take both previews and stable releases.

| Option | Default behavior | What happens if you turn it off |
| --- | --- | --- |
| **Automatic updates** | Check at launch and hourly. Set the interval from 15 minutes to 24 hours. | Stop background checks and launch the original installation without loading staged builds. |
| **Restart when idle** | After one minute without input, switch to a prepared build. Set the delay from 15 seconds to 30 minutes. | Keep working until the next launch. |
| **Live reload** | Apply changes to [Studio colors and scripted extensions](studio/live.json) in the same window when only those files and release metadata change. | Ignore live project overrides and use full updates for releases. |

The status bar announces a pending restart. Studio waits for Play, auditions, drags, conflicts and unfinished look drafts to end. Before restarting, it saves all edited views **even with autosave off**, flushes the journals and records the session. The new window restores open scenes, selections, camera and active view.

Studio builds the published tag with the Go module proxy and checksum database. It stages the executable in `Trogon/Studio` under your user cache and checks its build information and SHA-256 digest before launch.

- Closing Studio cancels a build in progress. A failed download or build leaves the working version available.
- If saving, recording the session or starting the update fails, the current editor stays open.
- If the new build cannot open the session, Studio tries the original build once with automatic updates off.

| Command | Result |
| --- | --- |
| `studio -version` | Show which build would start, including a ready update. |
| `studio -check-update` | Check published releases without installing anything. |
| `studio -update` | Prepare an update now and exit. |

### Try live reload

Save this as `studio.live.json` at the root of an open project. Within a second, the status bar changes color and **Raise selection** appears under **Extensions**. Click it to move selected objects up, then press **Ctrl+Z** to undo the command.

```json
{
  "theme": {"status": "#1c5187", "accent": "#73e1c8"},
  "extensions": [
    {
      "id": "tools.raise",
      "label": "Raise selection",
      "script": [{"move": [0, 1, 0]}, {"snap": 0.25}]
    }
  ]
}
```

The file overrides the built-in settings. Delete it to restore them. Invalid changes leave the last working settings in place. Theme keys are `accent`, `selection`, `panel`, `status`, `text` and `muted`, each a six-digit RGB color. Personal themes and accents take precedence. Choose **Studio** and **Theme** to follow the live colors again.

Up to four tools can each run 32 steps. A step moves the selection in local XYZ coordinates or snaps it to a positive grid spacing. Scripts run only on a click. Native Go plugins and general-purpose code require a compiled update.

## Project settings

Press **Ctrl+.** or click the **gear** in the top bar. You can also choose **Project settings** in your personal settings panel. Studio keeps changes as a draft until you apply them.

1. Search with **Ctrl+F**. Click a choice to filter its values by name or use **−/+** to step through them. Star frequently used fields.
2. Choose **Modified** to find changes and **Review** to revert individual fields. **Reload** replaces the draft with the last saved values.
3. Choose **Apply** or **Ctrl+S** to save `trogon.project.json` in the project root. Commit this file to share defaults. Choose **Cancel** to discard the draft.

| Section | Controls |
| --- | --- |
| General | Project name, company, version and application ID |
| Maps & startup | Game map and the separate scenes, screen, character and preview language that Studio opens |
| Player window | Size, resizing, vertical sync and frame limit |
| Rendering | Quality preset, anti-aliasing, resolution scale, shadow size, sun cascades and video memory budget |
| [Modules](docs/project-settings.md#module-settings) | GPU memory ceiling, deferred deletion, frames in flight, allocation step, probe resolution, shader variants, occlusion culling and background warmup. Platform overrides apply across profiles. |
| Stage lighting | Preview background, sun color and direction, ambient light and shadow distance |
| Camera & floor | Elevation, initial heading, near clipping, grid spacing and 3D axes |
| Studio overrides | Workspace, Startup, Viewport, Navigation, Editing and Performance. **Inherit** follows your personal preference. |

Use [Profiles](docs/project-settings.md#save-and-compare-setups) to save, compare or load named setups. Open one with `studio -project /path/to/project -profile "Art review"`. Changes apply to that profile while project identity stays shared. [Presets](docs/project-settings.md#transfer-settings-between-projects) copy one group between projects.

Studio checks for disk changes before saving. The active scene stays open after **Apply**. Startup files change on the next normal launch. Automatic restarts wait for the panel to close. See [game integration](docs/project-settings.md#read-player-defaults-in-go) to use the player defaults with `project/launch`.

## Extend it

Start a custom editor with `studio.Run`. Plugins register [project settings pages](docs/project-settings.md#register-a-plugin-page) with `extension.Settings` and commands with `extension.Commands`. Commands appear under **Extensions** and operate on the document and selection.

To make a full-window tool, register an `extension.Workspace` with `extension.Workspaces(app)` during plugin Build. Each visit opens a panel with its own values, actions, optional interactive canvas and animation callback. Open **Extension workspaces** from the command search while editing a scene.

### Manage Go extensions

Open a project in standalone Studio, stop Play and press **Ctrl+Shift+P**. Choose **Manage Go extensions**. Use the Trogon Go fork and keep the SDK available to the builder. Review each plugin before building or opening it. Plugin code runs with the same access as Studio.

1. Choose **Add local plugin** and select the folder containing its `go.mod`, or use **Add GitHub plugin** with a full path such as `github.com/team/sketchpad@v1.2.3`. Studio rejects floating versions. The plugin package lives at the module root and exports `New() core.Plugin`.
2. Choose **Review and build**. Check the list, then select **Build Studio**. Go can download dependencies. Studio checks that the linked versions match your pins. You can cancel during compilation. A failed build leaves the current executable in place.
3. Choose **Save and reopen** to save the session and switch executables. Studio restores your tabs, selection and camera. Choose **Stay here** to keep editing in the current build. The new executable is available under **Installed builds**.

Select a plugin to **Change pinned version**, **Choose local copy** or **Remove from next build**. Removing the last plugin builds a clean Studio. **Reset to running build** discards list edits. To disable a linked plugin for one project, use [Project settings → Modules → Plugins](docs/project-settings.md#enable-or-disable-an-optional-studio-plugin).

**Rebuild Studio** compiles the current list again. For local development, choose **Reload on next change → Watch and reopen**. Studio waits for a stable save in a linked local module, rebuilds once, then reopens after three idle seconds with saved documents and Play stopped. Use **Manage Go extensions → Stop automatic reload** to cancel. Changes to Go source, native source, `go.mod` and `go.sum` are watched. Rebuild manually for embedded assets or changes outside those folders. Each reload starts a fresh process. A plugin's private in-memory state ends with the old process.

To roll back, choose **Installed builds**, select a saved build by date and ID, review its sources and choose **Save and reopen**. **Use this plugin list** copies the old inputs into the editor for another build. A local folder uses its current contents when rebuilt. **Show build folder** locates the executable for direct launches. **Delete saved build** removes an inactive build and keeps your source files. The user cache holds these builds outside the project. Opening a project never selects an executable for you.

### Build an extension from the command line

From the SDK root, create and test the native sketchpad example, then build a separate Studio executable. Use a new directory and output name.

```sh
go run ./cmd/studioext new ../sketchpad github.com/example/sketchpad
go run ./cmd/studioext test ../sketchpad
go run ./cmd/studioext install ./studio-sketch ../sketchpad
./studio-sketch -extension-report
./studio-sketch -project /path/to/game -scene scenes/main.scene
```

The generated module exports `New() core.Plugin`. Replace the example module path with your own repository path before publishing. Use the Trogon Go fork for these commands. When working from an engine checkout, the generated `go.work` points to that checkout. The executable records its linked plugin sources, including absolute paths for local modules. Check `-extension-report` before distributing the executable. As with any Go program, package initialization runs even for a report.

To install a trusted GitHub module, pass its Go path and full version in place of the local folder, for example `github.com/team/sketchpad@v1.2.3`. You can pass several modules or directories after the output name. The command uses the Go module download settings and builds a host with optional plugins. Plugin code runs in Studio with the same access as Studio. Review the code before testing or launching it.

For project tools that place objects, see [Record and replay placements](../../docs/guides/studio-tools.md#record-and-replay-placements).

- [Plugin tool example](examples/distribute)
- [Headless example](examples/minimal/README.md#headless-scene-edit) for editing, undo, Play and saving without a window
- [Waterworks tools](https://github.com/TrogonEngine/waterworks/tree/main/cmd/editor) for game-specific rules

### Test

Run the editor module tests from the repository root.

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
```

### Releases and license

Trogon is before 1.0. A release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).

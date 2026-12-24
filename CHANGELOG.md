# Changelog

## Unreleased

### Added

- Turn the 3D view by dragging with the right mouse button and pan it with the middle one
- Right-click menus on objects and on empty space, and one Add object menu with shapes, lights and terrain
- Rename, duplicate and delete objects in 3D, with everything under them
- Position, rotation and scale in the inspector, to type or drag
- Fly through the 3D view: hold the right mouse button and use **W A S D**, **Q** and **E**
- Axes in the corner of the 3D view, to look from the top, the front or any other side
- A view without perspective, with **O**
- Frame everything, with **Home** or **Shift+F**, or by right-clicking empty space
- Studio remembers the camera of each scene
- Saved views: keep camera positions of a scene and go back to them
- Copy, cut and paste objects with everything under them, also between open scenes. Links inside the copy follow the copy
- Drag a handle or an object with Alt or Shift to move a copy
- Drag from empty space to select what the box touches. Ctrl adds. A click on empty space selects nothing
- **Ctrl+A** selects every object that is not hidden or locked. During a search it selects what the search found
- Click the same place again to reach the object behind
- Scale one axis with the three scale handles, or all axes with the one in the middle
- With snapping on, turns land on 15 degrees and scales on tenths. Hold Ctrl during a drag to turn snapping off, or on if it is off
- Press End to put an object on the surface below it
- Align several objects or space them evenly from the right-click menu
- The hierarchy shows children under their parents. The arrow of a parent folds and unfolds it, and selecting a folded object in the view opens its parents
- Drag rows onto another object to make them its children, or to **Move to the top level**. They keep their place in the world
- Search the hierarchy by name, type or component with **Ctrl+F**
- The hierarchy scrolls with the mouse wheel and a scroll bar, and follows what you select in the view. The pages are gone
- Hide an object in the editor with the eye of its row, or protect it with the lock. Games still show hidden objects. A locked object cannot be clicked in the view, moved or deleted
- **Shift**+click selects a range of rows in the hierarchy
- Cameras, meshes, terrain, lights, groups and empty objects have their own icons in the hierarchy
- Group the selected objects with **Ctrl+G** and ungroup them with **Ctrl+Shift+G**, or from the right-click menu
- Every component of the selected object in the inspector, in one list that scrolls, with all fields editable
- Add component, with a searchable list
- Copy, paste, reset and remove a component from the menu on its section
- A small button that puts a changed value back to its default
- A colour picker with hue, saturation, brightness and alpha
- Sliders for the strength, range and angles of a light, and for the preview light of a character
- Tooltips that say what a field or a button does
- Rename an object by clicking its name at the top of the inspector
- Rigid bodies and joints can be added and edited in Studio
- Make a new scene with **Ctrl+Shift+N** and open one with **Ctrl+O**, without leaving Studio
- Tabs for the open scenes, with a mark on unsaved ones. Closing one asks to save, discard or keep it
- A start page with your recent projects, **Open folder** and **New project**. It shows when Studio starts without a project
- Find and run any command, also those of extensions, with **Ctrl+Shift+P**
- A list of all shortcuts on **?**, where you can change each one
- An undo history. Click a step to go back or forward to it
- Names and shortcuts of icon buttons when the pointer rests on them or the keyboard is on them
- A new scene starts with a floor, a cube and the sun, like a new project. The floor is darker, so the sun no longer turns it white
- A tour of five steps greets new users: turn the view, add an object, move it, change a value, press Play. Each step ends when you do it. Skip a step, close the tour, or start it again with **Show the tour** in the Studio menu
- Empty panels and an empty scene say what to do next
- A button, tab or menu row that is off says why, in its tip and in the status bar when you click it
- **Shortcut presets** give Studio the keys of Blender or Unity. You can still change each key
- Every panel has a **?** that opens its manual page in the browser. **Open the manual** is in the Studio menu
- UI Design: drag widgets from **Add** onto the canvas. A line and a label show where a dragged widget will land, inside a container or beside it
- UI Design: guides and distances while you drag, and an orange warning when text would cover other text
- UI Design: select several widgets with **Ctrl+click** or a box, and change, move or delete them together in one undo step
- UI Design: double-click a text to edit it on the canvas. For a translated text Studio names the language file
- UI Design: right-click menu to rename, copy, paste, duplicate, delete, put in a row or column, and bring forward or back
- UI Design: **Compare sizes** shows phone, tablet and desktop side by side and marks what does not fit
- UI Design: ready-made main, pause, settings and inventory menus made of normal widgets
- A problems list shows what is wrong in the open scene, in the assets and in Go code. Click a row to go there. The status bar shows the count
- A log panel shows the output of the game, of the Go build and of Studio, with a level filter, search, copy and clear
- Errors stay in the status bar until you dismiss them or fix the cause
- Play can pause and step one frame, also in the Go preview
- After Stop you can keep changes that were made during Play. Studio lists them, and the ones you choose become one undo step
- Play can start from the current view: the arrow beside Play has the choice
- The View menu can show colliders as lines, and the frame time with the draw calls
- The assets are a panel under the 3D, 2D and UI Design views. It stays open while you work. Drag its upper edge to change its height
- The assets panel shows folders and pictures of models, materials and images. Search by name, or show one kind of file
- Drag a model from the assets panel into the 3D view. A box shows where it will stand: on the floor, on the ground or against the object under the pointer
- Files dropped from the desktop onto the 3D view are imported and placed there
- **Apply** puts a material on the selected objects. You can also drag it onto an object
- Make folders, materials and scenes from the assets panel. Studio never writes over a file
- Before you delete a file, Studio lists the scenes, prefabs and assets that use it
- An import shows its progress. Files that fail are listed with the reason until you dismiss the list
- **Add object** has a **Camera**. While a camera is selected, a small picture shows what it sees. Click the picture to look through the camera
- Type in the **Add object** menu to search it
- UI Design: double-click a translated text, or press **Enter**, to edit it on the canvas. The text goes to the language file that shows, such as `locale/de.json`, and a label names that file. Undo and redo cover these edits
- Icons for lights, cameras and empty objects in the 3D and 2D views. Click one to select the object
- **Ctrl+Z** brings back an asset that was just deleted
- Type any number beside a **−** and a **+** button, also as a sum such as `1.5*2`. **Enter** applies it as one undo step, and a number out of range says what the field accepts
- **Make it solid** and **Make it fall** in the right-click menu give objects a collider and a body that fit. Play in Studio simulates 3D physics
- **Add object → Player** in 3D: walk with **W A S D**, jump with **Space**, look around with the right mouse button. **Tab** frees the view
- **Replace with** puts another model or prefab in the place of the selected objects
- **Repeat the last action** with **Shift+R**
- **Duplicate in a row or grid**, with number, distance and direction
- Paste only the position, rotation or scale of the copied object
- Rename several objects at once with **F2**. They get numbers
- **Select all with the same** mesh, material or component, and named selections
- Drag a light, a camera or a shape from the Add list into the view
- Copy objects from one Studio window and paste them in another
- The order of objects changes by dragging between rows of the hierarchy. A double-click on a row goes to the object
- The hierarchy has colour marks, prefabs in blue, a warning on rows with a problem, and buttons to fold and unfold everything
- Studio in Portuguese, under **Language** in the settings. Searches find the Portuguese words too
- The inspector shows the size of an object in metres. A new size changes the scale
- A drag shows how far it went beside the pointer. X, Y or Z starts a change along one axis; type a number, such as `X`, `2`, `Enter`
- The object under the pointer has an outline. A long press lists everything under the pointer
- The menu beside the snapping button sets the distance and the angle, and snaps corners and edges to other objects
- The ruler (`M`) measures between two points
- The view turns around the selected object. A setting turns this off
- Four views show the scene from the top, the front and the right. Work in the main view; click in the others to select
- The View menu has groups and a tick for what is on. New in it: plain colours, lines, only the selection, hide the panels, ruler, save a picture
- Point lights show their range, spot lights their cone and cameras their frame while selected
- The Perspective button is a small button beside the axes
- The settings leave the 3D scene in sight. Themes and accent colours are pictures
- Studio remembers the window size, the maximised state and the open panels of each project. The desktop still chooses the place of the window
- Drag scene tabs to change their order. Right-click a tab to close all others
- The question before closing says how many changes each file has
- The status line follows the selection
- A refused action says why near the pointer, not only in the status line
- Project settings has a **Go program** that Play builds and runs. Studio asks once per project folder whether you trust it, and never builds or runs it when a project opens
- **Build game** makes a folder with a game for Windows, Linux or macOS, shows the progress and opens the folder
- **New project** offers four starts: empty, 3D first person, 2D platformer and menu only. A card shows the next step
- The start page has three example projects. Studio copies them to a folder you choose
- New package `starter`: a game program for Studio projects in one line, `starter.Main()`
- **New screen** in UI Design and in the assets panel. A click on a screen or a character in the assets panel opens it. The UI Design and Character tabs offer a list of files
- **Save scene as**, **Duplicate scene** and **Start the game here**
- **New Go component** writes a component and its rule and opens the file
- Play says why nothing moves, hides the icons and the grid, fills the window, runs in slow motion, starts again with one key and shows chosen values
- **Fix** buttons for a body without a collider, several cameras or suns, and links to objects that are gone
- Make a prefab from the selected objects: right-click them and choose **Make a prefab**
- Drag a prefab from the assets into the 3D view to place a copy of it
- The inspector shows only the values that do something: a point light has no angles, a sphere no width
- Search for a value in the inspector with the magnifier at its top
- Keep a component on top of the inspector, from its **⋯** menu. The most used ones come first by themselves
- Change values during Play in the normal inspector. **Keep changes** offers them afterwards
- Lock the inspector to an object with the lock at its top, and select others meanwhile
- Go to the object that a value points to, with the arrow beside it
- Choose an object, a mesh or a material by pointing at it: click the pointer beside the value, then an object in the view or in the hierarchy. Esc cancels
- Pictures in the lists of meshes and materials
- Keep the proportions of a scale: with the lock beside **Scale**, one number changes all three
- The last eight colours in the colour picker, and a button that takes a colour from the 3D view
- Values of a prefab's copy that differ from the prefab are bold, with an arrow that takes them back
- Notes on objects. They are saved in the scene and the finished game does not load them
- Select several files in the assets panel with **Ctrl** or **Shift** and move, delete or place them together. Either all files move or none, and Studio names the file that stands in the way
- Drag files onto a folder, onto the folder list or onto a part of the path to move them. Scenes and materials that use them keep working
- **Ctrl+Z** takes back a move, a delete or a change of import settings right after it
- The assets panel shows the folders of the project at the left. In a narrow panel they are folded until you open them
- The assets panel shows small pictures, large pictures or a list with kind, size and date. Click a column to sort. Studio remembers it for you
- Play a sound from its tile in the assets panel. Click again to stop
- **Preview** turns a model on all sides before you place it
- **Import settings** changes how a picture, model, sky or sound is imported, and imports it again
- Technical files are hidden in the assets panel. **Show technical files** brings them back
- File names use two lines in the assets panel. The tip shows the whole path
- Mark files as favourites and find the last ones you used. Both lists are yours and are not saved in the project
- UI Design: choose the picture of an image from small previews. A picture from elsewhere in the project is copied beside the screen
- UI Design: choose what a button does from a list: open a screen, go back, start a scene, go on or quit
- UI Design: name colours and text styles with **Colours and texts** and change them once for all screens
- UI Design: turn selected widgets into a part that other screens can use, with **Make a reusable part**
- UI Design: lock and hide widgets in **Structure**
- UI Design: see a button as it looks at rest, under the pointer, pressed, with the focus and turned off
- UI Design: play a screen with the keyboard, the mouse or, on Linux, a gamepad. Marks show where the focus goes next, and buttons open other screens
- UI Design: **Play over the scene** runs the open scene under the screen, as the player sees it

### Changed

- The move handles show as soon as something is selected, and **R** rotates
- **F** frames the selected object at its size
- The inspector's Fields button is called Details
- A click that shakes by up to 3 points no longer moves an object
- The mouse wheel zooms by default, towards the point under the pointer
- Sums such as `1.5*2` work in every field where a number is typed, also in the 2D inspector and in the dialogue editor
- A number field starts with its value selected; the arrow keys, Home, End and Ctrl+C, X and V work in it
- Angles show in degrees in the 3D inspector
- With several objects selected, the inspector shows the components they share and changes all of them in one step
- `editor` without `-project` opens the start page and no longer the example project
- Without `-scene`, a project opens with the scenes that were open last
- The folder in the top bar opens scenes. The gear opens Project settings. Studio settings are in the menu beside it
- Camera, Effects and GPU passes moved from the status bar to the **View** menu at the top of the 3D view
- UI Design: **Text**, **Button** and **Image** are first in the **Add** list
- UI Design: the inspector uses everyday names, such as "Space between", and hides less used properties behind **Show more**. Files keep their words
- New objects without parts are called "Empty" and no longer "Marker"
- The buttons for move, rotate, scale, axes and snapping are in the 3D view, beside **View**, and no longer in the inspector
- Saved views open from the **View** menu. The status bar shows fewer hints
- **Details** is now **Asset sources and prop brush**, in the **⋯** menu of the inspector. **Gameplay graph** is there too
- Lights, cameras and empty objects have the full inspector in the 2D view, with angles in degrees
- New objects go to the end of the hierarchy, in the order you add them
- The grid lies at height 0, and a new object stands on it
- The 2D inspector and Play use the same number boxes, switches and lists as the 3D inspector
- The interface uses British spelling
- The first tile is called "Tile"

### Fixed

- Rolling the wheel away from you zooms in. It was the wrong way round
- Thin lines no longer show through a floor at the height of the grid
- A copy of "Cube 2" is called "Cube 3", not "Cube 2 2"
- UI Design: a new empty container has a size you can see and drop into
- UI Design: a new widget in a Stack looks for a place without text
- **Put on surface below** finds flat floors
- A file moved to a folder that comes earlier in the alphabet was reported as a copy and could not be placed until Studio was opened again

## v0.1.0 - 2026-12-21

### Added

- feat: add camera, material and effect editing and GPU inspection ([#67](https://github.com/TrogonEngine/editor/pull/67))

### Changed

- Import, preview, duplicate and delete assets in Studio ([#58](https://github.com/TrogonEngine/editor/pull/58))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.10...v0.1.0)

## v0.1.0-alpha.10 - 2026-12-21

### Added

- feat(studio): preview animation state machines with GPU skinning ([#65](https://github.com/TrogonEngine/editor/pull/65))

### Performance

- perf(studio): adopt incremental world extraction and resident GPU scenes ([#61](https://github.com/TrogonEngine/editor/pull/61))

### Changed

- build(studio): pick up retained scene and GPU deformation updates ([#64](https://github.com/TrogonEngine/editor/pull/64))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.9...v0.1.0-alpha.10)

## v0.1.0-alpha.9 - 2026-12-20

### Changed

- Use the resident renderer and reuse static views by default ([#60](https://github.com/TrogonEngine/editor/pull/60))
- Restore the published changelog heading for Studio release drafts ([#59](https://github.com/TrogonEngine/editor/pull/59))
- Configure global illumination, device profiles and audio in Studio ([#55](https://github.com/TrogonEngine/editor/pull/55))
- Expose ray queries and asset streaming in Studio and player settings ([#54](https://github.com/TrogonEngine/editor/pull/54))
- Connect Studio previews to game actions and expand character and project controls ([#53](https://github.com/TrogonEngine/editor/pull/53))
- Preserve document data during recovery, merging and workspace rebuilds ([#52](https://github.com/TrogonEngine/editor/pull/52))
- Connect Trogon Studio to the GitHub Pages guides ([#51](https://github.com/TrogonEngine/editor/pull/51))
- Expose Studio scene editing and extension commands ([#48](https://github.com/TrogonEngine/editor/pull/48))
- Add Studio character assembly and animation editing tools ([#49](https://github.com/TrogonEngine/editor/pull/49))
- Guide Studio users through a first scene, UI Design, settings and recovery ([#47](https://github.com/TrogonEngine/editor/pull/47))
- Add window controls and unsaved work confirmation, drag items directly in UI Design ([#45](https://github.com/TrogonEngine/editor/pull/45))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.8...v0.1.0-alpha.9)

## v0.1.0-alpha.8 - 2026-12-17

### Added

- feat(studio): preview responsive game screens across display scales ([#43](https://github.com/TrogonEngine/editor/pull/43))
- feat(studio): add game list widgets, project filters and preset transfer ([#42](https://github.com/TrogonEngine/editor/pull/42))
- feat(studio): register plugin settings and apply GPU limits per profile and platform ([#41](https://github.com/TrogonEngine/editor/pull/41))
- feat(studio): add named project profiles, change review and 3D preview settings ([#40](https://github.com/TrogonEngine/editor/pull/40))
- feat(studio): add shared project settings and inheritable workspace overrides ([#39](https://github.com/TrogonEngine/editor/pull/39))
- feat(studio): expand searchable workspace, input and display preferences ([#37](https://github.com/TrogonEngine/editor/pull/37))

### Changed

- Give Studio controls room and reorder menu and list entries in UI Design ([#44](https://github.com/TrogonEngine/editor/pull/44))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.7...v0.1.0-alpha.8)

## v0.1.0-alpha.7 - 2026-12-16

### Added

- feat(studio): add persistent settings and save all views before updates ([#35](https://github.com/TrogonEngine/editor/pull/35))
- feat(studio): hot reload tools and resume sessions automatically after updates ([#33](https://github.com/TrogonEngine/editor/pull/33))

### Changed

- test(studio): select the restored terrain by its stable ID ([#36](https://github.com/TrogonEngine/editor/pull/36))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.6...v0.1.0-alpha.7)

## v0.1.0-alpha.6 - 2026-12-16

### Added

- feat(studio): author a generated world ([#31](https://github.com/TrogonEngine/editor/pull/31))
- feat(studio): show and place models from the assets folder ([#30](https://github.com/TrogonEngine/editor/pull/30))
- feat(document): journal agent steps that add, remove or rebuild entities ([#27](https://github.com/TrogonEngine/editor/pull/27))
- feat(uiscreen): draw a screen file into a picture ([#26](https://github.com/TrogonEngine/editor/pull/26))
- feat(ui): show where agents work, with halos, names and a pause bar ([#24](https://github.com/TrogonEngine/editor/pull/24))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.5...v0.1.0-alpha.6)

## v0.1.0-alpha.5 - 2026-12-16

### Breaking changes

- feat(studio)!: a new look, one .screen editor and plugin commands ([#21](https://github.com/TrogonEngine/editor/pull/21))

### Added

- feat(ui): shape menu and HUD labels, and use the trogonengine module paths ([#20](https://github.com/TrogonEngine/editor/pull/20))
- feat(studio): draw Studio's UI on the GPU, and run plugin commands ([#22](https://github.com/TrogonEngine/editor/pull/22))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.4...v0.1.0-alpha.5)

## v0.1.0-alpha.4 - 2026-12-14

### Added

- feat: assemble, save and audition a digital human in Studio (CHARACTERS-04) ([#18](https://github.com/TrogonEngine/editor/pull/18))
- feat: reuse a worlds layout in 2D and 3D with locked rooms ([#17](https://github.com/TrogonEngine/editor/pull/17))
- feat: design Game UI screens on a live canvas in Studio ([#15](https://github.com/TrogonEngine/editor/pull/15))
- feat: author and play a 2D map in Studio with the inspector (NEXT-03) ([#13](https://github.com/TrogonEngine/editor/pull/13))
- feat: procedural graph panel with branch re-run, hand edits and one-step bake ([#12](https://github.com/TrogonEngine/editor/pull/12))
- feat: isolate Play from authored state and snap marker drags ([#11](https://github.com/TrogonEngine/editor/pull/11))

### Changed

- document: merge a workspace's added entities and undo them out of order ([#19](https://github.com/TrogonEngine/editor/pull/19))
- Recover an unsaved multi-scene edit after interruption (M4-02) ([#10](https://github.com/TrogonEngine/editor/pull/10))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.3...v0.1.0-alpha.4)

## v0.1.0-alpha.3 - 2026-12-14

### Changed

- Pin goffi b20c249, shader 7d50e35, gpu d54f583, platform d0c41e9 ([#9](https://github.com/TrogonEngine/editor/pull/9))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.2...v0.1.0-alpha.3)

## v0.1.0-alpha.2 - 2026-12-14

### Changed

- Pin the forks at their synced heads ([#8](https://github.com/TrogonEngine/editor/pull/8))

[Full comparison](https://github.com/TrogonEngine/editor/compare/v0.1.0-alpha.1...v0.1.0-alpha.2)

## v0.1.0-alpha.1 - 2026-12-13

- Edit scenes in Studio with crash recovery.

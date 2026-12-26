# Trogon · Authoring tools

[Roadmap and issue drafts](roadmap.md) · [Who owns what](repositories.md) · [Worlds example](https://github.com/TrogonEngine/trogon/tree/main/worlds)

**Trogon Studio** is the editor. Its code remains in `editor`. **Trogon Physics**, **Trogon Render** and **Trogon Agents** are the `physics`, `render` and `agents` folders.

The proposed integration demonstration is a village crossed by a road. The creator generates the terrain, pins a house by hand and changes the density of the trees. A character points the way to the house. The player talks to her and follows the objective on the HUD. An automated test confirms that the road is still clear after the change.

**What already works** in the four engine folders

| Folder | Runnable example at the repository root |
| --- | --- |
| [Procedural](https://github.com/TrogonEngine/trogon/tree/main/procedural) | `go test -run ExampleGraph_Walk ./procedural` evaluates a graph with negative coordinates |
| [Worlds](https://github.com/TrogonEngine/trogon/tree/main/worlds) | `go run ./worlds/cmd/worlds -seed 42` generates a terrain with a reserved passage |
| [Game UI](https://github.com/TrogonEngine/trogon/tree/main/gameui) | `go run ./gameui/examples/pause` tests focus, keyboard and pointer in a windowless menu |
| [Characters](https://github.com/TrogonEngine/trogon/tree/main/characters) | `go run ./characters/examples/dialogue` evaluates an expression and a viseme at different instants |

The village is an integration goal. Visual editing, importing character models and generating complete worlds remain on the roadmap.

## 1. Trogon Procedural · procedural generation graphs

In Procedural, each node transforms data. Worlds connects these nodes to generate terrain, distribute objects and reserve paths. Another project will be able to use the same mechanism to distribute objects in interiors or vary the vegetation in an area drawn by hand.

In the [prototype](https://github.com/TrogonEngine/trogon/blob/main/procedural/graph.go), each node has a stable name, ordered inputs and a function. The compiler validates the entire graph, rejects cycles and missing references and runs only what feeds the chosen outputs. A random sample depends on the seed, the node, the global coordinates and the channel. Changing the order in which cells are visited preserves the result. Renaming the identifier of a random node changes its sequence.

| Stage | What the creator will be able to do | How to verify |
| --- | --- | --- |
| PROCEDURAL-01 | Connect points, transforms, attributes, curves, surfaces and volumes in reusable subgraphs | Reuse a scatterer in the forest and on a bookcase. An incompatible connection identifies both pins |
| PROCEDURAL-02 | Regenerate only the affected area, with memory and time limits | Change the order of the regions and the number of workers. Compare IDs and results. Cancel without changing the scene |
| PROCEDURAL-03 | Inspect intermediate values, the cost of each node and differences in the scene before applying | Change a parameter, keep the house marked as manual and undo the whole apply operation in one step |
| PROCEDURAL-04 | Ask Codex or Claude Code for a variation within explicit limits | Compare the same list of seeds, show the worst regression and wait for approval. Test with local responses in CI |

The editor will keep the graph as a document. The preview will be disposable. On apply, a generated layer will record the origin of each instance. A manual edit will be able to pin an instance or exclude an area. The regression test must store the seed, the graph hash, the asset versions, the region and the first divergent node.

## 2. Trogon Worlds · terrain and maps

3D map generation starts with the topography and the gameplay constraints. Trees and rocks come in after the essential routes are reserved. The same logical design will be able to feed a 2D projection.

| Stage | Deliverable | Failure that must appear in the editor |
| --- | --- | --- |
| WORLDS-01 | Terrain in chunks, water, biomes, materials and levels of detail | Crack between chunks or discontinuous normal at the change of detail |
| WORLDS-02 | Roads, trails and points of interest with navigation | The seed produces a climb beyond the character's limit. Mark the cell and the rule responsible |
| WORLDS-03 | Modular interiors, sockets, doors and objectives | The key ended up behind its own door. Reject the proposal before modifying the scene |
| WORLDS-04 | Adapters for 2D tiles and 3D prefabs | A route no longer reaches the same objective in both projections |

The [runnable example](https://github.com/TrogonEngine/trogon/blob/main/worlds/cmd/worlds/main.go) uses a straight strip reserved at Z = 0. It does not yet handle slopes, bridges, collisions, mesh routes or loading around the player.

## 3. Trogon Game UI · interfaces for games

In Game UI, the creator will be able to assemble a HUD over a running scene, simulate different player states and test navigation without leaving the preview. Trogon already has contracts for panels, HUD, text and actions. The new designer must share the layout, scale and focus rules with the game.

| Stage | Deliverable | Proposed demonstration |
| --- | --- | --- |
| GAMEUI-01 | Component tree, anchors, margins, styles, observable data and typed events | A windowless test measures the HUD position and detects an invalid data reference |
| GAMEUI-02 | Palette and hierarchy on the left, canvas in the centre, properties on the right and preview at different resolutions | Drag a bar, bind it to the player's health, switch the language and check the bounds at 4:3, 16:9 and 21:9 |
| GAMEUI-03 | Timeline, transitions, focus, keyboard, controller and reduced motion | Closing the inventory returns focus to the game without triggering the confirm action again |
| GAMEUI-04 | Interactive components on 3D surfaces and on screen | A terminal behind a wall receives no clicks. The same component works on the HUD |

The [optional Game UI painter](https://github.com/TrogonEngine/trogon/tree/main/gameui/paint) uses the same frame that receives the clicks. It draws on an RGBA surface with the [shared Studio styles](https://github.com/TrogonEngine/ui/tree/main/style). The game chooses how to draw text and can register textures and CPU shaders. The visual designer and controls on 3D surfaces remain on the roadmap.

## 4. Trogon Characters · character creation and animation

The first goal is to create an editable character that walks, looks at the person they are talking to and plays a synchronised line of speech. Use an original or licensed character for the tests and record the provenance of each part.

| Stage | Deliverable | Verification |
| --- | --- | --- |
| CHARACTERS-01 | Import body, face, rig, facial morph targets, eyes, teeth, hair and clothing | Reimporting keeps names, IDs and sockets. An incompatible reference pose produces a diagnostic |
| CHARACTERS-02 | Adapt movements between proportions, combine expressions, blink, look and synchronise visemes | Pausing and seeking to a section of the speech keeps synchronisation within one animation frame |
| CHARACTERS-03 | Skin, eye and hair shading with scalable quality | Measure frame time and VRAM in close-up and crowd on the RTX. Visually review the transitions |
| CHARACTERS-04 | Face and body editor, clothes, hairstyles, expressions and dialogue preview | Save a character, reopen it and undo a change of clothes without duplicating the source meshes |

## Proposed sequence

1. Start with PROCEDURAL-01, GAMEUI-01 and CHARACTERS-01 in parallel. Each contract has its own minimal example.
2. Use PROCEDURAL-02 and WORLDS-01 to generate continuous terrain. Develop the UI canvas and the facial animation in their respective modules.
3. Integrate the graph editor and validate the village routes. Test the interface with keyboard and controller and review the captures of the character.
4. Allow agent suggestions in copies of the scene. Record the comparison, ask for approval and apply with undo. Waterworks remains an independent example.

Each proposal in the [roadmap](roadmap.md) points to the folder responsible. Worlds depends on Procedural. Game UI and Characters work separately.

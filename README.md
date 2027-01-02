# Trogon Engine

![A trogon watches a red train cross the river below the Waterworks dam at sunset.](docs/brand/trogon-waterworks.webp)

Build 2D and 3D games in Go. Start with a single frame, explore a playable demo or edit a scene in Trogon Studio. The engine, editor and command-line tools share one Go module.

[SDK folders](docs/guides/conventions.md) · [Engine guide](https://trogonengine.github.io/docs/guide/) · [Module directory](https://trogonengine.github.io/docs/modules/) · [Release notes](https://trogonengine.github.io/docs/changelogs/trogon/)

## Render your first frame

With Git and Go 1.27.1 installed, run these commands in a shell. The software renderer runs on the CPU without a display or a C compiler.

```sh
git clone https://github.com/TrogonEngine/trogon.git
cd trogon
CGO_ENABLED=0 go run ./cmd/headless -backend software -width 320 -height 180 -out cubes.png
```

Open `cubes.png` and [compare it with the reference image](https://trogonengine.github.io/docs/tutorials/headless/#check-the-image). On a desktop, run `CGO_ENABLED=0 go run ./cmd/window` to explore the scene.

## Faultlight cave

[![Sunlight moves across fractured limestone as the camera glides into Faultlight cave](docs/media/faultlight.gif)](docs/media/faultlight.mp4?raw=true)

[Download the five-second flythrough (720p MP4)](docs/media/faultlight.mp4?raw=true). We built the cave with [Poly Haven](https://polyhaven.com/models/nature) rock scans and verified the GLB with [Trogon’s asset baker](assets/GUIDE.md#gltf-support). Blender Cycles rendered the preview.

## Choose your next step

- [Build a 3D scene in Go](scene3d/README.md) or open a GLB on desktop and in the browser with the [viewer](examples/viewer).
- [Use the Studio authoring tools and Web and mobile exports](docs/guides/studio-tools.md).
- [Create a game](https://trogonengine.github.io/docs/trogon/getting-started/) and test its first route.
- [Edit a scene in Studio](https://trogonengine.github.io/docs/tutorials/studio/) or [play Waterworks](https://trogonengine.github.io/docs/tutorials/waterworks/).
- [Run the SDK demos](examples/README.md) for terrain, crowds and multiplayer.
- [Play Lantern](examples/lantern/README.md), a small complete 2D game with menus, six levels, sound and saves.
- [Play Pine Crossing](examples/expedition/README.md) in Studio and change its two workers while it runs.
- [Break the gate in Spillway](examples/spillway/README.md) to see a storm, a flood, floating debris and GPU fire in the local engine workspace.
- [Glide over Dunes](examples/dunes/README.md) to follow gusts across sweeping sand ridges and through shafts of sunlight.
- [Follow a guard](examples/guard/README.md) that hears, sees, chases and searches, driven by a behaviour tree in a JSON file.
- [Look at MaterialX materials](examples/materialx/README.md) from your own files before they go into a game.
- [Work on the engine](https://trogonengine.github.io/docs/trogon/modules/) and read the [contribution guide](CONTRIBUTING.md).

Before 1.0, APIs and file formats can change between releases. Check the [version policy](https://trogonengine.github.io/docs/trogon/versions/) before upgrading.

## Find your way

| Folders | What is there |
| --- | --- |
| [core](core), [mods](mods), [plugin](plugin) | The game loop, worlds, scripts, mods and plugins in other programs |
| [render](render), [effects](effects), [text](text) | Drawing, films, particles and text |
| [ui](ui) | Widgets, themes and [screen files](ui/docs/SCREENS.md) for Studio and games |
| [physics](physics), [navigation](navigation), [animation](animation), [posegraph](posegraph), [characters](characters), [ai](ai) | What moves and how it decides |
| [mixer](mixer), [audio drivers](mixer/drivers) | Playback, recording, mixing and spatial audio |
| [assets](assets), [procedural](procedural), [worlds](worlds) | Importing files and generating content |
| [netcode](netcode), [steam](steam) | Playing together and on Steam |
| [editor](editor), [agents](agents), [playtest](playtest), [diagnostics](diagnostics) | Studio, AI agents, replayed tests and measurements |
| [cmd](cmd), [examples](examples/README.md) | Command-line tools and programs to run and read |
| [headless](headless), [trogontest](trogontest), [internal](internal), [tools](tools), [packaging](packaging) | Support for tests, checks and releases |
| [docs](docs) | [Guides](docs/guides), [plans](docs/plans) and design records |

## License

[GNU General Public License, version 3](LICENSE). A game that you give to others with engine code in it must come with its source under the same license.

The [UI toolkit](ui/LICENSE), [styles](ui/style/LICENSE) and [audio drivers](mixer/drivers/LICENSE) retain their MIT notices.

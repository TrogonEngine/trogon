# Trogon Engine

![A trogon flies over Harbor’s waterfront market as sunlight breaks through the rain.](docs/brand/trogon-harbor.webp)

Build 2D and 3D games in Go. The engine, Trogon Studio and the command-line tools share one Go module.

[SDK folders](docs/guides/conventions.md) · [Engine guide](https://trogonengine.github.io/docs/guide/) · [Module directory](https://trogonengine.github.io/docs/modules/) · [Release notes](https://trogonengine.github.io/docs/changelogs/trogon/)

## Play the demos

- **[Trogon Flight](https://github.com/TrogonEngine/canopy-flight)** · Fly through the Serra do Mar rainforest. Change the weather as you glide over the canopy or watch thousands of birds turn together at sunset.
- **[Harbor](https://github.com/TrogonEngine/harbor)** · Walk from the beach to the waterfront market. Stop at the café, fruit stall and florist to see the rain clear over the quay.

## Render your first frame

With Git and Go 1.27.1 installed, run these commands in a shell. The software renderer runs on the CPU without a display or a C compiler.

```sh
git clone https://github.com/TrogonEngine/trogon.git
cd trogon
CGO_ENABLED=0 go run ./cmd/headless -backend software -width 320 -height 180 -out cubes.png
```

Open `cubes.png` and [compare it with the reference image](https://trogonengine.github.io/docs/tutorials/headless/#check-the-image). On a desktop, run `CGO_ENABLED=0 go run ./cmd/window` to explore the scene.

## Choose your next step

- [Create a game](https://trogonengine.github.io/docs/trogon/getting-started/) and test its first route.
- [Build a 3D scene in Go](graphics/scene3d/README.md) or [edit one in Studio](https://trogonengine.github.io/docs/tutorials/studio/).
- [Export your game for the web or mobile](docs/guides/studio-tools.md).
- [Work on the engine](https://trogonengine.github.io/docs/trogon/modules/) and read the [contribution guide](CONTRIBUTING.md).

Before 1.0, APIs and file formats can change between releases. Check the [version policy](https://trogonengine.github.io/docs/trogon/versions/) before upgrading.

## Find your way

The [folder guide](docs/guides/conventions.md) explains how to choose a package. Each area is a directory in this checkout.

| Area | Packages | Responsibilities |
| --- | --- | --- |
| `foundation/` | [core](foundation/core), [diagnostics](foundation/diagnostics) | Runtime, world storage, shared contracts and diagnostics |
| `content/` | [assets](content/assets), [mods](content/mods), [plugin](content/plugin) | Asset import, data mods and extension hosts |
| `simulation/` | [ai](simulation/ai), [navigation](simulation/navigation), [physics](simulation/physics) | Decisions, pathfinding and physics |
| `actors/` | [animation](actors/animation), [characters](actors/characters), [posegraph](actors/posegraph) | Animation, character assembly and shared poses |
| `environment/` | [procedural](environment/procedural), [worlds](environment/worlds) | Procedural graphs, world generation and terrain |
| `graphics/` | [effects](graphics/effects), [render](graphics/render), [scene3d](graphics/scene3d) | Effects, rendering and interactive scenes |
| `presentation/` | [motion](presentation/motion), [text](presentation/text), [ui](presentation/ui) | Motion graphics, typography, widgets and screen files |
| `audio/` | [mixer](audio/mixer), [audio3d](audio/audio3d), [drivers](audio/drivers) | Mixing, spatial sound and device I/O |
| `network/` | [netcode](network/netcode), [steam](network/steam) | Network sessions and Steam services |
| `tools/` | [agents](tools/agents), [editor](tools/editor) | Automation, agent tools and Studio |
| `testing/` | [headless](testing/headless), [playtest](testing/playtest), [trogontest](testing/trogontest) | Headless execution, scenarios and Go test helpers |

Run [commands](cmd) and [examples](examples/README.md) from the SDK root. See [tools](tools) for checks, [packaging](packaging) for releases and [docs](docs) for guides and design records.

## License

[GNU General Public License, version 3](LICENSE). A game that you give to others with engine code in it must come with its source under the same license.

The [UI toolkit](presentation/ui/LICENSE), [styles](presentation/ui/style/LICENSE) and [audio drivers](audio/drivers/LICENSE) retain their MIT notices.

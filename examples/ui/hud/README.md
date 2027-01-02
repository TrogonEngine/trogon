# A HUD of your own

A diver's HUD and its menus, made from scratch. Run it from the root of the repository:

```
go run ./cmd/uiscreen run ./examples/ui/hud
```

Then change a file and save it. Esc opens the menu, with the styles and the parts of the HUD to move.

## Where things are

| File | What it is | A saved change |
|---|---|---|
| `ui/hud.screen` | Which parts there are, and where | shows at once |
| `ui/Visor.screen`, `ui/Compass.screen`, `ui/Depth.screen` | A part each, made of shapes and texts | shows at once |
| `ui/night.style` | Colors of a style | shows at once |
| `look.go` | The style `visor`, with the brackets on its plates | shows in about two seconds |
| `sonar.go` | A widget that files cannot describe | shows in about two seconds |
| `dive.go` | The values that the HUD shows | shows in about two seconds |
| `view.go` | The window, its keys and a picture of the sea in place of a game | shows in about two seconds |

For the last four, the game is built again while the old one goes on, and the new one takes over where that is: see `save` and `load` in `main.go`, and package [hot](../../../presentation/ui/hot).

## Make a part

1. Draw it in a vector program, and copy the attribute `d` of its path from the SVG file.
2. Make a file for it, such as `ui/Tank.screen`. The name of the file is the name of the widget.

   ```qml
   Stack {
       property value
       Shape { path: "M10 10 H70 L60 150 H20 Z"; viewBox: [80, 160]; color: halo }
       Shape { path: "M10 10 H70 L60 150 H20 Z"; viewBox: [80, 160]; color: primary; value: value; from: bottom; low: 0.2 }
   }
   ```

3. Use it in `ui/hud.screen`, inside `Hud`. With an `id`, the player can move it.

   ```qml
   Tank { id: tank; value: dive.air; anchor: bottomLeft }
   ```

`dive.air` is a value of the program. Add others to `data` in `dive.go`.

Colors by name, such as `primary` and `halo`, are those of the style, so the part fits into all of them.

## Make a widget in Go

Do it for what files cannot say: a list of things at places of their own, or something that moves by itself. Copy `sonar.go`:

- `Props` are what files can set. Give it one for each number and color that you want to try out, as files show a change at once.
- `Size` is how large it is if the file does not say it.
- `Draw` paints it. `primitives.DrawShape` draws paths, and `p.Time()` moves it.
- `library.Register` in `main.go` gives it to the files.

## Make a style

Start from one of package `game`, change its colors, and use `Custom` for the rest, as `visor` in `look.go` does. A file `*.style` with `"base": "visor"` changes the colors without code.

More is in [docs/SCREENS.md](../../../presentation/ui/docs/SCREENS.md).

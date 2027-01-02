# Lantern: a small complete game

You are a keeper with a lantern. Catch every firefly in six dark rooms and leave through the gate. The shades see your light from afar.

```sh
CGO_ENABLED=0 go run ./examples/lantern
```

| | Keyboard | Controller |
| --- | --- | --- |
| Walk, move in a menu | **W A S D** or the arrows | Left stick or the cross |
| Cover the lantern | Hold **Space** or **Shift** | Hold the bottom button or the right trigger |
| Choose | **Enter**, **Space** or **Shift** | Bottom button |
| Pause, go back | **Escape** | Right button or Start |

With the lantern covered you walk slowly and see little, but a shade notices you only from two metres instead of seven. Oil burns only while the lantern shines. When it runs out you go on in the dark.

Progress and best times are saved after each level. `-saves-dir DIR` keeps them elsewhere, `-level 3` starts at a level, `-seconds 60` ends the game after a minute and `-mute` starts without sound.

## What to look at

| File | Shows |
| --- | --- |
| [rules](rules/rules.go) | The game without pictures, in whole numbers, so that a run is the same everywhere |
| [rules/levels.go](rules/levels.go) | The levels as text. Change one, or add your own |
| [game.go](game.go) | Menus, input from the keyboard and controllers, and saves |
| [view.go](view.go) | A 2D scene with lights and shadows, a camera, and movement that is smooth on any screen |
| [panel.go](panel.go) | Text and menus over the scene, painted only when something changed |
| [sound.go](sound.go) | Sounds and music made in code, through the mixer |

The pictures are painted [in code](art.go) too, so the game is one file to give away:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o lantern ./examples/lantern
```

## Let an agent play

```sh
go run -tags agentapi ./examples/lantern -agent /tmp/lantern              # in the window, for you to watch
go run -tags agentapi ./examples/lantern -agent /tmp/lantern -no-window   # the rules alone, at full speed
```

Then [connect your agent](../../authoring/agents/GUIDE.md#let-an-agent-play-your-game). It starts like a new player and leaves your own progress alone. [agents.go](agents.go) tells it only what the screen shows, so it has to find the shades like you do. An agent played the two runs in [testdata/plays](testdata/plays), and each test run plays them again.

## Tests

```sh
go test ./examples/lantern/...
```

A bot plays every level to the end, against the shades. After a change to a level this tells whether it can still be won. Other tests play the game from the title to the next day's "Continue", and compare a lit room with a dark one. To look at the pictures, draw them on the GPU:

```sh
mkdir -p pictures
GOD3_GFX_BACKEND=vulkan LANTERN_PICTURES=$PWD/pictures go test -count=1 -run Pictures ./examples/lantern
```

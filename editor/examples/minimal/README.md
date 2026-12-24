# Minimal project

## Design a game screen

From the editor module root, run `go run ./cmd/studio -project examples/minimal`. Choose **UI Design** or press **U** to open [Expedition](screens/lists.screen). Press **F5** to select a destination and a supply. Press **Esc** to stop, then use the **hud.screen** tab to see the HUD. The [screen guide](../../docs/screens.md) explains how to add lists and wire them to game data.

Open [trail.screen](screens/trail.screen) for the Field guide. At 1280 × 720, change the DPI selector from 100% to 150% or 200% to watch the cards reflow. Select **gear** in the inspector to adjust the minimum cell width or maximum column count.

Open [waypoint.screen](screens/waypoint.screen) for a Relative layout. Select **name** to position the Moon Bay title against the camp label. Select **waypoint** to adjust the whole card’s margin and padding in the **Spacing** section.

## Headless scene edit

Run from the editor module root. The example copies the marker scene, moves the marker, tests undo and redo, simulates one tick, then saves and reopens the copy.

```sh
CGO_ENABLED=0 go run ./examples/minimal -project ./examples/minimal
CGO_ENABLED=0 go test ./project ./examples/minimal
```

`Scene.Play` clones the unsaved world. Destroy the clone after Play and close the document before shutting down the app.

# Character Studio

The stage shows a project's characters as the engine draws them, and plays their motions and lines. Parts are uploaded once. Each frame sends joint matrices and morph weights to the GPU, so skinning, morphs, lights and shadows run there.

![The stage with Ana running](images/character-studio.png)

```sh
CGO_ENABLED=0 go run ./cmd/editor -project examples/cast -character characters/ana.character
```

Press **C**. The stage never edits a preset. Choose **Build** or press **E** to change parts, rig, poses and dialogue, and **Esc** to return.

## Choose a character

The panel lists every `.character` file in the project, under **Main** or **Minor**. Click a card to open it. Save or undo your changes first: Studio refuses to leave unsaved edits behind.

- Presets with the same `id` are versions of one character. **V1** and **V2** switch between them and **A / B** shows two side by side in the same motion.
- **Compare**, then a card, puts another character beside this one.
- **Pose** opens the [body keys](characters.md#edit-body-keys) of the selected line in Build.
- Looks recolor materials. Each group has a row, such as **Eyes** or **Outfit**. The choice lasts for the session and is baked into an export.
- **Side glance** turns the eyes without moving the head. It needs the eye joints that [gaze](character-preview.md#what-the-preview-reads) uses.
- **Pose front** and **Pose profile** show the bind pose for reference.

## Frame the view

Drag to orbit, hold **Shift** to pan and scroll to zoom. **Body**, **Face** and **Legs** frame a region. **Front**, **¾**, **Left**, **Right** and **Back** turn the camera, and **Spin** keeps it turning.

The light menu offers two studios and the outdoor looks from the scene view. The button beside it removes the backdrop. **Quality** set to **Auto** drops ambient occlusion and then shadows if the preview stays below 27 frames per second for three seconds.

## Play

- **Presets** has motions, expressions and lines. Motions are sorted by name into **Walks & runs**, **Idles** and **Gestures**. Each source file is a set.
- **Speech** follows a line's mouth shapes while it plays.
- **Performance** combines a motion, an expression and a line.

The bar below has the transport, speed, loop, sound and a timeline to drag. Speech is audible at 1x only. Press **/** for all shortcuts.

Motions come from glTF files in the project's `animations` folder and from the worn parts. A clip appears when the skeleton has every joint that it moves. See [Import motion](characters.md#import-motion) for the accepted formats.

## Save a picture or a model

**Save PNG** writes the view without controls to `captures/`, up to 3840 pixels wide.

**Export GLB** writes `exports/<id>.glb`: the worn parts on one skeleton in the preset's base pose, the chosen looks, every motion that fits and every line with its face and body, sampled at 30 frames per second. Speech audio is not included, because glTF has no place for it. Neither command replaces an existing file.

## Preset fields

| Field | Holds |
| --- | --- |
| `title` | The name on the card. Without it the card shows the ID |
| `group` | `main`, the default, or `minor` |
| `version` | Tells presets of one ID apart, from 1 |
| `looks` | A list of `group`, `name` and `colors`, which maps glTF material names to `#rrggbb` |

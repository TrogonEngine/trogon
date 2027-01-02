# Preview a skinned character

Run Studio from the editor repository.

```sh
CGO_ENABLED=0 go run ./cmd/studio -project character/testdata -scene level.scene -character mesh.character
```

Press **C** to see Beacon, the sample robot, on the [stage](character-studio.md), then **E** to build. **M** chooses a morph and **−/+** changes its weight. A click on the weight lets you type it, and the same works for every number in the Character view. Try **blink** or **smile**, then undo with **Ctrl+Z**. Press **F5** to audition the greeting, **Space** to pause, **Left/Right** to step one authored frame and **Home** to rewind. The mouth, brows, head and hips follow the same cursor. The bind pose sets the framing once, so the camera stays still as joints move.

Press **R** to [adjust the base pose and rig slots](characters.md#edit-the-rig). Select a joint on the model and adjust its position or rotation across all lines. Choose [Edit skeleton](characters.md#edit-the-skeleton) to rename or reparent joints and change their rest transforms.

To edit body proportions, select **head** on Beacon. Under **Base pose**, use **Length** or **−/+** to move the joint along its original direction from its parent. Each step adds or removes 5% of the rest length. A change from 100% to 105% extends Beacon’s neck by 0.03 model units. On a humanoid rig, choose the elbow to adjust an upper arm or the knee to adjust a thigh. Each side is independent.

Press **0** to restore 100% while keeping rotations and sideways corrections. **Reset joint** clears all base corrections for that joint. **Ctrl+Z** undoes one step and **Ctrl+S** saves the offsets in the character preset. The source mesh stays untouched. Length is available for non-root joints with a shared, nonzero local rest translation across parts. A schematic preview cannot show the deformation.

Press **I** to [import a motion clip](characters.md#import-motion). Try **Look around** with **F5** to see the head turn while Beacon speaks.

Press **K** to [edit joint rotations](characters.md#edit-body-keys) on the selected line. Use **Page Down** to jump to the next authored key.

Press **F** to [edit speech, gaze, blinks and expression keys](characters.md#edit-face-keys).

## Inspect the mesh

Press **O** or choose **Inspect mesh** in the inspector. Choose **Profile** to look across the character or **Back** to see the reverse side. **Q/E** orbit in 15° steps and **W/S** tilt in 10° steps. **−/+** zoom out and in while the camera panel is open. The orthographic distance ranges from 12.5% to 400% of the original framing. Halving it doubles the size on screen.

Choose a slot on the left and click **Part** to center the part worn in that slot. For Beacon try **Head**. To follow a joint, use the **Joint** stepper and click **Focus joint**. The target follows the animated joint origin or the center of the deformed part during playback. The rig markers use the same projection. The camera returns to the character center if a swap or edit removes the target.

Press **0** in the camera panel to restore the original front view, distance and center. Press **O** again to return to morph controls. The view lasts for the session and never enters the character preset, scene or undo history. Use **Ctrl+Enter** and **Tab** to reach the camera controls from the keyboard.

## Adjust preview lighting

With a mesh visible, press **H** to switch between morphs and lighting. Try **Side** to see which way the head turns, or **Front** to inspect a mouth shape. **Back** moves the key behind the model. **Default** restores the original upper-left light and 45% ambient fill.

**Yaw** moves the key around the character in 10° steps. **Pitch** moves it up or down in 5° steps. With both angles at zero the key faces the model from the camera. **Ambient** changes the fill by five percentage points per step. A fixed rim light helps show the silhouette.

Lighting works in the clip picker, during playback and while paused. Close the body or face timeline before pressing **H**. The settings last for this session and leave the preset, source assets and scene unchanged. Materials marked `KHR_materials_unlit` keep their base colors under every light.

## What the preview reads

Studio loads only the mesh nodes selected by the [character preset](characters.md). Each source must match the file digest recorded during assembly. A swap or undo replaces the cached assembly. Previewing never writes to the glTF.

- Use a self-contained glTF or GLB with triangle primitives. Supply positions and optional indices. A material can supply a base color factor and texture. Parts without a material use the part color.
- Use `JOINTS_0` and `WEIGHTS_0` for up to four influences per vertex. Studio applies named position morphs before skinning. Each joint uses its posed world transform and inverse bind matrix. A rigid attachment follows the transform chain above its mesh node.
- Body keys rotate named joints after base-pose and clip adjustments. Gaze offsets the `head` joint and the eye joints named `eye.L` and `eye.R` or `leftEye` and `rightEye`.

## Base color textures

Embed a PNG or JPEG as a base64 data URI or a buffer view. Set `pbrMetallicRoughness.baseColorTexture` and supply the matching `TEXCOORD_n` attribute on the primitive. The default set is `TEXCOORD_0`. UVs start at the upper left and can use floats or normalized unsigned bytes or shorts. Studio applies the scale, rotation, offset and `texCoord` of `KHR_texture_transform`, as the import does. A part has one set of UVs here, so the transform of its first texture also places its other maps.

Studio multiplies the texture by the base color factor in linear color space. Each sampler axis can repeat, mirror or clamp to the edge. The software preview honors them. The engine repeats textures and filters them with mipmaps.

For cutouts such as eyelashes, use `alphaMode: "MASK"`. Pixels whose combined alpha falls below `alphaCutoff` (default 0.5) leave the geometry behind them visible.

For translucent surfaces such as tinted glasses, use `alphaMode: "BLEND"`. Studio multiplies the base color factor’s alpha by the texture’s alpha. Without a texture, only the factor sets opacity. Opaque surfaces and solid portions of masks block layers behind them. The engine sorts translucent parts from back to front.

## Limits

The engine draws the preview on the GPU with an orthographic camera facing the front by default. It shows both sides of each triangle, vertex colors, and normal, metallic-roughness, occlusion and emissive maps that use the same coordinates as the base color. A part can use up to 128 joints and 16 active morphs. Shadows are outside this view; the [stage](character-studio.md) has shadows. Without a renderer, such as in tests, a software preview shows base colors only.

A **Schematic preview** warning identifies the source and cause when available. For example, `mesh/guide.gltf: Chassis: triangles 500400 / 500000` means adding that primitive would exceed the shared triangle limit by 400. Reduce geometry in the source export or change a part. A frame that exceeds a drawing limit can recover after zooming out, rotating, advancing the pose or resizing the panel. Preview failures leave the slot selection intact.

The schematic view remains available automatically for unsupported or missing geometry, including the unweighted triangles in `guide.character`. Preview limits include 500,000 vertices, 500,000 triangles, 4 million position deltas 16,384 nodes across all sources, 4,096 joints per skin and a 12 megapixel panel with sides up to 8,192 pixels. The rasterizer counts pixels in clipped triangle bounding boxes. The frame budget is the greater of 8 million samples and 32 times the panel pixel count. The transparent pass uses the remaining budget up to 24 million samples. Transparent surfaces can contribute up to 32 layers per pixel and 2,097,152 visible fragments per frame. Each translucent surface covering a pixel counts as one fragment unless opaque depth hides it or its alpha is zero.

Studio decodes each referenced image once per assembly. The maximum image dimensions are 4096 × 4096 and each image can contain up to 16 MiB of compressed data. The combined budget is 128 images, 16,777,216 decoded pixels and 32 MiB of compressed data. External images, malformed textures, missing UV sets and images over budget trigger the schematic fallback.

Run `go test ./studio -run 'Test(Mesh|DigitalHuman)'` to check the character fixtures, embedded glTF and GLB textures, wrapping, alpha masking, intersecting translucent surfaces, depth ordering, lighting controls, skin weights, morph and joint motion, image caching, undo and seeking.

## Save expressions and frame a portrait

With the morph controls open and playback stopped, press **Ctrl+1**, **Ctrl+2** or **Ctrl+3** to store an expression. Press the corresponding number to recall it. Undo restores the previous edit. Save the character to keep the three slots across sessions. Expressions include the morphs on the worn head and face, including zero weights, leaving clothing and other independent morphs alone.

Press **O** and then **P** to frame the head and face. Portrait framing follows those parts through movement. Press **0** to reset the camera. The camera choice stays local to the current session.

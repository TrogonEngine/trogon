# Edit a motion clip in Studio

Use [Body keys](characters.md#edit-body-keys) to adjust the translation, rotation or scale of a joint in an imported clip. Edits live in the character preset. The source glTF or GLB stays unchanged.

## Adjust the sample hop

From the editor checkout, run Studio with the sample character.

```sh
go run ./cmd/studio -project character/testdata -scene level.scene -character mesh.character
```

1. Press **C** to open Character and **I** to choose a clip. Select **Little hop** on the **greet** line and press **Enter** to apply it.
2. Press **K** for Body keys. Select **Hips · Translation** under **Imported motion**. Inside Body keys, **I** jumps to the next imported track, useful on a long list of joints.
3. Press **Page Down** twice to reach the key at 375 ms. Increase **Y** to lift the hips by 1 cm per click. The mesh updates immediately.
4. Press **I** for **Hips · Scale**. Increase **Y** to stretch the hips along their local Y axis. Each step changes the multiplier by 0.05. A value of 1 uses the original bind scale.
5. Press **F5** to audition the line on a copy. Stop with **F5** to return to the same track and time. Use **Ctrl+Z** or **Ctrl+Y** to undo or redo, **Ctrl+S** to save and **Esc** to leave Body keys.

## Work with keyframes

Click a key or use **Page Up** and **Page Down** to visit the original times, including keys between frames. **Left** and **Right** step by the line's frame rate. **Enter** inserts a key at the sampled value. Changing an axis adds a key when the cursor is between keys.

**Move earlier** and **Move later** shift a key to an adjacent frame. The destination must be empty. **Delete** leaves at least one key per imported channel. A key beyond the line's end is retained. Extend the dialogue to reach it.

Translation is an offset in the parent coordinate system, measured in metres. Scale multiplies the joint's bind scale per axis. **Linear** channels interpolate the values between keys. **Step** channels hold the previous value until the next key. Editing preserves that interpolation mode.

## Edit a rotation and compare layers

1. Apply **Little hop** on the greet line, open **K** and select **Head**. Press **R** for the embedded head rotation. Use **Page Down** to visit the first key after zero.
2. Click **Yaw +** to turn one degree. The edit preserves the original fractional tick. A step between keys inserts a key at the sampled rotation.
3. Press **B** to hide the additive body tracks, then press it again to compare. Both modes keep the base pose, imported clip, facial motion and gaze. **F5** uses the same choice while this timeline is open. The switch leaves all keys, the playhead and the journal unchanged.
4. Select **Hips** and press **R**. Little hop has no hips rotation, so this adds a channel at the rest pose. **Ctrl+Z** removes the new channel in one step.

On any joint in a line with a motion clip, **T**, **R** and **S** select translation, rotation and scale. If a channel is missing, the button reads **Add** and creates a linear track with one key at tick zero. The starting values are zero translation, identity rotation and unit scale. **I** cycles the embedded channels. To edit the additive layer, select the joint above **Imported motion**.

The inspector uses degrees in local yaw, pitch and roll order. Pitch ranges from −90° to 90°. At either pole, yaw includes the equivalent roll. The preset stores unit XYZW quaternions. Neighboring orientations use consistent signs and linear rotation tracks take the short arc. A turn from 179° to −179° passes through 180°. A zero quaternion is invalid. Click an angle to type it.

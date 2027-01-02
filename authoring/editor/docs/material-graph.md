# Material graph in Studio

Select a mesh with a PBR `.material` asset, click **⋯** in the Inspector, open **Asset sources and prop brush** and choose **Material graph**. Studio previews the selected mesh in bind pose when it is loaded, with a sphere as a fallback. Use **Preview sphere** or **Preview selection** to switch. The footer reports UV and normal issues and estimates density at 1024 px. Source texture previews are uncompressed and capped at 1024 px. Use the texture slot and file buttons, then **Assign** to edit a binding.

1. Click the surface channel to cycle to the one you want to edit. **Add** a parameter. Its starting value comes from that channel. Adjust the value and click **Connect**.
2. Choose a function in the left panel and add it. Its inputs initially use the selected node. Cycle an input to change its source. The editor skips cycles. Connect the function output to as many channels or function inputs as needed.
3. Choose **New** to make a material instance. Adjusting a parameter now overrides it only for this instance. **Inherit master** removes the override. **Switch** cycles between the master and the instances.
4. Save the active selection. The asset baker folds constants into material values and compiles spatial expressions into the PBR pixel shader. Only the selected variant ships in that asset. The source retains the graph and all overrides. Undo and redo work before saving.

The scalar functions include mix, invert, square, smoothstep, min, max, multiply and add. The source supports 128 nodes and 64 variants. Colours use linear RGB. This panel works on the PBR source. The [browser editor](https://github.com/TrogonEngine/trogon/tree/main/graphics/render/docs/materialgraph) also exports custom unlit WGSL for separate shader registration.

## Projection and lighting

Use **Triplanar** for world-aligned projection or **Relief** for parallax from the red channel of the metallic/roughness texture. **Break tiling** blends offset copies, **Scale** changes the repeat rate and **Detail** adds fine normals. **Toon** applies stepped brightness with rim darkening. **Rotate light** helps check moving highlights.

The cinematic camera preview cycles through five built-in lighting presets and Radiance `.hdr` files below the project's `assets` directory. The panorama must be 2:1. This selector changes preview lighting only. Camera files retain their camera and grading settings.

## Thin film

**Thin film** in the left panel adds the colours of soap, oil or heat-tinted metal, which change with the viewing angle. Set the strength, the film's thickness in nanometres and its index of refraction. Thickness changes the hue. A higher index gives stronger colours. A dark or metallic surface shows them best. Choose **Thin film** again to remove it.

## Paint props

Select one mesh in the 3D scene, click **⋯** in the Inspector, open **Asset sources and prop brush** and enable **Paint props**. Choose a radius of 1.5, 3 or 6 metres. Click the ground to place a group of six props with varied scale and rotation. The brush copies the mesh, material and tint. It excludes scripts, child objects and physics. One undo removes one stamp. Choose **Stop painting** to resume normal selection.

## Install the starter materials

From the editor module, run the following with your project's path.

```sh
go run ./cmd/finishes -out /path/to/project/assets/finishes -size 512
```

The exporter creates eight editable materials with base colour, packed height/roughness/metallic and tangent normal textures. It generates unique asset IDs and refuses an existing destination. When copying a set, keep its `.meta` files beside the sources. Use the same IDs for the life of any scene that references them.

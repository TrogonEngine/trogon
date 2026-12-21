# Material graph in Studio

Select a mesh with a PBR `.material` asset, open **Fields** and choose **Material graph**. Studio draws a sphere using the viewport renderer. It previews the shader factors under a rotatable light. The sphere omits texture maps. Saving preserves texture references on the source material.

1. Click the surface channel to cycle to the one you want to edit. **Add** a parameter. Its starting value comes from that channel. Adjust the value and click **Connect**.
2. Choose a function in the left panel and add it. Its inputs initially use the selected node. Cycle an input to change its source. The editor skips cycles. Connect the function output to as many channels or function inputs as needed.
3. Choose **New** to make a material instance. Adjusting a parameter now overrides it only for this instance. **Inherit master** removes the override. **Switch** cycles between the master and the instances.
4. Save the active selection. The asset baker evaluates the graph into the ordinary material uniform values. Only the selected variant ships in that asset. The source retains the graph and all overrides. Undo and redo work before saving.

The scalar functions include mix, invert, square, smoothstep, min, max, multiply and add. The source supports 128 nodes and 64 variants. Colours use linear RGB. This panel works on the PBR source. The [browser editor](https://github.com/TrogonEngine/render/tree/main/docs/materialgraph) also exports custom unlit WGSL for separate shader registration.

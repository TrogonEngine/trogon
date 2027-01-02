# Regenerates blender-crate.glb, the M2 exit gate's Blender model:
#
#   blender -b --factory-startup --python plugins/assets/bake/testdata/blender-crate.py
#
# A 1 m crate standing on the origin, with two materials (a red top, the
# other faces pale wood: one mesh, two submeshes), and a thin pillar
# parented to it with one blue material.
import bpy, os

bpy.ops.wm.read_factory_settings(use_empty=True)

def material(name, rgba, roughness):
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    bsdf = m.node_tree.nodes["Principled BSDF"]
    bsdf.inputs["Base Color"].default_value = rgba
    bsdf.inputs["Roughness"].default_value = roughness
    bsdf.inputs["Metallic"].default_value = 0.0
    return m

wood = material("Wood", (0.8, 0.65, 0.45, 1), 0.7)
paint = material("RedPaint", (0.8, 0.05, 0.04, 1), 0.4)
blue = material("Blue", (0.05, 0.15, 0.8, 1), 0.5)

bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 0.5))
crate = bpy.context.active_object
crate.name = "Crate"
crate.data.materials.append(wood)
crate.data.materials.append(paint)
for p in crate.data.polygons:  # Blender is Z up: the top face's normal is +Z
    p.material_index = 1 if p.normal.z > 0.9 else 0

bpy.ops.mesh.primitive_cylinder_add(vertices=16, radius=0.1, depth=1, location=(0.3, 0.3, 1.5))
pillar = bpy.context.active_object
pillar.name = "Pillar"
pillar.data.materials.append(blue)
pillar.parent = crate
pillar.matrix_parent_inverse = crate.matrix_world.inverted()

out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "blender-crate.glb")
bpy.ops.export_scene.gltf(filepath=out, export_format="GLB", export_yup=True, export_apply=False,
                          export_materials="EXPORT", export_cameras=False, export_lights=False)

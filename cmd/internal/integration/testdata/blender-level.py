# Regenerates blender-level.glb, the level TestPhysicsBlenderLevel walks:
#
#   blender -b --factory-startup --python cmd/internal/integration/testdata/blender-level.py
#
# Blender is Z up; the glTF export is Y up, with glTF z = -(Blender y).
# Three lanes run along +X, each 2 m wide:
#
#   glTF z = -2: a 30 degree ramp from x = 2 to 6 (top 2.31 m), then a drop
#   glTF z =  0: five 0.25 m steps from x = 2, then a platform to x = 5.2
#   glTF z = +2: a 60 degree ramp from x = 2 (too steep to climb)
#
# A 16 m ground (a grid, so a character crosses many triangle edges) lies
# under them, and a wall closes the lanes at x = 7: one quad whose face
# looks away from the lanes, so only a double-sided collider stops a
# character there. Object transforms are kept (export_apply=False): the
# ground is scaled, the wall rotated, the ramps moved.
import bpy, bmesh, math, os

bpy.ops.wm.read_factory_settings(use_empty=True)

def mesh_object(name, verts, faces, location):
    me = bpy.data.meshes.new(name)
    me.from_pydata(verts, [], faces)
    bm = bmesh.new()
    bm.from_mesh(me)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    bm.to_mesh(me)
    bm.free()
    ob = bpy.data.objects.new(name, me)
    ob.location = location
    bpy.context.collection.objects.link(ob)
    return ob

def wedge(name, run, rise, y0, y1, location):
    # Rises along +X from height 0 at x = 0 to rise at x = run.
    v = [(0, y0, 0), (run, y0, 0), (run, y0, rise), (0, y1, 0), (run, y1, 0), (run, y1, rise)]
    f = [(0, 1, 2), (3, 5, 4), (0, 3, 4, 1), (1, 4, 5, 2), (0, 2, 5, 3)]
    return mesh_object(name, v, f, location)

bpy.ops.mesh.primitive_grid_add(x_subdivisions=8, y_subdivisions=8, size=2, location=(0, 0, 0))
ground = bpy.context.active_object
ground.name = "Ground"
ground.scale = (8, 8, 1)

wedge("Ramp30", 4, 4 * math.tan(math.radians(30)), 1, 3, (2, 0, 0))
wedge("Ramp60", 1.5, 1.5 * math.tan(math.radians(60)), -3, -1, (2, 0, 0))

steps = []
for i in range(5):
    top = 0.25 * (i + 1)
    run = 0.4 if i < 4 else 1.6  # the last step is the platform
    bpy.ops.mesh.primitive_cube_add(size=1, location=(2 + 0.4 * i + run / 2, 0, top / 2))
    s = bpy.context.active_object
    s.scale = (run, 2, top)
    steps.append(s)
bpy.ops.object.select_all(action="DESELECT")
for s in steps:
    s.select_set(True)
bpy.context.view_layer.objects.active = steps[0]
bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
bpy.ops.object.join()
bpy.context.active_object.name = "Stairs"

bpy.ops.mesh.primitive_plane_add(size=1, location=(7, 0, 1.5))
wall = bpy.context.active_object
wall.name = "Wall"
wall.scale = (3, 8, 1)  # local X becomes world Z after the rotation
wall.rotation_euler = (0, math.radians(90), 0)  # the face's normal turns to +X, away from the lanes

out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "blender-level.glb")
bpy.ops.export_scene.gltf(filepath=out, export_format="GLB", export_yup=True, export_apply=False,
                          export_materials="NONE", export_cameras=False, export_lights=False)

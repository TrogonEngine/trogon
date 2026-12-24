# Makes blender.abc: blender -b --factory-startup --python blender.py -- blender.abc
import bpy, math, sys
out = sys.argv[sys.argv.index("--")+1]
bpy.ops.wm.read_factory_settings(use_empty=True)
s = bpy.context.scene
s.render.fps = 24
s.frame_start, s.frame_end = 1, 25
# A flag: a grid of quads that waves, with UVs.
bpy.ops.mesh.primitive_grid_add(x_subdivisions=12, y_subdivisions=8, size=2, rotation=(math.pi/2,0,0), location=(0,0,1.5))
f = bpy.context.object; f.name = "flag"
f.shape_key_add(name="Basis")
for k in range(4):
    sk = f.shape_key_add(name="w%d"%k)
    for i, v in enumerate(f.data.vertices):
        sk.data[i].co.z = (v.co.x+1)*.15*math.sin(v.co.x*4 - k*math.pi/2)
for fr in range(1, 26):
    s.frame_set(fr)
    ph = (fr-1)/24*4
    for k in range(4):
        w = max(0, 1-min(abs(ph-k), abs(ph-k-4), abs(ph-k+4)))
        sk = f.data.shape_keys.key_blocks["w%d"%k]; sk.value = w; sk.keyframe_insert("value", frame=fr)
for p in f.data.polygons: p.use_smooth = True
# A box that turns about and moves under an empty, with flat faces.
e = bpy.data.objects.new("arm", None); bpy.context.collection.objects.link(e)
bpy.ops.mesh.primitive_cube_add(size=.5, location=(1.5,0,0)); b = bpy.context.object; b.name="box"; b.parent = e
for fr, a in ((1,0),(25,math.pi)):
    e.rotation_euler = (0,0,a); e.keyframe_insert("rotation_euler", frame=fr)
bpy.ops.wm.alembic_export(filepath=out, start=1, end=25, export_custom_properties=False, face_sets=True)

# Rebuild with blender -b -noaudio --factory-startup --python-exit-code 1 -P koi.py
# Generates an original rigid + skinned test scene. The world-space samples
# come from Blender's evaluated mesh before the FBX exporter runs.
import json
from math import sin, cos, pi
from pathlib import Path
from tempfile import TemporaryDirectory

import bpy
from mathutils import Vector

root = Path(__file__).resolve().parent
bpy.ops.wm.read_factory_settings(use_empty=True)
scene = bpy.context.scene
scene.name = "Swim"
scene.render.fps = 24
scene.frame_start, scene.frame_end = 1, 49
scene.render.resolution_x, scene.render.resolution_y = 1600, 1000

def paint(name, color):
    m = bpy.data.materials.new(name)
    bsdf = m.node_tree.nodes.get("Principled BSDF")
    bsdf.inputs["Base Color"].default_value = (*color, 1)
    bsdf.inputs["Roughness"].default_value = .36
    return m

def add(name, data):
    o = bpy.data.objects.new(name, data)
    scene.collection.objects.link(o)
    return o

scales = paint("Porcelain", (1, 1, 1))
gold = paint("Tangerine", (1, .23, .035))
ink = paint("Ink", (.008, .02, .038))
pearl = paint("Pearl", (1, .93, .68))
pixels = []
for y in range(64):
    for x in range(128):
        v = x + 3*sin(.25*y) + 2*sin(.52*y)
        rgb = (.96, .9, .71)
        if v < 31 or 49 < v < 75 or 92 < v < 103:
            rgb = (1, .085 + .06*sin(y*.16), .014)
        if 32 < v < 45 and abs(y-46) < 7 or (v-80)**2 + (y-12)**2 < 46:
            rgb = (.018, .044, .065)
        pixels.extend((*rgb, 1))
image = bpy.data.images.new("Glaze", 128, 64, alpha=False)
image.pixels[:] = pixels
tex = scales.node_tree.nodes.new("ShaderNodeTexImage")
tex.image = image
scales.node_tree.links.new(tex.outputs[0], scales.node_tree.nodes.get("Principled BSDF").inputs["Base Color"])

# Rings around X. The fins use their own material on the same skinned mesh.
rings = [(-1.38, .055, .08), (-1.27, .24, .24), (-1.05, .355, .39),
         (-.74, .44, .49), (-.35, .48, .54), (.05, .425, .475),
         (.38, .31, .36), (.68, .19, .25), (.94, .09, .155), (1.03, .05, .09)]
N = 20
verts, faces, uvs = [], [], []
for i, (x, ry, rz) in enumerate(rings):
    for j in range(N):
        a = j*2*pi/N
        verts.append((x, ry*cos(a), rz*sin(a)))
        if i:
            u, v = (i-1)/(len(rings)-1), i/(len(rings)-1)
            a, b = j/N, (j+1)/N
            lo, hi = (i-1)*N, i*N
            k = (j+1)%N
            faces.append((lo+j, lo+k, hi+k, hi+j))
            uvs.append([(u,a), (u,b), (v,b), (v,a)])
faces.extend([list(reversed(range(N))), list(range(len(verts)-N, len(verts)))])
body_parts = len(faces)

def fin(a, b, c, d):
    i = len(verts)
    verts.extend([a,b,c,d])
    faces.extend([(i,i+1,i+2), (i,i+3,i+1), (i+1,i+3,i+2), (i,i+2,i+3)])

for side in (-1, 1):
    fin((.82, -.07*side, 0), (.82, .07*side, 0),
        (1.64, 0, .59*side), (1.44, 0, 0))
    fin((-.7, .37*side, -.07), (-.28, .32*side, -.22),
        (.08, .90*side, -.38), (-.19, .59*side, -.18))
crest = len(verts)+2
fin((-.66, -.06, .44), (-.66,.06,.44), (.12, 0, .69), (.47,0,.29))
mesh = bpy.data.meshes.new("Koi")
mesh.from_pydata(verts, [], faces)
body = add("Koi", mesh)
mesh.materials.append(scales)
mesh.materials.append(gold)
uv = mesh.uv_layers.new()
for i, p in enumerate(mesh.polygons):
    p.material_index = int(i >= body_parts)
    p.use_smooth = i < body_parts-2
    if i < len(uvs):
        for ix, co in zip(p.loop_indices, uvs[i]):
            uv.data[ix].uv = co
import bmesh
bm = bmesh.new()
bm.from_mesh(mesh)
bmesh.ops.recalc_face_normals(bm, faces=list(bm.faces))
bm.to_mesh(mesh)
bm.free()
body.shape_key_add(name="Basis")
fan = body.shape_key_add(name="Fan")
fan.data[crest].co.z += .32

rig = add("Spine", bpy.data.armatures.new("Spine"))
bpy.context.view_layer.objects.active = rig
bpy.ops.object.mode_set(mode="EDIT")
parent = None
for name, start, end in [("Body", -1.28, .22), ("Tail", .22, 1.52)]:
    bone = rig.data.edit_bones.new(name)
    bone.head, bone.tail, bone.parent = (start, 0, 0), (end, 0, 0), parent
    parent = bone
bpy.ops.object.mode_set(mode="OBJECT")
body.parent = rig
body.modifiers.new("Bend", "ARMATURE").object = rig
base, tail = [body.vertex_groups.new(name=n) for n in ("Body", "Tail")]
for i, (x, y, z) in enumerate(verts):
    w = min(1, max(0, (x-.1)*1.6))
    if w < 1: base.add([i], 1-w, "REPLACE")
    if w > 0: tail.add([i], w, "REPLACE")
for name, x, y, z, size, mat in [
    ("Eye", -1, .346, .11, .126, pearl),
    ("Iris", -1.034, .415, .124, .083, ink),
    ("Spark", -1.062, .483, .155, .022, pearl)]:
    bpy.ops.mesh.primitive_uv_sphere_add(segments=16, ring_count=10, radius=size)
    obj = bpy.context.object
    obj.name = obj.data.name = name
    obj.location, obj.parent = (x, -y, z), rig
    obj.data.materials.append(mat)
    for p in obj.data.polygons: p.use_smooth = True
    other = add(name+" far", obj.data)
    other.location, other.parent = (x, y, z), rig

swing = rig.pose.bones["Tail"]
swing.rotation_mode = "XYZ"
for f in range(1, 50):
    t = (f-1)*pi/24
    swing.rotation_euler.z = .57*sin(t)
    swing.keyframe_insert("rotation_euler", frame=f)
    rig.location.z = .12*sin(2*t)
    rig.keyframe_insert("location", frame=f)
    fan.value = .5-.5*cos(t)
    fan.keyframe_insert("value", frame=f)

cam = add("Reef", bpy.data.cameras.new("Reef"))
cam.location = (-2.35, -5.12, 1.9)
cam.rotation_euler = (Vector((0,0,.05))-cam.location).to_track_quat("-Z","Y").to_euler()
cam.data.lens = 53
scene.camera = cam
sun = add("Sun", bpy.data.lights.new("Sun", "SUN"))
sun.rotation_euler = (.3, -.35, -.4)
sun.data.energy = .7
poses = []
for frame in (1, 7, 13, 25, 37, 49):
    scene.frame_set(frame)
    evaluated = body.evaluated_get(bpy.context.evaluated_depsgraph_get())
    points = []
    for i in (0, 45, 125, 163, 202, 210, crest):
        x,y,z = evaluated.matrix_world @ evaluated.data.vertices[i].co
        points.append((x,z,-y))
    poses.append(dict(time=(frame-1)/24, points=points))
(root/"koi.json").write_text(json.dumps(poses, indent=2)+"\n")
scene.frame_set(1)
with TemporaryDirectory() as folder:
    image.filepath_raw = str(Path(folder)/"glaze.png")
    image.file_format = "PNG"
    image.save()
    bpy.ops.export_scene.fbx(filepath=str(root/"koi.fbx"), add_leaf_bones=False,
        path_mode="COPY", embed_textures=True, use_mesh_modifiers=False,
        bake_anim_use_all_actions=False, bake_anim_use_nla_strips=False,
        bake_anim_simplify_factor=0, apply_scale_options="FBX_SCALE_ALL")

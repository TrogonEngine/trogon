"""Exports the open Blender file as the .glb that Trogon imports.

The add-on and the background worker of package link both use this module, so
saving in Blender and converting the saved file give the same result.
"""

import hashlib
import json
import os
import struct

import bpy

ID = "trogon_id"


def output(source):
    """The .glb of a source file: crate.blend gives crate.blend.glb."""
    return source + ".glb"


def _hash(text):
    return hashlib.sha256(text.encode("utf-8", "surrogatepass")).hexdigest()[:16]


def assign_ids():
    """Gives every mesh and material an ID that it keeps when it is renamed.

    The first ID comes from the name, so a file that was never saved with the
    add-on gets the same ones each time. Blender copies the ID with the
    datablock: the one whose name made it keeps it, or else the first.
    """
    for kind, blocks in (("mesh", bpy.data.meshes), ("material", bpy.data.materials)):
        used = {}
        blocks = sorted((b for b in blocks if b.library is None), key=lambda b: b.name)
        for b in blocks:
            if isinstance(b.get(ID), str) and b[ID] and (b[ID] not in used or b[ID] == _hash(kind + ":" + b.name)):
                used[b[ID]] = b
        for b in blocks:
            if used.get(b.get(ID)) is b:
                continue
            n, new = 0, _hash(kind + ":" + b.name)
            while new in used:
                n += 1
                new = _hash("%s:%s:%d" % (kind, b.name, n))
            b[ID] = new
            used[new] = b


def dependencies():
    """The files the open one reads: images, linked .blend files, caches."""
    paths = {os.path.realpath(p) for p in bpy.utils.blend_paths(absolute=True, packed=False)}
    return sorted(p for p in paths if os.path.isfile(p))


def _finish(data):
    """Names the images and the repeated meshes of a .glb."""
    magic, version, _ = struct.unpack_from("<III", data, 0)
    size, kind = struct.unpack_from("<II", data, 12)
    if magic != 0x46546C67 or version != 2 or kind != 0x4E4F534A:
        raise RuntimeError("Blender did not write a .glb")
    doc = json.loads(data[20 : 20 + size])
    users = {}
    for node in doc.get("nodes", []):
        if "mesh" in node:
            users.setdefault(node["mesh"], node.get("name", ""))
    # Objects that share a mesh but not their modifiers export one each.
    used = set()
    for i, mesh in enumerate(doc.get("meshes", [])):
        extras = mesh.get("extras") or {}
        if ID in extras and extras[ID] in used:
            extras[ID] = _hash(extras[ID] + ":" + users.get(i, ""))
        if ID in extras:
            if extras[ID] in used:
                del extras[ID]
            else:
                used.add(extras[ID])
    names = [image.get("name", "") for image in doc.get("images", [])]
    for image, name in zip(doc.get("images", []), names):
        if name and names.count(name) == 1:
            image.setdefault("extras", {})[ID] = _hash("image:" + name)
    text = json.dumps(doc, separators=(",", ":"), ensure_ascii=False).encode()
    text += b" " * (-len(text) % 4)
    rest = data[20 + size :]
    return struct.pack("<IIIII", magic, 2, 20 + len(text) + len(rest), len(text), kind) + text + rest


def export(target):
    """Writes the open file to target, and returns warnings.

    The file appears whole or not at all, and is left alone when nothing
    changed, so a running game reloads only what is new.
    """
    warnings = []
    assign_ids()
    apply = True
    meshes = [o for o in bpy.context.scene.objects if o.type == "MESH" and not o.hide_render]
    if any(o.data.shape_keys for o in meshes):
        apply = False
        loose = sorted(o.name for o in meshes if any(m.show_viewport and m.type != "ARMATURE" for m in o.modifiers))
        if loose:
            warnings.append("shape keys in the file: modifiers not applied on " + ", ".join(loose))
    folder, name = os.path.split(target)
    os.makedirs(folder, exist_ok=True)
    temp = os.path.join(folder, ".%s.%d.glb" % (name, os.getpid()))
    try:
        bpy.ops.export_scene.gltf(
            filepath=temp,
            export_format="GLB",
            export_yup=True,
            export_apply=apply,
            export_extras=True,
            export_cameras=False,
            export_lights=False,
            export_animations=bool(bpy.data.actions),
            use_renderable=True,
            check_existing=False,
        )
        with open(temp, "rb") as f:
            data = _finish(f.read())
        try:
            with open(target, "rb") as f:
                if f.read() == data:
                    return warnings
        except FileNotFoundError:
            pass
        with open(temp, "wb") as f:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())
        os.replace(temp, target)
    finally:
        if os.path.exists(temp):
            os.remove(temp)
    return warnings

"""Converts files for package link in one Blender process.

Reads one JSON request a line from standard input, {"in": path, "out": path},
and answers each with one line that starts with MARK. Everything else Blender
prints is noise.
"""

import json
import os
import sys
import traceback

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import bpy
from trogon_link import export as exporter

MARK = "\x1etrogon "

IMPORT = {
    ".fbx": "fbx_import",
    ".obj": "obj_import",
    ".stl": "stl_import",
    ".ply": "ply_import",
    ".abc": "alembic_import",
    ".usd": "usd_import",
    ".usda": "usd_import",
    ".usdc": "usd_import",
    ".usdz": "usd_import",
}


def convert(request):
    source, ext = request["in"], os.path.splitext(request["in"])[1].lower()
    if ext == ".blend":
        bpy.ops.wm.open_mainfile(filepath=source, load_ui=False, use_scripts=False)
    else:
        bpy.ops.wm.read_factory_settings(use_empty=True)
        getattr(bpy.ops.wm, IMPORT[ext])(filepath=source)
        if not bpy.context.scene.objects:
            raise RuntimeError("Blender found nothing to import in the file")
    warnings = exporter.export(request["out"])
    deps = [p for p in exporter.dependencies() if p != os.path.realpath(source)]
    if ext == ".obj" and os.path.isfile(source[:-4] + ".mtl"):
        deps.append(os.path.realpath(source[:-4] + ".mtl"))
    return {"warnings": warnings, "deps": deps}


def main():
    print(MARK + json.dumps({"ready": bpy.app.version_string}), flush=True)
    for line in sys.stdin:
        try:
            reply = convert(json.loads(line))
        except Exception as err:
            traceback.print_exc()
            reply = {"error": str(err).strip() or type(err).__name__}
        print("\n" + MARK + json.dumps(reply), flush=True)


main()

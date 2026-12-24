"""Sends the open file to a running Trogon game or editor."""

bl_info = {
    "name": "Trogon Link",
    "author": "Trogon",
    "version": (0, 1, 0),
    "blender": (4, 2, 0),
    "location": "3D Viewport > Sidebar > Trogon",
    "description": "Exports to a Trogon project on save, or while you edit",
    "category": "Import-Export",
}

import os
import time

import bpy
from bpy.app.handlers import persistent

from . import export as exporter

QUIET = 0.3  # seconds without a change before a live export

_state = {"changed": 0.0, "busy": False, "status": ""}


def _target(scene):
    source = bpy.data.filepath
    if not source:
        return ""
    folder = scene.trogon_folder
    if folder:
        return exporter.output(os.path.join(os.path.abspath(bpy.path.abspath(folder)), os.path.basename(source)))
    return exporter.output(source)


def _send(scene):
    """Exports, and returns an error text or ""."""
    target = _target(scene)
    if not target:
        return "Save the file first"
    _state["busy"] = True
    start = time.monotonic()
    try:
        warnings = exporter.export(target)
    except Exception as err:  # shown in the panel; the file is still saved
        _state["status"] = "Failed: %s" % err
        return str(err)
    finally:
        # Exporting evaluates the scene, which reports changes of its own.
        _state["changed"], _state["busy"] = 0.0, False
    _state["status"] = "%s in %.2f s" % (os.path.basename(target), time.monotonic() - start)
    for text in warnings:
        print("Trogon:", text)
        _state["status"] += " (%s)" % text
    return ""


class TROGON_OT_send(bpy.types.Operator):
    bl_idname = "trogon.send"
    bl_label = "Send to Trogon"
    bl_description = "Export now, and again each time the file is saved"

    @classmethod
    def poll(cls, context):
        return context.mode == "OBJECT" and bool(bpy.data.filepath)

    def execute(self, context):
        context.scene.trogon_linked = True
        err = _send(context.scene)
        if err:
            self.report({"ERROR"}, err)
            return {"CANCELLED"}
        self.report({"INFO"}, _state["status"])
        return {"FINISHED"}


class TROGON_PT_link(bpy.types.Panel):
    bl_label = "Trogon"
    bl_space_type = "VIEW_3D"
    bl_region_type = "UI"
    bl_category = "Trogon"

    def draw(self, context):
        col = self.layout.column()
        if not bpy.data.filepath:
            col.label(text="Save the file first")
        col.operator("trogon.send", icon="EXPORT")
        col.prop(context.scene, "trogon_linked")
        row = col.row()
        row.enabled = context.scene.trogon_linked
        row.prop(context.scene, "trogon_live")
        col.prop(context.scene, "trogon_folder")
        if _state["status"]:
            col.label(text=_state["status"])


@persistent
def _before_save(*_):
    if any(s.trogon_linked for s in bpy.data.scenes):
        exporter.assign_ids()


@persistent
def _after_save(*_):
    scene = bpy.context.scene
    if scene.trogon_linked:
        _send(scene)


@persistent
def _after_change(scene, depsgraph):
    if _state["busy"] or not scene.trogon_live or not scene.trogon_linked:
        return
    # Selecting and looking around are updates too, but change nothing.
    if any(u.is_updated_geometry or u.is_updated_transform or u.is_updated_shading for u in depsgraph.updates):
        _state["changed"] = time.monotonic()


@persistent
def _tick():
    changed = _state["changed"]
    if changed and time.monotonic() - changed >= QUIET:
        # Edit mode keeps its changes to itself until it ends.
        if bpy.context.mode == "OBJECT" and bpy.data.filepath:
            _send(bpy.context.scene)
    return 0.1


_classes = (TROGON_OT_send, TROGON_PT_link)
_handlers = (
    (bpy.app.handlers.save_pre, _before_save),
    (bpy.app.handlers.save_post, _after_save),
    (bpy.app.handlers.depsgraph_update_post, _after_change),
)


def register():
    for c in _classes:
        bpy.utils.register_class(c)
    bpy.types.Scene.trogon_linked = bpy.props.BoolProperty(name="Export on save", description="Export each time the file is saved")
    bpy.types.Scene.trogon_live = bpy.props.BoolProperty(name="Live", description="Also export shortly after each change in Object Mode, without saving")
    bpy.types.Scene.trogon_folder = bpy.props.StringProperty(name="Folder", subtype="DIR_PATH", description="Where to export. Empty is beside the file")
    for handlers, fn in _handlers:
        handlers.append(fn)
    bpy.app.timers.register(_tick, persistent=True)


def unregister():
    if bpy.app.timers.is_registered(_tick):
        bpy.app.timers.unregister(_tick)
    for handlers, fn in _handlers:
        handlers.remove(fn)
    del bpy.types.Scene.trogon_linked, bpy.types.Scene.trogon_live, bpy.types.Scene.trogon_folder
    for c in reversed(_classes):
        bpy.utils.unregister_class(c)

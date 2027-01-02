"""Installs the add-on in the user's Blender: -- <zip>."""

import sys

import bpy

path = sys.argv[sys.argv.index("--") + 1]
bpy.ops.preferences.addon_install(filepath=path, overwrite=True)
bpy.ops.preferences.addon_enable(module="trogon_link")
bpy.ops.wm.save_userpref()

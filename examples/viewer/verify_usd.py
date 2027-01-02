"""Check browser exports against the source at one second with OpenUSD 26.11.

Run after smoke.cjs with the output directory as the only argument.
"""
import json
from pathlib import Path
import struct
import sys
from zipfile import ZipFile, ZIP_STORED

from pxr import Gf, Usd, UsdGeom, UsdShade, UsdValidation


def offsets(path):
    result = {}
    with ZipFile(path) as package, path.open("rb") as data:
        assert package.testzip() is None
        for entry in package.infolist():
            data.seek(entry.header_offset)
            header = data.read(30)
            assert header[:4] == b"PK\x03\x04"
            assert entry.compress_type == ZIP_STORED and not entry.flag_bits & 9
            offset = data.tell() + sum(struct.unpack_from("<HH", header, 26))
            assert offset % 64 == 0, entry.filename
            result[entry.filename] = offset
    return result


def source_corners(stage):
    # Trogon expands indexed face-varying UVs. Compare each original face
    # corner, including repeated positions along the seams, in Y-up metres.
    cache = UsdGeom.XformCache(Usd.TimeCode(stage.GetTimeCodesPerSecond()))
    assert UsdGeom.GetStageUpAxis(stage) == "Z"
    unit = UsdGeom.GetStageMetersPerUnit(stage)
    rings = {}
    for prim in stage.Traverse():
        if not prim.IsA(UsdGeom.Mesh):
            continue
        mesh = UsdGeom.Mesh(prim)
        matrix = cache.GetLocalToWorldTransform(prim)
        points = []
        for pt in mesh.GetPointsAttr().Get():
            x, y, z = matrix.Transform(Gf.Vec3d(pt))
            points.append(Gf.Vec3d(x, z, -y) * unit)
        key = prim.GetParent().GetName(), prim.GetName()
        rings[key] = [points[i] for i in mesh.GetFaceVertexIndicesAttr().Get()]
    assert len(rings) == 6
    return rings


def check(path, context, rings):
    stage = Usd.Stage.Open(str(path))
    issues = context.Validate(stage)
    assert not issues, [issue.GetErrorAsString() for issue in issues]
    assert stage.GetDefaultPrim().GetPath() == "/Scene"
    assert UsdGeom.GetStageUpAxis(stage) == "Y"
    assert UsdGeom.GetStageMetersPerUnit(stage) == 1
    packed = path.suffix == ".usdz"
    cache = UsdGeom.XformCache()
    found = set()
    meshes = triangles = corners = maps = cameras = 0
    max_error = 0
    for prim in stage.Traverse():
        if prim.IsA(UsdGeom.Camera):
            cameras += 1
            assert prim.GetDisplayName() == "Portrait"
        if prim.HasAttribute("inputs:file"):
            assert prim.GetAttribute("inputs:file").Get().resolvedPath
            maps += 1
        if not prim.IsA(UsdGeom.Mesh):
            continue
        meshes += 1
        mesh = UsdGeom.Mesh(prim)
        assert UsdShade.MaterialBindingAPI(prim).ComputeBoundMaterial()[0]
        counts = mesh.GetFaceVertexCountsAttr().Get()
        assert set(counts) == {3}
        triangles += len(counts)
        parent = prim.GetParent()
        name = prim.GetDisplayName()
        while parent and parent.GetDisplayName() == name:
            parent = parent.GetParent()
        key = parent.GetDisplayName(), name
        if key not in rings:
            continue
        assert key not in found
        found.add(key)
        matrix = cache.GetLocalToWorldTransform(prim)
        for pt, target in zip(mesh.GetPointsAttr().Get(), rings[key], strict=True):
            error = (matrix.Transform(Gf.Vec3d(pt)) - target).GetLength()
            assert error < 1e-5, (key, error)
            max_error = max(error, max_error)
            corners += 1
    assert (meshes, triangles, cameras, maps) == (14, 7808, 1, int(packed))
    assert found == rings.keys() and corners == 6912
    return dict(file=path.name, issues=len(issues), meshes=meshes, triangles=triangles,
                cameras=cameras, resolvedTextures=maps, cornersCompared=corners,
                maxErrorMeters=max_error, packageOffsets=offsets(path) if packed else {})


if __name__ == "__main__":
    out = Path(sys.argv[1]).resolve()
    source = Path(__file__).resolve().parents[2] / "graphics/scene3d/testdata/orrery.usdz"
    rings = source_corners(Usd.Stage.Open(str(source)))
    validators = UsdValidation.ValidationRegistry().GetOrLoadAllValidators()
    context = UsdValidation.ValidationContext(validators)
    print(json.dumps(dict(openUSD=Usd.GetVersion(), validators=len(validators), seconds=1,
                          exports=[check(out / ("chromium-webgl-orbit." + ext), context, rings)
                                   for ext in ("usda", "usdz")]), indent=2))

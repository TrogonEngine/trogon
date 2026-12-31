"""Generate the animated PointInstancer fixture and independent OpenUSD poses.
Run with Python 3.12 and usd-core 26.11.
"""
from math import cos, sin, tau
from pathlib import Path
import os
import struct
from pxr import Gf, Sdf, Usd, UsdGeom, UsdUtils

os.chdir(Path(__file__).parent)
stage = Usd.Stage.CreateInMemory()
stage.SetStartTimeCode(0)
stage.SetEndTimeCode(48)
stage.SetTimeCodesPerSecond(24)
UsdGeom.SetStageUpAxis(stage, UsdGeom.Tokens.y)
UsdGeom.SetStageMetersPerUnit(stage, 1)
root = UsdGeom.Xform.Define(stage, "/Bloom")
stage.SetDefaultPrim(root.GetPrim())
field = UsdGeom.PointInstancer.Define(stage, "/Bloom/Field")
field.AddRotateZOp().Set(14)
base = field.GetPath().AppendChild("Library")
UsdGeom.Scope.Define(stage, base)
targets = []
for name, width, length in [("Petal", .35, 1.15), ("Bud", .4, .63)]:
    mesh = UsdGeom.Mesh.Define(stage, base.AppendChild(name))
    targets.append(mesh.GetPath())
    mesh.AddTranslateOp().Set((0, .04, .07))
    mesh.AddScaleOp().Set((width, length, .23))
    rim = [(0,-.18,0), (.78,.1,.13), (1,.46,.37), (.64,.79,.3),
           (0,1,.55), (-.64,.79,.3), (-1,.46,.37), (-.78,.1,.13)]
    mesh.CreatePointsAttr(rim+[(0,.41,1.42),(0,.41,-.75)])
    mesh.CreateFaceVertexCountsAttr([3]*16)
    mesh.CreateFaceVertexIndicesAttr([x for i in range(8) for x in (8,i,(i+1)%8,9,(i+1)%8,i)])
    mesh.CreateSubdivisionSchemeAttr("none")
    mesh.CreateDoubleSidedAttr(True)
field.CreatePrototypesRel().SetTargets(targets)
rings = [1, 8, 13, 21, 26, 34, 42, 47]
rows = [(ring, i, n) for ring, n in enumerate(rings) for i in range(n)]
ids = [(1<<56)+i for i in range(len(rows))]
ids[3:7] = [-5, -31, 100000, -(1<<58)]
field.CreateIdsAttr(ids)
field.DeactivateIds([ids[-6], ids[5]])
for t, hidden in [(0,[1,-1]), (12,[2,3,-2]), (24,[]), (36,[4]), (48,[1,-1])]:
    field.CreateInvisibleIdsAttr().Set([ids[i] for i in hidden],t)
for t in [0, 24, 48]:
    field.CreateProtoIndicesAttr().Set([int(r<2 or (r==4 and t==24)) for r,_,_ in rows], t)
palette = [(1,.33,.014),(1,.66,.08),(1,.82,.28),(1,.32,.14),(.86,.055,.055),
           (.60,.022,.13),(.21,.019,.14),(.004,.20,.23),(.002,.48,.45),(.005,.09,.15)]
color = UsdGeom.PrimvarsAPI(field).CreatePrimvar("displayColor", Sdf.ValueTypeNames.Color3fArray, "vertex")
color.Set(palette)
color.SetIndices([[1,0,1,3,4,5,7,8][r]+(i%3==2) for r,i,_ in rows])
for t in range(0,49,6):
    positions, rotations, scales = [], [], []
    for r, i, n in rows:
        phase = t*tau/48
        wave = r*.84+phase
        radius = .55*r*(1+.08*cos(wave))
        angle = i*tau/n+r*.89+.15*sin(wave)
        positions.append((-radius*sin(angle), radius*cos(angle), .20*(7-r)+.22*sin(wave)))
        spin = Gf.Rotation(Gf.Vec3d.ZAxis(), (angle+.28)*360/tau)
        lift = Gf.Rotation(Gf.Vec3d.XAxis(), 18+28*cos(wave))
        rotations.append(Gf.Quatf((lift*spin).GetQuat()))
        size = .82+.18*cos(wave)+.06*r
        scales.append((size, size*1.21, size))
    field.CreatePositionsAttr().Set(positions,t)
    field.CreateOrientationsfAttr().Set(rotations,t)
    field.CreateScalesAttr().Set(scales,t)
cam = UsdGeom.Camera.Define(stage, "/Bloom/Front")
cam.AddTranslateOp().Set((0,0,19))
cam.CreateFocalLengthAttr(28)
cam.CreateHorizontalApertureAttr(25)
cam.CreateVerticalApertureAttr(18)
cam.CreateClippingRangeAttr((.01,100))
for ext in ("usda","usdc"):
    assert stage.GetRootLayer().Export("bloom."+ext)
assert UsdUtils.CreateNewUsdzPackage(Sdf.AssetPath("bloom.usdc"), "bloom.usdz")

# Seconds, number of visible copies, then source row, prototype and
# row-major 4x4 world matrix. OpenUSD uses row vectors.
with open("bloom.poses","wb") as out:
    for t in [0, 5.25, 12, 23.5, 24, 36, 48]:
        matrices = field.ComputeInstanceTransformsAtTime(t,t,field.IncludeProtoXform,field.IgnoreMask)
        mask = field.ComputeMaskAtTime(t)
        world = field.ComputeLocalToWorldTransform(t)
        indices = field.GetProtoIndicesAttr().Get(t)
        out.write(struct.pack("<fI",t/24,sum(mask)))
        for i, m in enumerate(matrices):
            if mask[i]:
                out.write(struct.pack("<II16f", i, indices[i], *(x for row in m*world for x in row)))
        print(t, sum(mask))

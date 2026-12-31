"""Recreate the USD interoperability fixtures with usd-core 26.11."""
from math import cos, sin, tau
from pathlib import Path
import os
from pxr import Gf, Sdf, Usd, UsdGeom, UsdLux, UsdShade, UsdUtils

os.chdir(Path(__file__).parent)
stage = Usd.Stage.CreateInMemory()
stage.SetStartTimeCode(0)
stage.SetEndTimeCode(96)
stage.SetTimeCodesPerSecond(24)
UsdGeom.SetStageUpAxis(stage, UsdGeom.Tokens.z)
UsdGeom.SetStageMetersPerUnit(stage, .01)
root = UsdGeom.Xform.Define(stage, "/Orrery")
stage.SetDefaultPrim(root.GetPrim())
types = Sdf.ValueTypeNames

def shader(path, kind):
    s = UsdShade.Shader.Define(stage, path)
    s.CreateIdAttr(kind)
    return s

def paint(name, color, metal=0, glaze=False):
    path = "/Orrery/Looks/"+name
    mat = UsdShade.Material.Define(stage, path)
    s = shader(path+"/Surface", "UsdPreviewSurface")
    mat.CreateSurfaceOutput().ConnectToSource(s.ConnectableAPI(), "surface")
    s.CreateInput("metallic", types.Float).Set(metal)
    s.CreateInput("roughness", types.Float).Set(.3)
    if not glaze:
        s.CreateInput("diffuseColor", types.Color3f).Set(color)
    else:
        uv = shader(path+"/UV", "UsdPrimvarReader_float2")
        uv.CreateInput("varname", types.String).Set("st")
        tx = shader(path+"/Repeat", "UsdTransform2d")
        tx.CreateInput("in", types.Float2).ConnectToSource(uv.ConnectableAPI(), "result")
        tx.CreateInput("scale", types.Float2).Set((16, 1))
        tex = shader(path+"/Image", "UsdUVTexture")
        tex.CreateInput("file", types.Asset).Set(Sdf.AssetPath("./maps/glaze tile.png"))
        tex.CreateInput("st", types.Float2).ConnectToSource(tx.ConnectableAPI(), "result")
        tex.CreateInput("scale", types.Float4).Set((*color,1))
        tex.CreateInput("wrapS", types.Token).Set("repeat")
        s.CreateInput("diffuseColor", types.Color3f).ConnectToSource(tex.ConnectableAPI(), "rgb")
    return mat

brass = paint("Brass", (.92, .46, .09), .56)
blue = paint("Enamel", (.014, .05, .105), .19)
stripe = paint("Stripe", (.15, .72, .67), .12, True)
sun = paint("Sun", (1, .26, .024), .12)
moon = paint("Moon", (.99, .94, .79))
aqua = paint("Azure", (.014, .38, .47), .22)
rose = paint("Rose", (.75, .075, .043), .16)

def place(o, m, xyz):
    UsdShade.MaterialBindingAPI.Apply(o.GetPrim()).Bind(m)
    o.AddTranslateOp().Set(xyz)
    return o

def ball(path, m, pos, radius):
    o = place(UsdGeom.Sphere.Define(stage, path), m, pos)
    o.CreateRadiusAttr(radius)
    return o

def cylinder(name, m, z, r, height):
    o = place(UsdGeom.Cylinder.Define(stage, "/Orrery/"+name), m, (0,0,z))
    o.CreateRadiusAttr(r)
    o.CreateHeightAttr(height)

def ring(path, m, pos, radius, tube, tilt=0):
    o = place(UsdGeom.Mesh.Define(stage, path), m, pos)
    if tilt:
        o.AddRotateXOp().Set(tilt)
    pts, ns, faces, st = [], [], [], []
    N, W = 48, 6
    for i in range(N):
        a = tau*i/N
        for j in range(W):
            b = tau*j/W
            r = radius+tube*cos(b)
            pts.append((r*cos(a),r*sin(a),tube*sin(b)))
            ns.append((cos(b)*cos(a),cos(b)*sin(a),sin(b)))
            for x,y in [(i,j),(i+1,j),(i+1,j+1),(i,j+1)]:
                faces.append((x%N)*W+y%W)
                st.append((x/N,y/W))
    o.CreateFaceVertexCountsAttr([4]*(N*W))
    o.CreateFaceVertexIndicesAttr(faces)
    o.CreatePointsAttr(pts)
    o.CreateNormalsAttr(ns)
    o.SetNormalsInterpolation("vertex")
    o.CreateSubdivisionSchemeAttr("none")
    uv = UsdGeom.PrimvarsAPI(o).CreatePrimvar("st", types.TexCoord2fArray, "faceVarying")
    uv.Set(st)
    uv.SetIndices(list(range(len(st))))

cylinder("Foot", blue, 4, 92, 8)
cylinder("Rim", brass, 9, 89, 4)
cylinder("Plinth", blue, 17, 81, 13)
cylinder("Axle", brass, 58, 4, 82)
ring("/Orrery/Band", stripe, (0,0,18), 80, 5)
ball("/Orrery/Star", sun, (0,0,96), 39)
ring("/Orrery/Meridian", brass, (0,0,96), 46, 1.6, 65)
for i, (radius, z, tilt, size, color) in enumerate([(74,79,-12,12,moon),(112,103,7,18,aqua),(149,102,20,15,rose)]):
    base = "/Orrery/Arm"+str(i)
    arm = UsdGeom.Xform.Define(stage, base)
    arm.AddTranslateOp().Set((0,0,z))
    arm.AddRotateXOp().Set(tilt)
    rot = arm.AddRotateZOp()
    rot.Set(i*111,0)
    rot.Set(i*111+(3-i)*360,96)
    ring(base+"/Orbit", brass, (0,0,0), radius, 1.15)
    ball(base+"/Planet", color, (radius,0,0), size)
    if i==1:
        ring(base+"/Dust", moon, (radius,0,0), 26, 2.2, -32)
cam = UsdGeom.Camera.Define(stage, "/Orrery/Portrait")
cam.AddTranslateOp().Set((0,-650,360))
cam.AddRotateXOp().Set(68)
cam.CreateFocalLengthAttr(39)
cam.CreateHorizontalApertureAttr(22)
cam.CreateVerticalApertureAttr(15)
cam.CreateClippingRangeAttr((1,3000))
sunlight = UsdLux.DistantLight.Define(stage, "/Orrery/Key")
sunlight.CreateIntensityAttr(.65)
sunlight.AddRotateXYZOp().Set((32,-20,10))
for ext in ("usda","usdc"):
    assert stage.GetRootLayer().Export("orrery."+ext)
assert UsdUtils.CreateNewUsdzPackage(Sdf.AssetPath("orrery.usdc"), "orrery.usdz")

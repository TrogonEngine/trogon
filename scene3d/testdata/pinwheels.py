"""Rebuild with usd-core 26.11. All geometry, layer sources and samples are local."""
from math import cos, sin, pi, tau
from pathlib import Path
import os
import struct
from pxr import Gf, Sdf, Usd, UsdGeom, UsdShade

os.chdir(Path(__file__).parent)
Path("pinwheels/parts").mkdir(parents=True, exist_ok=True)
navy = (.003, .015, .055)
ink = (.008, .044, .067)
gold = (1, .49, .06)
bronze = (.47, .15, .01)
ivory = (1, .89, .56)
white = (1, 1, 1)


class Surface:
    def __init__(self):
        self.points, self.faces, self.colors = [], [], []

    def grid(self, rows, closed=False):
        prev = []
        for row in rows:
            ids = []
            for p, color in row:
                ids.append(len(self.points))
                self.points.append(p)
                self.colors.append(color)
            if prev:
                for i in range(0 if closed else 1, len(ids)):
                    face = [prev[i-1], prev[i], ids[i], ids[i-1]]
                    a, b, c, d = face if closed else face[::-1]
                    self.faces.extend(((a, b, c), (a, c, d)))
            prev = ids

    def lathe(self, profile, hub=False):
        def point(a, y, r):
            return (r*cos(a), r*sin(a), y) if hub else (r*cos(a), y, -.15-r*sin(a))
        self.grid([[(point(i*tau/48, y, r), color) for i in range(48)]
                   for y, r, color in profile], True)

    def save(self, stage, name, material=None):
        m = UsdGeom.Mesh.Define(stage, name)
        m.CreateSubdivisionSchemeAttr("none")
        m.CreateDoubleSidedAttr(True)
        m.CreatePointsAttr(self.points)
        m.CreateFaceVertexCountsAttr([3]*len(self.faces))
        m.CreateFaceVertexIndicesAttr([p for f in self.faces for p in f])
        m.CreateDisplayColorPrimvar("vertex").Set(self.colors)
        if material:
            UsdShade.MaterialBindingAPI.Apply(m.GetPrim()).Bind(material)


parts = Usd.Stage.CreateInMemory()
parts.SetTimeCodesPerSecond(12)
rotor = UsdGeom.Xform.Define(parts, "/Rotor")
parts.SetDefaultPrim(rotor.GetPrim())
enamel = UsdShade.Material.Define(parts, "/Rotor/Enamel")
shader = UsdShade.Shader.Define(parts, "/Rotor/Enamel/Surface")
shader.CreateIdAttr("UsdPreviewSurface")
shader.CreateInput("diffuseColor", Sdf.ValueTypeNames.Color3f).Set(white)
shader.CreateInput("roughness", Sdf.ValueTypeNames.Float).Set(.34)
shader.CreateInput("metallic", Sdf.ValueTypeNames.Float).Set(.16)
enamel.CreateSurfaceOutput().ConnectToSource(shader.ConnectableAPI(), "surface")

# Each curved blade is folded along a ridge, with a gold border following
# its leading edge. The back of each ribbon twists under the next blade.
sails, trim = Surface(), Surface()
for k in range(7):
    def at(t, u):
        r = .08 + t*(1.09-.22*u*u)
        a = k*tau/7 + .82*t + u*(.47-.12*t)
        z = .16*sin(t*pi)*(1-abs(u))+.12*u*t+.048*sin(t*tau)
        return r*cos(a), r*sin(a), z
    def color(t, u):
        f = (.27+.73*t**.6)*(1 if u <= 0 else .67)
        return f, f, f
    sails.grid([[(at(t, u), color(t, u)) for u in (-.93, -.72, -.44, -.17, 0, .08, .35, .68, 1)]
                for t in [i/18 for i in range(19)]])
    trim.grid([[(at(t, u), col) for u, col in [(-1, bronze), (-.98, ivory), (-.93, gold)]]
               for t in [i/18 for i in range(19)]])
    trim.grid([[(at(t, u), c) for u in (-.93, -.72, -.44, -.17, 0, .08, .35, .68, 1)]
               for t,c in [(1,gold),(1.014,ivory)]])
sails.save(parts, "/Rotor/Sails", enamel)
trim.lathe([(-.19,.05,ink),(-.18,.15,gold),(.1,.15,bronze),(.12,.18,gold),
            (.14,.18,ivory),(.15,.16,gold),(.154,.15,ink),(.16,.12,navy),
            (.17,.11,gold),(.2,.09,bronze),(.23,.05,gold),(.24,.001,ivory)], True)
trim.save(parts, "/Rotor/Trim")
stand = Surface()
stand.lathe([(0,.01,navy),(0,.45,navy),(.035,.5,bronze),(.05,.5,gold),
             (.07,.49,ivory),(.08,.47,ink),(.14,.46,navy),(.15,.46,gold),
             (.168,.45,gold),(.175,.44,ink),(.23,.38,navy),(.25,.32,ink),
             (.25,.31,gold),(.26,.3,bronze),(.27,.29,ink),(.29,.18,navy),
             (.31,.14,gold),(.325,.13,ivory),(.33,.105,gold),(.385,.095,ink),
             (.43,.07,navy),(.46,.067,gold),(.48,.067,gold),(.48,.052,ink),
             (1.73,.043,ink),(1.74,.047,gold),(1.84,.048,gold),(1.85,.07,bronze),
             (1.86,.068,navy),(2.11,.055,ink),(2.185,.04,gold),(2.2,.001,ivory)])
stand.save(parts, "/Stand")

# The root layer only authors the camera and one variant override. Positions
# are supplied by a stronger sublayer than the reference declarations.
def export(name, text):
    layer = Sdf.Layer.CreateAnonymous("layer.usda")
    assert layer.ImportFromString("#usda 1.0\n"+text.replace("EXT", ext))
    assert layer.Export(name+"."+ext)


for ext in ("usda", "usdc"):
    assert parts.GetRootLayer().Export("pinwheels/parts/metal."+ext)
    export("pinwheels/parts/wheel", '''(
    defaultPrim = "Wheel"
    timeCodesPerSecond = 12
)
def Xform "Wheel" (
    prepend variantSets = "enamel"
    variants = { string enamel = "Jade" }
) {
    double3 xformOp:translate = (0, -4, 0)
    uniform token[] xformOpOrder = ["xformOp:translate"]
    def "Pedestal" (references = @metal.EXT@</Stand>) {}
    def Xform "Rotor" (prepend payload = @metal.EXT@) {
        double3 xformOp:translate = (0, 2.11, 0)
        float xformOp:rotateZ.timeSamples = {0: 0, 12: 360, 24: 720, 36: 1080}
        uniform token[] xformOpOrder = ["xformOp:translate", "xformOp:rotateZ"]
    }
    variantSet "enamel" = {
''' + "".join('''
        "%s" {
            over "Rotor" {
                over "Enamel" {
                    over "Surface" {
                        color3f inputs:diffuseColor = %s
                    }
                }
            }
        }
''' % (name, color) for name, color in [
        ("Jade", (.008, .82, .64)), ("Vermilion", (1, .048, .008)), ("Azure", (.021, .26, 1))
    ]) + '''    }
}
''')
    export("pinwheels/field", '''(timeCodesPerSecond = 24)
def Xform "Garden" {
    def "West" (prepend references = @parts/wheel.EXT@ (offset=6; scale=1)) {}
    def "North" (references = @parts/wheel.EXT@</Wheel> (offset=6; scale=2)) {}
    def "East" (references = @parts/wheel.EXT@ (offset=6; scale=0.6666666666666666)) {}
}
''')
    export("pinwheels/arrange", '''over "Garden" {
''' + "".join('''
    over "%s" (variants = { string enamel = "%s" }) {
        double3 xformOp:translate = %s
        float xformOp:rotateY = %s
        float3 xformOp:scale = (%s,%s,%s)
        uniform token[] xformOpOrder = ["xformOp:translate","xformOp:rotateY","xformOp:scale"]
    }
''' % (name, hue, pos, angle, scale, scale, scale)
        for name, hue, pos, angle, scale in [
            ("West", "Jade", (-1.87, 0, .38), 18, .74),
            ("East", "Azure", (1.92, 0, .15), -14, .82),
            ("North", "Azure", (0, 0, -.35), 5, 1.09)])+"}\n")
    export("pinwheels", '''(
    defaultPrim = "Garden"
    metersPerUnit = 1
    upAxis = "Y"
    timeCodesPerSecond = 24
    startTimeCode = 6
    endTimeCode = 54
    subLayers = [@pinwheels/arrange.EXT@, @pinwheels/field.EXT@]
)
over "Garden" {
    over "North" (variants = { string enamel = "Vermilion" }) {}
    def Camera "GardenView" {
        double3 xformOp:translate = (0, 3.16, 9.45)
        float xformOp:rotateX = -9
        uniform token[] xformOpOrder = ["xformOp:translate","xformOp:rotateX"]
        float focalLength = 33
        float horizontalAperture = 24
        float verticalAperture = 17
        float2 clippingRange = (.1, 100)
    }
}
''')

with Sdf.ZipFileWriter.CreateNew("pinwheels.usdz") as archive:
    for name in ["pinwheels.usdc"] + sorted(str(p) for p in Path("pinwheels").rglob("*.usdc")):
        assert archive.AddFile(name)

stage = Usd.Stage.Open("pinwheels.usdz")
meshes = [UsdGeom.Mesh(p) for p in stage.Traverse() if p.IsA(UsdGeom.Mesh)]
assert len(meshes) == 9
with open("pinwheels.poses", "wb") as output:
    for frame in (0, 2, 4.5, 8, 12, 16, 20, 24, 29, 33.5, 41, 48):
        cache = UsdGeom.XformCache(frame+6)
        output.write(struct.pack("<fI", frame/24, len(meshes)))
        total = triangles = 0
        for mesh in meshes:
            world = cache.GetLocalToWorldTransform(mesh.GetPrim())
            indices = dict.fromkeys(mesh.GetFaceVertexIndicesAttr().Get())
            points = mesh.GetPointsAttr().Get()
            output.write(struct.pack("<I", len(indices)))
            for i in indices:
                output.write(struct.pack("<3f", *world.Transform(Gf.Vec3d(points[i]))))
            total += len(indices)
            triangles += len(mesh.GetFaceVertexCountsAttr().Get())
        if frame == 0:
            print(len(meshes), "meshes", total, "positions", triangles, "triangles")

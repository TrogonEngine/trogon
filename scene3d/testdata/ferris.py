"""Build the Ferris miniature and OpenUSD reference samples using usd-core 26.11."""
from math import cos, sin, pi, tau
from pathlib import Path
import json
import os
import struct
from pxr import Gf, Sdf, Usd, UsdGeom, UsdShade

os.chdir(Path(__file__).parent)
Path("ferris").mkdir(exist_ok=True)
blue = (.012, .075, .155)
navy = (.004, .022, .052)
coral = (.86, .025, .045)
jade = (.012, .51, .47)
cream = (1., .905, .68)
gold = (1., .52, .055)
brass = (.49, .18, .02)
sky = (.15, .68, .76)
white = (1., 1., 1.)
V = Gf.Vec3d
X, Y, Z = V(1, 0, 0), V(0, 1, 0), V(0, 0, 1)


class Surface:
    def __init__(self):
        self.positions, self.colors, self.indices = [], [], []

    def rings(self, rows):
        prev = []
        for row in rows:
            ids = []
            for point, tint in row:
                ids.append(len(self.positions))
                self.positions.append(tuple(point))
                self.colors.append(tint)
            if prev:
                for i in range(len(ids)):
                    a, b, c, d = prev[i-1], prev[i], ids[i], ids[i-1]
                    self.indices.extend([a, b, c, a, c, d])
            prev = ids

    def revolve(self, base, axis, profile, steps=24, width=1):
        u = Gf.Cross(Y if abs(axis[1]) < .99 else -Z, axis).GetNormalized()
        v = Gf.Cross(axis, u)
        self.rings([[(base+axis*z+u*(width*r*cos(tau*i/steps))+v*(r*sin(tau*i/steps)), color)
                     for i in range(steps)] for z, r, color in profile])

    def bar(self, a, b, r, tint, steps=8):
        length = (b-a).GetLength()
        self.revolve(a, (b-a)/length, [(0, r, tint), (length, r, tint)], steps)

    def rim(self, z, radius, section, tint, steps=80):
        self.revolve(V(0), Z, [(z+section*sin(i*pi/4), radius+section*cos(i*pi/4), tint)
                               for i in range(9)], steps)

    def bead(self, at, r, color):
        self.revolve(at, Z, [(r*sin(t), r*cos(t), color)
                             for t in [-1.54, -.82, 0, .82, 1.54]], 8)

    def save(self, stage, name):
        m = UsdGeom.Mesh.Define(stage, name)
        m.CreateSubdivisionSchemeAttr("none")
        m.CreatePointsAttr(self.positions)
        m.CreateFaceVertexCountsAttr([3]*(len(self.indices)//3))
        m.CreateFaceVertexIndicesAttr(self.indices)
        if any(c != white for c in self.colors):
            m.CreateDisplayColorPrimvar("vertex").Set(self.colors)
        return m


# The enamel and trim meshes are referenced eight times. Color assignments
# are all authored above the references, so the geometry stays shared.
cab = Usd.Stage.CreateInMemory()
cab.SetDefaultPrim(UsdGeom.Xform.Define(cab, "/Cabin").GetPrim())
shell, trim = Surface(), Surface()
shell.revolve(V(0), Y, [(-.74, .003, white), (-.74, .21, white), (-.725, .24, white),
                       (-.65, .293, white), (-.52, .32, white), (-.49, .32, white),
                       (-.49, .01, white)])
shell.revolve(V(0), Y, [(-.21, .012, white), (-.21, .326, white), (-.20, .336, white),
                       (-.171, .33, white), (-.10, .225, white), (-.075, .11, white), (-.07, .01, white)])
trim.revolve(V(0), Y, [(-.49, .265, navy), (-.48, .27, blue), (-.25, .265, sky), (-.195, .24, white)])
for h, rad in [(-.751, .215), (-.504, .321), (-.218, .336)]:
    trim.revolve(V(0), Y, [(h, rad-.018, brass), (h+.009, rad+.006, gold),
                           (h+.024, rad+.006, cream), (h+.029, rad-.026, gold)])
for i in range(8):
    v = X*cos(tau*i/8+pi/8)+Z*sin(tau*i/8+pi/8)
    trim.bar(v*.283-Y*.495, v*.28-Y*.2, .022, cream)
    trim.bead(v*.311-Y*.59, .026, gold)
trim.revolve(V(0), Y, [(-.095, .118, gold), (-.05, .095, brass), (.02, .068, gold)])
shell.save(cab, "/Cabin/Shell")
trim.save(cab, "/Cabin/Trim")

structure = Usd.Stage.CreateInMemory()
structure.SetDefaultPrim(UsdGeom.Xform.Define(structure, "/Structure").GetPrim())
foundation, wheel = Surface(), Surface()
foundation.revolve(V(0), Y, [
    (-3.15, .01, navy), (-3.15, .88, navy), (-3.115, 1, brass), (-3.08, 1.015, gold),
    (-3.05, 1.01, cream), (-3.03, 1., blue), (-2.945, .99, blue), (-2.94, 1, gold),
    (-2.91, 1., gold), (-2.89, .98, cream), (-2.87, .94, jade), (-2.86, .01, jade)
], 80, width=2.3)
for side in [-1, 1]:
    for sign in [-1, 1]:
        foot = V(1.23*sign, -2.86, side*.6)
        head = V(0, 0, side*.57)
        foundation.bar(foot, head, .087, blue, 16)
        foundation.bar(foot+Z*(side*.078), head+Z*(side*.078), .018, gold)
        foundation.revolve(foot, Y, [(0, .19, navy), (.05, .19, gold), (.055, .17, blue),
                                     (.17, .15, blue), (.19, .147, gold), (.2, .05, gold)])
    foundation.bar(V(-1.04, -2.36, side*.59), V(1.04, -2.36, side*.59), .043, blue)
    z = side*.39
    wheel.rim(z, 1.94, .064, jade)
    wheel.rim(z, 1.84, .022, gold)
    wheel.rim(z, 2.015, .018, cream)
    for i in range(8):
        theta = tau*i/8 + pi/8
        p = V(1.94*cos(theta), 1.94*sin(theta), z)
        for delta in [-.33, .33]:
            a = theta+delta
            wheel.bar(V(.28*cos(a), .28*sin(a), z), p, .025, cream)
        wheel.bar(V(0, 0, z), p, .016, coral)
        wheel.bead(p+Z*(side*.055), .09, gold)
        if side > 0:
            wheel.bar(p-Z*.78, p, .045, blue)
        for j in range(1, 6):
            a = theta+pi*j/24
            wheel.bead(V(1.94*cos(a), 1.94*sin(a), z+side*.059), .037, cream)

# Stationary brass axle with a star-shaped enamel rosette.
foundation.revolve(V(0), Z, [
    (-.75, .01, gold), (-.74, .27, blue), (-.66, .33, gold), (-.6, .32, gold),
    (-.57, .3, blue), (.57, .3, blue), (.615, .33, brass), (.64, .35, gold),
    (.72, .35, gold), (.75, .329, cream), (.76, .307, coral), (.774, .01, coral)
], 48)
foundation.rings([[(V((.278 if i%2==0 else .14)*scale*cos(pi*i/8),
                      (.278 if i%2==0 else .14)*scale*sin(pi*i/8), z), c)
                   for i in range(16)] for scale, z, c in [(1, .772, brass), (.91, .805, gold), (.025, .815, cream)]])
foundation.bead(V(0, 0, .82), .073, gold)
foundation.save(structure, "/Structure/Stand")
wheel.save(structure, "/Structure/Rim")

paints = {
    "Ivory": white, "Rose": (1., .023, .064), "Honey": (1., .46, .014),
    "Mint": (.006, .67, .54), "Ocean": (.02, .25, .97),
    "Clay": (.8, .71, .55), "Orchid": (.58, .037, .7),
}
for ext in ("usda", "usdc"):
    cab.GetRootLayer().Export("ferris/cabin."+ext)
    structure.GetRootLayer().Export("ferris/frame."+ext)
    stage = Usd.Stage.CreateInMemory()
    stage.SetStartTimeCode(0)
    stage.SetEndTimeCode(192)
    stage.SetTimeCodesPerSecond(24)
    UsdGeom.SetStageMetersPerUnit(stage, 1.)
    UsdGeom.SetStageUpAxis(stage, UsdGeom.Tokens.y)
    pier = UsdGeom.Xform.Define(stage, "/Pier").GetPrim()
    stage.SetDefaultPrim(pier)
    stand = stage.DefinePrim("/Pier/Stand")
    stand.GetReferences().AddReference("ferris/frame."+ext, "/Structure/Stand")
    spin = UsdGeom.Xform.Define(stage, "/Pier/Wheel")
    angle = spin.AddRotateZOp()
    angle.Set(0., 0)
    angle.Set(360., 192)
    stage.DefinePrim("/Pier/Wheel/Rim").GetReferences().AddReference("ferris/frame."+ext, "/Structure/Rim")
    cars = []
    for i in range(8):
        theta = tau*i/8+pi/8
        root = "/Pier/Wheel/Car"+str(i)
        cars.append(root)
        car = UsdGeom.Xform.Define(stage, root)
        car.GetPrim().GetReferences().AddReference("ferris/cabin."+ext)
        car.AddTranslateOp().Set((1.94*cos(theta), 1.94*sin(theta), 0))
        # Each cabin pivots in the opposite direction to stay upright.
        balance = car.AddRotateZOp()
        balance.Set(0., 0)
        balance.Set(-360., 192)
    cam = UsdGeom.Camera.Define(stage, "/Pier/Boardwalk")
    cam.AddTranslateOp().Set((2.68, 1.33, 10))
    cam.AddRotateXYZOp().Set((-10.3, 15, 0))
    cam.CreateFocalLengthAttr(34)
    cam.CreateHorizontalApertureAttr(25)
    cam.CreateVerticalApertureAttr(19.6)
    cam.CreateClippingRangeAttr((.1, 100))

    materials = {}
    for name, color in paints.items():
        material = UsdShade.Material.Define(stage, "/Pier/Looks/"+name)
        shader = UsdShade.Shader.Define(stage, "/Pier/Looks/"+name+"/Coat")
        shader.CreateIdAttr("UsdPreviewSurface")
        shader.CreateInput("diffuseColor", Sdf.ValueTypeNames.Color3f).Set(color)
        shader.CreateInput("roughness", Sdf.ValueTypeNames.Float).Set(.34)
        shader.CreateInput("metallic", Sdf.ValueTypeNames.Float).Set(.15)
        material.CreateSurfaceOutput().ConnectToSource(shader.ConnectableAPI(), "surface")
        materials[name] = material

    def group(name, includes=(), excludes=(), pattern=""):
        c = Usd.CollectionAPI.Apply(pier, name)
        if includes:
            c.CreateIncludesRel().SetTargets(includes)
        if excludes:
            c.CreateExcludesRel().SetTargets(excludes)
        if pattern:
            c.CreateMembershipExpressionAttr().Set(Sdf.PathExpression(pattern))
        return c

    api = UsdShade.MaterialBindingAPI.Apply(pier)
    api.Bind(materials["Ivory"])
    first = group("first", cars[:4])
    last = group("last", cars[4:])
    enamel = group("paint", [first.GetCollectionPath(), last.GetCollectionPath()],
                   [path+"/Trim" for path in cars])
    group("shells", pattern="/Pier/Wheel/Car?/Shell{isa:Mesh}")
    honey = group("yellow", [cars[i]+"/Shell" for i in (1, 5)])
    honey.CreateExpansionRuleAttr().Set("explicitOnly")
    mint = group("green", pattern="%:shells & //Car[26]//")
    ocean = group("blue", pattern="/Pier//Car[37]/Shell")
    api.Bind(enamel, materials["Rose"], "base")
    api.Bind(honey, materials["Honey"], "honey")
    api.Bind(mint, materials["Mint"], "mint")
    api.Bind(ocean, materials["Ocean"], "ocean")
    api.Bind(enamel, materials["Clay"], "clay", materialPurpose="preview")
    api.Bind(ocean, materials["Orchid"], "orchid", materialPurpose="full")
    pier.SetPropertyOrder(["material:binding:collection:"+name for name in ("honey", "mint", "ocean", "base")])
    stage.GetRootLayer().Export("ferris."+ext)

with Sdf.ZipFileWriter.CreateNew("ferris.usdz") as archive:
    for name in ("ferris.usdc", "ferris/cabin.usdc", "ferris/frame.usdc"):
        assert archive.AddFile(name)

references = {}
for ext in ("usda", "usdc", "usdz"):
    stage = Usd.Stage.Open("ferris."+ext)
    meshes = [UsdGeom.Mesh(p) for p in stage.Traverse() if p.IsA(UsdGeom.Mesh)]
    assert len(meshes) == 18
    for purpose in ("", "preview", "full"):
        assignments = []
        for mesh in meshes:
            mat, rel = UsdShade.MaterialBindingAPI(mesh.GetPrim()).ComputeBoundMaterial(purpose)
            name = mat.GetPrim().GetName()
            assignments.append(dict(path=str(mesh.GetPath()), material=name,
                                    color=paints[name], source=str(rel.GetPath())))
        assert assignments == references.setdefault(purpose or "all", assignments)
        if not purpose:
            assert [a["material"] for a in assignments if a["path"].endswith("Shell")] == [
                "Rose", "Honey", "Mint", "Ocean"]*2
Path("ferris.json").write_text(json.dumps(references, indent=2)+"\n")
with open("ferris.poses", "wb") as out:
    for frame in (0, 7, 12, 24, 31.25, 48, 63.5, 82, 96, 144, 168, 192):
        cache = UsdGeom.XformCache(frame)
        out.write(struct.pack("<fI", frame/24, len(meshes)))
        total = triangles = 0
        for mesh in meshes:
            transform = cache.GetLocalToWorldTransform(mesh.GetPrim())
            positions = mesh.GetPointsAttr().Get()
            indices = dict.fromkeys(mesh.GetFaceVertexIndicesAttr().Get())
            out.write(struct.pack("<I", len(indices)))
            for i in indices:
                out.write(struct.pack("<3f", *transform.Transform(V(positions[i]))))
            total += len(indices)
            triangles += len(mesh.GetFaceVertexCountsAttr().Get())
        if not frame:
            print(len(meshes), "meshes", total, "positions", triangles, "triangles")

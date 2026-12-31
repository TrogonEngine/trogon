"""Generate the value clip study and sample it with usd-core 26.11."""
from math import cos, sin, pi, tau, sqrt
from pathlib import Path
import os
import struct
from pxr import Gf, Sdf, Usd, UsdGeom

os.chdir(Path(__file__).parent)
Path("octopus").mkdir(exist_ok=True)
coral = (1, .094, .048)
apricot = (1, .38, .095)
peach = (1, .58, .34)
rose = (.73, .023, .057)
wine = (.31, .006, .033)
gold = (1, .47, .037)
cream = (1, .92, .68)
white = (1, 1, 1)
ice = (.51, .84, .92)
blue = (.014, .12, .2)
navy = (.004, .023, .077)
ink = (.003, .002, .015)
aqua = (.013, .63, .57)
vec = Gf.Vec3d


def mix(a, b, t):
    return tuple(x*(1-t)+y*t for x, y in zip(a, b))


class Model:
    def __init__(self):
        self.points, self.colors, self.faces = [], [], []

    def rings(self, rows):
        prev = []
        for ring in rows:
            ids = []
            for p, c in ring:
                ids.append(len(self.points))
                self.points.append(tuple(p))
                self.colors.append(c)
            if prev:
                for i in range(len(ids)):
                    self.faces += [(prev[i-1], prev[i], ids[i]), (prev[i-1], ids[i], ids[i-1])]
            prev = ids

    def lathe(self, profile, n=48, center=(0, 0, 0), angle=0):
        def point(y, r, a):
            x = r*cos(a)
            return vec(center)+vec(x*cos(angle)-y*sin(angle), y*cos(angle)+x*sin(angle), -r*sin(a))
        self.rings([[(point(y, r, tau*i/n), col) for i in range(n)] for y, r, col in profile])

    def oval(self, center, scale, color, n=18, m=10):
        def row(j):
            a = pi*(j/m-.5)*.998
            for i in range(n):
                b = tau*i/n
                yield vec(center)+vec(scale[0]*cos(a)*cos(b), scale[1]*sin(a), -scale[2]*cos(a)*sin(b)), color
        self.rings([list(row(j)) for j in range(m+1)])

    def tube(self, positions, radii, colors, n=14):
        # Cross sections follow the tangent so bends keep their thickness.
        rows = []
        for i, p in enumerate(positions):
            tangent = (positions[min(i+1,len(positions)-1)]-positions[max(0,i-1)]).GetNormalized()
            side = Gf.Cross(tangent, vec(0,0,1)).GetNormalized()
            normal = Gf.Cross(tangent, side)
            rows.append([(p+radii[i]*(side*cos(tau*j/n)+normal*sin(tau*j/n)), colors[i]) for j in range(n)])
        self.rings(rows)

    def author(self, stage, name, animated):
        mesh = UsdGeom.Mesh.Define(stage, "/Octopus/"+name)
        mesh.CreateSubdivisionSchemeAttr("none")
        mesh.CreateFaceVertexCountsAttr([3]*len(self.faces))
        mesh.CreateFaceVertexIndicesAttr([i for f in self.faces for i in f])
        mesh.CreateDisplayColorPrimvar("vertex").Set(self.colors)
        if animated:
            mesh.CreatePointsAttr()
        else:
            mesh.CreatePointsAttr(self.points)


def swimmer(bend, wave):
    body = Model()
    # Soft mantle with a darker collar. The eyes, cheeks and cap stay
    # attached to the rigid upper section as the underside contracts.
    body.lathe([(-.64,.006,peach),(-.62,.36,peach),(-.55,.61,rose),
                (-.43,.756,wine),(-.36,.834,rose),(-.29,.884,coral),
                (-.18,.912,coral),(-.015,.914,coral),(.14,.91,coral),
                (.32,.891,coral),(.49,.845,coral),(.63,.78,coral),
                (.76,.69,mix(coral,apricot,.3)),(.87,.57,mix(coral,apricot,.5)),
                (.95,.414,apricot),(1.013,.245,apricot),(1.035,.003,apricot)],64)
    body.points = [(x*(1-.09*bend*max(0,-y)), y-.11*bend*max(0,-y), z*(1-.09*bend*max(0,-y)))
                   for x,y,z in body.points]
    for k in range(8):
        a = (k+.5)*tau/8
        radial = vec(sin(a),0,cos(a))
        side = vec(cos(a),0,-sin(a))
        up = vec(0,1,0)
        pulse = .5*(1+sin(2*a+wave))
        def arm(t):
            r = .47+1.39*t-.35*bend*t*t+.13*sin(pi*t)
            y = -.385-.59*sin(.77*pi*t)-.21*bend*t
            y += (.56+.35*pulse+.18*bend)*t**4
            offset = (.25*sin(t*pi*1.47)+.115*t*cos(a+wave))*(-1 if k%2 else 1)
            return r*radial+y*up+side*offset
        rows = []
        for i in range(27):
            t = i/26
            tangent = (arm(t+.001)-arm(t-.001)).GetNormalized()
            down = Gf.Cross(side,tangent).GetNormalized()
            lateral = Gf.Cross(tangent,down)
            radius = .336-.235*t
            if i==26:
                radius = .06
            ring = []
            for j in range(18):
                b = j*tau/18
                color = mix(rose,coral,t**.5)
                if cos(b)>.51:
                    color = mix(peach,cream,.26*t)
                elif cos(b)>.1:
                    color = mix(wine,rose,t)
                ring.append((arm(t)+radius*(down*cos(b)+lateral*sin(b)),color))
            rows.append(ring)
            if i in (11,15,19,23):
                body.oval(arm(t)+down*radius, (.058,.052,.058), cream, 8, 5)
        for j in (1,2,3):
            a = pi*j/6
            rows.append([(arm(1)+tangent*(.06*sin(a))+(p-arm(1))*max(.01,cos(a)), col)
                         for p,col in rows[26]])
        body.rings(rows)
    return body


def face():
    m = Model()
    for s in (-1,1):
        x = .406*s
        m.oval((x,.182,.803),(.332,.358,.22),wine,28,16)
        m.oval((x,.19,.843),(.315,.329,.224),cream,32,20)
        m.oval((x-.025*s,.178,.99),(.225,.239,.131),blue,28,16)
        m.oval((x-.025*s,.189,1.026),(.19,.213,.129),ink,28,16)
        m.oval((x-.025*s-.063,.269,1.143),(.062,.069,.029),white)
        m.oval((x-.025*s+.083,.129,1.144),(.024,.026,.014),ice,12,8)
        m.oval((s*.62,-.12,.654),(.143,.065,.084),rose)
        for i in range(3):
            u = .522+i*.071
            m.oval((s*u,-.108+.035*(i%2),.736-.03*i),(.024,.024,.02),peach,12,6)
    arc = [vec(.176*sin(a),-.14-.108*cos(a),.903-.016*sin(a)**2) for a in [pi*(i/16-.5)*.85 for i in range(17)]]
    m.tube(arc,[.028]*17,[ink]*17)
    for p in (arc[0],arc[-1]):
        m.oval(p,(.028,.028,.028),ink,12,8)
    return m


def cap():
    m = Model()
    m.lathe([(-.055,.34,navy),(-.05,.482,navy),(-.033,.5,blue),(.005,.501,gold),
             (.025,.494,gold),(.045,.49,navy),(.13,.48,navy),(.148,.494,blue),
             (.18,.545,ice),(.23,.581,white),(.3,.61,white),(.364,.598,white),
             (.416,.53,cream),(.439,.41,ice),(.44,.18,ice),(.445,.004,white)],
            center=(-.18,.89,0),angle=.235)
    m.oval((-.268,1.38,0),(.119,.081,.115),gold)
    m.oval((-.184,1.025,.504),(.115,.121,.04),gold)
    m.oval((-.184,1.025,.539),(.089,.092,.026),navy)
    m.oval((-.184,1.025,.564),(.057,.059,.021),aqua)
    return m


kick = [(0,.0,0),(4,.15,.6),(8,.5,1.4),(12,1,2.1),(16,.85,2.6),(20,.62,pi)]
glide = [(0,.62,pi),(2,.45,3.6),(4,.19,4.2),(6,0,4.7),(8,-.25,5.1),
         (10,-.42,5.54),(12,-.3,5.8),(16,0,tau)]
base = Usd.Stage.CreateInMemory()
root = UsdGeom.Xform.Define(base,"/Octopus")
base.SetDefaultPrim(root.GetPrim())
base.SetStartTimeCode(0)
base.SetEndTimeCode(48)
base.SetTimeCodesPerSecond(24)
UsdGeom.SetStageMetersPerUnit(base,1)
UsdGeom.SetStageUpAxis(base,UsdGeom.Tokens.y)
root.AddTranslateOp()
swimmer(0,0).author(base,"Mantle",True)
face().author(base,"Face",False)
cap().author(base,"Hat",False)
cam = UsdGeom.Camera.Define(base,"/Portrait")
cam.AddTranslateOp().Set((.56,1.88,7.86))
cam.AddRotateXYZOp().Set((-12.5,4.07,0))
cam.CreateFocalLengthAttr(36)
cam.CreateVerticalApertureAttr(17)
cam.CreateHorizontalApertureAttr(24)
cam.CreateClippingRangeAttr((.1,100))


def clip(attr, data):
    stage = Usd.Stage.CreateInMemory()
    source = stage.OverridePrim("/Action"+("/Mantle" if attr=="points" else ""))
    typ = Sdf.ValueTypeNames.Point3fArray if attr=="points" else Sdf.ValueTypeNames.Double3
    prop = source.CreateAttribute(attr,typ,custom=False)
    for t,v in data:
        prop.Set(v,t)
    return stage


layers = {"manifest":clip("points",[])}
for name, poses in (("kick",kick),("glide",glide)):
    layers[name] = clip("points",[(t,swimmer(b,w).points) for t,b,w in poses])
for t, pos in [(0,(-.12,0,0)),(24,(.12,.315,.025)),(48,(-.12,0,0))]:
    layers["tide.%03d"%t] = clip("xformOp:translate",[(t,pos)])
api = Usd.ClipsAPI(root.GetPrim())
api.SetClipSets(Sdf.StringListOp.CreateExplicit(["pulse","tide"]))
api.SetClipPrimPath("/Action","pulse")
api.SetClipPrimPath("/Action","tide")
api.SetClipActive([(0,0),(24,1)],"pulse")
api.SetClipTimes([(0,0),(12,12),(16,12),(24,20),(24,0),(34,10),(38,6),(48,16)],"pulse")
api.SetClipTemplateStartTime(0,"tide")
api.SetClipTemplateEndTime(48,"tide")
api.SetClipTemplateStride(24,"tide")
for ext in ("usda","usdc"):
    for name,l in layers.items():
        assert l.GetRootLayer().Export("octopus/"+name+"."+ext)
    api.SetClipAssetPaths([Sdf.AssetPath("octopus/"+name+"."+ext) for name in ("kick","glide")],"pulse")
    api.SetClipManifestAssetPath(Sdf.AssetPath("octopus/manifest."+ext),"pulse")
    api.SetClipTemplateAssetPath("octopus/tide.###."+ext,"tide")
    assert base.GetRootLayer().Export("octopus."+ext)

with Sdf.ZipFileWriter.CreateNew("octopus.usdz") as archive:
    for name in ["octopus.usdc"] + ["octopus/"+k+".usdc" for k in layers]:
        assert archive.AddFile(name)

stage = Usd.Stage.Open("octopus.usdz")
meshes = [UsdGeom.Mesh(p) for p in stage.Traverse() if p.IsA(UsdGeom.Mesh)]
heave = stage.GetPrimAtPath("/Octopus").GetAttribute("xformOp:translate")
print("Tide",heave.GetTimeSamples())
print("Arms",meshes[0].GetPointsAttr().GetTimeSamples())
assert heave.GetTimeSamples()==[0,24,48]
assert len(meshes)==3
with open("octopus.poses","wb") as output:
    for frame in (0,3,7.5,12,15,18,21,23.75,24,24.25,29.5,34,37,39,43,48):
        cache = UsdGeom.XformCache(frame)
        output.write(struct.pack("<fI", frame/24,len(meshes)))
        total = triangles = 0
        for mesh in meshes:
            world = cache.GetLocalToWorldTransform(mesh.GetPrim())
            indices = dict.fromkeys(mesh.GetFaceVertexIndicesAttr().Get())
            points = mesh.GetPointsAttr().Get(frame)
            output.write(struct.pack("<I",len(indices)))
            for i in indices:
                output.write(struct.pack("<3f",*world.Transform(Gf.Vec3d(points[i]))))
            total += len(indices)
            triangles += len(mesh.GetFaceVertexCountsAttr().Get())
        if frame==0:
            print(len(meshes),"meshes",total,"positions",triangles,"triangles")

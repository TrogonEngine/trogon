"""Generate a swimming spotted ray and evaluated point samples with usd-core 26.11."""
from math import cos, exp, pi, sin, sqrt, tau
import os
from pathlib import Path
import random
import struct
from pxr import Gf, Sdf, Usd, UsdGeom, UsdUtils, Vt

os.chdir(Path(__file__).parent)
stage = Usd.Stage.CreateInMemory()
stage.SetStartTimeCode(8)
stage.SetEndTimeCode(56)
stage.SetTimeCodesPerSecond(24)
UsdGeom.SetStageMetersPerUnit(stage, 1)
UsdGeom.SetStageUpAxis(stage, UsdGeom.Tokens.y)
root = UsdGeom.Xform.Define(stage, "/Reef")
stage.SetDefaultPrim(root.GetPrim())
refs = []
ink = (.004, .009, .026)
night = (.008, .026, .095)
denim = (.016, .105, .29)
lagoon = (.002, .38, .49)
sea = (.005, .71, .72)
ice = (.45, .92, .95)
ivory = (.82, .88, .79)
gold = (1, .46, .036)


def mix(a, b, t):
    return tuple(x + (y-x)*t for x, y in zip(a, b))


def disc(x, v, upper=1):
    # v runs from the leading edge to the trailing edge.
    r = abs(x)/2.76
    head = exp(-((x/.54)**4))
    lead = 1.02 + .40*head - 1.46*r**1.38
    rear = -.44 - (1-r)**.7 * (.30 + .32*(1-r)**2 + .48*exp(-(x/.45)**2))
    z = lead + (rear-lead)*v
    thickness = (.065 + .076*(1-r) + .21*exp(-(x/.65)**2))*sin(pi*v)**.54*sqrt(1-r**8)
    y = (.04+.09*head)*cos(pi*v) + .025*(1-r)
    return x, y+upper*thickness*(1 if upper>0 else .62), z


def swim(point, phase):
    x, y, z = point
    r = abs(x)/2.76
    # Wave travels from the shoulders toward the tips and trailing edge.
    lead = phase - 1.65*r + 1.05*z
    y += .12*sin(phase-.2) + .10*z*cos(phase+.25)
    y += 1.22*r**1.78*sin(lead)
    x *= 1-.103*r*r*sin(lead)**2
    z += .08*r*sin(phase-1.4*r)
    yaw = .09*sin(phase-.45)
    return Gf.Vec3f(x*cos(yaw)+z*sin(yaw), y, z*cos(yaw)-x*sin(yaw))


class Mesh:
    def __init__(self, name):
        self.mesh = UsdGeom.Mesh.Define(stage, "/Reef/"+name)
        self.verts, self.colors, self.faces = [], [], []

    def vertex(self, p, color):
        self.verts.append(p)
        self.colors.append(color)
        return len(self.verts)-1

    def globe(self, center, scale, color, n=10):
        k = len(self.verts)
        for j in range(7):
            b = (j/6-.5)*pi
            for i in range(n):
                a = tau*i/n
                self.vertex((center[0]+scale[0]*cos(a)*cos(b), center[1]+scale[1]*sin(b),
                             center[2]+scale[2]*sin(a)*cos(b)), color)
        for j in range(6):
            for i in range(n):
                a, b = k+j*n+i, k+j*n+(i+1)%n
                if j>0:
                    self.faces.append((a,a+n,b))
                if j<5:
                    self.faces.append((b,a+n,b+n))

    def write(self, normals=False, pose=swim):
        mesh = self.mesh
        mesh.CreateSubdivisionSchemeAttr("none")
        mesh.CreateDoubleSidedAttr(True)
        ids = [i for face in self.faces for i in face]
        mesh.CreateFaceVertexCountsAttr([3]*len(self.faces))
        mesh.CreateFaceVertexIndicesAttr(ids)
        mesh.CreateDisplayColorPrimvar("vertex").Set(self.colors)
        if normals:
            mesh.SetNormalsInterpolation("vertex")
        for frame in range(33):
            time = 8 + 1.5*frame
            points = [pose(p,tau*frame/32) for p in self.verts]
            mesh.CreatePointsAttr().Set(Vt.Vec3fArray(points),time)
            if normals:
                values = [Gf.Vec3f(0) for _ in points]
                for i,j,k in self.faces:
                    n = Gf.Cross(points[j]-points[i], points[k]-points[i])
                    for index in (i,j,k):
                        values[index] += n
                mesh.CreateNormalsAttr().Set(Vt.Vec3fArray([n.GetNormalized() for n in values]),time)
        refs.append((mesh,list(dict.fromkeys(ids))))


ray = Mesh("Mantle")
nx, nv = 48, 16
for side in (1,-1):
    for j in range(nv+1):
        v = .5-.5*cos(pi*j/nv)
        for i in range(nx+1):
            x = 2.76*(i*2/nx-1)
            r = abs(x)/2.76
            if side>0:
                color = mix(night,denim,.48+.44*cos(7*r+2*v))
                if j<3 or j>nv-3:
                    color = [ice,sea,lagoon][min(j,nv-j)]
                elif i<3 or i>nx-3:
                    color = mix(sea,denim,min(i,nx-i)/3)
            else:
                color = mix(ivory,lagoon,.08+.50*r)
            k = ray.vertex(disc(x,v,side),color)
            if i and j:
                pair = [(k-nx-2,k-nx-1,k-1),(k-nx-1,k,k-1)]
                ray.faces.extend(pair if side==1 else [face[::-1] for face in pair])
ray.write(normals=True)

details = Mesh("Starlight")
rng = random.Random(504)
for side in (-1,1):
    # Each spot follows the same surface wave as the wing below it.
    for i in range(1,12):
        x = .21*i
        a,b = disc(x,0)[2],disc(x,1)[2]
        for j in range(round((b-a)/-.27)):
            v = .17 + (.66*(j+.45+.14*cos(i*1.5)))/round((b-a)/-.27)
            if x<.54 and v<.48:
                continue
            radius = rng.uniform(.019,.061)
            offset = x + .079*sin(8*v+i)
            color = rng.choice([ice,sea,ice,(.96,.93,.70),(.12,.62,.97)])
            k = len(details.verts)
            for m in range(8):
                theta = m*tau/8
                xx,yy,zz = disc((offset+radius*cos(theta))*side,v+radius*sin(theta)/(a-b))
                details.vertex((xx,yy+.016,zz),color)
            for m in range(1,7):
                face = (k,k+m,k+m+1)
                details.faces.append(face if side>0 else face[::-1])
    x = .285*side
    details.globe((x,.363,.91),(.153,.143,.207),night,14)
    details.globe((x+.047*side,.424,1.003),(.12,.113,.137),gold,14)
    details.globe((x+.056*side,.448,1.035),(.104,.101,.121),ink,14)
    details.globe((x+.056*side-.036,.518,1.102),(.027,.03,.026),ivory)
details.write()

tail = Mesh("Whip")
for j in range(49):
    u = j/48
    radius = .016+.10*(1-u)**7
    for i in range(7):
        angle = tau*i/7
        k = tail.vertex((radius*cos(angle),radius*sin(angle),u),
                        ice if j>42 and j%4<2 else night)
        if j:
            a = k-7
            b = a+1 if i<6 else a-6
            tail.faces.extend([(a,k,b),(b,k,b+7)])


def sweep(p, phase):
    x,y,u = p
    x += 1.27*u**1.4*sin(phase-3.4*u+.3)
    y += -.095-.23*u+.27*u*sin(phase-4*u)
    return swim((x,y,-1.29-u*2.7),phase)


tail.write(pose=sweep)
camera = UsdGeom.Camera.Define(stage,"/Reef/Glide")
camera.AddTranslateOp().Set((2.05,6.26,6.17))
camera.AddRotateXYZOp().Set((-42,17,0))
camera.CreateFocalLengthAttr(33)
camera.CreateVerticalApertureAttr(18)
camera.CreateHorizontalApertureAttr(24)
camera.CreateClippingRangeAttr((.1,100))

for ext in ("usda","usdc"):
    assert stage.GetRootLayer().Export("ray."+ext)
assert UsdUtils.CreateNewUsdzPackage(Sdf.AssetPath("ray.usdc"),"ray.usdz")

# Evaluate the saved package with OpenUSD, including between-frame poses.
reopened = Usd.Stage.Open("ray.usdz")
with open("ray.poses","wb") as out:
    for time in (8, 8.75, 14, 20, 23.75, 32, 33.5, 41.75, 47, 47.75, 55.25, 56):
        out.write(struct.pack("<fI",(time-8)/24,len(refs)))
        for src, order in refs:
            mesh = UsdGeom.Mesh.Get(reopened,src.GetPath())
            points = mesh.GetPointsAttr().Get(time)
            out.write(struct.pack("<I",len(order)))
            for i in order:
                out.write(struct.pack("<3f",*points[i]))
print([(str(m.GetPath()),len(order),len(m.GetFaceVertexCountsAttr().Get())) for m,order in refs])

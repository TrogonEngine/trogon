"""Rebuild with usd-core 26.11 and an OpenSubdiv 3.7 reference executable.

c++ -O2 -std=c++17 subdivision.cpp -losdCPU -o /tmp/subdivision
OSD_REFERENCE=/tmp/subdivision python3 kettle.py
"""
import math
import os
import struct
from pathlib import Path
from pxr import Gf, Sdf, Usd, UsdGeom, UsdUtils
from subdivision import evaluate

os.chdir(Path(__file__).parent)
stage=Usd.Stage.CreateInMemory()
stage.SetStartTimeCode(0)
stage.SetEndTimeCode(48)
stage.SetTimeCodesPerSecond(24)
UsdGeom.SetStageMetersPerUnit(stage,1)
UsdGeom.SetStageUpAxis(stage,UsdGeom.Tokens.y)
root=UsdGeom.Xform.Define(stage,"/Kettle")
stage.SetDefaultPrim(root.GetPrim())
navy=(.003,.015,.036)
blue=(.003,.064,.117)
deep=(.002,.125,.147)
teal=(.006,.296,.31)
jade=(.025,.51,.39)
mint=(.136,.74,.51)
ivory=(1,.87,.52)
gold=(1,.48,.038)
amber=(.72,.185,.014)
ruby=(.46,.008,.012)
coral=(1,.054,.012)
flame=(1,.215,.012)
wood=(.143,.034,.018)
ink=(.018,.005,.007)
refs=[]
times=list(range(0,49,4))


class Shell:
    def __init__(self,name,scheme="catmullClark"):
        self.mesh=UsdGeom.Mesh.Define(stage,"/Kettle/"+name)
        self.scheme=scheme
        self.points,self.faces,self.colors,self.creases=[],[],[],[]
        self.chains,self.sharp=[],[]

    def revolve(self,profile,n):
        # The ring normal lies in the XY plane, so the same builder
        # can turn the body, the curved spout and the swept handle.
        start=len(self.points)
        for k,(x,y,r,ang,col,flute,crease) in enumerate(profile):
            c,s=math.cos(ang),math.sin(ang)
            for j in range(n):
                a=j*math.tau/n
                radius=r*(1+flute*math.cos(8*a))
                dx=radius*math.cos(a)
                self.points.append((x+c*dx,y+s*dx,radius*math.sin(a)))
                self.colors.append(col(j) if callable(col) else col)
            if crease:
                begin=start+k*n
                chain=[begin+j for j in range(n)]+[begin]
                self.chains.append(chain)
                self.sharp.append(crease)
                self.creases.extend([(a,b,crease) for a,b in zip(chain,chain[1:])])
            if k:
                for j in range(n):
                    a=start+(k-1)*n+j
                    b=start+(k-1)*n+(j+1)%n
                    if self.scheme=="loop":
                        self.faces.extend([(a,a+n,b),(b,a+n,b+n)])
                    else:
                        self.faces.append((a,a+n,b+n,b))

    def finish(self,deform=None):
        m=self.mesh
        m.CreateSubdivisionSchemeAttr(self.scheme)
        m.CreateFaceVertexCountsAttr([len(f) for f in self.faces])
        m.CreateFaceVertexIndicesAttr([i for face in self.faces for i in face])
        if self.chains:
            m.CreateCreaseLengthsAttr(list(map(len,self.chains)))
            m.CreateCreaseIndicesAttr([i for chain in self.chains for i in chain])
            m.CreateCreaseSharpnessesAttr(self.sharp)
        m.CreateDisplayColorPrimvar("vertex").Set(self.colors)
        if deform:
            for t in times:
                m.CreatePointsAttr().Set([deform(t,*p) for p in self.points],t)
        else:
            m.CreatePointsAttr(self.points)
        refs.append(self)


pot=Shell("Porcelain")
pot.revolve([(0,y,r,0,c,w,s) for y,r,c,w,s in [
    (-.82,.027,navy,0,0),(-.82,.49,navy,0,1.2),(-.77,.5,gold,0,1.3),
    (-.744,.47,navy,0,0),(-.69,.65,blue,.02,0),(-.57,.86,deep,.055,0),
    (-.39,.99,teal,.08,0),(-.16,1.04,jade,.075,0),
    (-.04,1.04,lambda i: ivory if i%4==0 else teal,.06,0),
    (.06,1.03,lambda i: ivory if i%4==0 else deep,.05,0),
    (.17,1.0,lambda i: ivory if i%2==1 else teal,.04,0),
    (.28,.96,lambda i: ivory if i%4==2 else deep,.025,0),
    (.38,.90,lambda i: ivory if i%4==2 else teal,.01,0),
    (.43,.86,blue,0,0),(.45,.845,gold,0,.9),(.48,.825,ivory,0,.9),
    (.51,.79,blue,0,0),(.6,.66,deep,0,0),(.63,.565,navy,0,.6),
    (.68,.56,navy,0,0),(.705,.585,amber,0,1.15),(.745,.585,gold,0,1.35),
    (.75,.51,gold,0,1.1),(.69,.50,navy,0,0),(.48,.69,navy,0,0),
    (.12,.76,blue,0,0),(-.27,.66,blue,0,0),(-.50,.045,navy,0,0)
]],32)
# Hollow, flared pouring lip. The centreline bends from left to up.
pot.revolve([(x,y,r,a,c,0,s) for x,y,r,a,c,s in [
    (-.69,-.15,.34,1.40,deep,0),(-.98,-.11,.34,1.28,teal,0),
    (-1.21,.04,.25,.88,jade,0),(-1.32,.26,.165,.4,teal,0),
    (-1.39,.51,.138,.43,deep,0),(-1.47,.645,.15,.65,navy,0),
    (-1.54,.718,.178,.45,gold,.75),(-1.57,.80,.21,.21,ivory,.85),
    (-1.57,.802,.158,.21,gold,1.1),(-1.53,.70,.12,.45,navy,0),
    (-1.42,.49,.065,.43,navy,0),(-1.32,.23,.045,.4,navy,0)
]],12)


def bounce(t):
    return math.sin(t*math.pi/48)**4


def pulse(t,x,y,z):
    f=bounce(t)
    return x*(1+.075*f),y*(1-.14*f)-.115*f,z*(1+.075*f)


pot.finish(pulse)
lid=Shell("Lid")
lid.revolve([(0,y,r,0,col,flute,sharp) for y,r,col,flute,sharp in [
    (.675,.01,navy,0,0),(.675,.46,ruby,0,.7),(.732,.464,ruby,0,0),
    (.75,.61,ruby,0,.8),(.78,.624,coral,0,1.25),(.805,.595,flame,0,.85),
    (.81,.548,amber,0,0),(.835,.537,gold,0,.65),(.88,.495,coral,.015,0),
    (.96,.35,coral,.07,0),(1.015,.20,flame,.065,0),(1.03,.152,ruby,0,0),
    (1.07,.15,gold,0,.8),(1.10,.082,wood,0,0),(1.15,.097,ink,0,0),
    (1.18,.183,navy,0,.7),(1.24,.19,teal,0,.8),(1.29,.108,gold,0,0),
    (1.295,.01,amber,0,0)
]],16)


def lift(t,x,y,z):
    h=bounce(t)
    a=.21*h*math.sin(t*math.pi/16)
    return x*math.cos(a)-(y-.8)*math.sin(a),.8+(y-.8)*math.cos(a)+x*math.sin(a)+.24*h,z


lid.finish(lift)
handle=Shell("Walnut","loop")
curve=[]
for i in range(17):
    a=-1.88+i*3.76/16
    col=([navy,gold,amber,ink,wood,wood,ink,wood,wood])[min(i,16-i)]
    r=(.16,.165,.135,.103,.088,.09,.105,.114,.12)[min(i,16-i)]
    x=.944+.665*math.cos(a)
    y=.067+.582*math.sin(a)
    if i==16: x,y=.54,.494
    if i==15: x,y=.77,.571
    curve.append((x,y,r,a,col,0,0))
handle.revolve(curve,10)
handle.finish(pulse)
cam=UsdGeom.Camera.Define(stage,"/Kettle/Studio")
cam.AddTranslateOp().Set((1.32,2.07,6.72))
cam.AddRotateXYZOp().Set((-15,11.11,0))
cam.CreateFocalLengthAttr(39)
cam.CreateVerticalApertureAttr(17)
cam.CreateHorizontalApertureAttr(24)
cam.CreateClippingRangeAttr((.1,100))
for ext in ("usda","usdc"):
    assert stage.GetRootLayer().Export("kettle."+ext)
assert UsdUtils.CreateNewUsdzPackage(Sdf.AssetPath("kettle.usdc"),"kettle.usdz")
with open("kettle.poses","wb") as file:
    for t in (0,3,6.5,10,14,18,24,29.5,34,40,44,48):
        file.write(struct.pack("<fI",t/24,len(refs)))
        total=0
        for item in refs:
            values=item.mesh.GetPointsAttr().Get(t)
            points=evaluate(values,item.faces,item.scheme,creases=item.creases)
            file.write(struct.pack("<I",len(points)))
            for point in points:
                file.write(struct.pack("<3f",*point))
            total+=len(points)
        if t==0:
            print("controls",sum(len(m.points) for m in refs),"refined",total)
            print("triangles",sum(len(m.faces)*(16 if m.scheme=="loop" else 32) for m in refs))

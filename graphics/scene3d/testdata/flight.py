"""Rebuild the articulated trogon and reference poses with usd-core 26.11."""
import math
import os
import struct
from pathlib import Path
from pxr import Gf, Sdf, Usd, UsdGeom, UsdSkel, UsdUtils, Vt

os.chdir(Path(__file__).parent)
stage = Usd.Stage.CreateInMemory()
stage.SetStartTimeCode(4)
stage.SetEndTimeCode(52)
stage.SetTimeCodesPerSecond(24)
UsdGeom.SetStageMetersPerUnit(stage, 1)
UsdGeom.SetStageUpAxis(stage, UsdGeom.Tokens.y)
root = UsdSkel.Root.Define(stage, "/Trogon")
stage.SetDefaultPrim(root.GetPrim())
model = UsdGeom.Xform.Define(stage, "/Trogon/Plumage")
api = UsdSkel.BindingAPI.Apply(model.GetPrim())
api.CreateSkeletonRel().SetTargets([Sdf.Path("/Trogon/Rig")])

joints = ["Chest", "Chest/Head", "Chest/Head/Bill", "Chest/Left", "Chest/Left/Fan",
          "Chest/Right", "Chest/Right/Fan", "Chest/Tail"]
parents = [-1, 0, 1, 0, 3, 0, 5, 0]
origins = [(0,0,0),(0,.53,.25),(0,.61,.77),(-.29,.29,0),(-1.16,.53,-.05),
           (.29,.29,0),(1.16,.53,-.05),(0,-.49,-.14)]
offsets = [Gf.Vec3f(p) - (Gf.Vec3f(origins[j]) if j>=0 else Gf.Vec3f()) for p,j in zip(origins,parents)]
order = [5, 6, 1, 2, 0, 7, 4, 3]
animated = [7, 1, 4, 6, 3, 5, 0]  # The bill keeps its rest transform.
bind = Gf.Matrix4d(1).SetTranslate((.17,-.08,.12))
refs = []

# Linear colors, from the near-black tips to the bright flight feathers.
ink = (.006,.011,.032)
navy = (.008,.047,.093)
teal = (.003,.26,.235)
jade = (.006,.48,.30)
mint = (.11,.83,.53)
blue = (.005,.33,.57)
ruby = (.92,.019,.025)
flame = (1,.102,.018)
gold = (1,.49,.025)
ivory = (1,.92,.62)
white = (1,1,1)

class Mesh:
    def __init__(self,name):
        self.schema = UsdGeom.Mesh.Define(stage,"/Trogon/Plumage/"+name)
        self.points, self.colors, self.weights, self.faces = [], [], [], []
        self.spread = {}

    def point(self,p,color,weights):
        self.points.append(Gf.Vec3f(bind.GetInverse().Transform(Gf.Vec3d(p))))
        self.colors.append(color)
        self.weights.append(weights)
        return len(self.points)-1

    def oval(self, center, radii, color, joint, segments=12, tilt=0):
        start = len(self.points)
        c,s = math.cos(tilt),math.sin(tilt)
        for k in range(9):
            b = math.pi*(k/8-.5)
            for i in range(segments):
                a = i*math.tau/segments
                x = radii[0]*math.cos(b)*math.cos(a)
                y = radii[1]*math.sin(b)
                z = radii[2]*math.cos(b)*math.sin(a)
                self.point((x+center[0],c*y-s*z+center[1],s*y+c*z+center[2]),color,{joint:1})
        for k in range(8):
            for i in range(segments):
                a = start+k*segments+i
                b = start+k*segments+(i+1)%segments
                if k>0: self.faces.append((a,a+segments,b))
                if k<7: self.faces.append((b,a+segments,b+segments))

    def feather(self,base,tip,width,color,joint,outer=None,fan=0):
        start = len(self.points)
        d = Gf.Vec3d(tip)-Gf.Vec3d(base)
        across = Gf.Vec3d(-d[1],d[0],0).GetNormalized()
        normal = Gf.Cross(d,across).GetNormalized()
        for k,(u,w) in enumerate([(0,.35),(.34,.96),(.68,1),(.91,.62),(1,.04)]):
            center = Gf.Vec3d(base)+u*d + (.11*math.sin(math.pi*u))*normal
            weight = max(0,min(1, (abs(center[0])-.68)/.86)) if outer else 0
            weights = {joint:1-weight}
            if outer: weights[outer]=weight
            for i in range(6):
                a = math.tau*i/6
                p = center + width*w*(math.cos(a)*across+.38*math.sin(a)*normal)
                idx=self.point(p,color,weights)
                if fan: self.spread[idx]=Gf.Vec3f(fan*u*u,-.10*u,.09*u)
            if k:
                for i in range(6):
                    a=start+(k-1)*6+i
                    b=start+(k-1)*6+(i+1)%6
                    self.faces.extend([(a,b,a+6),(b,b+6,a+6)])

    def write(self,rigid=None):
        m=self.schema
        m.CreateSubdivisionSchemeAttr("none")
        m.CreatePointsAttr(self.points)
        indices=[x for face in self.faces for x in face]
        m.CreateFaceVertexCountsAttr([3]*len(self.faces))
        m.CreateFaceVertexIndicesAttr(indices)
        m.CreateDisplayColorPrimvar("vertex").Set(self.colors)
        binding=UsdSkel.BindingAPI.Apply(m.GetPrim())
        binding.CreateGeomBindTransformAttr(bind)
        if rigid is None:
            binding.CreateJointsAttr([joints[j] for j in order])
            ids,weights=[],[]
            for w in self.weights:
                entries=list(w.items())+[(0,0)]*(2-len(w))
                ids.extend(order.index(j) for j,_ in entries)
                weights.extend(v for _,v in entries)
            binding.CreateJointIndicesPrimvar(False,2).Set(ids)
            binding.CreateJointWeightsPrimvar(False,2).Set(weights)
        else:
            binding.SetRigidJointInfluence(rigid,1)
        if self.spread:
            shape=UsdSkel.BlendShape.Define(stage,m.GetPath().AppendChild("Furl"))
            shape.CreatePointIndicesAttr(list(self.spread.keys()))
            shape.CreateOffsetsAttr(list(self.spread.values()))
            half=shape.CreateInbetween("curl")
            half.SetWeight(.375)
            half.SetOffsets([Gf.Vec3f(v[0]*.18,v[1],-v[2]*2) for v in self.spread.values()])
            binding.CreateBlendShapesAttr(["Furl"])
            binding.CreateBlendShapeTargetsRel().SetTargets([shape.GetPath()])
        refs.append((m,binding,list(dict.fromkeys(indices))))

body=Mesh("Body")
body.oval((0,-.10,.02),(.48,.77,.48),navy,0,24,.23)
body.oval((0,-.24,.28),(.42,.57,.36),ruby,0,20,.24)
body.oval((0,.12,.26),(.469,.31,.377),ivory,0,20)
body.oval((0,.28,.23),(.498,.436,.458),teal,0,20)
body.oval((0,.675,.32),(.513,.482,.51),jade,1,24)
body.oval((0,.63,.48),(.485,.35,.41),ink,1,22)
for side in [-1,1]:
    body.oval((side*.307,.715,.758),(.151,.155,.081),gold,1)
    body.oval((side*.306,.717,.788),(.125,.124,.098),ink,1)
    body.oval((side*.306-.028,.757,.878),(.031,.031,.024),white,1,8)
    body.feather((side*.12,1,.37),(side*.21,1.17,-.34),.15,teal,1)
    body.feather((side*.03,1,.40),(side*.04,1.25,-.28),.14,jade,1)
for i in range(-3,4):
    body.feather((0,-.34,-.17),(i*.207,-2.01+.25*abs(i),-.67),.158,[teal,blue,navy,ink][abs(i)],7)
body.write()
bill=Mesh("Bill")
bill.oval((0,.57,.894),(.152,.116,.268),gold,2,12,-.23)
bill.oval((0,.49,.87),(.113,.08,.21),flame,2,12,-.25)
bill.write(2)
wings=Mesh("Wings")
for side in (-1,1):
    arm,fan=(3,4) if side<0 else (5,6)
    wings.feather((side*.21,.29,-.11),(side*1.9,.68,-.17),.25,navy,arm,fan)
    for i in range(10):
        u=i/9
        wings.feather((side*(.38+.63*u),.20+.3*u,-.11),
                      (side*(.79+1.94*u),-.82+1.82*u,-.34-.13*u),.217,
                      [navy,teal,navy,blue,navy,blue,navy,blue,teal,ink][i],arm,fan,side*(u-.42)*.41)
    for i in range(9):
        u=i/8
        wings.feather((side*.38,.28,.013),
                      (side*(.70+1.35*u),-.41+1.20*u,-.05),.177,
                      [teal,jade,teal,jade,teal,jade,teal,jade,mint][i],arm,fan)
    for i in range(6):
        u=i/5
        wings.feather((side*.29,.32,.097),
                      (side*(.66+.80*u),-.04+.75*u,.087),.155,
                      [jade,teal,mint,jade,mint,jade][i],arm,fan)
wings.write()

rig=UsdSkel.Skeleton.Define(stage,"/Trogon/Rig")
rig.AddTranslateOp().Set((.05,.03,-.05))
rig.CreateJointsAttr(joints)
rig.CreateBindTransformsAttr([Gf.Matrix4d(1).SetTranslate(p) for p in origins])
rig.CreateRestTransformsAttr([Gf.Matrix4d(1).SetTranslate(Gf.Vec3d(p)) for p in offsets])
anim=UsdSkel.Animation.Define(stage,"/Trogon/Rig/Flight")
UsdSkel.BindingAPI.Apply(rig.GetPrim()).CreateAnimationSourceRel().SetTargets([anim.GetPath()])
anim.CreateJointsAttr([joints[i] for i in animated])
anim.CreateScalesAttr([Gf.Vec3h(1) for i in animated])
anim.CreateBlendShapesAttr(["Unused","Furl"])
for frame in range(0,49,6):
    phase=frame*math.tau/48
    def turn(joint):
        angle=[-5,23,0,-24,-25,24,25,8][joint]
        axis=Gf.Vec3d.YAxis() if joint in [0,1] else Gf.Vec3d.ZAxis()
        return Gf.Quatf(Gf.Rotation(axis,angle*math.sin(phase+(1.1 if joint in [4,6] else 0))).GetQuat())
    pos=list(offsets)
    pos[0]=Gf.Vec3f(.06*math.sin(phase),-.14*math.cos(phase),0)
    anim.CreateTranslationsAttr().Set([pos[j] for j in animated],4+frame)
    anim.CreateRotationsAttr().Set([turn(j) for j in animated],4+frame)
for t,v in [(4,0),(28,1),(52,0)]: anim.CreateBlendShapeWeightsAttr().Set([.25,v],t)

cam=UsdGeom.Camera.Define(stage,"/Trogon/Portrait")
cam.AddTranslateOp().Set((1.5,.82,9.9))
cam.AddRotateXYZOp().Set((-6,8.5,0))
cam.CreateFocalLengthAttr(34)
cam.CreateVerticalApertureAttr(17)
cam.CreateHorizontalApertureAttr(23)
cam.CreateClippingRangeAttr((.1,100))
for ext in ("usda","usdc"):
    assert stage.GetRootLayer().Export("flight."+ext)
assert UsdUtils.CreateNewUsdzPackage(Sdf.AssetPath("flight.usdc"),"flight.usdz")

# Record the actual OpenUSD evaluation, including sparse in-betweens,
# influences, joint remapping and skeleton placement in world space.
cache=UsdSkel.Cache()
cache.Populate(root,Usd.PrimDefaultPredicate)
query=cache.GetSkelQuery(rig)
with open("flight.poses","wb") as file:
    for time in [4,8.5,13,16,22,28,34,43,48.5,52]:
        skin=query.ComputeSkinningTransforms(time)
        world=rig.ComputeLocalToWorldTransform(time)
        file.write(struct.pack("<fI",(time-4)/24,len(refs)))
        total=0
        for mesh,binding,order in refs:
            target=cache.GetSkinningQuery(mesh.GetPrim())
            points=mesh.GetPointsAttr().Get(time)
            if target.HasBlendShapes():
                weights=query.GetAnimQuery().ComputeBlendShapeWeights(time)
                weights=target.GetBlendShapeMapper().Remap(weights)
                shape=UsdSkel.BlendShapeQuery(binding)
                args=shape.ComputeSubShapeWeights(weights)
                assert shape.ComputeDeformedPoints(*args,shape.ComputeBlendShapePointIndices(),
                                                    shape.ComputeSubShapePointOffsets(),points)
            assert target.ComputeSkinnedPoints(skin,points,time)
            file.write(struct.pack("<I",len(order)))
            for i in order:
                v=world.Transform(Gf.Vec3d(points[i]))
                file.write(struct.pack("<3f",*v))
            total+=len(order)
        print(time,total)

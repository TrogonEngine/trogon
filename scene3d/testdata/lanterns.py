"""Rebuild the twin lanterns and their reference poses using usd-core 26.11."""
import math
import os
import struct
from pathlib import Path
from pxr import Gf, Sdf, Usd, UsdGeom, UsdSkel, UsdUtils

os.chdir(Path(__file__).parent)
stage = Usd.Stage.CreateInMemory()
stage.SetStartTimeCode(0)
stage.SetEndTimeCode(48)
stage.SetTimeCodesPerSecond(24)
UsdGeom.SetStageMetersPerUnit(stage, 1)
UsdGeom.SetStageUpAxis(stage, UsdGeom.Tokens.y)
root = UsdSkel.Root.Define(stage, "/Lanterns")
stage.SetDefaultPrim(root.GetPrim())

night, ocean, teal, jade = (.008,.016,.045), (.007,.08,.20), (.002,.30,.36), (.035,.68,.51)
gold, honey, copper, cream = (1,.54,.055), (.89,.30,.018), (.31,.068,.013), (1,.88,.47)
coral, ruby = (.99,.072,.025), (.41,.009,.038)
points, colors, indices, weights = [], [], [], []
count = 64
# One turned surface with enamel flutes, polished brass rims and two finials.
top = [(.93,.54,night),(.95,.56,honey),(.99,.56,gold),(1,.51,copper),
       (1.035,.48,night),(1.07,.46,teal),(1.09,.465,gold),(1.12,.46,honey),
       (1.14,.45,copper),(1.19,.36,night),(1.225,.27,ocean),(1.25,.19,jade),
       (1.27,.18,copper),(1.29,.19,gold),(1.32,.16,honey),(1.335,.085,copper),
       (1.39,.075,night),(1.43,.117,gold),(1.485,.125,honey),(1.54,.081,gold),
       (1.57,.002,copper)]
rows = [(-y,r,c) for y,r,c in reversed(top)]
for k in range(33):
    y = (k-16)*.057
    rows.append((y,.55+.32*math.cos(y*math.pi/1.9)**.7,None))
rows.extend(top)
for row,(y,r,c) in enumerate(rows):
    t = max(0,min(1,(y+.915)/1.83))
    w = t*t*(3-2*t)
    for i in range(count):
        angle = math.tau*i/count
        j = i%8
        radius = r
        if c is None:
            radius *= 1-.064*math.cos(8*angle)
            band = abs(row-len(top)-16)
            col = [gold,night,ocean,teal,jade,teal,ocean,night][j]
            if (i//8)%2 == 1:
                col = [gold,night,ruby,coral,honey,coral,ruby,night][j]
            if band in (13,15):
                col = honey if j else cream
            if j and abs(j-4)*2+band<=6:
                col = cream if band<2 and j==4 else gold if abs(j-4)*2+band>=4 else night
        else:
            col = c
            if 1.14<abs(y)<1.27:
                radius*=1+.03*math.cos(16*angle)
                if i%4==0: col=gold
        points.append((radius*math.cos(angle),y,radius*math.sin(angle)))
        colors.append(col)
        weights.extend([1-w,w])
        if row:
            a,b=(row-1)*count+i,(row-1)*count+(i+1)%count
            indices.extend([a,a+count,b,b,a+count,b+count])

refs = []
offset = Gf.Vec3d(.13,.04,-.07)
bind = Gf.Matrix4d(1).SetTranslate(offset)
joints = ["Base","Base/Crown"]
for side,name,method in [(1,"Right","dualQuaternion"),(-1,"Left","classicLinear")]:
    path="/Lanterns/"+name
    group=UsdGeom.Xform.Define(stage,path)
    group.AddTranslateOp().Set((1.115*side,0,0))
    rig=UsdSkel.Skeleton.Define(stage,path+"/Rig")
    rig.AddTranslateOp().Set(-offset)
    rig.CreateJointsAttr(joints)
    rig.CreateBindTransformsAttr([bind,bind])
    rig.CreateRestTransformsAttr([bind,Gf.Matrix4d(1)])
    anim=UsdSkel.Animation.Define(stage,path+"/Rig/Twist")
    UsdSkel.BindingAPI.Apply(rig.GetPrim()).CreateAnimationSourceRel().SetTargets([anim.GetPath()])
    anim.CreateJointsAttr(joints)
    anim.CreateScalesAttr([Gf.Vec3h(1)]*2)
    for frame in range(0,49,4):
        turn = math.sin(math.pi*frame/48)**2
        def rot(angle):
            return Gf.Quatf(Gf.Rotation(Gf.Vec3d.YAxis(),angle).GetQuat())
        anim.CreateTranslationsAttr().Set([Gf.Vec3f(offset),Gf.Vec3f(.09*turn,.065*turn,0)],frame)
        anim.CreateRotationsAttr().Set([rot(-81*turn),rot(162*turn)],frame)
    mesh=UsdGeom.Mesh.Define(stage,path+"/"+method)
    mesh.CreateSubdivisionSchemeAttr("none")
    mesh.CreatePointsAttr(points)
    mesh.CreateFaceVertexCountsAttr([3]*(len(indices)//3))
    mesh.CreateFaceVertexIndicesAttr(indices)
    mesh.CreateDisplayColorPrimvar("vertex").Set(colors)
    api=UsdSkel.BindingAPI.Apply(mesh.GetPrim())
    api.CreateSkeletonRel().SetTargets([rig.GetPath()])
    api.CreateSkinningMethodAttr(method)
    api.CreateGeomBindTransformAttr(bind)
    api.CreateJointIndicesPrimvar(False,2).Set([0,1]*len(points))
    api.CreateJointWeightsPrimvar(False,2).Set(weights)
    refs.append((rig,mesh))

cam=UsdGeom.Camera.Define(stage,"/Lanterns/Twist")
cam.AddTranslateOp().Set((0,.7,8))
cam.AddRotateXYZOp().Set((-5,0,0))
cam.CreateFocalLengthAttr(36)
cam.CreateVerticalApertureAttr(17)
cam.CreateHorizontalApertureAttr(25)
cam.CreateClippingRangeAttr((.1,100))
for ext in ("usda","usdc"):
    assert stage.GetRootLayer().Export("lanterns."+ext)
assert UsdUtils.CreateNewUsdzPackage(Sdf.AssetPath("lanterns.usdc"),"lanterns.usdz")

cache=UsdSkel.Cache()
cache.Populate(root,Usd.PrimDefaultPredicate)
order=list(dict.fromkeys(indices))
with open("lanterns.poses","wb") as file:
    for t in (0,3.5,8,11,15.5,20,24,27.5,33,38.5,44,48):
        file.write(struct.pack("<fI",t/24,len(refs)))
        for rig,mesh in refs:
            skin=cache.GetSkelQuery(rig).ComputeSkinningTransforms(t)
            world=rig.ComputeLocalToWorldTransform(t)
            target=cache.GetSkinningQuery(mesh.GetPrim())
            pose=mesh.GetPointsAttr().Get(t)
            assert target.ComputeSkinnedPoints(skin,pose,t)
            file.write(struct.pack("<I",len(order)))
            for i in order:
                v=world.Transform(Gf.Vec3d(pose[i]))
                file.write(struct.pack("<3f",*v))
            if t==24:
                mid=(len(rows)//2)*count
                print(mesh.GetPrim().GetName(),"diameter", (pose[mid]-pose[mid+count//2]).GetLength())
print("vertices",2*len(order),"triangles",2*len(indices)//3)

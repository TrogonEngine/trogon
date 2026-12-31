"""Generate independent limit positions using subdivision.cpp and OpenSubdiv 3.7."""
import json
import os
from pathlib import Path
import subprocess


def evaluate(points, faces, scheme="catmullClark", levels=2, boundary="edgeAndCorner",
             creases=(), corners=(), smooth=False):
    args = [levels, ("catmullClark", "loop", "bilinear").index(scheme),
            ("none", "edgeOnly", "edgeAndCorner").index(boundary), int(smooth),
            len(points), len(faces), len(creases), len(corners)]
    rows = [args, *points, *[[len(f), *f] for f in faces], *creases, *corners]
    text = "\n".join(" ".join(map(str, row)) for row in rows)+"\n"
    ref = os.environ.get("OSD_REFERENCE", "/tmp/trogon-osd/verify")
    lines = subprocess.check_output([ref],input=text,text=True).splitlines()
    assert lines[-1]=="end"
    return [list(map(float, line.split())) for line in lines[:-1]]


if __name__ == "__main__":
    cube = [(x,y,z) for z in (-1,1) for y in (-1,1) for x in (-1,1)]
    quads = [[0,2,3,1],[4,5,7,6],[0,1,5,4],[1,3,7,5],[3,2,6,7],[2,0,4,6]]
    tris = [[0,2,3],[0,3,1]]+quads[1:]
    pyramid = [(-1,0,-1),(1,0,-1),(1,0,1),(-1,0,1),(0,1.5,0)]
    cap = [[0,4,1],[1,4,2],[2,4,3],[3,4,0]]
    closed = cap+[[0,1,2],[2,3,0]]
    grid = [(x,y,(x*y)%3) for y in range(5) for x in range(5)]
    patch = [[x,x+1,x+6,x+5] for x in range(20) if x%5!=4]
    tests = {}
    def case(name, points, faces, scheme="catmullClark", levels=1,
             boundary="edgeAndCorner", smooth=False, creases=(), corners=()):
        expected=evaluate(points,faces,scheme,levels,boundary,creases,corners,smooth)
        tests[name]=dict(points=points,faces=faces,scheme=scheme,levels=levels,
                         boundary=boundary,smooth=smooth,creases=creases,
                         corners=corners,expected=expected)
        print(name,len(expected))
    case("cube",cube,quads)
    case("pinned",cube,quads,corners=[(4,10)])
    case("crease",cube,quads,creases=[(0,1,10),(1,3,10),(3,7,10)])
    case("fractional",cube,quads,levels=2,creases=[(4,5,.3),(5,7,.7),(7,6,1.5),(6,4,1.5)],corners=[(1,.6)])
    case("mixed",cube,tris,levels=2,smooth=True)
    case("bilinear",cube,tris,scheme="bilinear")
    case("fan",pyramid,cap,scheme="loop",levels=2)
    case("loop",pyramid,closed,scheme="loop",levels=2,creases=[(0,1,10),(1,2,10)])
    case("edgeOnly",grid,patch,boundary="edgeOnly")
    case("edgeAndCorner",grid,patch)
    case("none",grid,patch,boundary="none")
    Path(__file__).with_suffix(".json").write_text(json.dumps(tests,separators=(",",":"))+"\n")

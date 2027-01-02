package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

type vec = mgl32.Vec3
type pair = mgl32.Vec2
type controls = mgl32.Vec4

// The crest sweeps across the wind with a different bend for each ridge.
// Lean, bow and curl describe the spine in units of the ridge width.
type ridge struct {
	z, height, width, depth, start, speed float32
	lean, bow, curl                       float32
}

var ridges = [4]ridge{
	{-.96, 3.48, 7.16, 13.25, -3.41, .49, .245, .79, .165},
	{-12.6, 3.83, 9.5, 11.2, -9.2, .36, -.46, .79, -.27},
	{-16.2, 4.43, 9.8, 12.7, 5.75, .28, -.32, .57, -.23},
	{-30, 5.35, 14.1, 15.9, -10.7, .27, .12, .35, -.21},
}

func sin(x float32) float32 { return float32(math.Sin(float64(x))) }
func cos(x float32) float32 { return float32(math.Cos(float64(x))) }

// Repeat each train at a different spacing. Only the nearest crest can
// contribute at a point, so crossing the wrap leaves the surface continuous.
func centers(seconds float64) (c controls) {
	for i, d := range ridges {
		edge := float64(d.width) * 1.8
		c[i] = float32(math.Mod(float64(d.start)+edge+float64(seconds*float64(d.speed)), 2*edge) - edge)
	}
	return
}

func (d ridge) wrap(dx float32) float32 {
	period := 3.6 * d.width
	return dx - float32(period*float32(math.Floor(float64(dx/period+.5))))
}

// crest returns the lateral displacement and its derivative along Z.
// The travelling bend completes four cycles per repeat distance. Its
// phase and tangent match across the periodic boundary.
func (d ridge) crest(v, center float32) (float32, float32) {
	x := float32(v*(d.lean+float32(d.bow*v))) + float32(d.curl*sin(5*v))
	dx := d.lean + float32(2*d.bow*v) + float32(5*d.curl*cos(5*v))
	phase := float32(8*v) - (8*math.Pi/3.6)*center/d.width
	x += float32(.036 * sin(phase))
	dx += float32(.288 * cos(phase))
	return d.width * x, d.width * dx / d.depth
}

// A narrow rounded brink joins a broad windward slope to a short slip
// face. Taper both ends and return height and negative X/Z derivatives.
func (d ridge) sample(x, z, center float32) vec {
	v := (z - d.z) / d.depth
	taper := 1 - float32(v*v)
	if taper <= 0 {
		return vec{}
	}
	bend, slope := d.crest(v, center)
	dx := d.wrap(x - center - bend)
	w := .84 * d.width
	if dx < 0 {
		w = 1.64 * d.width
	}
	u := dx / w
	if u*u >= 1 {
		return vec{}
	}
	q := float32(math.Sqrt(float64(float32(u*u) + .0001)))
	a := max(0, 1-q)
	f := a * a * (1 + float32(.8*q))
	g := 1.2 * d.height * taper * taper * a * (1 + float32(2*q)) * u / (w * q)
	return vec{d.height * taper * taper * f, g, 4*d.height*v*taper*f/d.depth - float32(g*slope)}
}

func vertex(_ uint32, p, n vec, c controls) (vec, vec) {
	slope := n.Mul(1 / n[1])
	for i, d := range ridges {
		v := d.sample(p[0], p[2], c[i])
		p[1] += v[0]
		slope[0] += v[1]
		slope[2] += v[2]
	}
	return p, slope.Normalize()
}

// Generate the four constant footprints from the same data the particle
// integrator uses. Only the four X coordinates change during playback.
func sandMotion() render.Deformation {
	var code strings.Builder
	code.WriteString(`
fn dune(p:vec2<f32>,center:vec2<f32>,radius:vec2<f32>,height:f32,b:vec3<f32>)->vec3<f32>{
    let v=(p.y-center.y)/radius.y;
    let taper=1.0-v*v;
    if taper<=0.0 {return vec3<f32>(0.0);}
    let phase=8.0*v-(8.0*3.14159265359/3.6)*center.x/radius.x;
    let bend=radius.x*(v*(b.x+b.y*v)+b.z*sin(5.0*v)+0.036*sin(phase));
    let slope=radius.x*(b.x+2.0*b.y*v+5.0*b.z*cos(5.0*v)+0.288*cos(phase))/radius.y;
    let period=3.6*radius.x;
    let x=p.x-center.x-bend;
    let dx=x-period*floor(x/period+0.5);
    let w=radius.x*select(1.64,0.84,dx>=0.0);
    let u=dx/w;
    let q=sqrt(u*u+0.0001);
    let a=max(0.0,1.0-q);
    let f=a*a*(1.0+0.8*q);
    let g=1.2*height*taper*taper*a*(1.0+2.0*q)*u/(w*q);
    return vec3<f32>(height*taper*taper*f,g,4.0*height*v*taper*f/radius.y-g*slope);
}
fn deform_vertex(i:u32, p:vec3<f32>, n:vec3<f32>, c:vec4<f32>)->DeformedVertex{
    var lift=vec3<f32>(0.0);
`)
	var bound float32
	for i, d := range ridges {
		fmt.Fprintf(&code, "    lift+=dune(p.xz,vec2<f32>(c[%d],%.7f),vec2<f32>(%.7f,%.7f),%.7f,vec3<f32>(%.7f,%.7f,%.7f));\n", i, d.z, d.width, d.depth, d.height, d.lean, d.bow, d.curl)
		bound += d.height
	}
	code.WriteString(`
    let normal=normalize(n/n.y+vec3<f32>(lift.y,0.0,lift.z));
    return DeformedVertex(p+vec3<f32>(0.0,lift.x,0.0),normal);
}
`)
	return render.Deformation{MaxDisplacement: bound, Vertex: vertex, WGSL: code.String()}
}

// Curved, asymmetric ridges, with a sharper brink than the basin.
func bed(x, z float32) float32 {
	u := float32(.57*z) + float32(.17*x) + float32(.68*sin(float32(.37*x)-float32(.13*z))) + float32(.2*sin(float32(.59*x)+float32(.35*z)))
	v := sin(u + float32(.46*sin(u)))
	h := float32(.11*v) + float32(.24*sin(float32(.22*x)-float32(.17*z))) + float32(.13*sin(float32(.4*x)+float32(.09*z)))
	far := min(1, max(0, (-z-17)/33))
	return h + float32(far*(2.5+float32(2.9*sin(float32(.18*z)-float32(.076*x)+float32(1.7*sin(.108*x))))+float32(.78*sin(float32(.41*x)+float32(.25*z)))))
}

func surface(x, z float32, c controls) float32 {
	y := bed(x, z)
	for i, d := range ridges {
		y += d.sample(x, z, c[i])[0]
	}
	return y
}

// Pack more samples near the camera and continue past the shadow range.
func terrain() *gfx.MeshData {
	const nx, nz = 416, 288
	m := &gfx.MeshData{Label: "windward slopes", Format: gfx.MeshPosNormalUVTangent,
		Vertices: make([]float32, 0, (nx+1)*(nz+1)*12), Indices: make([]uint32, 0, nx*nz*6)}
	for j := range nz + 1 {
		v := float32(j) / nz
		z := 10 - 28*v - 104*v*v*v*v*v
		for i := range nx + 1 {
			u := 2*float32(i)/nx - 1
			x := 15*u + 108*u*u*u*u*u*u*u
			const eps = .035
			n := vec{bed(x-eps, z) - bed(x+eps, z), 2 * eps, bed(x, z-eps) - bed(x, z+eps)}.Normalize()
			twist := .084*sin(.71*z+.28*x) + .042*sin(1.5*z-.84*x)
			m.Vertices = append(m.Vertices, x, bed(x, z), z, n[0], n[1], n[2], (x+twist)*.173, z*.174, 1, 0, 0, -1)
			if i > 0 && j > 0 {
				k := uint32(j*(nx+1) + i)
				m.Indices = append(m.Indices, k-nx-2, k-nx-1, k, k-nx-2, k, k-1)
			}
		}
	}
	return m
}

// Fine mineral grains and seamless ripple normals use separate maps.
// The material can advect the ripples without sliding every grain.
func sandMaps(r *render.Renderer) (gfx.MaterialTextures, error) {
	const n = 512
	albedo, norm := make([]byte, n*n*4), make([]byte, n*n*4)
	rng := rand.New(rand.NewPCG(78, 831))
	ridge := func(u, v float32) float32 {
		q := 29*u + 1.89*sin(v+2*u) + .91*sin(3*v-u) + .55*sin(7*v+u)
		return sin(q) + .26*sin(2*q+.6) + .07*sin(3*q)
	}
	const tau = 2 * math.Pi / n
	for i := range n * n {
		u, v := float32(i%n)*tau, float32(i/n)*tau
		grain := rng.Float32() - .5
		lum := byte(214 + 64*grain)
		k := 4 * i
		albedo[k], albedo[k+1], albedo[k+2], albedo[k+3] = lum, lum, lum, 255
		dx := ridge(u-tau, v) - ridge(u+tau, v)
		dz := ridge(u, v-tau) - ridge(u, v+tau)
		normal := vec{.205*dx + grain*.17, .205*dz + .17*(rng.Float32()-.5), 1}.Normalize()
		for a, c := range normal {
			norm[k+a] = byte(127.5 + 127.5*c)
		}
		norm[k+3] = 255
	}
	var maps gfx.MaterialTextures
	for i, data := range [][]byte{albedo, norm} {
		t, err := surfaces.SquareTexture("sand", n, data, i == 0)
		if err != nil {
			return maps, err
		}
		id, err := r.UploadTexture(&t)
		if err != nil {
			return maps, err
		}
		if i == 0 {
			maps.BaseColor = id
		} else {
			maps.Normal = id
		}
	}
	return maps, nil
}

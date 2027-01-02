package render

import (
	"fmt"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func weaveHelpers(w *gfx.Weave) string {
	var bits uint64
	count := 0
	width := len(w.Pattern[0])
	for y, row := range w.Pattern {
		for x, top := range row {
			if top == '1' {
				bits |= 1 << uint(y*width+x)
				count++
			}
		}
	}
	rgb := func(v mgl32.Vec3) string {
		return fmt.Sprintf("vec3<f32>(%s,%s,%s)", wgslFloat(v[0]), wgslFloat(v[1]), wgslFloat(v[2]))
	}
	src, _ := builtinFile("weave.wgsl")
	return fmt.Sprintf(`
const WEAVE_SIZE=vec2<f32>(%d.0,%d.0);
const WEAVE_BITS=vec2<u32>(%du,%du);
const WEAVE_DENSITY=vec2<f32>(%s,%s);
const WEAVE_SHARE=%s;
const WEAVE_WARP=%s;
const WEAVE_WEFT=%s;
const WEAVE_CRIMP=%s;
`, width, len(w.Pattern), uint32(bits), uint32(bits>>32), wgslFloat(w.Threads[0]), wgslFloat(w.Threads[1]), wgslFloat(float32(count)/float32(width*len(w.Pattern))), rgb(w.Warp), rgb(w.Weft), wgslFloat(w.Crimp)) + src
}

func weaveLighting(src string) string {
	const include = `#include "pbr.wgsl"`
	if strings.Contains(src, include) {
		pbr, _ := builtinFile("pbr.wgsl")
		src = strings.Replace(src, include, pbr, 1)
	}
	return strings.Replace(src, "let fit = ltc_fit(rough, dot(n, v));", `var fit = ltc_fit(rough, dot(n, v));
    fit.minv = weave_ltc(fit.minv,polygon.local);`, 1)
}

const weaveUV = `
let weave_rotation=material.coating.xy;
let thread_uv=vec2<f32>(dot(surface_uv0,weave_rotation),dot(surface_uv0,vec2<f32>(-weave_rotation.y,weave_rotation.x)))*WEAVE_DENSITY;
let thread_pixel=abs(dpdx(thread_uv))+abs(dpdy(thread_uv));
`

const weaveShade = `
let fine_threads=1.0-smoothstep(0.22,0.95,max(thread_pixel.x,thread_pixel.y));
let warp=mix(WEAVE_SHARE,weave_coverage(thread_uv,thread_pixel),fine_threads);
albedo*=mix(WEAVE_WEFT,WEAVE_WARP,warp);
var warp_u=in.tangent.xyz-n*dot(n,in.tangent.xyz);
if dot(warp_u,warp_u)<1e-8 {warp_u=cross(n,select(vec3<f32>(0,1,0),vec3<f32>(1,0,0),abs(n.y)>0.9));}
warp_u=normalize(warp_u);
let across=warp_u*weave_rotation.x+cross(n,warp_u)*(weave_rotation.y*in.tangent.w*side);
let along=cross(n,across)*in.tangent.w*side;
let bend=sin(fract(thread_uv)*6.2831853)*WEAVE_CRIMP*fine_threads;
n=normalize(n-bend.x*warp*across-bend.y*(1.0-warp)*along);
thread_axis=normalize(across-n*dot(n,across));
let strength=select(abs(layers.finish.y),0.85,layers.finish.y==0.0);
thread_strength=strength*(2.0*warp-1.0);
layers.finish.y=thread_strength;
raw=clamp(sqrt(sqrt(raw*raw*raw*raw+0.125*WEAVE_CRIMP*WEAVE_CRIMP*(1.0-fine_threads))),0.045,1.0);
`

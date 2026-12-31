#version 300 es
precision highp float;
precision highp int;
in vec3 world, N;
in vec2 coords, alternate;
in vec4 vertexColor;
uniform int secondary;
uniform int materialShader;
uniform float shaderTime;
uniform vec4 shaderUniforms[16];
uniform bool feed;
in vec4 T;
out vec4 color;
uniform vec4 base, properties;
uniform vec3 eye, sun, light, emission;
uniform float ambient, dispersion;
uniform sampler2D albedoMap, metalsMap, normalMap, emissionMap;
uniform bool mapped, hasEnvironment;
uniform highp samplerCube diffuseCube, specularCube;
uniform bool shadowPass, hasShadow;
uniform highp sampler2D shadowMap;
uniform mat4 shadowVP;
uniform vec3 orthoView;
uniform int lightCount;
uniform vec4 lights[80];
uniform mat4 view;
uniform vec4 coatFactors, sheenFactors, specularFactors, mapScale;
uniform vec3 glassFactors, absorption, filmFactors;
uniform bool unlit;
// layer samplers
vec4 coat, sheen;
vec3 coatNormal;
uniform sampler2D opaque;
const float pi = 3.14159265;

uniform int transformMask;
uniform vec3 uvRows[34];
vec2 rawUV(int slot) {
    return (secondary & (1<<slot)) != 0 ? alternate : coords;
}
vec2 uv(int slot) {
    int bit = 1<<slot;
    vec2 st = rawUV(slot);
    if ((transformMask & bit) == 0) return st;
    return vec2(dot(uvRows[2*slot],vec3(st,1.)),dot(uvRows[2*slot+1],vec3(st,1.)));
}
float visibility(vec3 n) {
    if (!hasShadow) return 1.;
    vec3 p = (shadowVP * vec4(world,1.)).xyz * .5 + .5;
    if (any(lessThan(p,vec3(0.))) || any(greaterThan(p,vec3(1.)))) return 1.;
    float depth = p.z - max(.00010, .0006*(1.-dot(n,light)));
    float sum = 0.;
    vec2 texel = 1./vec2(textureSize(shadowMap,0));
    for (int i=-1;i<=1;i++) for (int j=-1;j<=1;j++) {
        sum += step(depth,texture(shadowMap,p.xy+vec2(i,j)*texel).r);
    }
    return sum/9.;
}

vec3 brdf(vec3 l,vec3 n,vec3 v,vec3 f0,vec3 diffuse,float rough) {
    vec3 h = normalize(v+l);
    float nl = max(0.,dot(n,l)), nv = max(.001,dot(n,v));
    float nh = max(0.,dot(n,h)), vh = max(0.,dot(v,h));
    float a = rough*rough;
    float f = nh*nh*(a*a-1.)+1.;
    float D = a*a / max(pi*f*f, .000001);
    if (abs(coat.z)>.001) {
        vec3 x=normalize(T.xyz-n*dot(T.xyz,n));
        x=x*cos(coat.w)+cross(n,x)*sin(coat.w);
        vec3 y=cross(n,x);
        float stretch=exp(1.35*coat.z);
        vec2 slope=vec2(dot(h,x)/stretch,dot(h,y)*stretch)/a;
        float d=dot(slope,slope)+nh*nh;
        D=1./max(pi*a*a*d*d,.000001);
    }
    float masking = .5 / max(nl*mix(nv,1.,a)+nv*mix(nl,1.,a),.00001);
    vec3 F = f0 + (1.-f0) * pow(1.-clamp(vh,0.,1.),5.);
    vec3 response=(1.-F)*diffuse/pi+D*masking*F;
    if(coat.x>0.) {
        float c=pow(max(.08,coat.y),4.);
        float cn=max(0.,dot(coatNormal,h));
        float g=cn*cn*(c-1.)+1.;
        float fresnel=.04+.96*pow(1.-clamp(vh,0.,1.),5.);
        response=mix(response,vec3(c*masking/max(pi*g*g,.000001)),coat.x*fresnel);
    }
    response+=sheen.rgb*pow(1.-clamp(vh,0.,1.),mix(5.,1.,sheen.a))*.6;
    return response*nl;
}

vec3 perturb(vec3 n, vec3 texel, float scale) {
    vec3 t = normalize(T.xyz - n * dot(n,T.xyz));
    vec3 b = cross(n,t) * T.w;
    return normalize(mat3(t,b,n)*((texel*2.-1.)*vec3(scale,scale,1.)));
}
// Same smooth lattice noise as surface_projection.wgsl.
float surface_hash(vec2 p) {
    vec3 q = fract(p.xyx * vec3(.1031,.1030,.0973));
    vec3 h = q + dot(q,q.yzx+vec3(33.33));
    return fract((h.x+h.y)*h.z);
}
float surface_noise(vec2 p) {
    vec2 i=floor(p), f=smoothstep(vec2(0.),vec2(1.),fract(p));
    return mix(mix(surface_hash(i),surface_hash(i+vec2(1.,0.)),f.x),
               mix(surface_hash(i+vec2(0.,1.)),surface_hash(i+vec2(1.)),f.x),f.y);
}
void main() {
    if(shadowPass && properties.z<=0.) {color=vec4(1.);return;}
    vec2 coord=uv(0);
    vec4 tex=texture(albedoMap,feed?vec2(coord.x,1.-coord.y):coord);
    if(feed)tex.rgb=pow(tex.rgb,vec3(2.2));
    vec4 paint = base * vertexColor * tex;
    vec3 n = normalize(N);
    if (mapped && mapScale.x!=0.) n=perturb(n,texture(normalMap,uv(2)).xyz,mapScale.x);
    float faceSign=gl_FrontFacing ? 1. : -1.;
    n *= faceSign;
    coatNormal=n;
    coat=coatFactors;
    sheen=sheenFactors;
    vec3 glass=glassFactors,film=filmFactors;
    vec4 spec=specularFactors;
    float ao=1.;
    vec3 v = dot(orthoView,orthoView)>0. ? orthoView : normalize(eye-world);
    vec2 mr = clamp(properties.xy * texture(metalsMap,uv(1)).bg,vec2(0.,.08),vec2(1.));
    vec3 glow=emission * texture(emissionMap,uv(3)).rgb;
    // material shader
    if (paint.a < properties.z) discard;
    if (shadowPass) { color=vec4(1.); return; }
    if(unlit) {color=vec4(pow(max(paint.rgb,vec3(0.)),vec3(1./2.2)),properties.w>0. ? paint.a : 1.);return;}
    mr=clamp(mr,vec2(0.,.08),vec2(1.));
    float eta=(glass.y-1.)/(glass.y+1.);
    vec3 F0 = mix(min(vec3(1.),spec.rgb*(eta*eta))*spec.a,paint.rgb,mr.x);
    if (film.x>0.) {
        float cosV=clamp(dot(n,v),0.,1.);
        float phase=4.*pi*film.z*sqrt(max(0.,film.y*film.y-1.+cosV*cosV));
        vec3 spectrum=.5+.5*cos(phase/vec3(650.,510.,460.));
        F0=mix(F0,clamp(F0+.32*spectrum,0.,1.),film.x);
    }
    vec3 F = F0 + (1.-F0) * pow(1.-clamp(dot(n,v),0.,1.),5.);
    vec3 diffuse = paint.rgb * (1.-mr.x) * (1.-glass.x);
    vec3 direct = brdf(light,n,v,F0,diffuse,mr.y) * sun * visibility(n);
    for (int i=0;i<lightCount;i++) {
        int j=i*5;
        vec4 pos=lights[j],power=lights[j+1],axis=lights[j+2],right=lights[j+3],up=lights[j+4];
        if (power.w==5.) {
            direct += brdf(-axis.xyz,n,v,F0,diffuse,mr.y)*power.rgb;
            continue;
        }
        int taps=power.w==2. ? 4 : 1;
        for (int k=0;k<taps;k++) {
            vec3 to=pos.xyz-world;
            if(taps==4) to += .57735*((k<2 ? -1. : 1.)*right.xyz + ((k%2)==0 ? -1. : 1.)*up.xyz);
            float d2=max(.0001,dot(to,to));
            vec3 l=to*inversesqrt(d2);
            float fade=clamp(1.-d2/(pos.w*pos.w),0.,1.);
            float gain=fade*fade/(d2*float(taps));
            float angle=dot(-l,axis.xyz);
            if (power.w==1.) gain*=smoothstep(axis.w,max(axis.w+.0001,right.w),angle);
            if (taps==4) gain*=up.w>0. ? abs(angle) : max(angle,0.);
            direct += brdf(l,n,v,F0,diffuse,mr.y)*power.rgb*gain;
        }
    }
    // A hemispheric studio fill and two broad strip lights in the reflection.
    vec3 r = reflect(-v,n);
    float studio = .15 + .42 * (r.y + 1.)
        + 2.4 * smoothstep(.67,.96,dot(r,normalize(vec3(-1.,.7,-.6))))
        + 1.4 * smoothstep(.83,.98,dot(r,normalize(vec3(1.,.4,.1))));
    vec3 indirect = ambient * sun * (diffuse*(.58+.28*n.y) + mix(studio,.65,mr.y)*F);
    if (hasEnvironment) {
        indirect = texture(diffuseCube,n).rgb*diffuse + textureLod(specularCube,r,mr.y*5.).rgb*F;
    }
    vec3 hdr = direct + indirect * ao + glow;
    vec3 ldr = clamp((hdr*(2.51*hdr+.03))/(hdr*(2.43*hdr+.59)+.14),0.,1.);
    if(glass.x>0.) {
        vec2 texel=gl_FragCoord.xy/vec2(textureSize(opaque,0));
        float distanceScale=max(.015,glass.z)/max(.1,length(eye-world));
        vec3 behind;
        if (dispersion>0. && glass.z>0. && glass.y>1.) {
            // Cauchy's equation at the red, green and blue sample wavelengths.
            vec3 nm=vec3(650.,550.,450.);
            float spread=(glass.y-1.)*(dispersion/20.);
            vec3 ior=max(vec3(1.),glass.y+spread*(523655./(nm*nm)-1.5168));
            for(int c=0;c<3;c++) {
                vec3 ray=mat3(view)*refract(-v,n,1./ior[c]);
                behind[c]=textureLod(opaque,clamp(texel+ray.xy*distanceScale,0.,1.),0.)[c];
            }
        } else {
            vec3 ray=mat3(view)*refract(-v,n,1./glass.y);
            behind=textureLod(opaque,clamp(texel+ray.xy*distanceScale,0.,1.),0.).rgb;
        }
        behind=pow(behind,vec3(2.2));
        ldr+=behind*glass.x*(1.-F)*paint.rgb*exp(-absorption*glass.z);
    }
    color = vec4(pow(ldr,vec3(1./2.2)),properties.w>0. ? paint.a : 1.);
}

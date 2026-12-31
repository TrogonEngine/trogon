#version 300 es
precision highp float;
in vec3 world, N;
in vec2 coords, alternate;
in vec4 vertexColor;
uniform int secondary;
in vec4 T;
out vec4 color;
uniform vec4 base, properties;
uniform vec3 eye, sun, light, emission;
uniform float ambient;
uniform sampler2D albedoMap, metalsMap, normalMap, emissionMap;
uniform bool mapped, hasEnvironment;
uniform highp samplerCube diffuseCube, specularCube;
const float pi = 3.14159265;

vec2 uv(int slot) { return (secondary & slot) != 0 ? alternate : coords; }
void main() {
    vec4 paint = base * vertexColor * texture(albedoMap,uv(1));
    if (paint.a < properties.z) discard;
    vec3 n = normalize(N);
    if (mapped) {
        vec3 t = normalize(T.xyz - n * dot(n,T.xyz));
        vec3 b = cross(n,t) * T.w;
        n = normalize(mat3(t,b,n) * (texture(normalMap,uv(4)).xyz * 2. - 1.));
    }
    if (!gl_FrontFacing) n = -n;
    vec3 v = normalize(eye-world);
    vec3 h = normalize(v+light);
    float nl = max(0.,dot(n,light)), nv = max(.001,dot(n,v));
    float nh = max(0.,dot(n,h)), vh = max(0.,dot(v,h));
    vec2 mr = clamp(properties.xy * texture(metalsMap,uv(2)).bg,vec2(0.,.08),vec2(1.));
    float a = mr.y*mr.y;
    float f = nh*nh*(a*a-1.)+1.;
    float D = a*a / max(pi*f*f, .000001);
    float visibility = .5 / max(nl*mix(nv,1.,a)+nv*mix(nl,1.,a),.00001);
    vec3 F0 = mix(vec3(.04),paint.rgb,mr.x);
    vec3 F = F0 + (1.-F0) * pow(1.-clamp(vh,0.,1.),5.);
    vec3 diffuse = paint.rgb * (1.-mr.x);
    vec3 direct = ((1.-F)*diffuse/pi + D*visibility*F) * sun * nl;
    // A hemispheric studio fill and two broad strip lights in the reflection.
    vec3 r = reflect(-v,n);
    float studio = .15 + .42 * (r.y + 1.)
        + 2.4 * smoothstep(.67,.96,dot(r,normalize(vec3(-1.,.7,-.6))))
        + 1.4 * smoothstep(.83,.98,dot(r,normalize(vec3(1.,.4,.1))));
    vec3 indirect = ambient * sun * (diffuse*(.58+.28*n.y) + mix(studio,.65,mr.y)*F);
    if (hasEnvironment) {
        indirect = texture(diffuseCube,n).rgb*diffuse + textureLod(specularCube,r,mr.y*5.).rgb*F;
    }
    vec3 hdr = direct + indirect + emission * texture(emissionMap,uv(8)).rgb;
    vec3 ldr = clamp((hdr*(2.51*hdr+.03))/(hdr*(2.43*hdr+.59)+.14),0.,1.);
    color = vec4(pow(ldr,vec3(1./2.2)),properties.w>0. ? paint.a : 1.);
}

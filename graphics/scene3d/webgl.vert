#version 300 es
layout(location=0) in vec3 position;
layout(location=1) in vec3 normal;
layout(location=2) in vec2 uv;
layout(location=3) in vec4 tangent;
layout(location=4) in mat4 model;
layout(location=8) in vec2 uv1;
layout(location=9) in vec4 tint;
layout(location=10) in vec4 jointIndex;
layout(location=11) in vec4 jointWeight;
uniform float shaderTime;
uniform vec4 shaderUniforms[16];
uniform int vertexProgram;
uniform highp sampler2D vertexTexture;
vec4 graph_sample(int slot, vec2 coord) {
    ivec2 size = textureSize(vertexTexture,0);
    ivec2 xy = min(ivec2(clamp(coord,0.,1.) * vec2(size)),size-1);
    return texelFetch(vertexTexture,xy,0);
}
uniform highp sampler2D deltaMap;
uniform highp sampler2D jointMap;
uniform ivec3 deformation; // targets, vertices, skin enabled
uniform ivec2 planes[16];
uniform float morphWeights[16];
uniform mat4 vp;
uniform float screenSize;
uniform vec2 viewportSize;
out vec3 world, N;
out vec2 coords, alternate;
out vec4 vertexColor;
out vec4 T;
vec4 delta(int at) {
    int width = textureSize(deltaMap, 0).x;
    return texelFetch(deltaMap, ivec2(at % width, at / width), 0);
}

mat4 joint(int j) {
    return mat4(texelFetch(jointMap, ivec2(0,j), 0), texelFetch(jointMap, ivec2(1,j), 0),
                texelFetch(jointMap, ivec2(2,j), 0), texelFetch(jointMap, ivec2(3,j), 0));
}

mat4 skinMatrix(ivec4 indices, vec4 weights) {
    ivec4 ids = indices & ivec4(127);
    return joint(ids.x) * weights.x + joint(ids.y) * weights.y
         + joint(ids.z) * weights.z + joint(ids.w) * weights.w;
}

void main() {
    vec3 pos = position, n = normal, t = tangent.xyz;
    vec4 tex = vec4(uv, uv1);
    vec4 color = tint;
    for (int i = 0; i < deformation.x; ++i) {
        float w = morphWeights[i];
        if (w == 0.) continue;
        int at = planes[i].x + gl_VertexID, mask = planes[i].y;
        if ((mask & 1) != 0) { pos += w * delta(at).xyz; at += deformation.y; }
        if ((mask & 2) != 0) { n += w * delta(at).xyz; at += deformation.y; }
        if ((mask & 4) != 0) { t += w * delta(at).xyz; at += deformation.y; }
        if ((mask & 8) != 0) { tex += w * delta(at); at += deformation.y; }
        if ((mask & 16) != 0) { color += w * delta(at); }
    }
    // vertex graph
    bool paired = deformation.z != 0 && jointIndex.x >= 16384.;
    if (deformation.z != 0) {
        ivec4 ids = ivec4(jointIndex);
        mat4 skin = skinMatrix(ids, jointWeight);
        pos = (skin * vec4(pos,1.)).xyz;
        if (paired) {
            n = (skinMatrix(ids >> 7, tangent) * vec4(n,1.)).xyz;
        } else {
            n = mat3(skin) * n;
            t = mat3(skin) * t;
        }
    }
    if (!paired && deformation.x + deformation.z != 0) {
        n = dot(n,n) < 1e-20 ? vec3(0.,1.,0.) : normalize(n);
        t = dot(t,t) < 1e-20 ? vec3(1.,0.,0.) : normalize(t);
    }
    vec4 p = model * vec4(pos,1.);
    world = p.xyz;
    N = transpose(inverse(mat3(model))) * n;
    T = vec4(mat3(model) * t, tangent.w * sign(determinant(mat3(model))));
    coords = tex.xy;
    alternate = tex.zw;
    vertexColor = clamp(color,0.,1.);
    vec4 clip = vp * p;
    if (screenSize != 0.) {
        vec2 offset = tangent.xy * screenSize;
        if (screenSize < 0.) {
            vec4 d = vp * (model * vec4(n, paired ? 1. : 0.));
            float sideSign = paired ? (jointIndex.x >= 32768. ? 1. : -1.) : tangent.y;
            vec2 axis = (d.xy * clip.w - clip.xy * d.w) * viewportSize;
            vec2 side = vec2(-axis.y, axis.x) * inversesqrt(max(dot(axis, axis), 1e-20));
            offset = side * (sideSign * -screenSize);
        }
        clip.xy += offset * clip.w / viewportSize;
        N = vec3(0., 0., 1.);
        T = vec4(1., 0., 0., 1.);
    }
    gl_Position = clip;
}

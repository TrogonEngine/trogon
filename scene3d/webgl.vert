#version 300 es
layout(location=0) in vec3 position;
layout(location=1) in vec3 normal;
layout(location=2) in vec2 uv;
layout(location=3) in vec4 tangent;
layout(location=4) in mat4 model;
layout(location=8) in vec2 uv1;
layout(location=9) in vec4 tint;
uniform mat4 vp;
out vec3 world, N;
out vec2 coords, alternate;
out vec4 vertexColor;
out vec4 T;
void main() {
    vec4 p = model * vec4(position,1.);
    world = p.xyz;
    N = transpose(inverse(mat3(model))) * normal;
    T = vec4(mat3(model) * tangent.xyz, tangent.w * sign(determinant(mat3(model))));
    coords = uv;
    alternate = uv1;
    vertexColor = tint;
    gl_Position = vp * p;
}

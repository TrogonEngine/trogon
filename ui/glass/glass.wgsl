// One pane of glass, the same as glass.Draw. See glass.Shader in Go.

struct Pane {
    shape: vec4f,   // center and half of the size
    corners: vec4f, // radius, radius of the lens, depth, pixels of a point
    clip: vec4f,    // from and to
    view: vec4f,    // size of the frame, opacity, blur
    light: vec4f,   // where it comes from, shine, width of the rim
    bend: vec4f,    // index for red, green and blue, thickness
    tint: vec4f,
    tone: vec4f,    // saturation, darkest, lightest, shadow
    plate: vec4f,   // instead of the glass if its alpha is not negative
}

@group(0) @binding(0) var<uniform> pane: Pane;
@group(0) @binding(1) var scene: texture_2d<f32>;
@group(0) @binding(2) var smooth_sampler: sampler;

const shadow_down = 6.0;
const shadow_far = 22.0;

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4f {
    let corner = vec2f(f32(i & 1u), f32(i >> 1u)); // a strip of two triangles
    var far = vec2f(1.0);
    var down = 0.0;
    if (pane.tone.w > 0.0) {
        far += vec2f(shadow_far * pane.corners.w);
        down = shadow_down * pane.corners.w;
    }
    let from_px = max(pane.shape.xy - pane.shape.zw - far, pane.clip.xy);
    let to_px = min(pane.shape.xy + pane.shape.zw + far + vec2f(0.0, down), pane.clip.zw);
    let at = mix(from_px, max(from_px, to_px), corner) / pane.view.xy;
    return vec4f(at.x * 2.0 - 1.0, 1.0 - at.y * 2.0, 0.0, 1.0);
}

// The distance from the edge, negative inside, and the way out.
fn edge(at: vec2f, radius: f32) -> vec3f {
    let p = at - pane.shape.xy;
    let side = select(vec2f(-1.0), vec2f(1.0), p >= vec2f(0.0));
    let q = abs(p) - pane.shape.zw + vec2f(radius);
    if (q.x > 0.0 && q.y > 0.0) {
        let l = length(q);
        return vec3f(l - radius, side * q / l);
    }
    if (q.x > q.y) {
        return vec3f(q.x - radius, side.x, 0.0);
    }
    return vec3f(q.y - radius, 0.0, side.y);
}

fn to_linear(c: vec3f) -> vec3f {
    return select(pow((c + 0.055) / 1.055, vec3f(2.4)), c / 12.92, c <= vec3f(0.04045));
}

fn to_gamma(c: vec3f) -> vec3f {
    let v = clamp(c, vec3f(0.0), vec3f(1.0));
    return select(1.055 * pow(max(v, vec3f(1e-6)), vec3f(1.0 / 2.4)) - 0.055, v * 12.92, v <= vec3f(0.0031308));
}

fn luminance(c: vec3f) -> f32 {
    return dot(c, vec3f(0.2126, 0.7152, 0.0722));
}

// How far light of one color moves inwards, for a thickness of 1.
fn bend(deep: f32, index: f32) -> f32 {
    let u = min(1.0 - deep, 0.998);
    let slope = pane.bend.w / max(pane.corners.z, 0.001) * u * u * u * pow(1.0 - u * u * u * u, -0.75);
    let into = atan(slope);
    return tan(into - asin(sin(into) / index));
}

const taps = 48;

// What is behind: three places, one for each color. Places on a spiral,
// each for the same part of the light.
fn behind(red: vec2f, green: vec2f, blue: vec2f) -> vec3f {
    let size = pane.view.xy;
    let blur = pane.view.w;
    if (blur < 0.3) {
        return to_linear(vec3f(
            textureSampleLevel(scene, smooth_sampler, red / size, 0.0).r,
            textureSampleLevel(scene, smooth_sampler, green / size, 0.0).g,
            textureSampleLevel(scene, smooth_sampler, blue / size, 0.0).b));
    }
    // Smaller copies of the frame, if there are some, fill the gaps.
    let level = max(log2(blur * 0.55), 0.0);
    var sum = vec3f(0.0);
    for (var i = 0; i < taps; i++) {
        let part = (f32(i) + 0.5) / f32(taps);
        let r = blur * sqrt(-2.0 * log(1.0 - part * 0.99));
        let turn = f32(i) * 2.3999632;
        let off = r * vec2f(cos(turn), sin(turn));
        sum += to_linear(vec3f(
            textureSampleLevel(scene, smooth_sampler, (red + off) / size, level).r,
            textureSampleLevel(scene, smooth_sampler, (green + off) / size, level).g,
            textureSampleLevel(scene, smooth_sampler, (blue + off) / size, level).b));
    }
    return sum / f32(taps);
}

fn press(v: f32, top: f32) -> f32 {
    return v * top / max(top + v * (1.0 - top), 1e-6);
}

// Between the darkest and the lightest.
fn keep(color: vec3f) -> vec3f {
    var c = color;
    let before = luminance(c);
    if (pane.tone.z < 1.0 && before > 0.0) {
        let y = min(before, 1.0);
        let to = press(y, pane.tone.z);
        let gray = 0.7 * (1.0 - to / y);
        c = to * (c / y * (1.0 - gray) + vec3f(gray));
    }
    let now = luminance(c);
    if (pane.tone.y > 0.0 && now < 1.0) {
        c += (vec3f(1.0) - c) * (1.0 - press(1.0 - now, 1.0 - pane.tone.y) / (1.0 - now));
    }
    return c;
}

fn shine(d: f32, deep: f32, normal: vec2f) -> f32 {
    let toward = dot(normal, pane.light.xy);
    let far = select(toward, -0.7 * toward, toward < 0.0);
    let line = clamp(pane.light.w - d, 0.0, 1.0);
    let u = 1.0 - deep;
    return min(pane.light.z * (line * (0.14 + 0.86 * far * far) + 0.22 * u * u * far * far), 1.0);
}

@fragment
fn fs_main(@builtin(position) position: vec4f) -> @location(0) vec4f {
    let at = position.xy;
    let outer = edge(at, pane.corners.x);
    var cover = clamp(0.5 - outer.x, 0.0, 1.0);

    let below = edge(at - vec2f(0.0, shadow_down * pane.corners.w), pane.corners.x).x;
    let near = clamp(0.5 - below / (2.0 * shadow_far * pane.corners.w), 0.0, 1.0);
    var dark = pane.tone.w * near * near * (3.0 - 2.0 * near) * pane.view.z;

    if (pane.plate.a >= 0.0) {
        let light = shine(-outer.x, 1.0, outer.yz);
        dark *= 1.0 - cover;
        cover *= (pane.plate.a + (1.0 - pane.plate.a) * light) * pane.view.z;
        return vec4f(mix(pane.plate.rgb, vec3f(1.0), light) * cover, 1.0 - (1.0 - dark) * (1.0 - cover));
    }
    cover *= pane.view.z;

    let lens = edge(at, pane.corners.y);
    var deep = 1.0;
    if (pane.corners.z > 0.0) {
        deep = clamp(-lens.x / pane.corners.z, 0.0, 1.0);
    }
    var move = vec3f(0.0);
    if (deep < 1.0) {
        move = pane.bend.w * vec3f(bend(deep, pane.bend.x), bend(deep, pane.bend.y), bend(deep, pane.bend.z));
    }
    var c = behind(at - lens.yz * move.x, at - lens.yz * move.y, at - lens.yz * move.z);
    c = max(mix(vec3f(luminance(c)), c, pane.tone.x), vec3f(0.0));
    c = keep(to_linear(mix(to_gamma(c), pane.tint.rgb, pane.tint.a)));
    c = mix(to_gamma(c), vec3f(1.0), shine(-outer.x, deep, lens.yz));
    return vec4f(c * cover, 1.0 - (1.0 - dark) * (1.0 - cover));
}

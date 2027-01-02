// The app's own boxes (`Window.shader`) on Linux: the WGSL of each of the Metal shaders in `ui/kit/*_metal.blood`, with the same
// maths in the same order, so change one and change the other. This file is put after shaders.wgsl.inc, whose quads, clips and
// colour functions it uses. A box's slot says which of these draws it (`ui_shade_entry` in wgpu_linux.c).
// The digits (`DIGITS` in digit_metal.blood) are read out of the Metal source the app hands over, and kept nowhere here.

@group(1) @binding(2) var<storage, read> DIGITS: array<u32>;

struct Lanes { v0: vec4<f32>, v1: vec4<f32>, v2: vec4<f32>, v3: vec4<f32> }

// A rise from `a` to `b` as Metal's smoothstep has it, which WGSL leaves open where `a` is the larger.
fn rise(a: f32, b: f32, x: f32) -> f32 {
    let t = clamp((x - a) / (b - a), 0.0, 1.0);
    return t * t * (3.0 - 2.0 * t);
}
// pow of a base that may be nought.
fn pw(x: f32, y: f32) -> f32 { return pow(max(x, 1e-12), y); }
fn turn(p: vec2<f32>, a: f32) -> vec2<f32> {
    let c = cos(a);
    let s = sin(a);
    return vec2<f32>(c * p.x + s * p.y, c * p.y - s * p.x);
}
fn chance(p: vec2<f32>) -> f32 {
    var q = fract(vec3<f32>(p.xyx) * 0.1031);
    q = q + dot(q, q.yzx + 33.33);
    return fract((q.x + q.y) * q.z);
}
fn hex(c: u32) -> vec3<f32> { return vec3<f32>(f32((c >> 16u) & 255u), f32((c >> 8u) & 255u), f32(c & 255u)) / 255.0; }
fn petal(at: vec2<f32>) -> f32 {
    let p = abs(vec2<f32>(at.x, at.y - 0.5));
    if ((p.y - 0.5) * 0.2939 > p.x * 0.5) { return length(p - vec2<f32>(0.0, 0.5)); }
    return length(p + vec2<f32>(0.2939, 0.0)) - 0.58;
}
fn half_wide(v: f32) -> f32 { return max(0.0, sqrt(max(0.0, 0.3364 - (v - 0.5) * (v - 0.5))) - 0.2939); }
fn ease5(a: f32) -> f32 {
    let x = clamp(a, 0.0, 1.0);
    return x * x * x * (x * (x * 6.0 - 15.0) + 10.0);
}
fn lay(under: ptr<function, vec4<f32>>, c: vec3<f32>, a: f32) {
    let u4 = *under;
    var out = vec4<f32>(mix(u4.rgb * u4.a, c, a), u4.a + a - u4.a * a);
    out = vec4<f32>(out.rgb / max(out.a, 0.0001), out.a);
    *under = out;
}

// ---- digit_metal.blood ----
fn texel(i: u32) -> f32 { return f32((DIGITS[i >> 2u] >> ((i & 3u) * 8u)) & 255u); }
fn scramble(p: vec2<f32>) -> u32 {
    let q = bitcast<vec2<u32>>(vec2<i32>(p));
    var h = q.x * 374761393u + q.y * 668265263u;
    h = (h ^ (h >> 13u)) * 1274126177u;
    return h ^ (h >> 16u);
}
fn speck(g: u32, q: vec2<f32>, px: f32) -> f32 {
    let t = (q + vec2<f32>(0.36, 0.48)) / 0.024;
    if (t.x < 0.0 || t.y < 0.0 || t.x >= 30.0 || t.y >= 40.0) { return 0.0; }
    return clamp(0.5 + 0.2 - (texel(g * 1200u + u32(t.y) * 30u + u32(t.x)) - 127.5) * 0.000627 * px, 0.0, 1.0);
}

// ---- scene_metal.blood ----
// The petals: their light, the tips, the heart.
fn scene_bloom(p: vec2<f32>) -> vec3<f32> {
    let r = length(p);
    var lobe = 0.0;
    var tips = 0.0;
    for (var i = 0; i < 3; i = i + 1) {
        var cs = vec2<f32>(1.0, 0.0);
        if (i == 0) { cs = vec2<f32>(-0.5, 0.8660); } else if (i == 1) { cs = vec2<f32>(-0.5, -0.8660); }
        let q = vec2<f32>(cs.x * p.x + cs.y * p.y, cs.x * p.y - cs.y * p.x);
        let y = -q.y;
        let k = clamp(y, 0.0, 1.0);
        let across = 1.0 - rise(0.35, 1.12, abs(q.x) / (0.13 + 0.92 * k * (1.0 - k)));
        lobe = max(lobe, across * rise(-0.10, 0.06, y) * (1.0 - rise(0.80, 1.10, y)) * mix(0.80, 0.24, rise(0.0, 0.78, r)));
        let t = vec2<f32>(q.x, y - 0.68);
        tips = tips + exp(-t.x * t.x * 9.1 - t.y * t.y * 6.67);
    }
    return vec3<f32>(lobe, min(tips, 1.0), exp(-r * r * 4.17));
}
fn scene_shade(at: vec2<f32>, size: vec2<f32>, scale: f32, time: f32, v: Lanes) -> vec4<f32> {
    let GRID = 7.0;
    let DEEP = vec3<f32>(0.082, 0.102, 0.369);
    let IRIS = vec3<f32>(0.357, 0.361, 0.941);
    let VIOLET = vec3<f32>(0.50, 0.40, 1.0);
    let ROSE = vec3<f32>(1.0, 0.78, 0.84);
    let R = v.v0.x;
    let f = f32(scramble(at * scale + floor(time * 12.0) * 117.0) & 0xffffu) / 65535.0 - 0.5;
    let far = at - v.v0.yz * size;
    let ground = v.v1.rgb;
    var col = ground + f * 0.010;
    let dark = v.v1.w > 0.5;
    if (dot(far, far) > R * R * 3.2) { return vec4<f32>(col, 1.0); }
    let cell = floor(far / GRID);
    let mid = (cell + 0.5) * GRID;
    let b = scene_bloom(far / R);
    col = mix(ground, VIOLET, b.y * select(0.20, 0.27, dark) * (1.0 - 0.55 * b.z));
    col = mix(col, ROSE, b.z * select(0.30, 0.36, dark)) + f * 0.010;
    if (b.x < 0.02) { return vec4<f32>(col, 1.0); }
    // Four numbers of chance for each digit, from one.
    let dice = unpack4x8unorm(scramble(cell));
    let n = 0.5 + 0.25 * (sin(mid.x * 0.013 + mid.y * 0.007 + time * 0.21) + sin(mid.y * 0.019 - mid.x * 0.008 - time * 0.16));
    let lit = scene_bloom(mid / R).x * (0.86 + 0.28 * n);
    let h = dice.x;
    let show = rise(0.03 + 0.05 * h, 0.85, lit);
    if (show <= 0.01) { return vec4<f32>(col, 1.0); }
    var INK = array<u32, 10>(1u, 7u, 4u, 2u, 3u, 5u, 9u, 6u, 0u, 8u);
    let digit = INK[u32(clamp(lit * 10.5 + h * 1.6 - 0.8, 0.0, 9.0))];
    let fs = GRID * mix(0.55, 1.40, clamp(lit * 1.15, 0.0, 1.0));
    let g = speck(digit, (far - mid) / fs, fs * scale) * show;
    let tint = select(mix(IRIS, DEEP, lit * 0.5), mix(vec3<f32>(0.80, 0.74, 1.0), vec3<f32>(1.0), lit), dark);
    return vec4<f32>(mix(col, tint, g * select(0.80, 0.92, dark)), 1.0);
}

// ---- read_metal.blood ----
fn read_shade(at: vec2<f32>, size: vec2<f32>, scale: f32, time: f32, v: Lanes) -> vec4<f32> {
    let CELL = vec2<f32>(8.0, 10.0);
    let far = v.v0.x;
    let tall = max(size.y * 0.62, 60.0);
    let cell = floor(at / CELL);
    let mid = (cell + 0.5) * CELL;
    let dice = unpack4x8unorm(scramble(cell));
    // The front goes from over the page to so far under it that the last of the trail is out too.
    let front = far * (size.y + tall) + (dice.x - 0.5) * 18.0;
    let back = (front - mid.y) / tall;
    if (back <= 0.0 || back >= 1.0) { return vec4<f32>(0.0); }
    let lit = rise(0.0, 0.06, back) * (1.0 - back) * (1.0 - back);
    let show = rise(dice.y * 0.55, dice.y * 0.55 + 0.25, lit);
    if (show <= 0.01) { return vec4<f32>(v.v1.rgb, lit * 0.10); }
    // Each turns over a few times as the front leaves it.
    let digit = u32(dice.z * 10.0 + floor(back * 9.0) * 3.0) % 10u;
    let fs = 10.5;
    let g = speck(digit, (at - mid) / fs, fs * scale) * show;
    return vec4<f32>(v.v1.rgb, max(g * 0.95, lit * 0.10));
}

// ---- bloom_metal.blood ----
fn hello_shade(at: vec2<f32>, size: vec2<f32>, scale: f32, time: f32, v: Lanes) -> vec4<f32> {
    var DUSK_AT = array<f32, 8>(0.0, 0.06, 0.13, 0.22, 0.33, 0.46, 0.6, 0.8);
    var DUSK = array<u32, 8>(0xffd3bdu, 0xffc0abu, 0xeeb0dcu, 0xa392f0u, 0x5a55ddu, 0x29259au, 0x0f1048u, 0x04061cu);
    let far = (length(at - vec2<f32>(size.x * 0.45, -size.y * 0.95)) - size.y * 0.95) / (size.y * 1.25);
    var c = hex(DUSK[0]);
    for (var i = 1; i < 8; i = i + 1) { c = mix(c, hex(DUSK[i]), clamp((far - DUSK_AT[i - 1]) / (DUSK_AT[i] - DUSK_AT[i - 1]), 0.0, 1.0)); }
    c = c + (chance(floor(at * scale)) - 0.5) * 0.085 * (1.0 - 0.6 * rise(0.4, 0.8, far));
    let mid = v.v0.yz;
    let r = v.v0.w;
    // A layer that has come to rest lights only what lies on the mark: how far this pixel is outside it. The Metal source has no
    // such line: a graphics card has the time, software Vulkan looked for a light in every layer at every pixel of the window.
    var lies = (at - mid) / r;
    lies.y = -lies.y;
    let off = min(petal(lies), min(petal(turn(lies, 2.0944)), petal(turn(lies, -2.0944))));
    // Lights in layers. A layer is one lattice, turned and drawn apart, which comes to rest on the mark; one stays as stars.
    for (var layer = 0; layer < 7; layer = layer + 1) {
        let stars = layer == 6;
        var e = 0.0;
        if (!stars) { e = ease5(v.v0.x * 1.7 - f32(layer) / 6.0 * 0.7); }
        // At rest a light sits within 0.022 of the mark and reaches 1.85 points and half a point of edge.
        if (e >= 1.0 && off > 0.022 + 2.35 / r) { continue; }
        let apart = mix(select(4.6, 5.6, stars), 1.0, e);
        let a = (1.0 - e) * select(-0.75, 0.95, (layer & 1) != 0) + f32(layer) * 0.7 * (1.0 - e) + time * 0.006 * (1.0 - e);
        var p = turn((at - mid) / r, a) / apart;
        p.y = -p.y;
        let cell = 0.041;
        let base = floor(p / cell - 0.5);
        for (var n = 0; n < 4; n = n + 1) {
            let id = base + vec2<f32>(f32(n & 1), f32(n >> 1u));
            let key = id + vec2<f32>(f32(layer) * 61.7 + 300.0, f32(layer) * 23.1 + 300.0);
            let h1 = chance(key);
            let h2 = chance(key + 71.3);
            let h3 = chance(key + 13.7);
            let h4 = chance(key + 37.9);
            let o = (id + 0.5 + (vec2<f32>(h1, h2) - 0.5) * 0.95) * cell + vec2<f32>(sin(time * 1.1 + h3 * 50.0), cos(time * 0.9 + h4 * 50.0)) * mix(0.010, 0.007, e);
            let d = length(p - o) * apart * r;
            let wide = mix(0.8 + 1.5 * h3 * h3, 0.85 + 1.0 * h3, e);
            if (d > wide + 0.5) { continue; }
            var inn = 0.0;
            if (e > 0.0) {
                var q = petal(o);
                q = min(q, petal(turn(o, 2.0944)));
                q = min(q, petal(turn(o, -2.0944)));
                var share = 0.0;
                if (abs(q) < 0.022) { share = 1.0; } else if (q < 0.0) { share = 0.2 + 0.8 * max(0.0, 1.0 - length(o) / 0.42); }
                inn = rise(0.0, 0.12, share - h4 * 0.98);
            }
            let blink = 0.62 + 0.38 * sin(time * (0.7 + h3) + h4 * 40.0);
            let free = select(0.75, 0.5, stars) * (0.2 + 0.55 * h4) * blink * step(h2, select(0.8, 0.5, stars));
            let ink = mix(mix(hex(0x8f90ffu), vec3<f32>(1.0), h3 * 0.5), mix(hex(0xffdec4u), hex(0xd9d8ffu), rise(0.12, 0.72, length(o))), e);
            let on = mix(free, inn * (0.6 + 0.4 * blink), e) * (1.0 - rise(wide * 0.45, wide + 0.3, d));
            c = c * (1.0 - on * 0.45) + ink * on;
        }
    }
    return vec4<f32>(clamp(c, vec3<f32>(0.0), vec3<f32>(1.0)), 1.0);
}

fn crest(x: f32, size: vec2<f32>) -> f32 {
    let k = (x - size.x * 0.4) / size.x;
    return size.y - 72.0 + k * k * 46.0;
}
fn field_shade(at: vec2<f32>, size: vec2<f32>, scale: f32, time: f32, v: Lanes) -> vec4<f32> {
    var INKS = array<u32, 6>(0xffffffu, 0xffffffu, 0xcbc5ffu, 0xffb796u, 0xffffffu, 0xf3b4eau);
    var FARS = array<u32, 6>(0xe2deffu, 0xe2deffu, 0xe9e6ffu, 0xffd9c6u, 0xe2deffu, 0xfbdcf6u);
    let px = 1.0 / scale;
    let y = at.y / size.y;
    let grain = chance(floor(at * scale)) - 0.5;
    var c = mix(v.v0.rgb, v.v1.rgb, rise(0.0, 1.0, y));
    // Stars, fewer the nearer the ground.
    let sky = floor(at / 24.0);
    let star = chance(sky + 300.0);
    let lit = length(at - (sky + 0.2 + 0.6 * vec2<f32>(chance(sky + 71.3), chance(sky + 13.7))) * 24.0);
    c = c + v.v1.w * step(0.72, star) * (1.0 - rise(0.3, 1.2, lit)) * (1.0 - y) * (0.35 + 0.25 * sin(time * (0.5 + star) + star * 90.0));
    let top = crest(at.x, size);
    let under = at.y - top;
    if (under > -40.0) {
        let deep = clamp(under / (size.y - top), 0.0, 1.0);
        let land = mix(mix(hex(0x8f8cffu), hex(0x5b5cf0u), rise(0.0, 0.4, deep)), hex(0x4a43e0u), rise(0.4, 0.8, deep));
        c = mix(c, land + grain * 0.05, rise(-px, px, under));
        c = mix(c, hex(0xfff1e6u), 1.0 - rise(1.1 - px * 0.5, 1.1 + px, abs(under)));
        for (var i = 0; i < 44; i = i + 1) {
            let k = vec2<f32>(f32(i) * 3.7 + 11.0, 5.0);
            let d = pw(f32(i) / 44.0, 1.25);
            let x = chance(k) * size.x;
            let h = chance(k + 9.1);
            let up = 1.0 - pw(1.0 - clamp(v.v0.w * 1.6 - d * 0.35 - 0.25 * h, 0.0, 1.0), 4.0);
            let z = mix(5.0, 37.0, d) * 0.62 * mix(0.6, 1.3, h) * up;
            if (z < 0.5) { continue; }
            let q0 = crest(x, size);
            let oy = q0 + 7.0 + d * (size.y - q0 - 7.0) * 0.95;
            let lean = 0.11 * sin(x * 0.0052 + oy * 0.002 - time * 1.05) + 0.05 * sin(x * 0.0121 - oy * 0.004 - time * 1.7 + 2.0);
            var p = at - vec2<f32>(x + lean * z * 0.7, oy);
            if (dot(p, p) > z * z * 1.1) { continue; }
            let open = select(1.0, mix(0.1, 0.4, h), chance(k + 4.4) < 0.2) * mix(0.3, 1.0, up);
            p = turn(vec2<f32>(p.x, -p.y / mix(0.68, 1.0, chance(k + 2.2))) / z, -(chance(k + 6.6) - 0.5) * 0.5 - lean * 1.5);
            let ink = i32(chance(k + 7.7) * 5.99);
            for (var n = 0; n < 3; n = n + 1) {
                var a = 0.0;
                if (n != 0) { a = select(-1.0, 1.0, n == 1) * mix(0.47, 2.0944, open); }
                let o = turn(p, a) / vec2<f32>(mix(0.62, 1.0, open), mix(0.86, 1.0, open));
                let q = petal(o);
                let on = 1.0 - rise(-px / z, px / z, q);
                if (on <= 0.0) { continue; }
                var leaf = mix(hex(INKS[ink]), hex(FARS[ink]), rise(0.56, 1.0, o.y));
                leaf = mix(leaf, hex(0xc5c0ffu), 0.5 * rise(0.02, -0.2, o.x) * step(0.0, o.y));
                leaf = mix(hex(0xffcfb4u), leaf, rise(0.10, 0.5, o.y));
                leaf = mix(leaf, vec3<f32>(1.0), (1.0 - rise(0.0, 0.03, abs(q + 0.01))) * 0.7);
                c = mix(c, clamp(leaf + grain * 0.09, vec3<f32>(0.0), vec3<f32>(1.0)), on);
            }
        }
    }
    return vec4<f32>(clamp(c + grain * 0.012, vec3<f32>(0.0), vec3<f32>(1.0)), 1.0);
}

fn plant_tint(body: vec3<f32>, far: vec3<f32>, dark: vec3<f32>, lit: vec3<f32>, u_: f32, v: f32, f: f32) -> vec3<f32> {
    var c = mix(body, far, rise(0.4, 1.0, v));
    c = mix(dark, c, rise(0.30, 0.80, f));
    c = mix(c, lit, rise(0.84, 1.0, f) * 0.55);
    let vein = abs(fract(u_ * 4.5 + 0.5) - 0.5) * 2.0;
    c = c - 0.05 * rise(0.75, 1.0, vein) * (1.0 - v) * rise(0.1, 0.35, v);
    c = mix(c, lit, exp(-u_ * u_ * 90.0) * 0.3 * rise(1.0, 0.3, v));
    c = mix(c, hex(0xf29ee0u) * mix(0.86, 1.06, f), exp(-(v - 0.27) * (v - 0.27) / 0.04) * 0.62);
    c = mix(c, hex(0xffdec4u), exp(-v * v * 17.0 - u_ * u_ * v * 1.5));
    c = mix(c, hex(0xfff7edu), exp(-v * v * 90.0) * 0.8);
    return mix(c, dark, rise(0.93, 1.0, abs(u_)) * 0.35 * rise(0.0, 0.3, v));
}
fn plant_shade(at: vec2<f32>, size: vec2<f32>, scale: f32, time: f32, v: Lanes) -> vec4<f32> {
    var BODY = array<u32, 4>(0x7fb0ffu, 0xff9a6bu, 0xf09be6u, 0x6764f8u);
    var FAR = array<u32, 4>(0xcfe0ffu, 0xffd0b5u, 0xfbdcf6u, 0xaaa6ffu);
    var DARK = array<u32, 4>(0x3f74e0u, 0xe0683au, 0xcf6fc6u, 0x3d36d6u);
    var LIT = array<u32, 4>(0xffffffu, 0xfff2eau, 0xffffffu, 0xece6ffu);
    let z = v.v1.x;
    let g = v.v1.y;
    let w = v.v1.w;
    let t = time + w * 7.0;
    let px = 1.0 / scale;
    let k = ease5(g * 1.25);
    let op = 1.0 - pw(1.0 - clamp((g - 0.52) / 0.48, 0.0, 1.0), 3.0);
    if (k <= 0.002) { return vec4<f32>(0.0); }
    let F = v.v0.zw;
    let H = v.v0.xy + vec2<f32>(sin(t * 0.62) * 0.045 + sin(t * 0.37 + 1.0) * 0.03, sin(t * 0.5 + 2.0) * 0.02) * z;
    let C = vec2<f32>(mix(F.x, H.x, -0.12) + z * 0.24 * select(-1.0, 1.0, v.v0.x < F.x), mix(F.y, H.y, 0.72));
    // The stem so far: the first `k` of the whole one.
    let M = mix(F, C, k);
    let E = mix(M, mix(C, H, k), k);
    let zz = z * mix(0.42, 1.0, 1.0 - pw(1.0 - clamp(g * 1.1, 0.0, 1.0), 4.0));
    if (abs(at.x - (F.x + E.x) * 0.5) > abs(F.x - E.x) * 0.5 + zz * 1.35 || at.y < E.y - zz * 1.2 || at.y > F.y + 2.0) { return vec4<f32>(0.0); }
    let ink = u32(v.v1.z) & 3u;
    let body = hex(BODY[ink]);
    let far = hex(FAR[ink]);
    let dark = hex(DARK[ink]);
    let lit = hex(LIT[ink]);
    let grain = chance(floor(at * scale / 1.25)) - 0.5;
    var out = vec4<f32>(0.0);
    // The stem climbs all the way, so a height is one place on it.
    let a = F.y - 2.0 * M.y + E.y;
    let b = 2.0 * (M.y - F.y);
    let c = F.y - at.y;
    var s = 0.0;
    if (abs(a) < 0.01) { s = -c / b; } else { s = 2.0 * c / (-b + sqrt(max(0.0, b * b - 4.0 * a * c))); }
    if (s >= 0.0 && s <= 1.0) {
        let on = mix(mix(F, M, s), mix(M, E, s), s);
        let dir = normalize(mix(M - F, E - M, s) + vec2<f32>(0.0, -0.001));
        let wide = z * mix(0.017, 0.0125, s);
        let d = (at.x - on.x) * abs(dir.y);
        lay(&out, mix(dark, far, clamp(0.5 - d / wide * 0.5, 0.0, 1.0) * 0.85), 1.0 - rise(wide - px * 0.5, wide + px * 0.7, abs(d)));
    }
    for (var i = 0; i < 2; i = i + 1) {
        let pos_ = select(0.80, 0.34, i == 0);
        let side = select(-1.0, 1.0, i == 0);
        let l = z * select(0.42, 1.0, i == 0) * rise(pos_, pos_ + 0.16, k);
        if (l < 1.0) { continue; }
        let on = mix(mix(F, C, pos_), mix(C, H, pos_), pos_);
        let dir = normalize(mix(C - F, H - C, pos_));
        let p = at - on;
        let up = turn(dir, -side * (0.86 + 0.05 * sin(t * 0.8 + f32(i))));
        let across = vec2<f32>(-up.y, up.x);
        var q = vec2<f32>(dot(p, across), dot(p, up)) / l;
        q.x = q.x - side * 0.22 * q.y * (1.0 - q.y);
        let e = petal(vec2<f32>(q.x / 0.66, q.y));
        let u_ = q.x / 0.66 / max(half_wide(q.y), 0.001);
        var leaf = mix(dark, far, rise(-1.0, 0.8, u_ * 0.8 * side + 0.2) * 0.9);
        leaf = mix(mix(leaf, hex(0xffdec4u), 0.6 * exp(-q.y * q.y * 26.0)), lit, exp(-u_ * u_ * 160.0) * 0.4);
        lay(&out, clamp(leaf + grain * 0.07, vec3<f32>(0.0), vec3<f32>(1.0)), 1.0 - rise(-px / l, px / l, e));
    }
    // The head: three petals in the round, each a flat leaf bent a little, seen from where the flower looks.
    let nod = op;
    let yaw = (-0.2 + sin(t * 0.43) * 0.13) * nod;
    let pitch = mix(-1.36, -0.2 + sin(t * 0.36 + 1.0) * 0.08, nod);
    let tip = mix(C - F, H - C, k);
    let roll = atan2(tip.x, -tip.y) * (1.0 - nod * 0.86);
    let cy = cos(yaw);
    let sy = sin(yaw);
    let cp = cos(pitch);
    let sp = sin(pitch);
    let p = turn(vec2<f32>(at.x - E.x, E.y - at.y), -roll) / zz;
    var A: array<vec3<f32>, 3>;
    var B: array<vec3<f32>, 3>;
    var order = array<i32, 3>(0, 1, 2);
    for (var i = 0; i < 3; i = i + 1) {
        let o = clamp(op * 1.15 - f32(i) * 0.07, 0.0, 1.0);
        let l = f32(i) * 2.0944 + (1.0 - o) * 0.35;
        let th = mix(0.20, 1.30, o);
        let along = vec3<f32>(sin(th) * sin(l), sin(th) * cos(l), cos(th));
        let across = vec3<f32>(cos(l), -sin(l), 0.0) * mix(0.86, 1.06, o);
        for (var n = 0; n < 2; n = n + 1) {
            var q = select(across, along, n == 0);
            q = vec3<f32>(q.x, cp * q.y - sp * q.z, sp * q.y + cp * q.z);
            q = vec3<f32>(cy * q.x + sy * q.z, q.y, -sy * q.x + cy * q.z);
            if (n == 0) { A[i] = q; } else { B[i] = q; }
        }
    }
    for (var n = 0; n < 2; n = n + 1) {
        for (var i = 0; i < 2 - n; i = i + 1) {
            if (A[order[i]].z > A[order[i + 1]].z) {
                let was = order[i];
                order[i] = order[i + 1];
                order[i + 1] = was;
            }
        }
    }
    for (var n = 0; n < 3; n = n + 1) {
        let i = order[n];
        var det = B[i].x * A[i].y - B[i].y * A[i].x;
        if (abs(det) < 0.02) { det = select(0.02, -0.02, det < 0.0); }
        let q = vec2<f32>(p.x * A[i].y - p.y * A[i].x, B[i].x * p.y - B[i].y * p.x) / det;
        let e = petal(q);
        let fine = px / zz / max(min(abs(det), 1.0), 0.2);
        let on = 1.0 - rise(-fine, fine, e);
        if (on <= 0.0) { continue; }
        let u_ = clamp(q.x / max(half_wide(q.y), 0.001), -1.0, 1.0);
        let face = select(1.0, -1.0, det < 0.0);
        var N = normalize(cross(B[i], A[i]) * 1.0 + B[i] * u_ * 0.55 - A[i] * (q.y - 0.45) * 0.9);
        if (N.z < 0.0) { N = -N; }
        let f = dot(N, normalize(vec3<f32>(-0.5, 0.62, 0.6))) * 0.5 + 0.5;
        var leaf = plant_tint(body, far, dark, lit, u_, clamp(q.y, 0.0, 1.0), f);
        if (face < 0.0) { leaf = mix(leaf, mix(body, dark, 0.45), 0.45); }
        leaf = leaf + grain * 0.13;
        leaf = mix(leaf, vec3<f32>(1.0), step(0.493, grain) * 0.5);
        lay(&out, clamp(leaf, vec3<f32>(0.0), vec3<f32>(1.0)), on);
    }
    for (var i = 0; i < 6; i = i + 1) {
        let l = f32(i % 3) * 2.0944 + select(0.0, 1.05, i > 2);
        let out_ = select(0.03, 0.07, i > 2);
        let wide = select(0.024, 0.018, i > 2);
        let d = length(p - vec2<f32>(sin(l), cos(l)) * out_ * op);
        let on = (1.0 - rise(wide - px / zz, wide + px / zz, d)) * rise(0.45, 0.9, op);
        lay(&out, mix(hex(0xffedd1u), hex(0xfa9966u), rise(0.0, wide * 1.4, d)), on);
    }
    return out;
}

// ---- figure_metal.blood ----
var<private> FORM: array<vec4<f32>, 6> = array<vec4<f32>, 6>(vec4<f32>(0.75, 0.64, 0.08, 0.0), vec4<f32>(0.73, 0.66, 0.05, 0.12), vec4<f32>(0.71, 0.67, 0.17, -0.05), vec4<f32>(0.71, 0.68, 0.09, 0.05), vec4<f32>(0.75, 0.61, -0.03, -0.09), vec4<f32>(0.71, 0.67, 0.20, 0.07));
fn egg(p: vec3<f32>, r: vec3<f32>) -> f32 {
    let a = length(p / r);
    let b = length(p / (r * r));
    return a * (a - 1.0) / max(b, 1e-4);
}
struct Who { shape: i32, ink: i32, hat: i32, yaw: f32, pitch: f32, roll: f32, bloom: f32, hatsize: f32 }
struct Hit { what: i32, far: f32, d: f32 }
fn figure_body(at: vec3<f32>, s: i32) -> f32 {
    var p = at;
    let f = FORM[s];
    let y = clamp(p.y / f.y, -1.2, 1.2);
    p.x = p.x - f.w * (y + 0.3) * 0.8;
    let wide = 1.0 - f.z * y;
    p.x = p.x / wide;
    p.z = p.z / wide;
    let n = mix(2.4, 3.0, rise(0.3, -0.7, y));
    let q = pow(abs(p / vec3<f32>(f.x, f.y, f.x * 0.90)) + 1e-4, vec3<f32>(n));
    return (pow(q.x + q.y + q.z, 1.0 / n) - 1.0) * f.y;
}
// petals round the y axis: n of them, each `l` long, `w` wide, lifted by `up`
fn petals(p: vec3<f32>, n: f32, l: f32, w: f32, t: f32, up: f32, out_: f32, spin: f32) -> f32 {
    let a = atan2(p.z, p.x) + spin;
    let span = 6.28318 / n;
    let k = (fract(a / span) - 0.5) * span;
    let r = length(p.xz);
    var q = vec3<f32>(r * cos(k) - out_, p.y, r * sin(k));
    let xy = turn(q.xy, up);
    q = vec3<f32>(xy.x - l, xy.y, q.z);
    return egg(q, vec3<f32>(l, t, w));
}
// what: 1 petal 2 heart 3 stem. far: how far out on the petal
fn hat_of(p: vec3<f32>, w: Who) -> Hit {
    let f = FORM[w.shape];
    let b = w.bloom;
    let s = w.hatsize;
    var q = vec3<f32>(0.0);
    var d = 9.0;
    var h = 9.0;
    var g = 9.0;
    var far = 0.0;
    switch (w.hat) {
        case 0: { // a daisy worn as a sun hat
            q = (p - vec3<f32>(-0.10 + f.w * 0.9, f.y * 0.90, 0.02)) / s;
            let xy = turn(q.xy, 0.20); q = vec3<f32>(xy.x, xy.y, q.z);
            let yz = turn(q.yz, 0.24); q = vec3<f32>(q.x, yz.x, yz.y);
            d = petals(q, 10.0, 0.36 * mix(0.62, 1.0, b), 0.165, 0.06, mix(1.30, -0.06, b), mix(0.24, 0.12, b), 0.0);
            h = egg(q - vec3<f32>(0.0, 0.05, 0.0), vec3<f32>(0.33, 0.24, 0.33));
            far = length(q.xz) / 0.8;
        }
        case 1: { // two leaves
            q = (p - vec3<f32>(f.w * 0.9 + 0.02, f.y * 0.92, 0.0)) / s;
            var c = q; c.x = c.x - 0.10 * c.y; c.y = c.y - clamp(c.y, 0.0, 0.20); g = length(c) - 0.045;
            q = q - vec3<f32>(0.02, 0.19, 0.0);
            let yz = turn(q.yz, 0.5); q = vec3<f32>(q.x, yz.x, yz.y);
            let xy = turn(q.xy, 0.12); q = vec3<f32>(xy.x, xy.y, q.z);
            d = petals(q, 2.0, 0.27, 0.17, 0.065, mix(1.25, 0.42, b), 0.0, 1.5708);
            far = length(q) / 0.55;
        }
        case 2: { // a flower at the ear
            q = (p - vec3<f32>(0.40 + f.w * 0.6 + (s - 1.0) * 0.10, f.y * 0.66 + (s - 1.0) * 0.35, 0.42)) / s;
            let yz = turn(q.yz, 1.12); q = vec3<f32>(q.x, yz.x, yz.y);
            let xy = turn(q.xy, -0.42); q = vec3<f32>(xy.x, xy.y, q.z);
            d = petals(q, 5.0, 0.175, 0.155, 0.085, mix(1.15, 0.22, b), 0.07, 0.3);
            h = length(q - vec3<f32>(0.0, 0.06, 0.0)) - 0.115;
            far = length(q.xz) / 0.42;
        }
        case 3: { // a crown of petals
            q = (p - vec3<f32>(f.w * 0.8, f.y * 0.80, 0.0)) / s;
            let xy = turn(q.xy, 0.10); q = vec3<f32>(xy.x, xy.y, q.z);
            let yz = turn(q.yz, 0.16); q = vec3<f32>(q.x, yz.x, yz.y);
            d = petals(q, 7.0, 0.25, 0.155, 0.07, mix(1.75, 1.22, b), 0.25, 0.0);
            far = clamp(q.y / 0.46, 0.0, 1.0);
        }
        case 4: { // a tulip on its stem
            q = (p - vec3<f32>(f.w * 0.9 - 0.05, f.y * 0.90, 0.0)) / s;
            var c = q; c.x = c.x - 0.25 * c.y * c.y; c.y = c.y - clamp(c.y, 0.0, 0.17); g = length(c) - 0.045;
            q = q - vec3<f32>(0.02, 0.15, 0.0);
            let xy = turn(q.xy, 0.10); q = vec3<f32>(xy.x, xy.y, q.z);
            d = petals(q, 5.0, 0.215, 0.145, 0.075, mix(1.62, 1.10, b), 0.05, 0.0);
            far = clamp(q.y / 0.40, 0.0, 1.0);
        }
        default: { // a bellflower pulled on like a cap
            q = (p - vec3<f32>(f.w * 0.9, f.y * 1.02, 0.0)) / s;
            let xy = turn(q.xy, -0.10); q = vec3<f32>(xy.x, xy.y, q.z);
            let yz = turn(q.yz, 0.10); q = vec3<f32>(q.x, yz.x, yz.y);
            d = petals(q, 6.0, 0.36 * mix(0.80, 1.0, b), 0.275, 0.09, mix(1.28, -0.42, b), mix(0.10, 0.03, b), 0.0);
            var c = q; c.x = c.x - 0.5 * c.y * c.y; c.y = c.y - clamp(c.y, 0.0, 0.20); g = length(c) - 0.05;
            far = length(q.xz) / 0.60;
        }
    }
    var what = 1;
    if (h < d) { d = h; what = 2; }
    if (g < d) { d = g; what = 3; }
    return Hit(what, far, d * s * 0.85);
}
// The nearer of the body (`what` 0) and what it wears.
fn whole(p: vec3<f32>, w: Who) -> Hit {
    let a = figure_body(p, w.shape) * 0.85;
    var b = hat_of(p, w);
    if (a < b.d) { b.what = 0; b.d = a; }
    return b;
}
fn slope(p: vec3<f32>, w: Who) -> vec3<f32> {
    let e = 0.006;
    let h = vec2<f32>(1.0, -1.0);
    return normalize(h.xyy * whole(p + h.xyy * e, w).d + h.yyx * whole(p + h.yyx * e, w).d + h.yxy * whole(p + h.yxy * e, w).d + h.xxx * whole(p + h.xxx * e, w).d);
}
fn into_own(at: vec3<f32>, w: Who) -> vec3<f32> {
    var p = at;
    let xy = turn(p.xy, w.roll); p = vec3<f32>(xy.x, xy.y, p.z);
    let yz = turn(p.yz, -w.pitch); p = vec3<f32>(p.x, yz.x, yz.y);
    let xz = turn(p.xz, w.yaw); p = vec3<f32>(xz.x, p.y, xz.y);
    return p;
}
fn face_mark(at: vec2<f32>, side: f32, kind: f32, open: f32, big: f32) -> f32 {
    var q = at;
    if (kind > 2.5) { q = turn(q, side * 0.50); } // worried
    else if (kind > 0.5) {
        let glad = kind > 1.5;
        let b = vec2<f32>(q.x, select(q.y, -q.y, glad));
        let R = 0.085 * big;
        let d = abs(length(b - vec2<f32>(0.0, R * 0.4)) - R) - 0.026 * big;
        return max(d, b.y - R * 0.45);
    }
    if (!(kind > 2.5)) { q.x = q.x - q.y * 0.16; }
    let b = vec2<f32>(0.066, max(0.125 * open, 0.026)) * big;
    let r = min(b.x, b.y);
    q = abs(q) - b + r;
    return length(max(q, vec2<f32>(0.0))) + min(max(q.x, q.y), 0.0) - r;
}
// How it stands at a moment.
struct Pose { yaw: f32, pitch: f32, roll: f32, look: f32, open: f32, sq: f32, lift: f32, bloom: f32, big: f32, kind: f32 }
fn quick(a: f32) -> f32 {
    let x = 1.0 - clamp(a, 0.0, 1.0);
    return 1.0 - x * x * x * x;
}
fn hump(x: f32) -> f32 { if (x <= 0.0 || x >= 1.0) { return 0.0; } return sin(x * 3.14159); }
// One leap in x 0 to 1: it crouches, flies, lands.
fn leap(p: ptr<function, Pose>, x: f32, high: f32) {
    if (x <= 0.0 || x >= 1.0) { return; }
    let down = hump(x / 0.26);
    let fly = (x - 0.17) / 0.50;
    let land = hump((x - 0.64) / 0.36);
    (*p).sq = (*p).sq + 0.17 * down * step(x, 0.26) + 0.15 * land * (1.2 - x);
    if (fly > 0.0 && fly < 1.0) {
        (*p).lift = (*p).lift + high * 4.0 * fly * (1.0 - fly);
        (*p).sq = (*p).sq - 0.10 * sin(fly * 3.14159);
        (*p).bloom = (*p).bloom + 0.10 * sin(fly * 3.14159);
    }
    (*p).bloom = (*p).bloom - 0.28 * land;
}
// 0 rests 1 works 2 waits for others 3 asks 4 is stuck 5 is done 6 sleeps.
fn stand(state: i32, t: f32, every: f32) -> Pose {
    var p = Pose(-0.26, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 1.0, 1.0, 0.0);
    let u_ = t - floor(t / every) * every;
    let blink = 1.0 - hump((u_ - 0.02) / 0.17);
    if (state == 0) { p.open = blink; }
    else if (state == 1) { let x = rise(0.0, 1.15, u_) - rise(1.25, 1.60, u_); p.yaw = mix(0.14, -0.14, x); p.look = mix(-0.09, 0.09, x); p.pitch = -0.20; p.open = 0.74; }
    else if (state == 2) { p.yaw = 0.50; p.pitch = 0.06; p.roll = 0.05; p.open = 0.60 * blink; p.sq = 0.03; p.bloom = 0.90; }
    else if (state == 3) { p.yaw = 0.0; p.pitch = 0.07; p.roll = 0.09; p.big = 1.20; p.open = blink; }
    else if (state == 4) { p.yaw = -0.12; p.pitch = -0.16; p.sq = 0.09; p.bloom = 0.42; p.kind = 3.0; p.open = blink; }
    else if (state == 5) { p.yaw = 0.0; p.roll = -0.06; p.kind = 2.0; p.big = 1.10; p.bloom = 1.0; }
    else { p.yaw = 0.20; p.pitch = -0.11; p.kind = 1.0; p.bloom = 0.0; p.sq = 0.075; }
    return p;
}
// From one state to the next, `m` from 0 to 1 in time.
fn pose_of(was: i32, now: i32, m: f32, t: f32, every: f32, much: f32) -> Pose {
    var b = stand(now, t, every);
    if (m >= 1.0) { return b; }
    if (was < 0) {
        let up = 1.0 - pw(1.0 - m, 3.0) * cos(m * 9.0);
        b.sq = b.sq + (1.0 - up) * 0.55;
        b.bloom = b.bloom * quick((m - 0.35) / 0.6);
        b.open = b.open * rise(0.45, 0.6, m);
        b.yaw = b.yaw * quick((m - 0.5) * 2.0);
        return b;
    }
    let a = stand(was, t, every);
    let e = quick(m * 1.6);
    let h = quick((m - 0.10) * 1.4);
    var p: Pose;
    p.yaw = mix(a.yaw, b.yaw, e); p.pitch = mix(a.pitch, b.pitch, e); p.roll = mix(a.roll, b.roll, e); p.look = mix(a.look, b.look, e);
    p.sq = mix(a.sq, b.sq, e); p.lift = mix(a.lift, b.lift, e); p.bloom = mix(a.bloom, b.bloom, h); p.big = mix(a.big, b.big, e);
    p.kind = select(b.kind, a.kind, m < 0.16);
    p.open = select(b.open, a.open, m < 0.16) * (1.0 - hump(m / 0.32));
    if (now == 1) { p.pitch = p.pitch - 0.26 * much * hump(m / 0.6); p.sq = p.sq + 0.09 * much * hump(m / 0.6); } // a nod
    else if (now == 3) { leap(&p, m, 0.26 * much); }
    else if (now == 5) { leap(&p, m, 0.30 * much); }
    else if (was == 6) { p.sq = p.sq - 0.13 * much * hump(m); } // it stretches
    else if (now == 4) { p.sq = p.sq + 0.10 * much * hump(m / 0.6); }
    return p;
}
fn figure_shade(at: vec2<f32>, size: vec2<f32>, scale: f32, time: f32, v: Lanes) -> vec4<f32> {
    // a body, from its top to its foot: deep, itself, the light that comes from below
    var DEEP = array<u32, 6>(0x1230b8u, 0xc01c22u, 0x0c6b40u, 0xb3125fu, 0x04616fu, 0xb4500au);
    var BODY = array<u32, 6>(0x2b74ffu, 0xff5630u, 0x2dbb58u, 0xff4a92u, 0x10adb4u, 0xf8951cu);
    var GLOW = array<u32, 6>(0xa2e4ffu, 0xffc77au, 0xcdf985u, 0xffc4dcu, 0xaeffe2u, 0xfff09cu);
    // what it wears: petals (near the heart, tip), heart
    var PETAL = array<u32, 6>(0xffb21fu, 0x5fd06au, 0xff6fb0u, 0xffd23fu, 0xff7a4au, 0x4f9cffu);
    var TIP = array<u32, 6>(0xffe88au, 0xc8f58cu, 0xffd0e6u, 0xfff3b0u, 0xffcfa0u, 0xc4e6ffu);
    var HEART = array<u32, 6>(0xd9641cu, 0x2f9a50u, 0xffd76au, 0xff8f2eu, 0xffe27au, 0xffe27au);
    var w: Who;
    w.shape = i32(v.v0.x); w.ink = i32(v.v0.y); w.hat = i32(v.v0.z); w.hatsize = v.v2.z;
    var z = pose_of(i32(v.v1.x), i32(v.v1.y), v.v1.z, select(time, 0.6, v.v2.y > 0.5), v.v0.w, v.v2.x);
    if (v.v3.x > 0.0) {
        let m = 1.0 - v.v3.x;
        z.sq = z.sq + 0.16 * exp(-5.0 * m) * cos(m * 9.0);
        z.open = z.open * rise(0.08, 0.24, m);
        z.bloom = z.bloom * (0.45 + 0.55 * quick(m / 0.6));
    }
    // the pointer is at the words, beside it: it looks up at that. One that sleeps does not wake, and one that is stuck stays low.
    let seen = v.v3.z * select(1.0, 0.0, z.kind == 1.0);
    z.yaw = mix(z.yaw, -0.42, seen); z.look = mix(z.look, 0.03, seen); z.big = z.big * (1.0 + 0.10 * seen); z.roll = mix(z.roll, 0.0, seen);
    z.pitch = mix(z.pitch, select(0.07, -0.08, z.kind > 2.5), seen); z.open = mix(z.open, max(z.open, 1.0), seen);
    z.sq = z.sq + 0.11 * v.v3.w;
    w.yaw = z.yaw; w.pitch = z.pitch; w.roll = z.roll; w.bloom = clamp(z.bloom, 0.0, 1.0);
    let r = min(size.x, size.y) * 0.5 / 1.5;
    let sq = z.sq;
    let lift = z.lift;
    let eyes = z.big * v.v2.w;
    let night = v.v1.w > 0.5;
    let deep = hex(DEEP[w.ink]);
    let own = hex(BODY[w.ink]);
    let glow = hex(GLOW[w.ink]);
    let petal_ink = hex(PETAL[w.hat]);
    let tip = hex(TIP[w.hat]);
    let heart = hex(HEART[w.hat]);
    let foot = -0.80;
    var sum = vec4<f32>(0.0);
    var here = (at - size * 0.5) / r;
    here.y = -here.y;
    // the light it throws on the floor
    let g = (here - vec2<f32>(0.0, foot - 0.05)) / vec2<f32>(0.62 * (1.0 - lift * 0.6), 0.115);
    let pool = exp(-dot(g, g) * 1.1) * (1.0 - lift * 1.2) * v.v2.x;
    let N = select(2, 3, r * scale < 40.0); // samples a side: a large one has pixels enough
    for (var j = 0; j < N * N; j = j + 1) {
        let o = (vec2<f32>(f32(j % N), f32(j / N)) + 0.5) / f32(N) - 0.5;
        var p = (at + o / scale - size * 0.5) / r;
        p.y = -p.y;
        p.y = p.y - lift;
        p.y = (p.y - foot) / (1.0 - sq) + foot;
        p.x = p.x / (1.0 + sq * 0.6);
        var at0 = vec3<f32>(p.x, p.y + 0.17, 2.2);
        var dir = vec3<f32>(0.0, 0.0, -1.0);
        let ayz = turn(at0.yz, -0.12); at0 = vec3<f32>(at0.x, ayz.x, ayz.y);
        let dyz = turn(dir.yz, -0.12); dir = vec3<f32>(dir.x, dyz.x, dyz.y);
        var t = 0.6;
        var what = 0;
        var far = 0.0;
        var hit = false;
        var q = vec3<f32>(0.0);
        let a = into_own(at0, w);
        let b = into_own(dir, w);
        for (var i = 0; i < 64 && t < 4.0; i = i + 1) {
            q = a + b * t;
            let found = whole(q, w);
            what = found.what;
            far = found.far;
            if (found.d < 0.002) { hit = true; break; }
            t = t + found.d * 0.9;
        }
        if (!hit) { continue; }
        let M = slope(q, w);
        var S = M; // back to the viewer's own axes, for the light
        let sxz = turn(S.xz, -w.yaw); S = vec3<f32>(sxz.x, S.y, sxz.y);
        let syz = turn(S.yz, w.pitch); S = vec3<f32>(S.x, syz.x, syz.y);
        let sxy = turn(S.xy, -w.roll); S = vec3<f32>(sxy.x, sxy.y, S.z);
        let edge = 1.0 - clamp(dot(M, -b), 0.0, 1.0);
        let key = clamp(dot(S, normalize(vec3<f32>(-0.5, 0.72, 0.55))), 0.0, 1.0);
        let low = clamp(-S.y, 0.0, 1.0);
        var c = vec3<f32>(0.0);
        if (what == 0) {
            let y = q.y / FORM[w.shape].y * 0.5 + 0.5;
            c = mix(own, deep, rise(0.42, 1.02, y));
            c = mix(c, glow, pw(rise(0.62, -0.04, y), 1.7) * 0.95);
            c = mix(c, mix(own, glow, 0.55), pw(edge, 2.6) * 0.55); // soft skin: light comes through at the rim
            c = c + glow * pw(key, 5.0) * 0.16;
            let near = hat_of(q + M * 0.10, w).d;
            c = c * mix(0.62, 1.0, rise(-0.02, 0.17, near)); // the hat's shadow
            if (dot(q, vec3<f32>(0.0, 0.0, 1.0)) > 0.0) {
                let e = q.xy - vec2<f32>(FORM[w.shape].w * 0.4 + z.look, 0.03);
                let big = eyes;
                let d = min(face_mark(e + vec2<f32>(0.155 * big, 0.0), -1.0, z.kind, z.open, big), face_mark(e - vec2<f32>(0.155 * big, 0.0), 1.0, z.kind, z.open, big));
                c = mix(c, vec3<f32>(1.0), 1.0 - rise(-0.006, 0.006, d));
            }
        } else {
            if (what == 2) { c = heart; } else if (what == 3) { c = hex(0x35a853u); } else { c = mix(petal_ink, tip, rise(0.35, 1.05, far)); }
            c = c * mix(0.66, 1.10, rise(0.0, 0.85, key + 0.25 * low));
            c = mix(c, mix(c, vec3<f32>(1.0), 0.6), pw(edge, 3.0) * 0.4);
            c = c + pw(key, 14.0) * 0.18;
            c = c * mix(0.72, 1.0, rise(0.0, 0.10, figure_body(q, w.shape)));
        }
        c = c + (chance(floor(at * scale)) - 0.5) * 0.035;
        sum = sum + vec4<f32>(clamp(c, vec3<f32>(0.0), vec3<f32>(1.0)), 1.0);
    }
    let A = sum.a / f32(N * N);
    let C = sum.rgb / max(sum.a, 1.0);
    let under = clamp(pool * select(0.55, 0.42, night), 0.0, 1.0);
    let floorink = mix(own, glow, select(0.30, 0.35, night));
    let out = A + under * (1.0 - A);
    return vec4<f32>((C * A + floorink * under * (1.0 - A)) / max(out, 1e-4), out);
}

// ---- What is around each: the quad's lanes back into values and time, its clip and opacity, and the target's colour. ----
struct ShadeAt { q: QuadInst, at: vec2<f32>, time: f32, cov: f32, v: Lanes }
fn shade_of(in: QuadVOut) -> ShadeAt {
    var s: ShadeAt;
    s.q = quads[in.iid];
    let pt = frag_pt(in.pos);
    s.at = pt - s.q.rect.xy;
    let inside = s.at.x >= 0.0 && s.at.y >= 0.0 && s.at.x < s.q.rect.z && s.at.y < s.q.rect.w;
    let lit = f16x4(s.q.shadow);
    s.time = 0.0;
    if (lit.z > 0.0) { s.time = (lit.x * 256.0 + lit.y) / lit.z; }
    s.cov = select(0.0, lit.w * inst_shows(s.q.flags, s.q.clip, pt, 0.5 / max(u.scale, 1.0)), inside);
    s.v = Lanes(f16x4(s.q.radii), f16x4(s.q.border), f16x4(s.q.fill), f16x4(s.q.second_ink));
    return s;
}
fn shade_out(c: vec4<f32>, cov: f32) -> vec4<f32> {
    let a = clamp(c.a, 0.0, 1.0) * cov;
    if (a <= 0.0005) { discard; }
    return to_target(vec4<f32>(vec3<f32>(txb_srgb_decode(c.r), txb_srgb_decode(c.g), txb_srgb_decode(c.b)) * a, a));
}

@fragment
fn scene_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let s = shade_of(in);
    if (s.cov <= 0.0) { discard; }
    return shade_out(scene_shade(s.at, s.q.rect.zw, u.scale, s.time, s.v), s.cov);
}
@fragment
fn hello_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let s = shade_of(in);
    if (s.cov <= 0.0) { discard; }
    return shade_out(hello_shade(s.at, s.q.rect.zw, u.scale, s.time, s.v), s.cov);
}
@fragment
fn field_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let s = shade_of(in);
    if (s.cov <= 0.0) { discard; }
    return shade_out(field_shade(s.at, s.q.rect.zw, u.scale, s.time, s.v), s.cov);
}
@fragment
fn plant_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let s = shade_of(in);
    if (s.cov <= 0.0) { discard; }
    return shade_out(plant_shade(s.at, s.q.rect.zw, u.scale, s.time, s.v), s.cov);
}
@fragment
fn read_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let s = shade_of(in);
    if (s.cov <= 0.0) { discard; }
    return shade_out(read_shade(s.at, s.q.rect.zw, u.scale, s.time, s.v), s.cov);
}
@fragment
fn figure_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let s = shade_of(in);
    if (s.cov <= 0.0) { discard; }
    return shade_out(figure_shade(s.at, s.q.rect.zw, u.scale, s.time, s.v), s.cov);
}

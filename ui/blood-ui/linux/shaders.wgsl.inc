// Owned WGSL shaders for ui (pkg/ui/linux/shaders.wgsl.inc), the port of mac/shaders.metal.inc, for wgpu on Linux
// and for WebGPU in a browser:
// - Instanced 80-byte QuadInst: continuous squircle corners, crisp 1px borders,
//   Wallace analytical Gaussian box shadows (polynomial erf), rounded clip, Jimenez dither.
// - Instanced 40-byte GlyphInst: R8 4-subpixel-bin atlas with linear-premultiplied blend, a run in motion moved
//   between pixels or turned and scaled by bend, and a BGRA8 atlas for emoji (icon_fs) sharing glyph_vs.
// - Instanced 64-byte StrokeInst: quadratic Bezier and circle-arc distance fields, an arc-length
//   window with a feathered tail, dashes, and round caps, so a canvas line is one instance.
// - Instanced 64-byte ImageInst: an uploaded RGBA8 texture stretched over a rect, clipped and tinted.
// - Frosted backdrop: a 9-tap separable Gaussian ping-pong, laid inside each QUAD_FROST overlay quad.
// The structs below are mac/ui_types.h (derived from pkg/ui/gpu/abi.blood) byte for byte, with
// each f16x4 read as two u32 halves and each f16x2 as one u32, since storage buffers here carry no
// f16. Colours arrive linear and premultiplied.
//
// WebGPU's core has no dual-source blending, so the two shaders that need it on the Mac are two draws here, one
// instance at a time: vibrancy_fs then vibrancy_alpha_fs, frost_fs then frost_alpha_fs. The first of a pair blends
// colour One, OneMinusSrcAlpha and alpha Zero, OneMinusSrcAlpha; the second colour Zero, One and alpha One, One.

// On: the target holds encoded sRGB (a plain unorm format), so blending works on encoded values as CSS does. Off: it is
// an -srgb format and the hardware blends linear light. UI_BLEND_SRGB on the Mac.
override ui_blend_srgb: bool = false;

struct QuadInst {
    rect: vec4<f32>,
    clip: vec4<f32>,
    kind: u32,
    flags: u32,
    radii: vec2<u32>,
    border: vec2<u32>,
    fill: vec2<u32>,
    second_ink: vec2<u32>,
    shadow: vec2<u32>,
}

struct TriInst {
    a: vec2<f32>,
    b: vec2<f32>,
    c: vec2<f32>,
    ink_a: vec2<u32>,
    ink_b: vec2<u32>,
    ink_c: vec2<u32>,
    info: vec4<u32>,
}

struct GlyphInst {
    pos: vec2<f32>,
    color: vec2<u32>,
    size: u32,
    uv_pos: u32,
    uv_size: u32,
    clip_ix: u32,
    bend: vec2<u32>,
}

// meta in ui_types.h; meta is a reserved word in WGSL.
struct StrokeInst {
    ctrl: vec4<f32>,
    end_w: vec4<f32>,
    arc: vec2<u32>,
    ink: vec2<u32>,
    info: vec4<u32>,
}

struct ImageInst {
    rect: vec4<f32>,
    clip: vec4<f32>,
    uv: vec4<f32>,
    tint: vec2<u32>,
    image: u32,
    flags: u32,
}

struct FrameUniforms {
    viewport_pt: vec2<f32>,
    scale: f32,
    frame_ix: u32,
}

struct ClipRect {
    rect: vec4<f32>,
    radii: vec4<f32>,
    softs: vec4<u32>,
}

@group(0) @binding(0) var<uniform> u: FrameUniforms;
@group(0) @binding(1) var<storage, read> quads: array<QuadInst>;
@group(0) @binding(2) var<storage, read> glyphs: array<GlyphInst>;
@group(0) @binding(3) var<storage, read> clips: array<ClipRect>;
@group(0) @binding(4) var<storage, read> strokes: array<StrokeInst>;
@group(0) @binding(5) var<storage, read> images: array<ImageInst>;
@group(0) @binding(6) var atlas: texture_2d<f32>;
@group(0) @binding(7) var atlas_samp: sampler;
@group(0) @binding(8) var<storage, read> triangles: array<TriInst>;
// An image, the emoji atlas, or what a blur reads.
@group(1) @binding(0) var image_tex: texture_2d<f32>;
@group(1) @binding(1) var image_samp: sampler;

fn f16x4(v: vec2<u32>) -> vec4<f32> {
    return vec4<f32>(unpack2x16float(v.x), unpack2x16float(v.y));
}

fn txb_srgb_encode(l: f32) -> f32 {
    return select(1.055 * pow(max(l, 0.0031308), 1.0 / 2.4) - 0.055, l * 12.92, l <= 0.0031308);
}

fn txb_srgb_decode(c: f32) -> f32 {
    return select(pow(max(c + 0.055, 0.09545) / 1.055, 2.4), c / 12.92, c <= 0.04045);
}

// A linear-premultiplied color as the target blends it.
fn to_target(c: vec4<f32>) -> vec4<f32> {
    if (!ui_blend_srgb || c.a <= 0.0) { return c; }
    let l = c.rgb / c.a;
    return vec4<f32>(vec3<f32>(txb_srgb_encode(l.r), txb_srgb_encode(l.g), txb_srgb_encode(l.b)) * c.a, c.a);
}

fn to_ndc(pt: vec2<f32>) -> vec4<f32> {
    let vp = max(u.viewport_pt, vec2<f32>(1.0));
    return vec4<f32>((pt.x / vp.x) * 2.0 - 1.0, 1.0 - (pt.y / vp.y) * 2.0, 0.0, 1.0);
}

// The point of a pixel, from its own position and not interpolated, so every primitive sharing a pixel center
// computes the same bits for clipping and sharp rectangle coverage. The target is round(viewport_pt * scale) pixels.
fn frag_pt(pos: vec4<f32>) -> vec2<f32> {
    let s = max(u.scale, 1e-4);
    let vp = max(u.viewport_pt, vec2<f32>(1.0));
    let px = max(floor(vp * s + 0.5), vec2<f32>(1.0));
    return select((pos.xy * vp) / px, pos.xy / s, px == vp * s);
}

// Half-open [x0, x1) x [y0, y1) prevents double-blending or 1px gaps at fractional-scale edges.
fn clip_reject(c: vec4<f32>, pt: vec2<f32>) -> bool {
    if (all(c == vec4<f32>(0.0))) { return false; }
    return !(c.z > 0.0) || !(c.w > 0.0) || pt.x < c.x || pt.x >= c.x + c.z || pt.y < c.y || pt.y >= c.y + c.w;
}

// Exact 4-corner CSG intersection clip coverage in [0, 1].
// All-zero rect is unclipped (1.0); max(radii) <= 0.01 keeps the exact AABB fast path (0 or 1).
// Inherited radii are never shrunk to the sub-rect, avoiding bleed on short lines/nested clips
// and eliminating midline discontinuities when r_i > min(w, h) * 0.5.
fn clip_coverage(cr: ClipRect, pt: vec2<f32>, aa: f32) -> f32 {
    let c = cr.rect;
    if (all(c == vec4<f32>(0.0))) { return 1.0; }
    let x0 = c.x;
    let y0 = c.y;
    let x1 = c.x + c.z;
    let y1 = c.y + c.w;
    if (!(c.z > 0.0 && c.w > 0.0 && c.z < 1e9 && c.w < 1e9) ||
        !(pt.x >= x0 && pt.x <= x1 && pt.y >= y0 && pt.y <= y1)) {
        return 0.0;
    }
    let tl = select(0.0, cr.radii.x, cr.radii.x > 0.01 && cr.radii.x < 1e9);
    let tr = select(0.0, cr.radii.y, cr.radii.y > 0.01 && cr.radii.y < 1e9);
    let br = select(0.0, cr.radii.z, cr.radii.z > 0.01 && cr.radii.z < 1e9);
    let bl = select(0.0, cr.radii.w, cr.radii.w > 0.01 && cr.radii.w < 1e9);
    let max_r = max(max(tl, tr), max(br, bl));
    if (max_r <= 0.01) { return select(0.0, 1.0, pt.x < x1 && pt.y < y1); }
    let qbox = vec2<f32>(max(x0 - pt.x, pt.x - x1), max(y0 - pt.y, pt.y - y1));
    var d = length(max(qbox, vec2<f32>(0.0))) + min(max(qbox.x, qbox.y), 0.0);
    if (tl > 0.0 && pt.x < x0 + tl && pt.y < y0 + tl) { d = max(d, length(pt - vec2<f32>(x0 + tl, y0 + tl)) - tl); }
    if (tr > 0.0 && pt.x > x1 - tr && pt.y < y0 + tr) { d = max(d, length(pt - vec2<f32>(x1 - tr, y0 + tr)) - tr); }
    if (br > 0.0 && pt.x > x1 - br && pt.y > y1 - br) { d = max(d, length(pt - vec2<f32>(x1 - br, y1 - br)) - br); }
    if (bl > 0.0 && pt.x < x0 + bl && pt.y > y1 - bl) { d = max(d, length(pt - vec2<f32>(x0 + bl, y1 - bl)) - bl); }
    return clamp(0.5 - d / (2.0 * aa), 0.0, 1.0);
}

// The threshold of the dot `at` lies in, each 2 points wide.
fn soft_dot(at: vec2<f32>) -> f32 {
    let c = vec2<u32>(max(floor(at * 0.5), vec2<f32>(0.0))) & vec2<u32>(7u);
    let x = c.x ^ c.y;
    let y = c.y;
    var m = 0u;
    for (var b = 0u; b < 3u; b = b + 1u) {
        m = m | (((x >> b) & 1u) << (5u - 2u * b)) | (((y >> b) & 1u) << (4u - 2u * b));
    }
    return (f32(m) + 0.5) / 64.0;
}

// How much of what clip `slot` cuts shows at `pt`. Each lane of `softs` is the slot after that of a box whose edges are soft,
// where `radii` is how deep they are at the left, top, right and bottom (gpu/soft.blood): what is drawn loses its own opacity
// evenly over that way, or, where it is less than 0, in dots that get fewer: an 8 by 8 ordered dither, fixed to that box.
fn clip_shows(slot: u32, pt: vec2<f32>, aa: f32) -> f32 {
    let cr = clips[slot];
    var cov = clip_coverage(cr, pt, aa);
    if (cov <= 0.0005) { return 0.0; }
    for (var i = 0u; i < 4u; i = i + 1u) {
        let soft = cr.softs[i];
        if (soft == 0u) { break; }
        let e = clips[min(soft - 1u, arrayLength(&clips) - 1u)];
        let way = vec4<f32>(pt - e.rect.xy, e.rect.xy + e.rect.zw - pt);
        let deep = abs(e.radii);
        let part = select(clamp(way / max(deep, vec4<f32>(0.01)), vec4<f32>(0.0), vec4<f32>(1.0)), vec4<f32>(1.0), deep <= vec4<f32>(0.01));
        var left = part.x * part.y * part.z * part.w;
        if (any(e.radii < vec4<f32>(-0.01))) { left = select(0.0, 1.0, left > soft_dot(pt - e.rect.xy)); }
        cov = cov * left;
    }
    return cov;
}

// How much shows of a quad or an image at `pt`: bit 5 of its flags selects clips[flags >> 16] (rounded, soft);
// otherwise `clip` is an inline AABB where all-zero is none and zero-area hides it.
fn inst_shows(flags: u32, clip: vec4<f32>, pt: vec2<f32>, aa: f32) -> f32 {
    if ((flags & 32u) == 0u) { return select(1.0, 0.0, clip_reject(clip, pt)); }
    let slot = flags >> 16u;
    if (slot >= arrayLength(&clips)) { return 0.0; }
    return clip_shows(slot, pt, aa);
}

// Abramowitz & Stegun 7.1.26 polynomial erf (max error < 1.5e-7) for Wallace analytical box shadows.
fn poly_erf(x: f32) -> f32 {
    let s = sign(x);
    let a = abs(x);
    let t = 1.0 / (1.0 + 0.3275911 * a);
    let y = 1.0 - (((((1.061405429 * t - 1.453152027) * t) + 1.421413741) * t - 0.284496736) * t + 0.254829592) * t * exp(-a * a);
    return s * y;
}

// Analytical Gaussian-convolved rounded box shadow. Straight edges stay flush with the box
// (half-plane erf at signed distance d); rounded corners add a 3-point tangential Gauss-Hermite
// curvature correction for the corner arc, smoothed into the straight-edge segments.
fn shadow_rounded_box(p: vec2<f32>, half_size: vec2<f32>, r: f32, sigma: f32, sharp: bool) -> f32 {
    let s = max(sigma * 0.5, 0.5);
    let inv_s = 1.0 / (1.41421356 * s);
    let qa = abs(p);
    // Sharp rectangle: exact separable Wallace convolution across the entire quad.
    if (sharp) {
        let gx = 0.5 * (poly_erf((half_size.x - qa.x) * inv_s) + poly_erf((half_size.x + qa.x) * inv_s));
        let gy = 0.5 * (poly_erf((half_size.y - qa.y) * inv_s) + poly_erf((half_size.y + qa.y) * inv_s));
        return clamp(gx * gy, 0.0, 1.0);
    }
    let rad = clamp(r, 0.0, min(half_size.x, half_size.y));
    let q = qa - (half_size - vec2<f32>(rad));
    let qp = max(q, vec2<f32>(0.0));
    let d = length(qp) + min(max(q.x, q.y), 0.0) - rad;
    let base = 0.5 * (1.0 - poly_erf(d * inv_s));
    let delta = 3.0 * s * s / (2.0 * max(rad, 1e-3));
    let arc = 0.6666667 * base + 0.3333333 * (0.5 * (1.0 - poly_erf((d + delta) * inv_s)));
    var corner_w = 0.0;
    if (q.x > 0.0 && q.y > 0.0) {
        corner_w = 1.0;
    } else if (q.y > 0.0) {
        corner_w = clamp(0.5 + q.x * (0.5 / s), 0.0, 1.0);
    } else if (q.x > 0.0) {
        corner_w = clamp(0.5 + q.y * (0.5 / s), 0.0, 1.0);
    }
    return clamp(mix(base, arc, corner_w), 0.0, 1.0);
}

// One row of `layer_shadow`: how much of the row `y` below the box's centre the blur sees from `x`.
fn layer_row(x: f32, y: f32, sigma: f32, radii: vec4<f32>, half_size: vec2<f32>) -> f32 {
    let corner = select(radii.xy, radii.wz, y > 0.0);
    let delta = min(vec2<f32>(half_size.y) - corner - abs(y), vec2<f32>(0.0));
    let edge = half_size.x - corner + sqrt(max(corner * corner - delta * delta, vec2<f32>(0.0)));
    let k = 0.70710678 / sigma;
    return 0.5 * (poly_erf((x + edge.y) * k) - poly_erf((x - edge.x) * k));
}

// A rounded box blurred by a Gaussian of `sigma`: exact along a row, four samples over +-3 sigma down.
fn layer_shadow(p: vec2<f32>, half_size: vec2<f32>, sigma: f32, radii: vec4<f32>) -> f32 {
    let corner = max(max(radii.x, radii.y), max(radii.z, radii.w));
    if (abs(p.x) <= half_size.x - 6.0 * sigma && abs(p.y) <= half_size.y - corner - 6.0 * sigma) { return 1.0; }
    // min of max, as Metal's clamp: with a box smaller than the reach the two ends may cross.
    let lo = min(max(-3.0 * sigma, p.y - half_size.y), p.y + half_size.y);
    let hi = min(max(3.0 * sigma, p.y - half_size.y), p.y + half_size.y);
    let dy = (hi - lo) * 0.25;
    var y = lo + dy * 0.5;
    var v = 0.0;
    for (var i = 0; i < 4; i = i + 1) {
        v = v + layer_row(p.x, p.y - y, sigma, radii, half_size) * exp(-0.5 * y * y / (sigma * sigma)) * dy;
        y = y + dy;
    }
    return clamp(v * 0.39894228 / sigma, 0.0, 1.0);
}

// Continuous Apple-style squircle SDF: gentle p=2.7 superellipse for cards/panes, blending
// smoothly to a true circular arc (p=2.0) by rad >= 0.95 * min_half so pills/switches stay round.
fn sdf_rrect(p: vec2<f32>, half_size: vec2<f32>, r: f32, squircle: bool) -> f32 {
    let min_half = min(half_size.x, half_size.y);
    let rad = min(r, min_half);
    let q = abs(p) - (half_size - vec2<f32>(rad));
    let qp = max(q, vec2<f32>(0.0));
    var outer: f32;
    if (squircle && rad > 1.5 && rad < min_half * 0.95 && qp.x > 0.0 && qp.y > 0.0) {
        let ratio = rad / max(min_half, 1e-4);
        let exp_p = mix(2.7, 2.0, smoothstep(0.55, 0.95, ratio));
        let n = qp / rad;
        outer = pow(pow(n.x, exp_p) + pow(n.y, exp_p), 1.0 / exp_p) * rad;
    } else {
        outer = length(qp);
    }
    return outer + min(max(q.x, q.y), 0.0) - rad;
}

// Selects the quadrant corner radius for p from (TL, TR, BR, BL) = (x, y, z, w).
fn quad_corner_radius(p: vec2<f32>, r: vec4<f32>) -> f32 {
    let pair = select(r.xw, r.yz, p.x > 0.0);
    return max(select(pair.x, pair.y, p.y > 0.0), 0.0);
}

// How much of the pixel at `p` a layer's box covers, blurred by `blur` (CSS: twice sigma), before the
// box itself is cut out. A corner that is square stays square when the layer grows.
fn layer_coverage(p: vec2<f32>, half_size: vec2<f32>, box_radii: vec4<f32>, grow: f32, blur: f32, px: f32, squircle: bool) -> f32 {
    if (half_size.x <= 0.0 || half_size.y <= 0.0) { return 0.0; }
    let radii = select(vec4<f32>(0.0), max(box_radii + grow, vec4<f32>(0.0)), box_radii > vec4<f32>(0.01));
    if (blur > 0.01) {
        return layer_shadow(p, half_size, max(blur * 0.5, px * 0.5), min(radii, vec4<f32>(min(half_size.x, half_size.y))));
    }
    let rad = quad_corner_radius(p, radii);
    if (rad <= 0.01) {
        let e = clamp((min(half_size, p + px * 0.5) - max(-half_size, p - px * 0.5)) / px, vec2<f32>(0.0), vec2<f32>(1.0));
        return e.x * e.y;
    }
    return clamp(0.5 - sdf_rrect(p, half_size, rad, squircle) / px, 0.0, 1.0);
}

fn shadow_corner_radius(sp: vec2<f32>, r: vec4<f32>, sigma: f32) -> f32 {
    let s = max(sigma * 0.5, 0.5);
    let tx = smoothstep(-s, s, sp.x);
    let ty = smoothstep(-s, s, sp.y);
    let top_r = mix(max(r.x, 0.0), max(r.y, 0.0), tx);
    let bot_r = mix(max(r.w, 0.0), max(r.z, 0.0), tx);
    return mix(top_r, bot_r, ty);
}

// Jimenez interleaved gradient noise (sub-LSB triangular dither against 8-bit banding).
fn ign_dither(pixel_pos: vec2<f32>) -> f32 {
    let n = fract(52.9829189 * fract(dot(pixel_pos, vec2<f32>(0.06711056, 0.00583715))));
    return (n - 0.5) / 255.0;
}

// Scale linear-space IGN dither by the local inverse sRGB OETF derivative (dL/dE) so noise
// stays within +-0.5 sRGB LSB across the ramp instead of amplifying by 12.92x near black.
fn ign_dither_srgb(pixel_pos: vec2<f32>, premul: vec4<f32>) -> vec3<f32> {
    let d = ign_dither(pixel_pos);
    let unpre = premul.rgb / max(premul.a, 1e-6);
    let slope = clamp(2.27488 * pow(max(unpre, vec3<f32>(0.0031308)), vec3<f32>(7.0 / 12.0)),
                      vec3<f32>(1.0 / 12.92), vec3<f32>(1.0));
    return max(premul.rgb + d * slope * premul.a, vec3<f32>(0.0));
}

// Corner vid of the two triangles (0,0) (1,0) (0,1) and (1,0) (1,1) (0,1) covering a unit square.
fn unit_quad(vid: u32) -> vec2<f32> {
    return vec2<f32>(f32((0x1Au >> vid) & 1u), f32((0x34u >> vid) & 1u));
}

// How much of the pixel at `pt` the box of `q` covers, and (y) how far that pixel is outside it.
fn quad_cover(q: QuadInst, r4: vec4<f32>, pt: vec2<f32>, aa: f32) -> vec2<f32> {
    let half_sz = q.rect.zw * 0.5;
    let p = pt - (q.rect.xy + half_sz);
    let d = sdf_rrect(p, half_sz, quad_corner_radius(p, r4), (q.flags & 1u) != 0u);
    // Sharp axis-aligned rectangles (panes, 1px hairlines, scrims) use direct half-open corner bounds against `pt`, so
    // adjacent quads share an exact boundary with zero 1px gaps or double-blended seams.
    if (max(max(r4.x, r4.y), max(r4.z, r4.w)) <= 0.01) {
        let inside = pt.x >= q.rect.x && pt.x < q.rect.x + q.rect.z && pt.y >= q.rect.y && pt.y < q.rect.y + q.rect.w;
        return vec2<f32>(select(0.0, 1.0, inside), d);
    }
    return vec2<f32>(clamp(0.5 - d / (2.0 * aa), 0.0, 1.0), d);
}

struct QuadVOut {
    @builtin(position) pos: vec4<f32>,
    @location(0) @interpolate(flat) iid: u32,
}

@vertex
fn quad_vs(@builtin(vertex_index) vid: u32, @builtin(instance_index) iid: u32) -> QuadVOut {
    let q = quads[iid];
    let sh = f16x4(q.shadow);
    // Only a plain rect casts a shadow: a glass quad keeps its rim light in the shadow lanes.
    var pad = select(1.5, sh.x * 2.4 + abs(sh.y) + 2.0, q.kind == 0u && sh.x > 0.01 && sh.w > 0.001);
    // An outer layer (kind 6) reaches three sigmas past its own box, which its dy moves.
    var down = 0.0;
    if (q.kind == 6u && sh.w < 0.5) {
        pad = max(sh.x * 1.5 + sh.z + 1.5, 0.0);
        down = sh.y;
    }
    let lo = q.rect.xy + vec2<f32>(0.0, down) - pad;
    let hi = q.rect.xy + q.rect.zw + vec2<f32>(0.0, down) + pad;
    var out: QuadVOut;
    out.pos = to_ndc(mix(lo, hi, unit_quad(vid)));
    out.iid = iid;
    return out;
}

// Whether `p` is well inside a box: at least a point and a half from every edge and from the curve of every corner.
fn well_inside(p: vec2<f32>, half_size: vec2<f32>, r: f32, margin: f32) -> bool {
    let q = half_size - abs(p);
    return min(q.x, q.y) > margin && max(q.x, q.y) > r + margin;
}

@fragment
fn quad_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let q = quads[in.iid];
    // A box a shader of the app draws (64 and its slot) is drawn by that shader, and by none it stays empty: its lanes are
    // the shader's values, which as a colour and a shadow are a black shape.
    if (q.kind > 64u) { discard; }
    let fill = f16x4(q.fill);
    let aa = 0.5 / max(u.scale, 1.0);
    let pt = frag_pt(in.pos);
    let clip_cov = inst_shows(q.flags, q.clip, pt, aa);
    if (clip_cov <= 0.0005) { discard; }
    let half_sz = q.rect.zw * 0.5;
    let p = pt - (q.rect.xy + half_sz);
    let r4 = f16x4(q.radii);
    let rad = quad_corner_radius(p, r4);
    let max_rad = max(max(r4.x, r4.y), max(r4.z, r4.w));
    let squircle = (q.flags & 1u) != 0u;
    // Most of a large box is far from its edges, where the sums below come to its fill, or for an outer shadow to nothing.
    // The Metal source leaves them out for neither: a graphics card has the time, software Vulkan pays for every pixel.
    if (q.kind == 6u && f16x4(q.shadow).w <= 0.5 && well_inside(p, half_sz, rad, 2.0)) { discard; }
    if (q.kind == 0u && clip_cov >= 1.0 && all(q.shadow == vec2<u32>(0u)) && well_inside(p, half_sz, rad, f16x4(q.border).x + 2.0)) {
        return to_target(fill);
    }
    let cover = quad_cover(q, r4, pt, aa);
    let fill_cov = cover.x;
    let d = cover.y;
    // A vibrancy hole (kind 1) is vibrancy_fs and vibrancy_alpha_fs. Drawn by this alone, only its tint shows.
    if (q.kind == 1u) {
        let vc = fill_cov * clip_cov;
        if (vc <= 0.0005) { discard; }
        return to_target(fill * vc);
    }
    // Radial Gaussian glow (kind 4): rect = center/half-extents, fill = peak premul linear sRGB, shadow.x = sigma.
    if (q.kind == 4u) {
        let ur = p / max(half_sz, vec2<f32>(1e-4));
        let d2 = dot(ur, ur);
        if (d2 >= 1.0) { discard; }
        let s0 = f16x4(q.shadow).x;
        let sigma = select(0.45, s0, s0 > 0.01);
        let k = 0.5 / (sigma * sigma);
        let edge = exp(-k);
        let fall = clamp((exp(-k * d2) - edge) / max(1.0 - edge, 1e-5), 0.0, 1.0) * (1.0 - d2);
        let out_col = fill * (fall * clip_cov);
        if (out_col.a <= 0.0005) { discard; }
        return to_target(vec4<f32>(ign_dither_srgb(in.pos.xy, out_col), out_col.a));
    }
    // Glass (kind 2 a surface, kind 3 a pill), lit as mac/shaders.metal.inc lights it. border: rim width,
    // glow spread, glow strength; shadow: rim sheen, corner catch-light, top-down wash.
    if (q.kind == 2u || q.kind == 3u) {
        if (fill_cov <= 0.0005) { discard; }
        let rim = f16x4(q.border);
        let lit = f16x4(q.shadow);
        let rim_ink = f16x4(q.second_ink);
        let pill = q.kind == 3u;
        // A C-infinity smooth two-sided outward normal inside the rounded rect (max_rad prevents midline steps on asymmetric radii).
        let k = min(vec2<f32>(max(max_rad * 1.25, 12.0)), max(half_sz * 0.85, vec2<f32>(2.0)));
        let d_pos = max(half_sz - p, vec2<f32>(0.0));
        let d_neg = max(half_sz + p, vec2<f32>(0.0));
        let raw_n = exp(-d_pos / k) - exp(-d_neg / k);
        let n = raw_n / sqrt(dot(raw_n, raw_n) + 0.015);
        let top_light = clamp(-n.y, 0.0, 1.0);
        let bot_bounce = clamp(n.y, 0.0, 1.0);
        let diag_tl = pow(clamp(dot(n, normalize(vec2<f32>(-0.65, -0.76))), 0.0, 1.0), 2.1);
        let diag_br = pow(clamp(dot(n, normalize(vec2<f32>(0.65, 0.76))), 0.0, 1.0), 2.4);
        // The highlight takes the rim's hue at full brightness: white when the rim is neutral.
        var hi = vec3<f32>(1.0);
        if (rim_ink.w > 0.0005) {
            let unpre = clamp(rim_ink.rgb / max(rim_ink.w, 0.0005), vec3<f32>(0.0), vec3<f32>(1.0));
            hi = unpre / max(max(unpre.r, unpre.g), max(unpre.b, 0.001));
        }
        var col = fill * fill_cov;
        if (lit.z > 0.0005) {
            let ny = clamp((pt.y - q.rect.y) / max(q.rect.w, 1.0), 0.0, 1.0);
            let sheen = exp(-ny * 5.2) * lit.z * fill_cov;
            col = vec4<f32>(col.rgb + hi * sheen, clamp(col.a + sheen * 0.4, 0.0, 1.0));
        }
        if (rim.z > 0.0005) {
            let fresnel = exp(-max(-d, 0.0) / (max(rim.y, 1.0) * 0.36)) * fill_cov;
            let dir_w = select(0.72 + 0.28 * top_light + 0.14 * bot_bounce + lit.y * (0.25 * diag_tl + 0.18 * diag_br), 0.45 + 0.65 * top_light, pill);
            let g = fresnel * rim.z * dir_w;
            let gc = vec4<f32>(hi * g, clamp(g * 0.82, 0.0, 0.88));
            col = gc + col * (1.0 - gc.a);
        }
        let ring = clamp(fill_cov - clamp(0.5 - (d + max(rim.x, 0.5)) / (2.0 * aa), 0.0, 1.0), 0.0, 1.0);
        if (ring > 0.0005 && rim_ink.w > 0.0005) {
            let rim_w = select(0.45 + 0.55 * top_light + 0.25 * bot_bounce + lit.x * (0.35 * diag_tl + 0.22 * diag_br), 0.30 + 0.85 * top_light, pill);
            var bc = rim_ink * (ring * rim_w);
            if ((q.flags & 16u) == 0u && rim.w > 0.0005) {
                let prism = rim.w * ring * (0.35 + 0.65 * (diag_tl + diag_br));
                let disp = vec3<f32>(clamp(-n.x, 0.0, 1.0), clamp(abs(n.y), 0.0, 1.0) * 0.5, clamp(n.x, 0.0, 1.0));
                bc = vec4<f32>(bc.rgb + disp * (prism * 0.35), bc.a);
            }
            col = bc + col * (1.0 - clamp(bc.a, 0.0, 1.0));
        }
        col = col * clip_cov;
        if (col.a <= 0.0005) { discard; }
        return to_target(vec4<f32>(ign_dither_srgb(in.pos.xy, col), col.a));
    }
    // Rounded 2-stop linear gradient (kind 5): fill -> second_ink, shadow.x > 0.5 vertical,
    // border.x + shadow.y optional inner rim.
    if (q.kind == 5u) {
        if (fill_cov <= 0.0005) { discard; }
        let gsh = f16x4(q.shadow);
        let gb = f16x4(q.border);
        let tx = clamp((pt.x - q.rect.x) / max(q.rect.z, 1.0), 0.0, 1.0);
        let ty = clamp((pt.y - q.rect.y) / max(q.rect.w, 1.0), 0.0, 1.0);
        var t = select(tx, ty, gsh.x > 0.5);
        // Stops of its own: shadow.z and shadow.w of the way.
        if (gsh.w > gsh.z) { t = clamp((t - gsh.z) / (gsh.w - gsh.z), 0.0, 1.0); }
        let grad = mix(fill, f16x4(q.second_ink), t);
        var ra = 0.0;
        if (gb.x > 0.01 && gsh.y > 0.001) {
            let ring = clamp(fill_cov - clamp(0.5 - (d + gb.x) / (2.0 * aa), 0.0, 1.0), 0.0, 1.0);
            ra = clamp(gsh.y * ring, 0.0, 1.0);
        }
        let gcol = (vec4<f32>(ra, ra, ra, ra) + grad * max(fill_cov - ra, 0.0)) * clip_cov;
        if (gcol.a <= 0.0005) { discard; }
        return to_target(vec4<f32>(ign_dither_srgb(in.pos.xy, gcol), gcol.a));
    }
    // One CSS box-shadow layer (kind 6): shadow = blur, dy, spread, inside. Under a solid box
    // (border.x) it runs a pixel in, so no light seam shows between their two soft edges.
    if (q.kind == 6u) {
        let layer = f16x4(q.shadow);
        let inset = layer.w > 0.5;
        var room = 1.0 - fill_cov;
        if (inset) {
            room = fill_cov;
        } else if (f16x4(q.border).x > 0.5) {
            room = clamp(1.5 + d / (2.0 * aa), 0.0, 1.0);
        }
        if (room * clip_cov <= 0.0005) { discard; }
        let grow = select(layer.z, -layer.z, inset);
        let cov = layer_coverage(p - vec2<f32>(0.0, layer.y), half_sz + grow, r4, grow, layer.x, 2.0 * aa, squircle);
        var lcol = fill * (select(cov, 1.0 - cov, inset) * room * clip_cov);
        if (lcol.a <= 0.0005) { discard; }
        if (layer.x > 0.01) { lcol = vec4<f32>(ign_dither_srgb(in.pos.xy, lcol), lcol.a); }
        return to_target(lcol);
    }
    // 1. Wallace analytical Gaussian box shadow (drawn outside and behind the box).
    var out_col = vec4<f32>(0.0);
    let shadow = f16x4(q.shadow);
    let has_shadow = shadow.x > 0.01 && shadow.w > 0.001;
    if (has_shadow) {
        let sp = p - vec2<f32>(0.0, shadow.y);
        out_col = vec4<f32>(0.0, 0.0, 0.0, shadow_rounded_box(sp, half_sz, shadow_corner_radius(sp, r4, shadow.x), shadow.x, max_rad <= 0.01) * shadow.w);
    }
    // 2. Partition the shared outer SDF coverage between inner border ring and interior fill
    //    so outer AA is never double-counted, then composite once over the shadow.
    //    border.y: the sides without a line (1 left, 2 top, 4 right, 8 bottom); border.z: over 0,
    //    the fill stays inside the line, but for the sides it names less 1. A frosted quad keeps its own numbers there and has neither.
    var bc = vec4<f32>(0.0);
    let border = f16x4(q.border);
    let bw = border.x;
    let ink = f16x4(q.second_ink);
    let frosted = (q.flags & 16u) != 0u;
    var body = fill_cov;
    if (bw > 0.01 && ink.w > 0.001) {
        let off = select(u32(border.y), 0u, frosted);
        var inner_d = d + bw;
        if (off != 0u) {
            let l = select(bw, -4.0, (off & 1u) != 0u);
            let t = select(bw, -4.0, (off & 2u) != 0u);
            let r = select(bw, -4.0, (off & 4u) != 0u);
            let b = select(bw, -4.0, (off & 8u) != 0u);
            inner_d = sdf_rrect(p - 0.5 * vec2<f32>(l - r, t - b), half_sz - 0.5 * vec2<f32>(l + r, t + b), max(rad - bw, 0.0), squircle);
        }
        let inner_cov = clamp(0.5 - inner_d / (2.0 * aa), 0.0, 1.0);
        bc = ink * clamp(fill_cov - inner_cov, 0.0, 1.0);
        if (!frosted && border.z > 0.5) {
            let reach = u32(border.z - 0.5);
            let l = select(bw, -4.0, (reach & 1u) != 0u);
            let t = select(bw, -4.0, (reach & 2u) != 0u);
            var in_d = inner_d;
            if (reach != 0u || off != 0u) {
                in_d = sdf_rrect(p - 0.5 * vec2<f32>(l - bw, t - bw), half_sz - 0.5 * vec2<f32>(l + bw, t + bw), max(rad - bw, 0.0), squircle);
            }
            body = min(fill_cov, clamp(0.5 - in_d / (2.0 * aa), 0.0, 1.0));
        } else if (ui_blend_srgb && !has_shadow) {
            // The line lies over the fill as CSS lays it: mixed as the target holds colors.
            let both = (to_target(bc) + to_target(fill * fill_cov) * (1.0 - bc.a)) * clip_cov;
            if (both.a <= 0.0005) { discard; }
            return both;
        }
    }
    let quad_col = bc + fill * max(body - select(bc.a, 0.0, body < fill_cov), 0.0);
    out_col = quad_col + out_col * (1.0 - clamp(quad_col.a, 0.0, 1.0));
    out_col = out_col * clip_cov;
    if (out_col.a <= 0.0005) { discard; }
    // A constant fill has no ramp to band; dither only where the shadow ramp is visible.
    if (has_shadow && quad_col.a < 1.0) {
        out_col = vec4<f32>(ign_dither_srgb(in.pos.xy, out_col), out_col.a);
    }
    return to_target(out_col);
}

// Vibrancy hole (kind 1): clears what is under it, colour and alpha, by its coverage, and lays its translucent tint
// there, so whatever lies behind the surface shows through. Two draws; the blends are at the top of this file.
fn vibrancy_cover(in: QuadVOut) -> f32 {
    let q = quads[in.iid];
    let aa = 0.5 / max(u.scale, 1.0);
    let pt = frag_pt(in.pos);
    return quad_cover(q, f16x4(q.radii), pt, aa).x * inst_shows(q.flags, q.clip, pt, aa);
}

@fragment
fn vibrancy_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let vc = vibrancy_cover(in);
    if (vc <= 0.0005) { discard; }
    return vec4<f32>(to_target(f16x4(quads[in.iid].fill) * vc).rgb, vc);
}

@fragment
fn vibrancy_alpha_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let vc = vibrancy_cover(in);
    if (vc <= 0.0005) { discard; }
    return vec4<f32>(0.0, 0.0, 0.0, f16x4(quads[in.iid].fill).a * vc);
}

struct GlyphVOut {
    @builtin(position) pos: vec4<f32>,
    @location(0) uv: vec2<f32>,
    @location(1) @interpolate(flat) color: vec4<f32>,
    @location(2) @interpolate(flat) clip_ix: u32,
    // The pixel's place in the glyph's bitmap, in texels from its top left.
    @location(3) cell: vec2<f32>,
    // How far right of and below the pixel grid the glyph sits, 0..1 pixels: zero for text at rest, and -1 for a bent one.
    @location(4) @interpolate(flat) frac: vec2<f32>,
    @location(5) @interpolate(flat) size: vec2<f32>,
}

@vertex
fn glyph_vs(@builtin(vertex_index) vid: u32, @builtin(instance_index) iid: u32) -> GlyphVOut {
    let g = glyphs[iid];
    let o = unit_quad(vid);
    // Text at rest sits on whole pixels, where px0 is g.pos and frac and grow are zero. A run in
    // motion (TextRun.shift) sits between pixels: its quad stays on the grid, a pixel wider and
    // taller, and glyph_fs moves the coverage by frac inside it.
    let px0 = floor(g.pos);
    let frac = g.pos - px0;
    let grow = ceil(frac);
    let sz = unpack2x16float(g.size);
    let uvs = unpack2x16float(g.uv_size);
    let uv0 = unpack2x16float(g.uv_pos);
    let per_texel = uvs / max(sz, vec2<f32>(1.0));
    let bend = f16x4(g.bend);
    var out: GlyphVOut;
    out.color = f16x4(g.color);
    out.clip_ix = g.clip_ix;
    out.size = sz;
    if (any(bend != vec4<f32>(0.0))) {
        // A turned or scaled glyph: its bitmap and a texel round it, carried corner by corner.
        let cell = mix(vec2<f32>(-1.0), sz + 1.0, o);
        let at = g.pos + cell + vec2<f32>(dot(bend.xy, cell), dot(bend.zw, cell));
        out.pos = to_ndc(at / max(u.scale, 1e-4));
        out.uv = uv0 + cell * per_texel;
        out.cell = cell;
        out.frac = vec2<f32>(-1.0);
        return out;
    }
    out.cell = o * sz + o * grow;
    out.pos = to_ndc((px0 + out.cell) / max(u.scale, 1e-4));
    out.uv = uv0 + o * uvs + o * grow * per_texel;
    out.frac = frac;
    return out;
}

fn txb_srgb_cov(a: f32, ink_lin: f32, ink_srgb: f32, bg_srgb: f32) -> f32 {
    let bg_lin = txb_srgb_decode(bg_srgb);
    let denom = ink_lin - bg_lin;
    if (abs(denom) < 0.02) { return a; }
    let target_lin = txb_srgb_decode(mix(bg_srgb, ink_srgb, a));
    return clamp((target_lin - bg_lin) / denom, 0.0, 1.0);
}

// Linear-light *_sRGB coverage transfer (matches mac/shaders.metal.inc): analytical IEC 61966-2-1
// sRGB-blend inverse across light backdrops (pol == 1) and dark backdrops (pol == 2).
fn txb_text_coverage(cov: f32, luminance: f32, pol: u32) -> f32 {
    let a = clamp(cov, 0.0, 1.0);
    let ink_lin = clamp(luminance, 0.0, 1.0);
    let ink_srgb = txb_srgb_encode(ink_lin);
    if (pol == 1u) { return txb_srgb_cov(a, ink_lin, ink_srgb, 0.94); }
    if (pol == 2u) { return txb_srgb_cov(a, ink_lin, ink_srgb, 0.06); }
    let t = smoothstep(0.35, 0.65, ink_srgb);
    return mix(txb_srgb_cov(a, ink_lin, ink_srgb, 0.94), txb_srgb_cov(a, ink_lin, ink_srgb, 0.06), t);
}

// How much of a glyph or an emoji its clip leaves. Bits 0..15 of clip_ix select one of the clips (0xFFFF = none); bits
// 30..31 are a glyph's backdrop polarity (0/3 auto, 1 light, 2 dark).
fn word_clip(in: GlyphVOut) -> f32 {
    let slot = in.clip_ix & 0xFFFFu;
    if (slot == 0xFFFFu || slot >= arrayLength(&clips)) { return 1.0; }
    return clip_shows(slot, frag_pt(in.pos), 0.5 / max(u.scale, 1.0));
}

@fragment
fn glyph_fs(in: GlyphVOut) -> @location(0) vec4<f32> {
    let coverage_scale = word_clip(in);
    if (coverage_scale <= 0.0) { discard; }
    let pol = in.clip_ix >> 30u;
    var cov = textureSampleLevel(atlas, atlas_samp, in.uv, 0.0).r;
    if (in.frac.x < 0.0) {
        // Between the four texels round the pixel's place in the bitmap; outside it there is nothing, whatever the
        // atlas holds there.
        let texel = 1.0 / vec2<f32>(textureDimensions(atlas));
        let first = floor(in.cell - 0.5);
        let part = in.cell - 0.5 - first;
        let origin = in.uv - in.cell * texel;
        var c = vec4<f32>(0.0);
        for (var k = 0u; k < 4u; k = k + 1u) {
            let cell = first + vec2<f32>(f32(k & 1u), f32(k >> 1u));
            if (all(cell >= vec2<f32>(0.0)) && all(cell < in.size)) {
                c[k] = textureSampleLevel(atlas, atlas_samp, origin + (cell + 0.5) * texel, 0.0).r;
            }
        }
        cov = mix(mix(c.x, c.y, part.x), mix(c.z, c.w, part.x), part.y);
    } else if (in.frac.x > 0.0 || in.frac.y > 0.0) {
        // The glyph is frac of a pixel right of and below this pixel grid, so each pixel takes its
        // own texel and the ones to the left and above, weighted by frac: the bitmap moved by a
        // fraction of a pixel. A texel outside the glyph's own bitmap counts as empty, whatever
        // the atlas holds there.
        let texel = 1.0 / vec2<f32>(textureDimensions(atlas));
        let here = step(in.cell, in.size);
        let back = step(vec2<f32>(1.0), in.cell);
        let c00 = cov * here.x * here.y;
        let c10 = textureSampleLevel(atlas, atlas_samp, in.uv - vec2<f32>(texel.x, 0.0), 0.0).r * back.x * here.y;
        let c01 = textureSampleLevel(atlas, atlas_samp, in.uv - vec2<f32>(0.0, texel.y), 0.0).r * here.x * back.y;
        let c11 = textureSampleLevel(atlas, atlas_samp, in.uv - texel, 0.0).r * back.x * back.y;
        cov = mix(mix(c00, c10, in.frac.x), mix(c01, c11, in.frac.x), in.frac.y);
    }
    if (cov <= 0.002) { discard; }
    // Unpremultiply the linear run colour to judge polarity, then apply polarity-aware coverage.
    let lin = in.color;
    let alpha = max(lin.a, 1e-6);
    let luminance = clamp(dot(lin.rgb / alpha, vec3<f32>(0.2126, 0.7152, 0.0722)), 0.0, 1.0);
    // Blending encoded values gives the stem weight of CoreGraphics by itself.
    var boosted = cov;
    if (!ui_blend_srgb) { boosted = txb_text_coverage(cov, luminance, pol); }
    boosted = boosted * coverage_scale;
    if (boosted <= 0.002) { discard; }
    return to_target(lin * boosted);
}

// An emoji of a text, from a BGRA8 atlas of encoded, premultiplied texels in image_tex (a plain unorm format: a filter
// never decodes them), placed by glyph_vs. A positive color.a tints an alpha mask; a negative one draws the texel's
// own colour, -color.a of it.
@fragment
fn icon_fs(in: GlyphVOut) -> @location(0) vec4<f32> {
    // An emoji of a text in motion stands between pixels: its bitmap moves by that much under this grid.
    let step_uv = vec2<f32>(dpdx(in.uv.x), dpdy(in.uv.y));
    let clip_cov = word_clip(in);
    if (clip_cov <= 0.0) { discard; }
    let tex = textureSampleLevel(image_tex, image_samp, in.uv - max(in.frac, vec2<f32>(0.0)) * step_uv, 0.0);
    if (tex.a <= 0.002) { discard; }
    if (in.color.a > 0.001) { return to_target(in.color * (tex.a * clip_cov)); }
    let sr = clamp(tex.rgb / tex.a, vec3<f32>(0.0), vec3<f32>(1.0));
    let lin = vec3<f32>(txb_srgb_decode(sr.r), txb_srgb_decode(sr.g), txb_srgb_decode(sr.b)) * tex.a;
    return to_target(vec4<f32>(lin, tex.a) * (-in.color.a * clip_cov));
}

struct StrokeVOut {
    @builtin(position) pos: vec4<f32>,
    @location(0) @interpolate(flat) iid: u32,
}

// One stroke instance covers its curve's bounding box plus a point of feather; the fragment shader
// keeps only what lies within half_width of the centre line and inside the arc window.
@vertex
fn stroke_vs(@builtin(vertex_index) vid: u32, @builtin(instance_index) iid: u32) -> StrokeVOut {
    let s = strokes[iid];
    let pad = s.end_w.z + 2.0;
    var lo: vec2<f32>;
    var hi: vec2<f32>;
    if (s.info.w == 2u) {
        let r = s.end_w.x + pad;
        lo = s.ctrl.xy - vec2<f32>(r);
        hi = s.ctrl.xy + vec2<f32>(r);
    } else {
        lo = min(s.ctrl.xy, min(s.ctrl.zw, s.end_w.xy)) - vec2<f32>(pad);
        hi = max(s.ctrl.xy, max(s.ctrl.zw, s.end_w.xy)) + vec2<f32>(pad);
    }
    var out: StrokeVOut;
    out.pos = to_ndc(mix(lo, hi, unit_quad(vid)));
    out.iid = iid;
    return out;
}

fn bezier_at(p0: vec2<f32>, p1: vec2<f32>, p2: vec2<f32>, t: f32) -> vec2<f32> {
    let m = 1.0 - t;
    return m * m * p0 + 2.0 * m * t * p1 + t * t * p2;
}

// The t on a quadratic Bezier nearest p, by five Newton steps from the midpoint.
fn bezier_t(p: vec2<f32>, p0: vec2<f32>, p1: vec2<f32>, p2: vec2<f32>) -> f32 {
    var t = 0.5;
    for (var i = 0; i < 5; i = i + 1) {
        let m = 1.0 - t;
        let db = 2.0 * m * (p1 - p0) + 2.0 * t * (p2 - p1);
        t = clamp(t - dot(bezier_at(p0, p1, p2, t) - p, db) / (dot(db, db) + 1e-5), 0.0, 1.0);
    }
    return t;
}

// Antiderivative of sqrt(u^2 + d2) for exact quadratic Bezier arc length (factor of 2 cancels).
fn bezier_speed_int(x: f32, d2: f32, eps: f32) -> f32 {
    let r = sqrt(x * x + d2);
    var lt = 0.0;
    if (d2 > eps) {
        lt = d2 * sign(x) * log(max((abs(x) + r) / sqrt(d2), 1.0));
    }
    return 0.5 * (x * r + lt);
}

// Half-arc-length integral int_0^t |a + x*b| dx where a = p1 - p0, b = p0 - 2*p1 + p2.
fn bezier_arc_len(a: vec2<f32>, b: vec2<f32>, t: f32) -> f32 {
    let c2 = dot(a, a);
    let a2 = dot(b, b);
    if (a2 <= 1e-4 * c2) { return t * length(a + (0.5 * t) * b); }
    let sa = sqrt(a2);
    let u0 = dot(a, b) / sa;
    let u1 = u0 + sa * t;
    let d2 = max(c2 - u0 * u0, 0.0);
    let eps = 1e-10 * max(c2, a2);
    return max((bezier_speed_int(u1, d2, eps) - bezier_speed_int(u0, d2, eps)) / sa, 0.0);
}

// Safeguarded Newton inversion of normalized arc length s_norm in (0, 1) to parameter t.
fn bezier_t_for_s(a: vec2<f32>, b: vec2<f32>, total: f32, s_norm: f32) -> f32 {
    if (s_norm <= 0.0 || s_norm >= 1.0 || total <= 1e-6) { return s_norm; }
    let goal = s_norm * total;
    var lo = 0.0;
    var hi = 1.0;
    var t = s_norm;
    for (var i = 0; i < 6; i = i + 1) {
        let err = bezier_arc_len(a, b, t) - goal;
        if (abs(err) <= 1e-5 * total) { return t; }
        if (err < 0.0) { lo = t; } else { hi = t; }
        let spd = length(a + t * b);
        let mid = 0.5 * (lo + hi);
        let cand = select(mid, t - err / spd, spd > 1e-5);
        t = select(mid, cand, cand > lo && cand < hi);
    }
    return t;
}

@fragment
fn stroke_fs(in: StrokeVOut) -> @location(0) vec4<f32> {
    let s = strokes[in.iid];
    let hw = s.end_w.z;
    let len = s.end_w.w;
    let aa = 0.75 / max(u.scale, 1.0);
    let p = frag_pt(in.pos);
    var clip_cov = 1.0;
    let cix = s.info.x;
    if (cix != 0xFFFFFFFFu && cix < arrayLength(&clips)) {
        clip_cov = clip_shows(cix, p, 0.5 / max(u.scale, 1.0));
        if (clip_cov <= 0.0005) { discard; }
    }
    let arc = f16x4(s.arc);
    let s0 = arc.x;
    let s1 = arc.y;
    let feather = arc.z;
    let period = arc.w;
    let dashed = (s.info.z & 16u) != 0u && period > 0.01;
    let is_arc = s.info.w == 2u;
    let a0 = s.ctrl.z;
    let sweep = s.ctrl.w - a0;
    var d: f32;
    var t: f32;
    if (is_arc) {
        // Where p falls along the swept angle, as a fraction of the sweep. Wrapping forward into
        // [0, 2*pi), or back into (-2*pi, 0] when the sweep runs the other way, keeps a sweep past
        // 180 degrees whole. WGSL's float % truncates like C's fmod.
        let v = p - s.ctrl.xy;
        d = abs(length(v) - s.end_w.x);
        var ang = a0;
        if (dot(v, v) >= 1e-12) { ang = atan2(v.y, v.x); }
        var rel = (ang - a0) % 6.2831853;
        if (sweep >= 0.0) {
            if (rel < 0.0) { rel = rel + 6.2831853; }
        } else if (rel > 0.0) {
            rel = rel - 6.2831853;
        }
        t = select(rel / sweep, 0.0, sweep == 0.0);
    } else {
        t = bezier_t(p, s.ctrl.xy, s.ctrl.zw, s.end_w.xy);
        d = length(p - bezier_at(s.ctrl.xy, s.ctrl.zw, s.end_w.xy, t));
    }
    var use_arc_len = false;
    var ba = vec2<f32>(0.0);
    var bb = vec2<f32>(0.0);
    var bez_total = 0.0;
    let t_raw = t;
    if (!is_arc && (s0 > 0.0 || s1 < 1.0 || feather > 0.01 || dashed)) {
        let p0 = s.ctrl.xy;
        let p1 = s.ctrl.zw;
        let p2 = s.end_w.xy;
        ba = p1 - p0;
        bb = p0 - 2.0 * p1 + p2;
        if (dot(bb, bb) > 1e-4 * dot(ba, ba)) {
            bez_total = bezier_arc_len(ba, bb, 1.0);
            if (bez_total > 1e-6) {
                use_arc_len = true;
                if (t_raw <= 0.0) {
                    t = 0.0;
                } else if (t_raw >= 1.0) {
                    t = 1.0;
                } else {
                    t = clamp(bezier_arc_len(ba, bb, t_raw) / bez_total, 0.0, 1.0);
                }
            }
        }
    }
    // A round cap is a disc of the half width at each end of the visible window, so its distance
    // folds in before the window discards anything, and only the ends the window shows get a cap.
    if ((s.info.z & 1u) != 0u) {
        var e0: vec2<f32>;
        var e1: vec2<f32>;
        if (is_arc) {
            let r = s.end_w.x;
            e0 = s.ctrl.xy + r * vec2<f32>(cos(a0 + sweep * s0), sin(a0 + sweep * s0));
            e1 = s.ctrl.xy + r * vec2<f32>(cos(a0 + sweep * s1), sin(a0 + sweep * s1));
        } else {
            let t0 = select(s0, bezier_t_for_s(ba, bb, bez_total, s0), use_arc_len);
            let t1 = select(s1, bezier_t_for_s(ba, bb, bez_total, s1), use_arc_len);
            e0 = bezier_at(s.ctrl.xy, s.ctrl.zw, s.end_w.xy, t0);
            e1 = bezier_at(s.ctrl.xy, s.ctrl.zw, s.end_w.xy, t1);
        }
        let d0 = length(p - e0);
        let d1 = length(p - e1);
        let cap_d = min(d0, d1);
        if (t < s0 || t > s1) {
            if (cap_d > hw + aa) { discard; }
            d = cap_d;
            t = select(s1, s0, d0 <= d1);
        } else {
            d = min(d, cap_d);
        }
    } else {
        if (t < s0 || t > s1) { discard; }
        if (!is_arc) {
            let p0 = s.ctrl.xy;
            let p1 = s.ctrl.zw;
            let p2 = s.end_w.xy;
            if (s0 <= 0.0 && t_raw <= 0.0) {
                var tg0 = p1 - p0;
                if (dot(tg0, tg0) < 1e-8) { tg0 = p2 - p0; }
                if (dot(p - p0, tg0) < 0.0) { discard; }
            }
            if (s1 >= 1.0 && t_raw >= 1.0) {
                var tg1 = p2 - p1;
                if (dot(tg1, tg1) < 1e-8) { tg1 = p2 - p0; }
                if (dot(p - p2, tg1) > 0.0) { discard; }
            }
        }
    }
    let cov = clamp((hw + 0.5 * aa - d) / max(aa, 1e-4), 0.0, 1.0) * clip_cov;
    if (cov <= 0.002) { discard; }
    var fade = 1.0;
    if (feather > 0.01) {
        let span = max(len * u.scale, 1e-3);
        fade = clamp((t - s0) * span / feather, 0.0, 1.0);
        fade = fade * fade;
    }
    if (dashed) {
        let duty = f32(s.info.y) / 255.0;
        if (fract(t * len / period) > duty) { discard; }
    }
    let ink = f16x4(s.ink);
    let a = ink.a * cov * fade;
    if (a <= 0.0005) { discard; }
    var out_col = vec4<f32>(ink.rgb * cov * fade, a);
    if (feather > 0.01) {
        out_col = vec4<f32>(ign_dither_srgb(in.pos.xy, out_col), a);
    }
    return to_target(out_col);
}

struct ImageVOut {
    @builtin(position) pos: vec4<f32>,
    @location(0) uv: vec2<f32>,
    @location(1) @interpolate(flat) iid: u32,
}

// One image instance is its rect as two triangles, its texture coordinates spread across it.
@vertex
fn image_vs(@builtin(vertex_index) vid: u32, @builtin(instance_index) iid: u32) -> ImageVOut {
    let m = images[iid];
    let o = unit_quad(vid);
    var out: ImageVOut;
    out.pos = to_ndc(m.rect.xy + o * m.rect.zw);
    out.uv = mix(m.uv.xy, m.uv.zw, o);
    out.iid = iid;
    return out;
}

// The texture holds straight-alpha sRGB texels the sampler reads back linear: premultiply, then tint.
@fragment
fn image_fs(in: ImageVOut) -> @location(0) vec4<f32> {
    let m = images[in.iid];
    let clip_cov = inst_shows(m.flags, m.clip, frag_pt(in.pos), 0.5 / max(u.scale, 1.0));
    if (clip_cov <= 0.0005) { discard; }
    let c = textureSampleLevel(image_tex, image_samp, in.uv, 0.0);
    let out_col = vec4<f32>(c.rgb * c.a, c.a) * f16x4(m.tint) * clip_cov;
    if (out_col.a <= 0.0005) { discard; }
    return to_target(out_col);
}

fn cross2(a: vec2<f32>, b: vec2<f32>) -> f32 { return a.x * b.y - a.y * b.x; }

// How much of a pixel lies inside the edge `e`, `d` points from it: all or nothing on one two triangles share.
fn tri_edge_cov(d: f32, e: vec2<f32>, sgn: f32, aa: f32, sharp: bool) -> f32 {
    if (!sharp) { return clamp(0.5 + d / (2.0 * aa), 0.0, 1.0); }
    let dir = e * sgn;
    let tl = dir.y < 0.0 || (dir.y == 0.0 && dir.x > 0.0);
    return select(0.0, 1.0, d > 0.0 || (d == 0.0 && tl));
}

// One 64-byte Gouraud-shaded triangle over its padded bounding quad for analytical edge AA: six corners, as every other.
@vertex
fn tri_vs(@builtin(vertex_index) vid: u32, @builtin(instance_index) iid: u32) -> QuadVOut {
    let t = triangles[iid];
    let lo = min(t.a, min(t.b, t.c)) - 1.5;
    let hi = max(t.a, max(t.b, t.c)) + 1.5;
    var out: QuadVOut;
    out.pos = to_ndc(mix(lo, hi, unit_quad(vid)));
    out.iid = iid;
    return out;
}

@fragment
fn tri_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let t = triangles[in.iid];
    let pt = frag_pt(in.pos);
    let aa = 0.5 / max(u.scale, 1.0);
    var clip_cov = 1.0;
    let cix = t.info.x;
    if (cix != 0xFFFFFFFFu && cix < arrayLength(&clips)) {
        clip_cov = clip_shows(cix, pt, aa);
        if (clip_cov <= 0.0005) { discard; }
    }
    let e0 = t.b - t.a;
    let e1 = t.c - t.b;
    let e2 = t.a - t.c;
    let area2 = cross2(e0, t.c - t.a);
    if (abs(area2) < 1e-5) { discard; }
    let sgn = select(-1.0, 1.0, area2 >= 0.0);
    let fl = t.info.y;
    let c0 = tri_edge_cov(sgn * cross2(e0, pt - t.a) / max(length(e0), 1e-5), e0, sgn, aa, (fl & 8u) != 0u);
    let c1 = tri_edge_cov(sgn * cross2(e1, pt - t.b) / max(length(e1), 1e-5), e1, sgn, aa, (fl & 16u) != 0u);
    let c2 = tri_edge_cov(sgn * cross2(e2, pt - t.c) / max(length(e2), 1e-5), e2, sgn, aa, (fl & 32u) != 0u);
    let cov = min(c0, min(c1, c2)) * clip_cov;
    if (cov <= 0.0005) { discard; }
    let wa = cross2(e1, pt - t.b) / area2;
    let wc = cross2(e0, pt - t.a) / area2;
    var w = max(vec3<f32>(wa, 1.0 - wa - wc, wc), vec3<f32>(0.0));
    w = w / max(w.x + w.y + w.z, 1e-6);
    var col = (f16x4(t.ink_a) * w.x + f16x4(t.ink_b) * w.y + f16x4(t.ink_c) * w.z) * cov;
    if (col.a <= 0.0005) { discard; }
    if (!(all(t.ink_a == t.ink_b) && all(t.ink_a == t.ink_c))) {
        col = vec4<f32>(ign_dither_srgb(in.pos.xy, col), col.a);
    }
    return to_target(col);
}

// Frosted backdrop. Before the overlay draws, what is painted is blurred into two smaller targets in turn, one direction
// a pass, and laid inside each overlay quad that frosts. All a pass needs is in the frame's own buffers: a blur is
// draw(3, 1, 3 * pass, first), where `first` is the first quad that frosts, which says for all of them how they blur, and
// a frost is draw(6, 1, 0, quad). A plain blur (Style.blur, border.y of a rect) is passes 0 and 1 at a texel a point;
// a frost is passes 2 to 7 at half that. image_tex is what a pass reads: the target first, then the pass before.
struct BlurVOut {
    @builtin(position) pos: vec4<f32>,
    @location(0) uv: vec2<f32>,
    @location(1) @interpolate(flat) texel_step: vec2<f32>,
}

// The points a rect's plain blur spreads (its sigma), or 0 for a frost.
fn plain_blur(q: QuadInst) -> f32 {
    return select(0.0, f16x4(q.border).y, q.kind == 0u);
}

@vertex
fn blur_vs(@builtin(vertex_index) vid: u32, @builtin(instance_index) iid: u32) -> BlurVOut {
    let pass_ix = vid / 3u;
    let v = vid % 3u;
    let p = vec2<f32>(f32((v << 1u) & 2u), f32(v & 2u));
    // The nine taps, one texel apart, have a standard deviation of 1.69 texels.
    var spacing = plain_blur(quads[iid]) / 1.6893;
    var part = 1.0;
    if (pass_ix >= 2u) {
        part = 2.0;
        spacing = 1.5;
        if (pass_ix >= 4u) { spacing = 3.2; }
        if (pass_ix >= 6u) { spacing = 6.0; }
    }
    let texel = 1.0 / max(floor(u.viewport_pt / part), vec2<f32>(1.0));
    var out: BlurVOut;
    out.pos = vec4<f32>(p * 2.0 - 1.0, 0.0, 1.0);
    out.uv = vec2<f32>(p.x, 1.0 - p.y);
    out.texel_step = select(vec2<f32>(spacing * texel.x, 0.0), vec2<f32>(0.0, spacing * texel.y), (pass_ix & 1u) != 0u);
    return out;
}

@fragment
fn blur_fs(in: BlurVOut) -> @location(0) vec4<f32> {
    var weights = array<f32, 5>(0.2270270270, 0.1945945946, 0.1216216216, 0.0540540541, 0.0162162162);
    var acc = textureSampleLevel(image_tex, image_samp, in.uv, 0.0) * weights[0];
    for (var i = 1u; i < 5u; i = i + 1u) {
        let o = in.texel_step * f32(i);
        acc = acc + (textureSampleLevel(image_tex, image_samp, in.uv + o, 0.0) + textureSampleLevel(image_tex, image_samp, in.uv - o, 0.0)) * weights[i];
    }
    return acc;
}

@vertex
fn frost_vs(@builtin(vertex_index) vid: u32, @builtin(instance_index) iid: u32) -> QuadVOut {
    let r = quads[iid].rect;
    var out: QuadVOut;
    out.pos = to_ndc(mix(r.xy - 1.0, r.xy + r.zw + 1.0, unit_quad(vid)));
    out.iid = iid;
    return out;
}

fn frost_cover(q: QuadInst, pt: vec2<f32>) -> vec2<f32> {
    let aa = 0.5 / max(u.scale, 1.0);
    let cover = quad_cover(q, f16x4(q.radii), pt, aa);
    return vec2<f32>(cover.x * inst_shows(q.flags, q.clip, pt, aa) * clamp(f16x4(q.border).w, 0.0, 1.0), cover.y);
}

// Where the blur is read for `pt`: under a frost bent toward its centre within a few points of the rim, the way a thick
// pane refracts.
fn frost_under(q: QuadInst, pt: vec2<f32>, d: f32) -> vec4<f32> {
    var at = pt;
    if (plain_blur(q) <= 0.0) {
        let half_sz = q.rect.zw * 0.5;
        at = pt - (pt - (q.rect.xy + half_sz)) / max(half_sz, vec2<f32>(1.0)) * (exp(-max(-d, 0.0) / 5.0) * 3.0);
    }
    return textureSampleLevel(image_tex, image_samp, at / max(u.viewport_pt, vec2<f32>(1.0)), 0.0);
}

// A plain blur is what is under the box and nothing more. A frost has its chroma scattered a little, a soft lift toward
// the top and a thin specular rim lit from above. Two draws; the blends are at the top of this file.
@fragment
fn frost_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let q = quads[in.iid];
    let pt = frag_pt(in.pos);
    let cover = frost_cover(q, pt);
    let k = cover.x;
    if (k <= 0.0005) { discard; }
    var b = frost_under(q, pt, cover.y);
    if (plain_blur(q) > 0.0) { return vec4<f32>(b.rgb * k, k); }
    if (ui_blend_srgb && b.a > 0.0) {
        let e = b.rgb / b.a;
        b = vec4<f32>(vec3<f32>(txb_srgb_decode(e.r), txb_srgb_decode(e.g), txb_srgb_decode(e.b)) * b.a, b.a);
    }
    let half_sz = q.rect.zw * 0.5;
    let across = (pt - (q.rect.xy + half_sz)) / max(half_sz, vec2<f32>(1.0));
    let edge = exp(-max(-cover.y, 0.0) / 5.0);
    // Linear sRGB / ITU-R BT.709 luminance weights.
    let lum = dot(b.rgb, vec3<f32>(0.2126390, 0.7151687, 0.0721923));
    let scattered = mix(b.rgb, vec3<f32>(lum), 0.28);
    let top_t = clamp(1.0 - (pt.y - q.rect.y) / max(q.rect.w, 1.0), 0.0, 1.0);
    let frost_lift = (0.008 + 0.012 * top_t * top_t) * b.a;
    let spec = edge * edge * (0.25 + 0.75 * clamp(-across.y, 0.0, 1.0)) * 0.06;
    return vec4<f32>(to_target(vec4<f32>(scattered + frost_lift + spec, b.a)).rgb * k, k);
}

@fragment
fn frost_alpha_fs(in: QuadVOut) -> @location(0) vec4<f32> {
    let q = quads[in.iid];
    let pt = frag_pt(in.pos);
    let cover = frost_cover(q, pt);
    if (cover.x <= 0.0005) { discard; }
    return vec4<f32>(0.0, 0.0, 0.0, frost_under(q, pt, cover.y).a * cover.x);
}

// Owned HLSL shaders for ui on Windows (pkg/ui/win/shaders.hlsl), the D3D12 port of
// pkg/ui/linux/shaders.wgsl.inc and pkg/ui/mac/shaders.metal.inc:
// - Instanced 80-byte QuadInst: continuous squircle corners, crisp 1px borders,
//   Wallace analytical Gaussian box shadows (polynomial erf), glass, radial glow,
//   2-stop linear gradient, vibrancy hole-punch, Jimenez dither.
// - Instanced 64-byte TriInst: analytical edge-AA Gouraud-shaded triangles with
//   optional sharp shared edges and per-instance clip rects.
// - Instanced 40-byte GlyphInst: DirectWrite grayscale R8 4-subpixel-bin atlas with
//   fractional TextRun.shift coverage interpolation and linear-premultiplied blend.
// - Instanced 64-byte StrokeInst: quadratic Bezier and circle-arc distance fields,
//   arc-length window with feathered tail, dashes, and round caps.
// - Instanced 64-byte ImageInst: uploaded RGBA8 sRGB or external texture stretched
//   over a rect, clipped and tinted.
// The maths is that of ../mac/shaders.metal.inc: change one and change the other.
// Struct layouts match pkg/ui/mac/ui_types.h byte-for-byte; f16x4 is packed as uint2
// and f16x2 as uint, unpacked via f16tof32() for 100% Feature Level 11_0+ and WARP support.

struct QuadInst {
    float4 rect;
    float4 clip;
    uint   kind;
    uint   flags;
    uint2  radii;
    uint2  border;
    uint2  fill;
    uint2  second_ink;
    uint2  shadow;
};

struct TriInst {
    float2 a;
    float2 b;
    float2 c;
    uint2  ink_a;
    uint2  ink_b;
    uint2  ink_c;
    uint4  meta;
};

struct GlyphInst {
    float2 pos;
    uint2  color;
    uint   size;
    uint   uv_pos;
    uint   uv_size;
    uint   clip_ix;
    uint2  bend;
};

struct StrokeInst {
    float4 ctrl;
    float4 end_w;
    uint2  arc;
    uint2  ink;
    uint4  meta;
};

struct ImageInst {
    float4 rect;
    float4 clip;
    float4 uv;
    uint2  tint;
    uint   image;
    uint   flags;
};

struct ClipRect {
    float4 rect;
    float4 radii;
    uint4  softs;
};

cbuffer FrameCB : register(b0) {
    float2 viewport_pt;
    float  scale;
    uint   frame_ix;
};

cbuffer DrawCB : register(b1) {
    uint   base_instance;
    uint   clip_count;
    uint   image_flags;
    // UI_BLEND_SRGB of the host: the target holds encoded sRGB, so blending works on encoded values as CSS does.
    // Off, the target is an _SRGB format and the hardware blends linear light.
    uint   ui_blend_srgb;
    float2 target_px;
};

StructuredBuffer<QuadInst>   quads   : register(t0);
StructuredBuffer<TriInst>    tris    : register(t1);
StructuredBuffer<GlyphInst>  glyphs  : register(t2);
StructuredBuffer<ClipRect>   clips   : register(t3);
StructuredBuffer<StrokeInst> strokes : register(t4);
StructuredBuffer<ImageInst>  images  : register(t5);
Texture2D<float>             atlas     : register(t6);
Texture2D<float4>            image_tex : register(t7);

SamplerState atlas_samp : register(s0);
SamplerState image_samp : register(s1);

float2 unpack_f16x2(uint v) {
    return float2(f16tof32(v & 0xFFFFu), f16tof32(v >> 16));
}

float4 unpack_f16x4(uint2 v) {
    return float4(
        f16tof32(v.x & 0xFFFFu), f16tof32(v.x >> 16),
        f16tof32(v.y & 0xFFFFu), f16tof32(v.y >> 16)
    );
}

float4 to_ndc(float2 pt) {
    float2 vp = max(viewport_pt, float2(1.0, 1.0));
    return float4((pt.x / vp.x) * 2.0 - 1.0, 1.0 - (pt.y / vp.y) * 2.0, 0.0, 1.0);
}

float txb_srgb_encode(float l) {
    return (l <= 0.0031308) ? (l * 12.92) : (1.055 * pow(max(l, 0.0031308), 1.0 / 2.4) - 0.055);
}

float txb_srgb_decode(float c) {
    return (c <= 0.04045) ? (c / 12.92) : pow(max(c + 0.055, 0.09545) / 1.055, 2.4);
}

// A linear-premultiplied color as the target blends it.
float4 to_target(float4 c) {
    if (ui_blend_srgb == 0u || c.a <= 0.0) { return c; }
    float3 l = c.rgb / c.a;
    return float4(float3(txb_srgb_encode(l.r), txb_srgb_encode(l.g), txb_srgb_encode(l.b)) * c.a, c.a);
}

// Logical points from the rasterized fragment position, so every primitive sharing a pixel center
// computes the exact same bit-for-bit `pt` for clipping and sharp rectangle coverage.
float2 frag_pt(float4 pos) {
    float s = max(scale, 1e-4);
    float2 vp = max(viewport_pt, float2(1.0, 1.0));
    float2 px = max(target_px, float2(1.0, 1.0));
    return select(px == vp * s, pos.xy / s, (pos.xy * vp) / px);
}

// Per-instance clip in points: all-zero is none, and one with no area hides the instance.
// Half-open [x0, x1) x [y0, y1) prevents double-blending or 1px gaps at fractional-scale edges.
bool clip_reject(float4 c, float2 pt) {
    if (!any(c != 0.0)) { return false; }
    return !(c.z > 0.0) || !(c.w > 0.0) ||
           pt.x < c.x || pt.x >= c.x + c.z ||
           pt.y < c.y || pt.y >= c.y + c.w;
}

// Exact 4-corner CSG intersection clip coverage in [0, 1].
// All-zero rect is unclipped (1.0); max(radii) <= 0.01 keeps the exact AABB fast path (0 or 1).
// Inherited radii are never shrunk to the sub-rect, avoiding bleed on short lines/nested clips
// and eliminating midline discontinuities when r_i > min(w, h) * 0.5.
float clip_coverage(ClipRect cr, float2 pt, float aa) {
    float4 c = cr.rect;
    if (!any(c != 0.0)) { return 1.0; }
    float x0 = c.x, y0 = c.y, x1 = c.x + c.z, y1 = c.y + c.w;
    if (!(c.z > 0.0 && c.w > 0.0 && c.z < 1e9 && c.w < 1e9) ||
        !(pt.x >= x0 && pt.x <= x1 && pt.y >= y0 && pt.y <= y1)) {
        return 0.0;
    }
    float tl = (cr.radii.x > 0.01 && cr.radii.x < 1e9) ? cr.radii.x : 0.0;
    float tr = (cr.radii.y > 0.01 && cr.radii.y < 1e9) ? cr.radii.y : 0.0;
    float br = (cr.radii.z > 0.01 && cr.radii.z < 1e9) ? cr.radii.z : 0.0;
    float bl = (cr.radii.w > 0.01 && cr.radii.w < 1e9) ? cr.radii.w : 0.0;
    float max_r = max(max(tl, tr), max(br, bl));
    if (max_r <= 0.01) { return (pt.x < x1 && pt.y < y1) ? 1.0 : 0.0; }
    float2 qbox = float2(max(x0 - pt.x, pt.x - x1), max(y0 - pt.y, pt.y - y1));
    float d = length(max(qbox, float2(0.0, 0.0))) + min(max(qbox.x, qbox.y), 0.0);
    if (tl > 0.0 && pt.x < x0 + tl && pt.y < y0 + tl) { d = max(d, length(pt - float2(x0 + tl, y0 + tl)) - tl); }
    if (tr > 0.0 && pt.x > x1 - tr && pt.y < y0 + tr) { d = max(d, length(pt - float2(x1 - tr, y0 + tr)) - tr); }
    if (br > 0.0 && pt.x > x1 - br && pt.y > y1 - br) { d = max(d, length(pt - float2(x1 - br, y1 - br)) - br); }
    if (bl > 0.0 && pt.x < x0 + bl && pt.y > y1 - bl) { d = max(d, length(pt - float2(x0 + bl, y1 - bl)) - bl); }
    return saturate(0.5 - d / (2.0 * aa));
}

// The threshold of the dot `at` lies in, each 2 points wide.
float soft_dot(float2 at) {
    uint2 c = uint2(max(floor(at * 0.5), float2(0.0, 0.0))) & 7u;
    uint x = c.x ^ c.y, y = c.y, m = 0u;
    for (uint b = 0u; b < 3u; b++) { m |= (((x >> b) & 1u) << (5u - 2u * b)) | (((y >> b) & 1u) << (4u - 2u * b)); }
    return ((float)m + 0.5) / 64.0;
}

// How much of what clip `slot` cuts shows at `pt`. Each lane of `softs` is the slot after that of a box whose edges are soft,
// where `radii` is how deep they are at the left, top, right and bottom (gpu/soft.blood): what is drawn loses its own opacity
// evenly over that way, or, where it is less than 0, in dots that get fewer: an 8 by 8 ordered dither, fixed to that box.
float clip_shows(uint slot, float2 pt, float aa) {
    ClipRect cr = clips[slot];
    float cov = clip_coverage(cr, pt, aa);
    if (cov <= 0.0005) { return 0.0; }
    for (uint i = 0u; i < 4u && cr.softs[i] != 0u; i++) {
        ClipRect e = clips[min(cr.softs[i] - 1u, 16383u)];
        float4 way = float4(pt - e.rect.xy, e.rect.xy + e.rect.zw - pt);
        float4 deep = abs(e.radii);
        float4 part = select(deep <= 0.01, float4(1.0, 1.0, 1.0, 1.0), saturate(way / max(deep, float4(0.01, 0.01, 0.01, 0.01))));
        float left = part.x * part.y * part.z * part.w;
        if (any(e.radii < -0.01)) { left = left > soft_dot(pt - e.rect.xy) ? 1.0 : 0.0; }
        cov *= left;
    }
    return cov;
}

// Abramowitz & Stegun 7.1.26 polynomial erf (max error < 1.5e-7) for Wallace analytical box shadows.
float poly_erf(float x) {
    float s = sign(x);
    float a = abs(x);
    float t = 1.0 / (1.0 + 0.3275911 * a);
    float y = 1.0 - (((((1.061405429 * t - 1.453152027) * t) + 1.421413741) * t - 0.284496736) * t + 0.254829592) * t * exp(-a * a);
    return s * y;
}

// Analytical Gaussian-convolved rounded box shadow. Straight edges stay flush with the box
// (half-plane erf at signed distance d); rounded corners add a 3-point tangential Gauss-Hermite
// curvature correction for the corner arc, smoothed into the straight-edge segments.
float shadow_rounded_box(float2 p, float2 half_size, float r, float sigma, bool sharp) {
    float s = max(sigma * 0.5, 0.5);
    float inv_s = 1.0 / (1.41421356 * s);
    float2 qa = abs(p);
    // Sharp rectangle: exact separable Wallace convolution across the entire quad.
    if (sharp) {
        float gx = 0.5 * (poly_erf((half_size.x - qa.x) * inv_s) + poly_erf((half_size.x + qa.x) * inv_s));
        float gy = 0.5 * (poly_erf((half_size.y - qa.y) * inv_s) + poly_erf((half_size.y + qa.y) * inv_s));
        return saturate(gx * gy);
    }
    float rad = clamp(r, 0.0, min(half_size.x, half_size.y));
    float2 q = qa - (half_size - float2(rad, rad));
    float2 qp = max(q, float2(0.0, 0.0));
    float d = length(qp) + min(max(q.x, q.y), 0.0) - rad;
    float base = 0.5 * (1.0 - poly_erf(d * inv_s));
    float delta = 3.0 * s * s / (2.0 * max(rad, 1e-3));
    float arc = 0.6666667 * base + 0.3333333 * (0.5 * (1.0 - poly_erf((d + delta) * inv_s)));
    float corner_w = 0.0;
    if (q.x > 0.0 && q.y > 0.0) {
        corner_w = 1.0;
    } else if (q.y > 0.0) {
        corner_w = saturate(0.5 + q.x * (0.5 / s));
    } else if (q.x > 0.0) {
        corner_w = saturate(0.5 + q.y * (0.5 / s));
    }
    return saturate(lerp(base, arc, corner_w));
}

// One row of `layer_shadow`: how much of the row `y` below the box's centre the blur sees from `x`.
float layer_row(float x, float y, float sigma, float4 radii, float2 half_size) {
    float2 corner = (y > 0.0) ? radii.wz : radii.xy;
    float2 delta = min(float2(half_size.y, half_size.y) - corner - abs(y), float2(0.0, 0.0));
    float2 edge = half_size.x - corner + sqrt(max(corner * corner - delta * delta, float2(0.0, 0.0)));
    float k = 0.70710678 / sigma;
    return 0.5 * (poly_erf((x + edge.y) * k) - poly_erf((x - edge.x) * k));
}

// A rounded box blurred by a Gaussian of `sigma`: exact along a row, four samples over +-3 sigma down.
float layer_shadow(float2 p, float2 half_size, float sigma, float4 radii) {
    float corner = max(max(radii.x, radii.y), max(radii.z, radii.w));
    if (abs(p.x) <= half_size.x - 6.0 * sigma && abs(p.y) <= half_size.y - corner - 6.0 * sigma) { return 1.0; }
    float lo = clamp(-3.0 * sigma, p.y - half_size.y, p.y + half_size.y);
    float hi = clamp(3.0 * sigma, p.y - half_size.y, p.y + half_size.y);
    float dy = (hi - lo) * 0.25, y = lo + dy * 0.5, v = 0.0;
    [unroll]
    for (int i = 0; i < 4; i++) {
        v += layer_row(p.x, p.y - y, sigma, radii, half_size) * exp(-0.5 * y * y / (sigma * sigma)) * dy;
        y += dy;
    }
    return saturate(v * 0.39894228 / sigma);
}

// Continuous Apple-style squircle SDF: gentle p=2.7 superellipse for cards/panes, blending
// smoothly to a true circular arc (p=2.0) by rad >= 0.95 * min_half so pills/switches stay round.
float sdf_rrect(float2 p, float2 half_size, float r, bool squircle) {
    float min_half = min(half_size.x, half_size.y);
    float rad = min(r, min_half);
    float2 q = abs(p) - (half_size - float2(rad, rad));
    float2 qp = max(q, float2(0.0, 0.0));
    float outer;
    if (squircle && rad > 1.5 && rad < min_half * 0.95 && qp.x > 0.0 && qp.y > 0.0) {
        float ratio = rad / max(min_half, 1e-4);
        float exp_p = lerp(2.7, 2.0, smoothstep(0.55, 0.95, ratio));
        float2 n = qp / rad;
        outer = pow(pow(max(n.x, 0.0), exp_p) + pow(max(n.y, 0.0), exp_p), 1.0 / exp_p) * rad;
    } else {
        outer = length(qp);
    }
    return outer + min(max(q.x, q.y), 0.0) - rad;
}

// Selects the quadrant corner radius for p from (TL, TR, BR, BL) = (x, y, z, w).
float quad_corner_radius(float2 p, float4 r) {
    float2 pair = (p.x > 0.0) ? r.yz : r.xw;
    return max((p.y > 0.0) ? pair.y : pair.x, 0.0);
}

float shadow_corner_radius(float2 sp, float4 r, float sigma) {
    float s = max(sigma * 0.5, 0.5);
    float tx = smoothstep(-s, s, sp.x);
    float ty = smoothstep(-s, s, sp.y);
    float top_r = lerp(max(r.x, 0.0), max(r.y, 0.0), tx);
    float bot_r = lerp(max(r.w, 0.0), max(r.z, 0.0), tx);
    return lerp(top_r, bot_r, ty);
}

// How much of the pixel at `p` a layer's box covers, blurred by `blur` (CSS: twice sigma), before the
// box itself is cut out. A corner that is square stays square when the layer grows.
float layer_coverage(float2 p, float2 half_size, float4 box_radii, float grow, float blur, float px, bool squircle) {
    if (half_size.x <= 0.0 || half_size.y <= 0.0) { return 0.0; }
    float4 radii = select(box_radii > 0.01, max(box_radii + grow, 0.0), float4(0.0, 0.0, 0.0, 0.0));
    if (blur > 0.01) { return layer_shadow(p, half_size, max(blur * 0.5, px * 0.5), min(radii, min(half_size.x, half_size.y))); }
    float rad = quad_corner_radius(p, radii);
    if (rad <= 0.01) {
        float2 e = saturate((min(half_size, p + px * 0.5) - max(-half_size, p - px * 0.5)) / px);
        return e.x * e.y;
    }
    return saturate(0.5 - sdf_rrect(p, half_size, rad, squircle) / px);
}

// Jimenez interleaved gradient noise (sub-LSB triangular dither against 8-bit banding).
float ign_dither(float2 pixel_pos) {
    float n = frac(52.9829189 * frac(dot(pixel_pos, float2(0.06711056, 0.00583715))));
    return (n - 0.5) / 255.0;
}

// Scale linear-space IGN dither by the local inverse sRGB OETF derivative (dL/dE) so noise
// stays within +-0.5 sRGB LSB across the ramp instead of amplifying by 12.92x near black.
float3 ign_dither_srgb(float2 pixel_pos, float4 premul) {
    float d = ign_dither(pixel_pos);
    float3 unpre = premul.rgb / max(premul.a, 1e-6);
    float3 slope = clamp(2.27488 * pow(max(unpre, float3(0.0031308, 0.0031308, 0.0031308)), float3(7.0 / 12.0, 7.0 / 12.0, 7.0 / 12.0)),
                         float3(1.0 / 12.92, 1.0 / 12.92, 1.0 / 12.92), float3(1.0, 1.0, 1.0));
    return max(premul.rgb + d * slope * premul.a, float3(0.0, 0.0, 0.0));
}

// Corner vid of the two triangles (0,0) (1,0) (0,1) and (1,0) (1,1) (0,1) covering a unit square.
float2 unit_quad(uint vid) {
    return float2((float)((0x1Au >> vid) & 1u), (float)((0x34u >> vid) & 1u));
}

float cross2(float2 a, float2 b) {
    return a.x * b.y - a.y * b.x;
}

// -----------------------------------------------------------------------------
// Quad & Vibrancy pipelines
// -----------------------------------------------------------------------------

struct QuadVOut {
    float4 pos : SV_Position;
    nointerpolation uint iid : TEXCOORD0;
};

// Dual-source output for quad_fs: target 0 is the premultiplied color, target 1's alpha the destination's
// attenuation (out = color + dst * (1 - mask.a)). Regular quads set mask.a = color.a (premultiplied
// source-over); a vibrancy hole sets mask.a = its coverage, so it punches an anti-aliased alpha hole even
// over opaque quads.
struct QuadFOut {
    float4 color : SV_Target0;
    float4 mask  : SV_Target1;
};

QuadFOut quad_out(float4 color, float mask) {
    QuadFOut o;
    o.color = color;
    o.mask = float4(0.0, 0.0, 0.0, mask);
    return o;
}

QuadFOut quad_over(float4 c) {
    return quad_out(to_target(c), c.a);
}

QuadVOut quad_vs(uint vid : SV_VertexID, uint inst_id : SV_InstanceID) {
    uint iid = base_instance + inst_id;
    QuadInst q = quads[iid];
    float4 sh = unpack_f16x4(q.shadow);
    // Only a plain rect casts a shadow: a glass quad keeps its rim light in the shadow lanes.
    float pad = (q.kind == 0u && sh.x > 0.01 && sh.w > 0.001) ? (sh.x * 2.4 + abs(sh.y) + 2.0) : 1.5;
    // An outer layer (kind 6) reaches three sigmas past its own box, which its dy moves.
    float down = 0.0;
    if (q.kind == 6u && sh.w < 0.5) {
        pad = max(sh.x * 1.5 + sh.z + 1.5, 0.0);
        down = sh.y;
    }
    float2 lo = q.rect.xy + float2(-pad, down - pad);
    float2 hi = q.rect.xy + q.rect.zw + float2(pad, down + pad);
    QuadVOut outv;
    outv.pos = to_ndc(lerp(lo, hi, unit_quad(vid)));
    outv.iid = iid;
    return outv;
}

QuadFOut quad_fs(QuadVOut inp) {
    QuadInst q = quads[inp.iid];
    float2 pt = frag_pt(inp.pos);
    float aa = 0.5 / max(scale, 1.0);
    // Per-instance clip: bit 5 (UI_FLAG_CLIP_INDEX) selects clips[flags >> 16] (rounded);
    // otherwise q.clip is an inline AABB where all-zero is none and zero-area hides the quad.
    float clip_cov = 1.0;
    if ((q.flags & 32u) != 0u) {
        uint cslot = q.flags >> 16u;
        if (cslot >= clip_count) { discard; }
        clip_cov = clip_shows(cslot, pt, aa);
        if (clip_cov <= 0.0005) { discard; }
    } else if (clip_reject(q.clip, pt)) {
        discard;
    }

    float2 half_sz = q.rect.zw * 0.5;
    float2 p = pt - (q.rect.xy + half_sz);
    float4 r4 = unpack_f16x4(q.radii);
    float rad = quad_corner_radius(p, r4);
    float max_rad = max(max(r4.x, r4.y), max(r4.z, r4.w));
    bool squircle = (q.flags & 1u) != 0u;
    float4 fill = unpack_f16x4(q.fill);
    float4 second_ink = unpack_f16x4(q.second_ink);
    float4 border = unpack_f16x4(q.border);
    float4 shadow = unpack_f16x4(q.shadow);

    float d = sdf_rrect(p, half_sz, rad, squircle);
    // Sharp axis-aligned rectangles (panes, 1px hairlines, scrims) use direct half-open corner
    // bounds against `pt` (avoiding `center +/- half_sz` rounding drift) so adjacent quads share
    // an exact boundary with zero 1px gaps or double-blended seams.
    float fill_cov = (max_rad <= 0.01)
        ? ((pt.x >= q.rect.x && pt.x < q.rect.x + q.rect.z &&
            pt.y >= q.rect.y && pt.y < q.rect.y + q.rect.w) ? 1.0 : 0.0)
        : saturate(0.5 - d / (2.0 * aa));

    // Vibrancy hole (kind 1): punch alpha (or lay an optional translucent tint) through the mask, so what
    // is behind the window shows through even over earlier opaque quads.
    if (q.kind == 1u) {
        float vc = fill_cov * clip_cov;
        if (vc <= 0.0005) { discard; }
        return quad_out(to_target(fill * vc), vc);
    }

    // Radial Gaussian glow (kind 4): rect = center/half-extents, fill = peak premul linear sRGB, shadow.x = sigma.
    if (q.kind == 4u) {
        float2 ur = p / max(half_sz, float2(1e-4, 1e-4));
        float d2 = dot(ur, ur);
        if (d2 >= 1.0) { discard; }
        float sigma = (shadow.x > 0.01) ? shadow.x : 0.45;
        float k = 0.5 / (sigma * sigma);
        float edge = exp(-k);
        float fall = saturate((exp(-k * d2) - edge) / max(1.0 - edge, 1e-5)) * (1.0 - d2);
        float4 out_col = fill * (fall * clip_cov);
        if (out_col.a <= 0.0005) { discard; }
        return quad_over(float4(ign_dither_srgb(inp.pos.xy, out_col), out_col.a));
    }

    // Glass (kind 2 a surface, kind 3 a pill). border: rim width, glow spread, glow strength;
    // shadow: rim sheen, corner catch-light, top-down wash; second_ink: the rim's light.
    if (q.kind == 2u || q.kind == 3u) {
        if (fill_cov <= 0.0005) { discard; }
        float inset = max(-d, 0.0);
        float bw = max(border.x, 0.5);
        float glow_spread = max(border.y, 1.0);
        float glow_str = border.z;
        float top_sheen = shadow.x;
        float corner_boost = shadow.y;
        float wash = shadow.z;

        // A C-infinity smooth two-sided outward normal inside the rounded rect (max_rad prevents midline steps on asymmetric radii).
        float big = max(max_rad * 1.25, 12.0);
        float2 k = min(float2(big, big), max(half_sz * 0.85, float2(2.0, 2.0)));
        float2 d_pos = max(half_sz - p, float2(0.0, 0.0));
        float2 d_neg = max(half_sz + p, float2(0.0, 0.0));
        float2 raw_n = exp(-d_pos / k) - exp(-d_neg / k);
        float2 n = raw_n / sqrt(dot(raw_n, raw_n) + 0.015);
        float top_light = saturate(-n.y);
        float bot_bounce = saturate(n.y);
        float diag_tl = pow(saturate(dot(n, normalize(float2(-0.65, -0.76)))), 2.1);
        float diag_br = pow(saturate(dot(n, normalize(float2(0.65, 0.76)))), 2.4);

        // The highlight takes the rim's hue at full brightness: white when the rim is neutral.
        float3 hi_tint = float3(1.0, 1.0, 1.0);
        if (second_ink.w > 0.0005) {
            float3 unpre = saturate(second_ink.rgb / max(second_ink.w, 0.0005));
            float mx = max(max(unpre.r, unpre.g), max(unpre.b, 0.001));
            hi_tint = unpre / mx;
        }

        float ny = saturate((pt.y - q.rect.y) / max(q.rect.w, 1.0));
        float4 out_col = fill * fill_cov;
        if (wash > 0.0005) {
            float sheen = exp(-ny * 5.2) * wash * fill_cov;
            out_col = float4(out_col.rgb + hi_tint * sheen, saturate(out_col.a + sheen * 0.4));
        }
        if (glow_str > 0.0005) {
            float fresnel = exp(-inset / (glow_spread * 0.36)) * fill_cov;
            float dir_w = (q.kind == 3u)
                ? (0.45 + 0.65 * top_light)
                : (0.72 + 0.28 * top_light + 0.14 * bot_bounce + corner_boost * (0.25 * diag_tl + 0.18 * diag_br));
            float g_amt = fresnel * glow_str * dir_w;
            float4 gc = float4(hi_tint * g_amt, clamp(g_amt * 0.82, 0.0, 0.88));
            out_col = gc + out_col * (1.0 - gc.a);
        }
        float inner_cov = saturate(0.5 - (d + bw) / (2.0 * aa));
        float ring = saturate(fill_cov - inner_cov);
        if (ring > 0.0005 && second_ink.w > 0.0005) {
            float rim_w = (q.kind == 3u)
                ? (0.30 + 0.85 * top_light)
                : (0.45 + 0.55 * top_light + 0.25 * bot_bounce + top_sheen * (0.35 * diag_tl + 0.22 * diag_br));
            float4 bc = second_ink * (ring * rim_w);
            // Optional chromatic prism dispersion packed in border.w when QUAD_FROST (bit 4) is unset.
            if ((q.flags & 16u) == 0u && border.w > 0.0005) {
                float prism = border.w * ring * (0.35 + 0.65 * (diag_tl + diag_br));
                float3 disp = float3(saturate(-n.x), saturate(abs(n.y)) * 0.5, saturate(n.x));
                bc = float4(bc.rgb + disp * (prism * 0.35), bc.a);
            }
            out_col = bc + out_col * (1.0 - saturate(bc.a));
        }
        out_col *= clip_cov;
        if (out_col.a <= 0.0005) { discard; }
        return quad_over(float4(ign_dither_srgb(inp.pos.xy, out_col), out_col.a));
    }

    // Rounded 2-stop linear gradient (kind 5): fill -> second_ink, shadow.x > 0.5 vertical,
    // border.x + shadow.y optional inner rim.
    if (q.kind == 5u) {
        if (fill_cov <= 0.0005) { discard; }
        float t = (shadow.x > 0.5)
            ? saturate((pt.y - q.rect.y) / max(q.rect.w, 1.0))
            : saturate((pt.x - q.rect.x) / max(q.rect.z, 1.0));
        // Stops of its own: shadow.z and shadow.w of the way.
        if (shadow.w > shadow.z) { t = saturate((t - shadow.z) / (shadow.w - shadow.z)); }
        float4 grad = lerp(fill, second_ink, t);
        float bw = border.x;
        float rim_a = shadow.y;
        float ra = 0.0;
        if (bw > 0.01 && rim_a > 0.001) {
            float inner_cov = saturate(0.5 - (d + bw) / (2.0 * aa));
            float ring = saturate(fill_cov - inner_cov);
            ra = saturate(rim_a * ring);
        }
        float4 out_col = float4(ra, ra, ra, ra) + grad * max(fill_cov - ra, 0.0);
        out_col *= clip_cov;
        if (out_col.a <= 0.0005) { discard; }
        return quad_over(float4(ign_dither_srgb(inp.pos.xy, out_col), out_col.a));
    }

    // One CSS box-shadow layer (kind 6): shadow = blur, dy, spread, inside. Under a solid box
    // (border.x) it runs a pixel in, so no light seam shows between their two soft edges.
    if (q.kind == 6u) {
        bool inset = shadow.w > 0.5;
        float room = inset ? fill_cov : border.x > 0.5 ? saturate(1.5 + d / (2.0 * aa)) : 1.0 - fill_cov;
        if (room * clip_cov <= 0.0005) { discard; }
        float layer_blur = shadow.x;
        float grow = inset ? -shadow.z : shadow.z;
        float cov = layer_coverage(p - float2(0.0, shadow.y), half_sz + grow, r4, grow, layer_blur, 2.0 * aa, squircle);
        float4 out_col = fill * ((inset ? 1.0 - cov : cov) * room * clip_cov);
        if (out_col.a <= 0.0005) { discard; }
        if (layer_blur > 0.01) { out_col = float4(ign_dither_srgb(inp.pos.xy, out_col), out_col.a); }
        return quad_over(out_col);
    }

    // 1. Wallace analytical Gaussian box shadow (drawn outside/behind box).
    float4 out_col = float4(0.0, 0.0, 0.0, 0.0);
    bool has_shadow = shadow.x > 0.01 && shadow.w > 0.001;
    if (has_shadow) {
        float2 sp = p - float2(0.0, shadow.y);
        float sh = shadow_rounded_box(sp, half_sz, shadow_corner_radius(sp, r4, shadow.x), shadow.x, max_rad <= 0.01) * shadow.w;
        // Premultiplied black shadow.
        out_col = float4(0.0, 0.0, 0.0, sh);
    }

    // 2. Partition the shared outer SDF coverage between inner border ring and interior fill
    //    so outer AA is never double-counted, then composite once over the shadow.
    //    border.y: the sides without a line (1 left, 2 top, 4 right, 8 bottom); border.z: over 0,
    //    the fill stays inside the line, but for the sides it names less 1. A frosted quad keeps its own numbers there and has neither.
    float4 bc = float4(0.0, 0.0, 0.0, 0.0);
    float bw = border.x;
    float body = fill_cov;
    if (bw > 0.01 && second_ink.w > 0.001) {
        uint off = (q.flags & 16u) != 0u ? 0u : (uint)border.y;
        float inner_d = d + bw;
        if (off != 0u) {
            float l = (off & 1u) != 0u ? -4.0 : bw, t = (off & 2u) != 0u ? -4.0 : bw;
            float r = (off & 4u) != 0u ? -4.0 : bw, b = (off & 8u) != 0u ? -4.0 : bw;
            inner_d = sdf_rrect(p - 0.5 * float2(l - r, t - b), half_sz - 0.5 * float2(l + r, t + b), max(rad - bw, 0.0), squircle);
        }
        float inner_cov = saturate(0.5 - inner_d / (2.0 * aa));
        float ring = saturate(fill_cov - inner_cov);
        bc = second_ink * ring;
        if ((q.flags & 16u) == 0u && border.z > 0.5) {
            uint reach = (uint)(border.z - 0.5);
            float l = (reach & 1u) != 0u ? -4.0 : bw, t = (reach & 2u) != 0u ? -4.0 : bw;
            float in_d = inner_d;
            if (reach != 0u || off != 0u) {
                in_d = sdf_rrect(p - 0.5 * float2(l - bw, t - bw), half_sz - 0.5 * float2(l + bw, t + bw), max(rad - bw, 0.0), squircle);
            }
            body = min(fill_cov, saturate(0.5 - in_d / (2.0 * aa)));
        } else if (ui_blend_srgb != 0u && !has_shadow) {
            // The line lies over the fill as CSS lays it: mixed as the target holds colors.
            float4 over = to_target(bc), under = to_target(fill * fill_cov);
            float4 both = (over + under * (1.0 - bc.a)) * clip_cov;
            if (both.a <= 0.0005) { discard; }
            return quad_out(both, both.a);
        }
    }
    float4 quad_col = bc + fill * max(body - (body < fill_cov ? 0.0 : bc.a), 0.0);
    out_col = quad_col + out_col * (1.0 - saturate(quad_col.a));

    out_col *= clip_cov;
    if (out_col.a <= 0.0005) { discard; }
    // A constant fill has no ramp to band; dither only where the shadow ramp is visible.
    if (has_shadow && quad_col.a < 1.0) {
        out_col = float4(ign_dither_srgb(inp.pos.xy, out_col), out_col.a);
    }
    return quad_over(out_col);
}

// -----------------------------------------------------------------------------
// Triangle pipeline
// -----------------------------------------------------------------------------

float tri_edge_cov(float d, float2 e, float sgn, float aa, bool sharp) {
    if (!sharp) {
        return saturate(0.5 + d / (2.0 * aa));
    }
    float2 dir = e * sgn;
    bool tl = (dir.y < 0.0) || (dir.y == 0.0 && dir.x > 0.0);
    return (d > 0.0 || (d == 0.0 && tl)) ? 1.0 : 0.0;
}

struct TriVOut {
    float4 pos : SV_Position;
    nointerpolation uint iid : TEXCOORD0;
};

TriVOut tri_vs(uint vid : SV_VertexID, uint inst_id : SV_InstanceID) {
    uint iid = base_instance + inst_id;
    TriInst t = tris[iid];
    float2 lo = min(t.a, min(t.b, t.c)) - float2(1.5, 1.5);
    float2 hi = max(t.a, max(t.b, t.c)) + float2(1.5, 1.5);
    TriVOut outv;
    outv.pos = to_ndc(lerp(lo, hi, unit_quad(vid)));
    outv.iid = iid;
    return outv;
}

float4 tri_fs(TriVOut inp) : SV_Target0 {
    TriInst t = tris[inp.iid];
    float2 pt = frag_pt(inp.pos);
    float aa = 0.5 / max(scale, 1.0);
    float clip_cov = 1.0;
    uint cix = t.meta.x;
    if (cix != 0xFFFFFFFFu && cix < clip_count) {
        clip_cov = clip_shows(cix, pt, aa);
        if (clip_cov <= 0.0005) { discard; }
    }
    float2 e0 = t.b - t.a;
    float2 e1 = t.c - t.b;
    float2 e2 = t.a - t.c;
    float area2 = cross2(e0, t.c - t.a);
    if (abs(area2) < 1e-5) { discard; }
    float sgn = (area2 >= 0.0) ? 1.0 : -1.0;
    uint fl = t.meta.y;
    float c0 = tri_edge_cov(sgn * cross2(e0, pt - t.a) / max(length(e0), 1e-5), e0, sgn, aa, (fl & 8u) != 0u);
    float c1 = tri_edge_cov(sgn * cross2(e1, pt - t.b) / max(length(e1), 1e-5), e1, sgn, aa, (fl & 16u) != 0u);
    float c2 = tri_edge_cov(sgn * cross2(e2, pt - t.c) / max(length(e2), 1e-5), e2, sgn, aa, (fl & 32u) != 0u);
    float cov = min(c0, min(c1, c2)) * clip_cov;
    if (cov <= 0.0005) { discard; }
    float wa = cross2(e1, pt - t.b) / area2;
    float wc = cross2(e0, pt - t.a) / area2;
    float3 w = max(float3(wa, 1.0 - wa - wc, wc), float3(0.0, 0.0, 0.0));
    w /= max(w.x + w.y + w.z, 1e-6);
    float4 ink_a = unpack_f16x4(t.ink_a);
    float4 ink_b = unpack_f16x4(t.ink_b);
    float4 ink_c = unpack_f16x4(t.ink_c);
    float4 col = (ink_a * w.x + ink_b * w.y + ink_c * w.z) * cov;
    if (col.a <= 0.0005) { discard; }
    if (!(all(ink_a == ink_b) && all(ink_a == ink_c))) {
        col = float4(ign_dither_srgb(inp.pos.xy, col), col.a);
    }
    return to_target(col);
}

// -----------------------------------------------------------------------------
// Glyph pipeline
// -----------------------------------------------------------------------------

struct GlyphVOut {
    float4 pos  : SV_Position;
    float2 uv   : TEXCOORD0;
    nointerpolation float4 color   : TEXCOORD2;
    nointerpolation uint   clip_ix : TEXCOORD3;
    float2 cell : TEXCOORD4;
    nointerpolation float2 frac_px : TEXCOORD5;
    nointerpolation float2 size    : TEXCOORD6;
};

GlyphVOut glyph_vs(uint vid : SV_VertexID, uint inst_id : SV_InstanceID) {
    uint iid = base_instance + inst_id;
    GlyphInst g = glyphs[iid];
    float2 o = unit_quad(vid);
    float2 px0 = floor(g.pos);
    float2 frac_px = g.pos - px0;
    float2 grow = ceil(frac_px);
    float2 sz = unpack_f16x2(g.size);
    float2 uvs = unpack_f16x2(g.uv_size);
    GlyphVOut outv;
    outv.color = unpack_f16x4(g.color);
    outv.clip_ix = g.clip_ix;
    outv.size = sz;
    float4 bend = unpack_f16x4(g.bend);
    float2 cell;
    if (any(bend != 0.0)) {
        // A turned or scaled glyph: its bitmap and a texel round it, carried corner by corner.
        cell = lerp(float2(-1.0, -1.0), sz + 1.0, o);
        float2 at = g.pos + cell + float2(dot(bend.xy, cell), dot(bend.zw, cell));
        outv.pos = to_ndc(at / max(scale, 1e-4));
        outv.uv = unpack_f16x2(g.uv_pos) + cell * (uvs / max(sz, float2(1.0, 1.0)));
        outv.frac_px = float2(-1.0, -1.0);
    } else {
        cell = o * sz + o * grow;
        outv.pos = to_ndc((px0 + cell) / max(scale, 1e-4));
        outv.uv = unpack_f16x2(g.uv_pos) + o * uvs + o * grow * (uvs / max(sz, float2(1.0, 1.0)));
        outv.frac_px = frac_px;
    }
    outv.cell = cell;
    return outv;
}

float txb_srgb_cov(float a, float ink_lin, float ink_srgb, float bg_srgb) {
    float bg_lin = txb_srgb_decode(bg_srgb);
    float denom = ink_lin - bg_lin;
    if (abs(denom) < 0.02) { return a; }
    float target_lin = txb_srgb_decode(lerp(bg_srgb, ink_srgb, a));
    return saturate((target_lin - bg_lin) / denom);
}

// Linear-light *_sRGB coverage transfer (matches mac/shaders.metal.inc): analytical IEC 61966-2-1
// sRGB-blend inverse across light backdrops (pol == 1) and dark backdrops (pol == 2).
float txb_text_coverage(float cov, float luminance, uint pol) {
    float a = saturate(cov);
    float ink_lin = saturate(luminance);
    float ink_srgb = txb_srgb_encode(ink_lin);
    if (pol == 1u) { return txb_srgb_cov(a, ink_lin, ink_srgb, 0.94); }
    if (pol == 2u) { return txb_srgb_cov(a, ink_lin, ink_srgb, 0.06); }
    float t = smoothstep(0.35, 0.65, ink_srgb);
    return lerp(txb_srgb_cov(a, ink_lin, ink_srgb, 0.94), txb_srgb_cov(a, ink_lin, ink_srgb, 0.06), t);
}

float4 glyph_fs(GlyphVOut inp) : SV_Target0 {
    float coverage_scale = 1.0;
    uint pol = inp.clip_ix >> 30u;
    uint slot = inp.clip_ix & 0xFFFFu;
    if (slot < clip_count) {
        coverage_scale = clip_shows(slot, frag_pt(inp.pos), 0.5 / max(scale, 1.0));
        if (coverage_scale <= 0.0) { discard; }
    }
    float cov = atlas.SampleLevel(atlas_samp, inp.uv, 0.0).r;
    if (inp.frac_px.x < 0.0) {
        // Between the four texels round the pixel's place in the bitmap; outside it there is nothing, whatever the
        // atlas holds there.
        uint bw, bh;
        atlas.GetDimensions(bw, bh);
        float2 one = 1.0 / float2((float)bw, (float)bh);
        float2 first = floor(inp.cell - 0.5), part = inp.cell - 0.5 - first;
        float2 origin = inp.uv - inp.cell * one;
        float c[4];
        for (uint k = 0u; k < 4u; k++) {
            float2 at = first + float2((float)(k & 1u), (float)(k >> 1u));
            bool held = all(at >= 0.0) && all(at < inp.size);
            c[k] = held ? atlas.SampleLevel(atlas_samp, origin + (at + 0.5) * one, 0.0).r : 0.0;
        }
        cov = lerp(lerp(c[0], c[1], part.x), lerp(c[2], c[3], part.x), part.y);
    } else if (inp.frac_px.x > 0.0 || inp.frac_px.y > 0.0) {
        uint aw, ah;
        atlas.GetDimensions(aw, ah);
        float2 texel = 1.0 / max(float2((float)aw, (float)ah), float2(1.0, 1.0));
        float2 here = step(inp.cell, inp.size);
        float2 back = step(float2(1.0, 1.0), inp.cell);
        float c00 = cov * here.x * here.y;
        float c10 = atlas.SampleLevel(atlas_samp, inp.uv - float2(texel.x, 0.0), 0.0).r * back.x * here.y;
        float c01 = atlas.SampleLevel(atlas_samp, inp.uv - float2(0.0, texel.y), 0.0).r * here.x * back.y;
        float c11 = atlas.SampleLevel(atlas_samp, inp.uv - texel, 0.0).r * back.x * back.y;
        cov = lerp(lerp(c00, c10, inp.frac_px.x), lerp(c01, c11, inp.frac_px.x), inp.frac_px.y);
    }
    if (cov <= 0.002) { discard; }
    // Unpremultiply the linear run colour to judge polarity, then apply polarity-aware coverage.
    float4 lin = inp.color;
    float alpha = max(lin.a, 1e-6);
    float luminance = saturate(dot(lin.rgb / alpha, float3(0.2126, 0.7152, 0.0722)));
    // Blending encoded values gives CoreGraphics' stem weight by itself.
    float boosted = (ui_blend_srgb != 0u ? cov : txb_text_coverage(cov, luminance, pol)) * coverage_scale;
    if (boosted <= 0.002) { discard; }
    return to_target(lin * boosted);
}

// One icon, or an emoji in a text, from a BGRA8 atlas (sRGB-premultiplied, sampled unorm so bilinear filtering never
// applies sRGB decode to c_srgb * alpha), positioned by glyph_vs: positive color.a tints an alpha-mask symbol with
// linear-premultiplied color; negative color.a draws the texel's own colour, -color.a of it.
float4 icon_fs(GlyphVOut inp) : SV_Target0 {
    // An emoji of a text in motion stands between pixels: its bitmap moves by that much under this grid.
    float2 step_uv = float2(ddx(inp.uv.x), ddy(inp.uv.y));
    float clip_cov = 1.0;
    uint slot = inp.clip_ix & 0xFFFFu;
    if (slot < clip_count) {
        clip_cov = clip_shows(slot, frag_pt(inp.pos), 0.5 / max(scale, 1.0));
        if (clip_cov <= 0.0) { discard; }
    }
    float4 tex = image_tex.SampleLevel(image_samp, inp.uv - max(inp.frac_px, 0.0) * step_uv, 0.0);
    if (tex.a <= 0.002) { discard; }
    float4 tint = inp.color;
    if (tint.a > 0.001) { return to_target(tint * (tex.a * clip_cov)); }
    float op = -tint.a;
    float3 sr = saturate(tex.rgb / tex.a);
    float3 lin = float3(txb_srgb_decode(sr.r), txb_srgb_decode(sr.g), txb_srgb_decode(sr.b)) * tex.a;
    return to_target(float4(lin, tex.a) * (op * clip_cov));
}

// -----------------------------------------------------------------------------
// Stroke pipeline
// -----------------------------------------------------------------------------

struct StrokeVOut {
    float4 pos : SV_Position;
    float2 pt  : TEXCOORD0;
    nointerpolation uint iid : TEXCOORD1;
};

StrokeVOut stroke_vs(uint vid : SV_VertexID, uint inst_id : SV_InstanceID) {
    uint iid = base_instance + inst_id;
    StrokeInst s = strokes[iid];
    float pad = s.end_w.z + 2.0;
    float2 lo;
    float2 hi;
    if (s.meta.w == 2u) {
        float r = s.end_w.x + pad;
        lo = s.ctrl.xy - float2(r, r);
        hi = s.ctrl.xy + float2(r, r);
    } else {
        lo = min(s.ctrl.xy, min(s.ctrl.zw, s.end_w.xy)) - float2(pad, pad);
        hi = max(s.ctrl.xy, max(s.ctrl.zw, s.end_w.xy)) + float2(pad, pad);
    }
    float2 o = unit_quad(vid);
    StrokeVOut outv;
    outv.pt = lerp(lo, hi, o);
    outv.pos = to_ndc(outv.pt);
    outv.iid = iid;
    return outv;
}

float2 bezier_at(float2 p0, float2 p1, float2 p2, float t) {
    float m = 1.0 - t;
    return m * m * p0 + 2.0 * m * t * p1 + t * t * p2;
}

float bezier_t(float2 p, float2 p0, float2 p1, float2 p2) {
    float t = 0.5;
    [unroll]
    for (int i = 0; i < 5; i++) {
        float m = 1.0 - t;
        float2 db = 2.0 * m * (p1 - p0) + 2.0 * t * (p2 - p1);
        t = saturate(t - dot(bezier_at(p0, p1, p2, t) - p, db) / (dot(db, db) + 1e-5));
    }
    return t;
}

// Antiderivative of sqrt(u^2 + d2) for exact quadratic Bezier arc length (factor of 2 cancels).
float bezier_speed_int(float x, float d2, float eps) {
    float r = sqrt(x * x + d2);
    float lt = (d2 > eps) ? (d2 * sign(x) * log(max((abs(x) + r) / sqrt(d2), 1.0))) : 0.0;
    return 0.5 * (x * r + lt);
}

// Half-arc-length integral int_0^t |a + x*b| dx where a = p1 - p0, b = p0 - 2*p1 + p2.
float bezier_arc_len(float2 a, float2 b, float t) {
    float c2 = dot(a, a);
    float a2 = dot(b, b);
    if (a2 <= 1e-4 * c2) { return t * length(a + (0.5 * t) * b); }
    float sa = sqrt(a2);
    float u0 = dot(a, b) / sa;
    float u1 = u0 + sa * t;
    float d2 = max(c2 - u0 * u0, 0.0);
    float eps = 1e-10 * max(c2, a2);
    return max((bezier_speed_int(u1, d2, eps) - bezier_speed_int(u0, d2, eps)) / sa, 0.0);
}

// Safeguarded Newton inversion of normalized arc length target in (0, 1) to parameter t.
float bezier_t_for_s(float2 a, float2 b, float total, float target) {
    if (target <= 0.0 || target >= 1.0 || total <= 1e-6) { return target; }
    float goal = target * total;
    float lo = 0.0;
    float hi = 1.0;
    float t = target;
    for (int i = 0; i < 6; i++) {
        float err = bezier_arc_len(a, b, t) - goal;
        if (abs(err) <= 1e-5 * total) { return t; }
        if (err < 0.0) { lo = t; } else { hi = t; }
        float spd = length(a + t * b);
        float mid = 0.5 * (lo + hi);
        float cand = (spd > 1e-5) ? (t - err / spd) : mid;
        t = (cand > lo && cand < hi) ? cand : mid;
    }
    return t;
}

float4 stroke_fs(StrokeVOut inp) : SV_Target0 {
    StrokeInst s = strokes[inp.iid];
    float aa = 0.75 / max(scale, 1.0);
    float clip_cov = 1.0;
    uint cix = s.meta.x;
    if (cix != 0xFFFFFFFFu && cix < clip_count) {
        clip_cov = clip_shows(cix, frag_pt(inp.pos), 0.5 / max(scale, 1.0));
        if (clip_cov <= 0.0005) { discard; }
    }
    float hw = s.end_w.z;
    float len = s.end_w.w;
    float2 p = frag_pt(inp.pos);
    float4 arc = unpack_f16x4(s.arc);
    float s0 = arc.x;
    float s1 = arc.y;
    float feather = arc.z;
    float period = arc.w;
    bool dashed = (s.meta.z & 16u) != 0u && period > 0.01;
    bool is_arc = (s.meta.w == 2u);
    float a0 = s.ctrl.z;
    float sweep = s.ctrl.w - a0;
    float d;
    float t;
    if (is_arc) {
        float2 v = p - s.ctrl.xy;
        d = abs(length(v) - s.end_w.x);
        float ang = (dot(v, v) >= 1e-12) ? atan2(v.y, v.x) : a0;
        float rel = fmod(ang - a0, 6.2831853);
        if (sweep >= 0.0) {
            if (rel < 0.0) { rel = rel + 6.2831853; }
        } else if (rel > 0.0) {
            rel = rel - 6.2831853;
        }
        t = (sweep == 0.0) ? 0.0 : (rel / sweep);
    } else {
        t = bezier_t(p, s.ctrl.xy, s.ctrl.zw, s.end_w.xy);
        d = length(p - bezier_at(s.ctrl.xy, s.ctrl.zw, s.end_w.xy, t));
    }
    bool use_arc_len = false;
    float2 ba = float2(0.0, 0.0);
    float2 bb = float2(0.0, 0.0);
    float bez_total = 0.0;
    float t_raw = t;
    if (!is_arc && (s0 > 0.0 || s1 < 1.0 || feather > 0.01 || dashed)) {
        float2 p0 = s.ctrl.xy;
        float2 p1 = s.ctrl.zw;
        float2 p2 = s.end_w.xy;
        ba = p1 - p0;
        bb = p0 - 2.0 * p1 + p2;
        if (dot(bb, bb) > 1e-4 * dot(ba, ba)) {
            bez_total = bezier_arc_len(ba, bb, 1.0);
            if (bez_total > 1e-6) {
                use_arc_len = true;
                t = (t_raw <= 0.0) ? 0.0 : ((t_raw >= 1.0) ? 1.0 : saturate(bezier_arc_len(ba, bb, t_raw) / bez_total));
            }
        }
    }
    if ((s.meta.z & 1u) != 0u) {
        float2 e0;
        float2 e1;
        if (is_arc) {
            float r = s.end_w.x;
            e0 = s.ctrl.xy + r * float2(cos(a0 + sweep * s0), sin(a0 + sweep * s0));
            e1 = s.ctrl.xy + r * float2(cos(a0 + sweep * s1), sin(a0 + sweep * s1));
        } else {
            float t0 = use_arc_len ? bezier_t_for_s(ba, bb, bez_total, s0) : s0;
            float t1 = use_arc_len ? bezier_t_for_s(ba, bb, bez_total, s1) : s1;
            e0 = bezier_at(s.ctrl.xy, s.ctrl.zw, s.end_w.xy, t0);
            e1 = bezier_at(s.ctrl.xy, s.ctrl.zw, s.end_w.xy, t1);
        }
        float d0 = length(p - e0);
        float d1 = length(p - e1);
        float cap_d = min(d0, d1);
        if (t < s0 || t > s1) {
            if (cap_d > hw + aa) { discard; }
            d = cap_d;
            t = (d0 <= d1) ? s0 : s1;
        } else {
            d = min(d, cap_d);
        }
    } else {
        if (t < s0 || t > s1) { discard; }
        if (!is_arc) {
            float2 p0 = s.ctrl.xy;
            float2 p1 = s.ctrl.zw;
            float2 p2 = s.end_w.xy;
            if (s0 <= 0.0 && t_raw <= 0.0) {
                float2 tg0 = p1 - p0;
                if (dot(tg0, tg0) < 1e-8) { tg0 = p2 - p0; }
                if (dot(p - p0, tg0) < 0.0) { discard; }
            }
            if (s1 >= 1.0 && t_raw >= 1.0) {
                float2 tg1 = p2 - p1;
                if (dot(tg1, tg1) < 1e-8) { tg1 = p2 - p0; }
                if (dot(p - p2, tg1) > 0.0) { discard; }
            }
        }
    }
    float cov = saturate((hw + 0.5 * aa - d) / max(aa, 1e-4)) * clip_cov;
    if (cov <= 0.002) { discard; }
    float fade = 1.0;
    if (feather > 0.01) {
        float span = max(len * scale, 1e-3);
        fade = saturate((t - s0) * span / feather);
        fade = fade * fade;
    }
    if (dashed) {
        float duty = (float)s.meta.y / 255.0;
        if (frac(t * len / period) > duty) { discard; }
    }
    float4 ink = unpack_f16x4(s.ink);
    float a = ink.a * cov * fade;
    if (a <= 0.0005) { discard; }
    float4 out_col = float4(ink.rgb * cov * fade, a);
    if (feather > 0.01) {
        out_col = float4(ign_dither_srgb(inp.pos.xy, out_col), a);
    }
    return to_target(out_col);
}

// -----------------------------------------------------------------------------
// Image pipeline
// -----------------------------------------------------------------------------

struct ImageVOut {
    float4 pos : SV_Position;
    float2 pt  : TEXCOORD0;
    float2 uv  : TEXCOORD1;
    nointerpolation uint iid : TEXCOORD2;
};

ImageVOut image_vs(uint vid : SV_VertexID, uint inst_id : SV_InstanceID) {
    uint iid = base_instance + inst_id;
    ImageInst m = images[iid];
    float2 o = unit_quad(vid);
    ImageVOut outv;
    outv.pt = m.rect.xy + o * m.rect.zw;
    outv.pos = to_ndc(outv.pt);
    outv.uv = lerp(m.uv.xy, m.uv.zw, o);
    outv.iid = iid;
    return outv;
}

float4 image_fs(ImageVOut inp) : SV_Target0 {
    ImageInst m = images[inp.iid];
    float clip_cov = 1.0;
    float2 pt = frag_pt(inp.pos);
    if ((m.flags & 32u) != 0u) {
        uint cslot = m.flags >> 16u;
        if (cslot >= clip_count) { discard; }
        clip_cov = clip_shows(cslot, pt, 0.5 / max(scale, 1.0));
        if (clip_cov <= 0.0005) { discard; }
    } else if (clip_reject(m.clip, pt)) {
        discard;
    }
    float4 c = image_tex.SampleLevel(image_samp, inp.uv, 0.0);
    float4 premul = ((image_flags & 1u) != 0u) ? c : float4(c.rgb * c.a, c.a);
    float4 out_col = premul * unpack_f16x4(m.tint) * clip_cov;
    if (out_col.a <= 0.0005) { discard; }
    return to_target(out_col);
}

// -----------------------------------------------------------------------------
// Frosted backdrop. Before the overlay draws, what is painted is blurred into two smaller targets in turn, one
// direction a pass, and laid inside each overlay quad that frosts. A blur is three vertices with the pass in
// image_flags and, in base_instance, the first quad that frosts, which says for all of them how they blur; a frost
// is six vertices with its quad in base_instance. image_tex is what a pass reads: the target first, then the pass
// before. A plain blur (Style.blur, border.y of a rect) is passes 0 and 1 at a texel a point; a frost is passes 2 to
// 7 at half that.
// -----------------------------------------------------------------------------
struct BlurVOut {
    float4 pos : SV_Position;
    float2 uv  : TEXCOORD0;
    nointerpolation float2 texel_step : TEXCOORD1;
};

// The points a rect's plain blur spreads (its sigma), or 0 for a frost.
float plain_blur(QuadInst q) {
    return q.kind == 0u ? unpack_f16x4(q.border).y : 0.0;
}

BlurVOut blur_vs(uint vid : SV_VertexID) {
    uint pass_ix = image_flags;
    float2 p = float2((float)((vid << 1u) & 2u), (float)(vid & 2u));
    // The nine taps, one texel apart, have a standard deviation of 1.69 texels.
    float spacing = plain_blur(quads[base_instance]) / 1.6893;
    float part = 1.0;
    if (pass_ix >= 2u) {
        part = 2.0;
        spacing = 1.5;
        if (pass_ix >= 4u) { spacing = 3.2; }
        if (pass_ix >= 6u) { spacing = 6.0; }
    }
    float2 texel = 1.0 / max(floor(viewport_pt / part), float2(1.0, 1.0));
    BlurVOut outv;
    outv.pos = float4(p * 2.0 - 1.0, 0.0, 1.0);
    outv.uv = float2(p.x, 1.0 - p.y);
    outv.texel_step = (pass_ix & 1u) != 0u ? float2(0.0, spacing * texel.y) : float2(spacing * texel.x, 0.0);
    return outv;
}

static const float BLUR_WEIGHTS[5] = { 0.2270270270, 0.1945945946, 0.1216216216, 0.0540540541, 0.0162162162 };

float4 blur_fs(BlurVOut inp) : SV_Target0 {
    float4 acc = image_tex.SampleLevel(image_samp, inp.uv, 0.0) * BLUR_WEIGHTS[0];
    for (uint i = 1u; i < 5u; i++) {
        float2 o = inp.texel_step * (float)i;
        acc += (image_tex.SampleLevel(image_samp, inp.uv + o, 0.0) + image_tex.SampleLevel(image_samp, inp.uv - o, 0.0)) * BLUR_WEIGHTS[i];
    }
    return acc;
}

QuadVOut frost_vs(uint vid : SV_VertexID) {
    QuadInst q = quads[base_instance];
    QuadVOut outv;
    outv.pos = to_ndc(lerp(q.rect.xy - 1.0, q.rect.xy + q.rect.zw + 1.0, unit_quad(vid)));
    outv.iid = base_instance;
    return outv;
}

// Dual-source output: target 0 is the frosted color at coverage k, target 1 carries the blurred alpha, so the alpha
// channel blends to lerp(dst.a, blurred.a, k) instead of saturating to opaque.
struct FrostFOut {
    float4 color  : SV_Target0;
    float4 source : SV_Target1;
};

// The blur under the panel, bent toward its centre within a few points of the rim the way a thick pane refracts, its
// chroma scattered a little, with a soft frost lift toward the top and a thin specular rim lit from above. A plain
// blur is what is under the box and nothing more.
FrostFOut frost_fs(QuadVOut inp) {
    QuadInst q = quads[inp.iid];
    float2 pt = frag_pt(inp.pos);
    float aa = 0.5 / max(scale, 1.0);
    float clip_cov = 1.0;
    if ((q.flags & 32u) != 0u) {
        uint cslot = q.flags >> 16u;
        if (cslot >= clip_count) { discard; }
        clip_cov = clip_shows(cslot, pt, aa);
        if (clip_cov <= 0.0005) { discard; }
    } else if (clip_reject(q.clip, pt)) {
        discard;
    }
    float2 half_sz = q.rect.zw * 0.5;
    float2 p = pt - (q.rect.xy + half_sz);
    float4 r4 = unpack_f16x4(q.radii);
    float4 border = unpack_f16x4(q.border);
    float rad = quad_corner_radius(p, r4);
    float max_rad = max(max(r4.x, r4.y), max(r4.z, r4.w));
    float d = sdf_rrect(p, half_sz, rad, (q.flags & 1u) != 0u);
    float cov = (max_rad <= 0.01)
        ? ((pt.x >= q.rect.x && pt.x < q.rect.x + q.rect.z &&
            pt.y >= q.rect.y && pt.y < q.rect.y + q.rect.w) ? 1.0 : 0.0)
        : saturate(0.5 - d / (2.0 * aa));
    float k = cov * clip_cov * saturate(border.w);
    if (k <= 0.0005) { discard; }
    FrostFOut o;
    if (plain_blur(q) > 0.0) {
        float4 under = image_tex.SampleLevel(image_samp, pt / max(viewport_pt, float2(1.0, 1.0)), 0.0);
        o.color = float4(under.rgb * k, k);
        o.source = float4(0.0, 0.0, 0.0, under.a);
        return o;
    }
    float edge = exp(-max(-d, 0.0) / 5.0);
    float2 across = p / max(half_sz, float2(1.0, 1.0));
    float2 bent = pt - across * (edge * 3.0);
    float4 b = image_tex.SampleLevel(image_samp, bent / max(viewport_pt, float2(1.0, 1.0)), 0.0);
    if (ui_blend_srgb != 0u && b.a > 0.0) {
        float3 e = b.rgb / b.a;
        b = float4(float3(txb_srgb_decode(e.r), txb_srgb_decode(e.g), txb_srgb_decode(e.b)) * b.a, b.a);
    }
    // Linear sRGB / ITU-R BT.709 luminance weights.
    float lum = dot(b.rgb, float3(0.2126390, 0.7151687, 0.0721923));
    float3 scattered = lerp(b.rgb, float3(lum, lum, lum), 0.28);
    float top_t = saturate(1.0 - (pt.y - q.rect.y) / max(q.rect.w, 1.0));
    float frost_lift = (0.008 + 0.012 * top_t * top_t) * b.a;
    float spec = edge * edge * (0.25 + 0.75 * saturate(-across.y)) * 0.06;
    float3 frosted = scattered + (frost_lift + spec);
    o.color = float4(to_target(float4(frosted, b.a)).rgb * k, k);
    o.source = float4(0.0, 0.0, 0.0, b.a);
    return o;
}

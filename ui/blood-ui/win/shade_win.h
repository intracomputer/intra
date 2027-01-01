// A box a shader of the app draws (`Window.shader`). The app writes it once, in Metal's language (`ui/kit/*_metal.blood`), and
// here it is read as HLSL: the two differ in a handful of words. Compiled as it arrives by the compiler Windows carries
// (d3dcompiler_47.dll), with the declarations of shaders.hlsl in front, so it draws with the clip and colour of every other box.
// Included by d3d12_win.c alone.
#ifndef UI_SHADE_WIN_H
#define UI_SHADE_WIN_H

#include <d3dcompiler.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static const char SHADE_RENDERER[] = {
#embed "shaders.hlsl"
    , 0
};

// What the compiler Windows carries lacks: shaders.hlsl's `select`, which is newer than it, and Metal's names for two functions.
// `in` and `out` are words of HLSL that a shader uses as names.
static const char SHADE_OLDER[] = "#define select(c, a, b) ((c) ? (a) : (b))\n";
static const char SHADE_WORDS[] = "\nfloat4 unpack_unorm4x8_to_float(uint u) { return float4(u & 255u, (u >> 8) & 255u, (u >> 16) & 255u, u >> 24) / 255.0; }"
    "\n#define fract frac\n#define mix lerp\n#define in v_in\n#define out v_out\n";
static const char SHADE_UNSAID[] = "\n#undef in\n#undef out\n";

// The box around an app's `shade`: the quad's lanes back into values and time, its clip and opacity (SHADE_FS in mac/shade_mac.h).
static const char SHADE_BOX[] =
    "\n"
    "QuadFOut shade_fs(QuadVOut inp) {\n"
    "    QuadInst q = quads[inp.iid];\n"
    "    float2 pt = frag_pt(inp.pos);\n"
    "    if (any(pt < q.rect.xy) || any(pt - q.rect.xy >= q.rect.zw)) discard;\n"
    "    float4 shadow = unpack_f16x4(q.shadow);\n"
    "    float cov = shadow.w;\n"
    "    if ((q.flags & 32u) == 0u) {\n"
    "        if (clip_reject(q.clip, pt)) discard;\n"
    "    } else {\n"
    "        uint slot = q.flags >> 16u;\n"
    "        if (slot >= clip_count) discard;\n"
    "        cov *= clip_shows(slot, pt, 0.5 / max(scale, 1.0));\n"
    "    }\n"
    "    if (cov <= 0.0) discard;\n"
    "    float4 v[4] = { unpack_f16x4(q.radii), unpack_f16x4(q.border), unpack_f16x4(q.fill), unpack_f16x4(q.second_ink) };\n"
    "    float time = shadow.z > 0.0 ? (shadow.x * 256.0 + shadow.y) / shadow.z : 0.0;\n"
    "    float4 c = shade(pt - q.rect.xy, q.rect.zw, scale, time, v);\n"
    "    float a = saturate(c.a) * cov;\n"
    "    if (a <= 0.0005) discard;\n"
    "    return quad_over(float4(float3(txb_srgb_decode(c.r), txb_srgb_decode(c.g), txb_srgb_decode(c.b)) * a, a));\n"
    "}\n";

typedef struct { char *at; size_t len, cap; } ShadeText;

static bool shade_add(ShadeText *t, const char *s, size_t n) {
    if (t->len + n + 1 > t->cap) {
        size_t cap = (t->len + n + 1) * 2;
        char *at = realloc(t->at, cap);
        if (!at) return false;
        t->at = at;
        t->cap = cap;
    }
    memcpy(t->at + t->len, s, n);
    t->len += n;
    t->at[t->len] = 0;
    return true;
}

static bool shade_word(char c) { return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'); }

static bool shade_at(const char *p, const char *end, const char *word) {
    size_t n = strlen(word);
    return (size_t)(end - p) >= n && memcmp(p, word, n) == 0;
}

// HLSL has no `float3(x)`, only the cast `(float3)(x)`. With `p` at a vector's name: the length of the name when one thing is inside.
static size_t shade_single(const char *p, const char *end) {
    static const char *const types[] = { "float2", "float3", "float4", "half2", "half3", "half4" };
    for (size_t i = 0; i < sizeof(types) / sizeof(types[0]); i++) {
        size_t n = strlen(types[i]);
        if (!shade_at(p, end, types[i]) || p + n >= end || p[n] != '(') continue;
        int deep = 0;
        for (const char *q = p + n; q < end; q++) {
            if (*q == '(') deep++;
            else if (*q == ')' && --deep == 0) return n;
            else if (*q == ',' && deep == 1) return 0;
        }
    }
    return 0;
}

// What is written otherwise: `constant` tables, and what Metal takes by address. The values are the box's four.
static bool shade_read(ShadeText *t, const char *msl, size_t len) {
    const char *p = msl, *end = msl + len;
    bool ok = true;
    while (ok && p < end) {
        bool starts = p == msl || !shade_word(p[-1]);
        size_t one = starts ? shade_single(p, end) : 0;
        if (one) {
            ok = shade_add(t, "(", 1) && shade_add(t, p, one) && shade_add(t, ")", 1);
            p += one;
        } else if (starts && shade_at(p, end, "thread const float4 *v")) {
            ok = shade_add(t, "float4 v[4]", 11);
            p += strlen("thread const float4 *v");
        } else if (starts && shade_at(p, end, "constant ")) {
            ok = shade_add(t, "static const ", 13);
            p += 9;
        } else if (starts && shade_at(p, end, "thread ")) {
            p += 7;
            bool fixed = shade_at(p, end, "const ");
            if (fixed) p += 6;
            const char *type = p;
            while (p < end && shade_word(*p)) p++;
            const char *after = p;
            while (p < end && *p == ' ') p++;
            if (p < end && *p == '&') {
                p++;
                ok = (fixed || shade_add(t, "inout ", 6)) && shade_add(t, type, (size_t)(after - type)) && shade_add(t, " ", 1);
            } else {
                ok = shade_add(t, type, (size_t)(after - type));
                p = after;
            }
        } else {
            ok = shade_add(t, p, 1);
            p++;
        }
    }
    return ok;
}

/// The whole HLSL of one app shader, or NULL. The caller frees it.
static char *shade_hlsl(const char *msl, size_t len) {
    ShadeText t = {0};
    bool ok = shade_add(&t, SHADE_OLDER, sizeof(SHADE_OLDER) - 1) && shade_add(&t, SHADE_RENDERER, sizeof(SHADE_RENDERER) - 1)
        && shade_add(&t, SHADE_WORDS, sizeof(SHADE_WORDS) - 1) && shade_read(&t, msl, len)
        && shade_add(&t, SHADE_UNSAID, sizeof(SHADE_UNSAID) - 1) && shade_add(&t, SHADE_BOX, sizeof(SHADE_BOX) - 1);
    if (!ok) { free(t.at); return NULL; }
    return t.at;
}

// One entry point of `hlsl`, or NULL and the compiler's words on stderr.
static ID3DBlob *shade_compile(const char *hlsl, const char *entry, const char *profile) {
    static pD3DCompile compile;
    if (!compile) {
        HMODULE dll = LoadLibraryExW(L"d3dcompiler_47.dll", NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
        if (dll) compile = (pD3DCompile)(void *)GetProcAddress(dll, "D3DCompile");
        if (!compile) return NULL;
    }
    ID3DBlob *code = NULL, *said = NULL;
    HRESULT hr = compile(hlsl, strlen(hlsl), "app shader", NULL, NULL, entry, profile, D3DCOMPILE_OPTIMIZATION_LEVEL1, 0, &code, &said);
    if (FAILED(hr)) {
        fprintf(stderr, "ui d3d12: a shader of the app does not compile (0x%08lx): %s\n", (unsigned long)hr,
                said ? (const char *)ID3D10Blob_GetBufferPointer(said) : "");
        if (code) ID3D10Blob_Release(code);
        code = NULL;
    }
    if (said) ID3D10Blob_Release(said);
    return code;
}

#endif

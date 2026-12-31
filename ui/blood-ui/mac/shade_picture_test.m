// A large shader in a window is a picture (shade_mac.h): the same pixels as drawn where it stands, painted again only when
// what it is painted of changes, and beside the frames when it is slow. Run by mac_smoke_tests.blood.
#include "mac/metal_mac.m"
#include <unistd.h>
enum { W = 800, H = 500, PX = W * H * 4 };
static const char SRC[] = "static float4 shade(float2 at, float2 size, float scale, float time, thread const float4 *v) {\n"
    "    float2 c = at / size;\n    return float4(c.x, c.y, fract(time + dot(floor(at / 3.0f), float2(0.37f, 0.61f))) * v[0].r, 1.0f - 0.5f * c.x);\n}\n";
static uint8_t whole[PX], shown[PX];
static _Atomic int woken;
static void wake(void *ctx) { (void)ctx; atomic_fetch_add(&woken, 1); }
// What was there each time the window heard of a shader: the boxes of slots 4 and 5, and what paints their pictures.
static int heard[8];
static void hears(void *ctx) {
    UiMetal *m = ctx;
    int n = atomic_fetch_add(&woken, 1);
    if (n < 8) heard[n] = (m->materials.state[3] ? 1 : 0) | (m->materials.state[4] ? 2 : 0) | (m->materials.show[3] ? 4 : 0) | (m->materials.show[4] ? 8 : 0);
}

static bool draw(UiMetal *m, float value, int step) {
    QuadInst q[2];
    memset(q, 0, sizeof(q));
    q[0].rect = (blood_f32x4){ 0, 0, W, H }; q[0].clip = (blood_f32x4){ 0, 0, W - 40, H };
    q[0].kind = UI_QUAD_MATERIAL_BASE + 3u;
    q[0].radii[0] = value;
    q[0].shadow = (blood_f16x4){ 0, (_Float16)step, 24, 0.8f };
    q[1].rect = (blood_f32x4){ 20, 20, 100, 30 }; q[1].clip = (blood_f32x4){ 0, 0, W, H }; q[1].fill = (blood_f16x4){ 1, 1, 1, 1 };
    // Two frames on end: the second is owed until the Mac has a buffer for it, as from one tick to the next.
    for (int i = 0; i < 1000; i++, usleep(1000)) {
        if (ui_metal_render_frame(m, q, 2, NULL, 0, NULL, 0, NULL, 0, NULL, 0, NULL, 0, NULL, 0, NULL, 0, 0, 0)) return true;
    }
    return false;
}
static int off(void) {
    int most = 0;
    for (int i = 0; i < PX; i++) most = MAX(most, abs(whole[i] - shown[i]));
    return most;
}
static void rest(UiMetal *m) { dispatch_group_wait(m->shades.out, DISPATCH_TIME_FOREVER); }

int main(void) { @autoreleasepool {
    CAMetalLayer *layer = [CAMetalLayer layer];
    layer.drawableSize = CGSizeMake(W, H);
    UiMetal *m = ui_metal_create((__bridge void *)layer, W, H, 1, false);
    if (!m) return 1;
    ui_metal_set_icon_ready_cb(m, wake, NULL);
    if (!ui_metal_shader(m, 3, (const uint8_t *)SRC, sizeof(SRC) - 1, true)) return 2;
    id<MTLRenderPipelineState> paint = m->materials.paint[2];
    if (!paint) return 3;
    m->materials.paint[2] = nil;
    if (!draw(m, 1, 5) || ui_metal_read_pixels(m, whole, PX) != PX || m->shades.pictures[0]) return 4;
    m->materials.paint[2] = paint;
    m->shades.slower = 0.001;
    if (!draw(m, 1, 5) || ui_metal_read_pixels(m, shown, PX) != PX || !m->shades.pictures[0]) return 5;
    if (off() > 2) { fprintf(stderr, "a picture is off by %d\n", off()); return 6; }

    // The same again is not painted; another value is, within its frame.
    UiShadePicture *p = m->shades.pictures[0];
    rest(m);
    p->costs = 0;
    for (int i = 0; i < 5; i++) if (!draw(m, 1, 5)) return 7;
    rest(m);
    if (p->costs) return 8;
    if (!draw(m, 0.5f, 5) || (float)p->shown_of.quad.radii[0] != 0.5f || m->shades.queue) return 9;

    // Slow: a frame shows the last that is done, at once, and is asked for again when the next is. In motion it has fewer pixels.
    rest(m);
    m->shades.slower = 1e6;
    p->costs = 0;
    for (int i = 0; i < 3; i++) { if (!draw(m, 0.125f * (float)(i + 1), 5)) return 10; rest(m); }
    atomic_store(&woken, 0);
    if (!draw(m, 0.75f, 5) || !p->slow || (float)p->shown_of.quad.radii[0] == 0.75f) return 11;
    rest(m);
    if (!atomic_load(&woken)) return 12;
    if (!draw(m, 0.75f, 5) || (float)p->shown_of.quad.radii[0] != 0.75f || p->shown_of.w != W / 2) return 13;
    // Standing still it is painted whole, after the frame that says so.
    rest(m);
    if (!draw(m, 0.75f, 5) || p->shown_of.w != W) return 14;
    // Two at once: the second waits its turn, and the window hears of it.
    rest(m);
    atomic_store(&woken, 0);
    if (!draw(m, 0.25f, 5) || !draw(m, 0.375f, 5)) return 15;
    rest(m);
    if (atomic_load(&woken) < 2) return 16;
    // Two that nobody waits for: the window hears of each box before any picture's part is made.
    rest(m);
    atomic_store(&woken, 0);
    ui_metal_set_icon_ready_cb(m, hears, m);
    for (uint32_t slot = 4; slot < 6; slot++) if (!ui_metal_shader(m, slot, (const uint8_t *)SRC, sizeof(SRC) - 1, false)) return 17;
    for (int i = 0; i < 20000 && atomic_load(&woken) < 4; i++) usleep(1000);
    if (heard[0] != 1 || heard[1] != 3 || heard[2] != 7 || heard[3] != 15) { fprintf(stderr, "heard %d %d %d %d\n", heard[0], heard[1], heard[2], heard[3]); return 18; }
    // One that closes at once waits for what is on its way, and no more.
    if (!ui_metal_shader(m, 6, (const uint8_t *)SRC, sizeof(SRC) - 1, false)) return 19;
    ui_metal_destroy(m);
    return 0;
} }

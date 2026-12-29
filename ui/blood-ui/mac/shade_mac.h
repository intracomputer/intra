// A large box a shader of the app draws (`ui_metal_shader`) is a picture in a window: painted when what it is painted of
// changes, and shown by every frame, so a key or a press over it costs a frame what a photo there would. Quick to paint, it
// is painted within its frame. Slow, it is painted beside the frames, on a queue of its own: they show the last one that is
// done, and none waits. Then it is also painted 60 times a second at most, and at fewer pixels while it moves.
// Included by metal_mac.m alone.
#ifndef UI_SHADE_MAC_H
#define UI_SHADE_MAC_H

enum { SHADE_PICTURES = 2, SHADE_COSTS = 2, SHADE_STEP_PX = 128, SHADE_IDLE_FRAMES = 240 };
#define SHADE_LEAST_PX 262144.0       // smaller ones, as an avatar, are drawn where they stand
#define SHADE_SLOW_NS 4000000.0       // half a frame at 120 Hz
#define SHADE_QUICK_NS 3000000.0      // and quick again under this
#define SHADE_MOVING_NS 8000000.0     // half of the time between two at 60 a second
#define SHADE_GAP_NS 16000000uLL

// What a picture is painted of: the quad without its place, its clip and its opacity.
typedef struct { QuadInst quad; uint32_t w, h; } UiShadeOf;

// The fields are under `mu`: the GPU tells it is done on a thread of its own.
@interface UiShadePicture : NSObject {
@public
    pthread_mutex_t mu;
    id<MTLTexture> shown, next;
    UiShadeOf shown_of, next_of, asked_of;
    uint64_t shown_read, next_read;   // the frame that last read each
    double cost;                      // the least it took lately, in ns a pixel
    uint32_t costs, idle;
    bool slow, busy, done, wanted, used;
}
@end
@implementation UiShadePicture
- (instancetype)init { if ((self = [super init])) pthread_mutex_init(&mu, NULL); return self; }
- (void)dealloc { pthread_mutex_destroy(&mu); }
@end

typedef struct { id<MTLTexture> tex; uint32_t quad; float to[2]; } UiShadeShown;

typedef struct {
    id<MTLRenderPipelineState> state[UI_MAX_MATERIALS];
    id<MTLRenderPipelineState> paint[UI_MAX_MATERIALS], show[UI_MAX_MATERIALS];
    bool any;
    // This frame's.
    UiShadeShown shown[SHADE_PICTURES];
    uint32_t shown_n;
} UiMaterialPipelines;

typedef struct {
    UiShadePicture *pictures[SHADE_PICTURES];
    id<MTLCommandQueue> queue;        // made for the first slow one
    id<MTLEvent> read;                // says which frames are done reading
    uint64_t frames;
    dispatch_group_t out;             // what still answers
    double slower;                    // a test's: how many times as long each says it took
} UiShades;

// The rest of an app's `shade`: the quad's lanes back into values and time, its clip and opacity, and the target's colour.
static const char SHADE_FS[] =
    "\nstatic float4 shade_colour(QuadInst q, float2 at, float scale) {\n"
    "    float4 v[4] = { float4(q.radii), float4(q.border), float4(q.fill), float4(q.second_ink) };\n"
    "    float fps = float(q.shadow.z);\n"
    "    float time = fps > 0.0f ? (float(q.shadow.x) * 256.0f + float(q.shadow.y)) / fps : 0.0f;\n"
    "    float4 c = shade(at, q.rect.zw, scale, time, v);\n"
    "    return float4(txb_srgb_decode(c.r), txb_srgb_decode(c.g), txb_srgb_decode(c.b), clamp(c.a, 0.0f, 1.0f));\n"
    "}\n"
    "static float shade_shows(QuadInst q, float2 pt, float scale, device const ClipRect *clips) {\n"
    "    if (any(pt < q.rect.xy) || any(pt - q.rect.xy >= q.rect.zw)) return 0.0f;\n"
    "    if ((q.flags & 32u) == 0u) return clip_reject(q.clip, pt) ? 0.0f : float(q.shadow.w);\n"
    "    uint slot = q.flags >> 16u;\n"
    "    return slot >= 16384u ? 0.0f : float(q.shadow.w) * clip_shows(clips, slot, pt, 0.5f / max(scale, 1.0f));\n"
    "}\n"
    "fragment QuadFOut shade_fs(QuadVOut in [[stage_in]], device const QuadInst *quads [[buffer(0)]],\n"
    "    constant FrameUniforms &u [[buffer(1)]], device const ClipRect *clips [[buffer(2)]], constant float2 &target_px [[buffer(4)]]) {\n"
    "    QuadInst q = quads[in.iid];\n"
    "    float2 pt = frag_pt(in.pos, u.viewport_pt, target_px, u.scale);\n"
    "    float cov = shade_shows(q, pt, u.scale, clips);\n"
    "    if (cov <= 0.0f) discard_fragment();\n"
    "    float4 c = shade_colour(q, pt - q.rect.xy, u.scale);\n"
    "    float a = c.a * cov;\n"
    "    if (a <= 0.0005f) discard_fragment();\n"
    "    return quad_over(float4(c.rgb * a, a));\n"
    "}\n"
    "struct ShadeAll { float4 pos [[position]]; };\n"
    "vertex ShadeAll shade_all_vs(uint i [[vertex_id]]) { return ShadeAll { float4(i == 1u ? 3.0f : -1.0f, i == 2u ? 3.0f : -1.0f, 0.0f, 1.0f) }; }\n"
    "fragment float4 shade_paint_fs(ShadeAll in [[stage_in]], constant QuadInst &quad [[buffer(0)]], constant float2 &px [[buffer(1)]]) {\n"
    "    QuadInst q = quad;\n"
    "    float4 c = shade_colour(q, in.pos.xy / px * q.rect.zw, px.x / q.rect.z);\n"
    "    return float4(to_target(float4(c.rgb, 1.0f)).rgb, c.a);\n"
    "}\n"
    "fragment QuadFOut shade_show_fs(QuadVOut in [[stage_in]], device const QuadInst *quads [[buffer(0)]],\n"
    "    constant FrameUniforms &u [[buffer(1)]], device const ClipRect *clips [[buffer(2)]], constant float2 &target_px [[buffer(4)]],\n"
    "    constant float2 &to [[buffer(5)]], texture2d<float> picture [[texture(0)]]) {\n"
    "    constexpr sampler smooth(filter::linear, address::clamp_to_edge);\n"
    "    QuadInst q = quads[in.iid];\n"
    "    float2 pt = frag_pt(in.pos, u.viewport_pt, target_px, u.scale);\n"
    "    float cov = shade_shows(q, pt, u.scale, clips);\n"
    "    if (cov <= 0.0f) discard_fragment();\n"
    "    float2 px = float2(picture.get_width(), picture.get_height());\n"
    "    float4 c = picture.sample(smooth, min((pt - q.rect.xy) / q.rect.zw * to, to - 0.5f) / px);\n"
    "    float a = c.a * cov;\n"
    "    if (a <= 0.0005f) discard_fragment();\n"
    "    return QuadFOut { float4(c.rgb * a, a), float4(0.0f, 0.0f, 0.0f, a) };\n"
    "}\n";

static bool shade_same(const UiShadeOf *a, const UiShadeOf *b) { return memcmp(a, b, sizeof(*a)) == 0; }

static void shade_room(id<MTLDevice> dev, id<MTLTexture> __strong *tex, uint32_t w, uint32_t h) {
    NSUInteger tw = (w + SHADE_STEP_PX - 1u) / SHADE_STEP_PX * SHADE_STEP_PX, th = (h + SHADE_STEP_PX - 1u) / SHADE_STEP_PX * SHADE_STEP_PX;
    if (*tex && (*tex).width == tw && (*tex).height == th) return;
    MTLTextureDescriptor *td = [MTLTextureDescriptor texture2DDescriptorWithPixelFormat:UI_TARGET_FORMAT width:tw height:th mipmapped:NO];
    td.storageMode = MTLStorageModePrivate;
    td.usage = MTLTextureUsageRenderTarget | MTLTextureUsageShaderRead;
    *tex = [dev newTextureWithDescriptor:td];
}

static bool shade_paint(id<MTLCommandBuffer> cb, id<MTLRenderPipelineState> pso, id<MTLTexture> tex, const UiShadeOf *of) {
    MTLRenderPassDescriptor *pass = [MTLRenderPassDescriptor renderPassDescriptor];
    pass.colorAttachments[0].texture = tex;
    pass.colorAttachments[0].loadAction = MTLLoadActionDontCare;
    pass.colorAttachments[0].storeAction = MTLStoreActionStore;
    id<MTLRenderCommandEncoder> enc = [cb renderCommandEncoderWithDescriptor:pass];
    if (!enc) return false;
    float px[2] = { (float)of->w, (float)of->h };
    [enc setViewport:(MTLViewport){ 0, 0, of->w, of->h, 0, 1 }];
    [enc setScissorRect:(MTLScissorRect){ 0, 0, of->w, of->h }];
    [enc setRenderPipelineState:pso];
    [enc setFragmentBytes:&of->quad length:sizeof(of->quad) atIndex:0];
    [enc setFragmentBytes:px length:sizeof(px) atIndex:1];
    [enc drawPrimitives:MTLPrimitiveTypeTriangle vertexStart:0 vertexCount:3];
    [enc endEncoding];
    return true;
}

// Under `mu`. Another app on the GPU makes one take longer, never shorter: the least of late is what it costs.
static void shade_cost(UiShadePicture *p, id<MTLCommandBuffer> done, double px, double slower) {
    double ns = (done.GPUEndTime - done.GPUStartTime) * 1e9 * slower / px;
    if (done.status != MTLCommandBufferStatusCompleted || !(ns > 0.0)) return;
    p->cost = p->costs ? fmin(p->cost * 1.001, ns) : ns;
    if (p->costs < SHADE_COSTS) p->costs++;
}

// How many of its pixels one that takes `ns` for all of them is painted at, each way. Fewer are seen where it stands.
static double shade_share(double ns, bool still) {
    if (still || ns <= SHADE_MOVING_NS) return 1.0;
    return ns * 0.5625 <= SHADE_MOVING_NS ? 0.75 : 0.5;
}

// The picture of `quad` this frame shows, painted anew if it has to be.
static void shade_picture(UiShades *s, UiShadePicture *p, id<MTLCommandQueue> frames, id<MTLRenderPipelineState> pso,
                          const QuadInst *quad, float scale, void (^wake)(void), UiShadeShown *out) {
    UiShadeOf of;
    memset(&of, 0, sizeof(of));
    of.quad = *quad;
    of.quad.rect = (blood_f32x4){ 0, 0, quad->rect[2], quad->rect[3] };
    of.quad.clip = (blood_f32x4){ 0, 0, 0, 0 };
    of.quad.flags = 0u;
    of.quad.shadow[3] = 0;
    double w = fmax(1.0, round((double)quad->rect[2] * scale)), h = fmax(1.0, round((double)quad->rect[3] * scale));
    double slower = s->slower > 0.0 ? s->slower : 1.0;
    pthread_mutex_lock(&p->mu);
    if (p->done) {
        id<MTLTexture> tex = p->shown;
        uint64_t read = p->shown_read;
        p->shown = p->next; p->shown_of = p->next_of; p->shown_read = p->next_read;
        p->next = tex; p->next_read = read;
        p->done = false;
    }
    if (p->costs >= SHADE_COSTS) p->slow = p->cost * w * h > (p->slow ? SHADE_QUICK_NS : SHADE_SLOW_NS);
    if (p->slow) {
        // One that stands still differs from the last in its time alone.
        UiShadeOf was = p->asked_of;
        was.quad.shadow = of.quad.shadow;
        double share = shade_share(p->cost * w * h, shade_same(&was, &of));
        p->asked_of = of;
        w = ceil(w * share); h = ceil(h * share);
    }
    of.w = (uint32_t)w; of.h = (uint32_t)h;
    if (p->shown && shade_same(&p->shown_of, &of)) {
    } else if (p->busy) {
        p->wanted = true;
    } else {
        bool beside = p->slow && p->shown;
        if (beside && !s->queue) { s->queue = [frames.device newCommandQueue]; s->read = [frames.device newEvent]; }
        id<MTLCommandBuffer> cb = [beside ? s->queue : frames commandBuffer];
        if (beside && p->next_read && s->read) [cb encodeWaitForEvent:s->read value:p->next_read];
        shade_room(frames.device, beside ? &p->next : &p->shown, of.w, of.h);
        id<MTLTexture> tex = beside ? p->next : p->shown;
        if (cb && tex && shade_paint(cb, pso, tex, &of)) {
            if (beside) { p->next_of = of; p->busy = true; } else p->shown_of = of;
            dispatch_group_t group = s->out;
            uint64_t asked = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
            dispatch_group_enter(group);
            [cb addCompletedHandler:^(id<MTLCommandBuffer> done) {
                pthread_mutex_lock(&p->mu);
                shade_cost(p, done, w * h, slower);
                if (beside) p->done = done.status == MTLCommandBufferStatusCompleted && p->next == tex;
                pthread_mutex_unlock(&p->mu);
                if (!beside) { dispatch_group_leave(group); return; }
                wake();
                uint64_t took = clock_gettime_nsec_np(CLOCK_UPTIME_RAW) - asked;
                dispatch_after(dispatch_time(DISPATCH_TIME_NOW, took < SHADE_GAP_NS ? (int64_t)(SHADE_GAP_NS - took) : 0), dispatch_get_global_queue(QOS_CLASS_USER_INTERACTIVE, 0), ^{
                    pthread_mutex_lock(&p->mu);
                    bool again = p->wanted;
                    p->busy = p->wanted = false;
                    pthread_mutex_unlock(&p->mu);
                    if (again) wake();
                    dispatch_group_leave(group);
                });
            }];
            [cb commit];
        } else if (!beside) p->shown = nil;
    }
    // `next` may be on its way with other sizes: what is shown says how far it is painted.
    if (p->shown) *out = (UiShadeShown){ .tex = p->shown, .to = { (float)p->shown_of.w, (float)p->shown_of.h } };
    p->shown_read = s->frames + 1u;
    pthread_mutex_unlock(&p->mu);
}

// Finds the large shaders among `quads` and has a picture ready for each. One with no pipeline yet is drawn where it stands.
static void shade_pictures(UiShades *s, id<MTLCommandQueue> frames, const QuadInst *quads, uint32_t from, uint32_t to, float scale, void (^wake)(void), UiMaterialPipelines *mats) {
    for (uint32_t i = from; i < to && mats->shown_n < SHADE_PICTURES; i++) {
        const QuadInst *q = &quads[i];
        if (q->kind <= UI_QUAD_MATERIAL_BASE || q->kind > UI_QUAD_MATERIAL_BASE + UI_MAX_MATERIALS) continue;
        uint32_t slot = q->kind - UI_QUAD_MATERIAL_BASE - 1u;
        if (!mats->paint[slot] || !mats->show[slot] || (double)q->rect[2] * q->rect[3] * scale * scale < SHADE_LEAST_PX) continue;
        if (!s->out) s->out = dispatch_group_create();
        uint32_t n = mats->shown_n;
        if (!s->pictures[n]) s->pictures[n] = [UiShadePicture new];
        UiShadeShown shown = {0};
        shade_picture(s, s->pictures[n], frames, mats->paint[slot], q, scale, wake, &shown);
        if (!shown.tex) continue;
        shown.quad = i;
        mats->shown[mats->shown_n++] = shown;
    }
}

// After a frame's encoding: those it didn't show for a while give their memory back.
static void shade_sweep(UiShades *s, uint32_t shown) {
    for (uint32_t i = 0; i < SHADE_PICTURES; i++) {
        UiShadePicture *p = s->pictures[i];
        if (!p) continue;
        if (i < shown) p->idle = 0u;
        else if (++p->idle == SHADE_IDLE_FRAMES) s->pictures[i] = nil;
    }
}

// The last thing before a frame's `commit`: from then on its pictures may be painted over.
static void shade_read(UiShades *s, id<MTLCommandBuffer> cb) {
    s->frames++;
    if (s->read) [cb encodeSignalEvent:s->read value:s->frames];
}
#endif

// Paints a frame of `ui.web.Surface`: with WebGPU by `linux/shaders.wgsl.inc`, as `linux/wgpu_linux.c` does, else with Canvas 2D.
// What stands on the overlay layer has a canvas of its own, above the page's inputs.
import {
  STRIDE, QUAD, QUAD_KIND, TRI, STROKE, IMAGE, BINDING, ROLE,
  CTRL_OVERLAY, QUAD_OVERLAY, QUAD_FROST, QUAD_CLIP_INDEX, QUAD_FIELD_MARK, QUAD_OVERLAY_BAND_SHIFT, QUAD_OVERLAY_BAND_MASK, NO_CLIP,
} from './abi.js'
import { FACES, Glyphs, decodeHalf, lightAt, leftAt, nextWords, placed, readClipSlot, runClip, sanitizeRadii, validCount } from './text.js'
import { isShade, shades } from './shade.js'

export const load = async path => {
  const r = await fetch(path)
  if (!r.ok) throw Error(`${path}: HTTP ${r.status}`)
  return r
}

function linToSrgbByte(c) {
  if (!(c > 0)) return 0
  if (c >= 1) return 255
  const s = c < 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055
  return Math.min(255, Math.max(0, Math.round(255 * s)))
}

function finiteNonNeg(v) {
  return Number.isFinite(v) && v > 0 ? v : 0
}

// Matches `inst_clip_ok` in pkg/ui/ui_clips.h: drop indexed clips past the frame's clip table.
function instClipOk(flags, clipCount) {
  return (flags & QUAD_CLIP_INDEX) === 0 || (flags >>> 16) < clipCount
}

function reset2dPaintState(ctx) {
  ctx.globalAlpha = 1
  ctx.globalCompositeOperation = 'source-over'
  ctx.shadowColor = 'rgba(0,0,0,0)'
  ctx.shadowBlur = 0
  ctx.shadowOffsetX = 0
  ctx.shadowOffsetY = 0
  ctx.filter = 'none'
  if (typeof ctx.setLineDash === 'function') ctx.setLineDash([])
}

const FOCUS_OUTSET = 3.5
const FOCUS_BORDER = 1.5
const GEOM_EPS = 0.01
const QUAD_SQUIRCLE = 1
const FOCUS_RING_ALLOWED_FLAGS = QUAD_SQUIRCLE | QUAD_OVERLAY | QUAD_CLIP_INDEX | QUAD_OVERLAY_BAND_MASK

function isHalfZero(data, off) {
  return (data.getUint16(off, true) & 0x7fff) === 0
}

function isHalf4Zero(data, off) {
  return isHalfZero(data, off) && isHalfZero(data, off + 2) && isHalfZero(data, off + 4) && isHalfZero(data, off + 6)
}

function approxEq(a, b) {
  return Math.abs(a - b) <= GEOM_EPS
}

function suppressionTargets(frame) {
  const c = frame?.focused
  if (!c) return [null, null]
  const target = { rect: c.rect, overlay: !!(c.overlay || (c.flags & CTRL_OVERLAY)) }
  return [c.role === ROLE.textField ? target : null, frame.pointerFocus ? target : null]
}

// Suppress Blood's internal caret/selection/preedit marks for the focused single-line textField
// (tagged `QUAD_FIELD_MARK` by `emit_paint_rect(..., own_clip = true)` in paint_rect.blood, on
// the matching overlay layer) and the focus-ring quad when focus came from a pointer
// (`gpu_encode.blood:449-461`: same overlay bit, clear fill, 1.5 pt border, outset 3.5 pt on all
// four sides, radii >= 3.5 pt, zero shadow, no frost).
export function isSuppressedQuad(data, p, field, pointerFocus = null) {
  const kind = data.getUint32(p + QUAD.kind, true)
  if (kind !== QUAD_KIND.rect) return false
  const flags = data.getUint32(p + QUAD.flags, true)
  const lowFlags = flags & 0xffff
  const quadOverlay = (flags & QUAD_OVERLAY) !== 0
  if (field && (flags & QUAD_FIELD_MARK) !== 0 && quadOverlay === !!field.overlay) {
    return true
  }
  if (pointerFocus && quadOverlay === !!pointerFocus.overlay && (lowFlags & ~FOCUS_RING_ALLOWED_FLAGS) === 0
      && isHalfZero(data, p + QUAD.fill + 6) && isHalf4Zero(data, p + QUAD.shadow)
      && isHalfZero(data, p + QUAD.border + 2) && isHalfZero(data, p + QUAD.border + 4) && isHalfZero(data, p + QUAD.border + 6)) {
    const x = data.getFloat32(p + QUAD.rect, true)
    const y = data.getFloat32(p + QUAD.rect + 4, true)
    const w = data.getFloat32(p + QUAD.rect + 8, true)
    const h = data.getFloat32(p + QUAD.rect + 12, true)
    const [fx, fy, fw, fh] = pointerFocus.rect
    const border = decodeHalf(data.getUint16(p + QUAD.border, true))
    if (Number.isFinite(fx) && Number.isFinite(fy) && Number.isFinite(fw) && Number.isFinite(fh)
        && approxEq(border, FOCUS_BORDER)
        && approxEq(x, fx - FOCUS_OUTSET) && approxEq(y, fy - FOCUS_OUTSET)
        && approxEq(x + w, fx + fw + FOCUS_OUTSET) && approxEq(y + h, fy + fh + FOCUS_OUTSET)) {
      const minR = FOCUS_OUTSET - GEOM_EPS
      if (decodeHalf(data.getUint16(p + QUAD.radii, true)) >= minR
          && decodeHalf(data.getUint16(p + QUAD.radii + 2, true)) >= minR
          && decodeHalf(data.getUint16(p + QUAD.radii + 4, true)) >= minR
          && decodeHalf(data.getUint16(p + QUAD.radii + 6, true)) >= minR) {
        return true
      }
    }
  }
  return false
}

function clip(ctx, [x, y, w, h], radii = null) {
  if (x === 0 && y === 0 && w === 0 && h === 0) return
  const cw = finiteNonNeg(w)
  const ch = finiteNonNeg(h)
  const safeRadii = sanitizeRadii(radii)
  ctx.beginPath()
  if (!Number.isFinite(x) || !Number.isFinite(y) || cw === 0 || ch === 0) {
    ctx.rect(-1, -1, 0, 0)
  } else if (safeRadii) {
    ctx.roundRect(x, y, cw, ch, safeRadii)
  } else {
    ctx.rect(x, y, cw, ch)
  }
  ctx.clip()
}

// The order a frame is painted in: the base layer, then the overlay (from OVER on), each by its draw bands. `orderOf` says
// what stands where among `count` things: its place from 0 to 511, or -1 for one that is not drawn.
const OVER = 256
const PLACES = 512
// `used` names the places something stands in, from the lowest up: a handful of them, and no other is looked at.
const NONE = { first: new Uint32Array(PLACES + 1), items: new Uint32Array(0), direct: true, used: [] }
function ordered(count, orderOf) {
  if (!count) return NONE
  const first = new Uint32Array(PLACES + 1)
  const places = new Int16Array(count), used = []
  let last = 0, direct = true
  for (let i = 0; i < count; i++) {
    const at = places[i] = orderOf(i)
    if (at < last) direct = false
    else last = at
    if (at >= 0 && first[at]++ === 0) used.push(at)
  }
  used.sort((a, b) => a - b)
  // From how many stand in a place to where it begins, and how far each has come.
  const next = new Uint32Array(PLACES)
  let before = 0, done = 0
  for (const at of used) {
    const here = first[at]
    first.fill(before, done, at + 1)
    next[at] = before
    before += here
    done = at + 1
  }
  first.fill(before, done)
  const items = new Uint32Array(before)
  for (let i = 0; i < count; i++) if (places[i] >= 0) items[next[places[i]]++] = i
  return { first, items, direct, used }
}
const span = (kind, at) => [kind.first[at], kind.first[at + 1] - kind.first[at]]
/** The places any of `kinds` stands in, from `from` up to `to`. */
const placesOf = (kinds, from, to) => [...new Set(kinds.flatMap(kind => kind.used))].filter(at => at >= from && at < to).sort((a, b) => a - b)
const placeOf = flags => (flags & QUAD_OVERLAY ? OVER : 0) + ((flags & QUAD_OVERLAY_BAND_MASK) >>> QUAD_OVERLAY_BAND_SHIFT)
const viewOf = (bytes, count, stride) => count ? new DataView(bytes.buffer, bytes.byteOffset, count * stride) : null

function orderedQuads(frame, clipCount) {
  const count = validCount(frame.quads, frame.count, STRIDE.quad), data = viewOf(frame.quads, count, STRIDE.quad)
  const [field, pointerFocus] = suppressionTargets(frame)
  return ordered(count, i => {
    const p = i * STRIDE.quad, flags = data.getUint32(p + QUAD.flags, true)
    if (!instClipOk(flags, clipCount) || ((field || pointerFocus) && isSuppressedQuad(data, p, field, pointerFocus))) return -1
    return placeOf(flags)
  })
}
const orderedRuns = frame => ordered(frame.runs?.length ?? 0, i => (frame.runs[i].overlay ? OVER : 0) + frame.runs[i].band)

// Answers the painter's name, `draw(frame, width, height, scale)`, what ends it, and `picture(image, source)`: the `ImageBitmap` that
// stands for an image id of the frames, or null when it goes. It is the painter's from then on, which closes it.
// A browser takes the graphics away when it likes: Android does so to a page in the background. They are then made again, and
// `again()` asks for a frame, or `again(err)` says that nothing here can draw. Graphics lost as soon as they are made are Canvas
// 2D's turn.
export async function renderer(back, again, overlay = null) {
  let paint = null, end = () => {}, ended = false
  const pictures = new Map(), shaded = shades(() => { if (!ended) again() })
  const gpu = async () => {
    const adapter = await navigator.gpu.requestAdapter()
    if (!adapter) throw Error('No WebGPU adapter')
    const device = await adapter.requestDevice()
    let mine = true
    end = () => {
      if (!mine) return
      mine = false
      made?.destroy()
      try { device.destroy() } catch {}
    }
    let made = null
    try {
      const code = await (await load(new URL('ui.wgsl', import.meta.url))).text()
      made = await painter(device, code, navigator.gpu.getPreferredCanvasFormat(), back, overlay, shaded)
    } catch (err) {
      end()
      throw err
    }
    const since = performance.now()
    device.lost.then(() => {
      if (!mine) return
      end()
      paint = null
      return make(performance.now() - since > SETTLED_MS).then(() => { if (!ended) again() }, again)
    })
    paint = made
    for (const [image, source] of pictures) made.picture(image, source)
    return 'WebGPU'
  }
  // A canvas that has given a WebGPU context gives no other.
  const fresh = canvas => {
    const next = canvas.cloneNode()
    canvas.replaceWith(next)
    return next.getContext('2d')
  }
  const make = async wanted => {
    if (wanted && typeof navigator !== 'undefined' && navigator.gpu) {
      try { return await gpu() } catch (err) { console.warn('Using Canvas 2D:', err.message) }
    }
    if (ended) return ''
    const ctx = fresh(back), over = overlay ? fresh(overlay) : null
    // What was on a canvas that was taken away is gone when it comes back.
    for (const one of [ctx, over]) one?.canvas?.addEventListener('contextrestored', () => { if (!ended) again() })
    paint = (frame, w, h, scale) => { paint2d(ctx, over, frame, w, h, scale, pictures, shaded); return false }
    return 'Canvas 2D'
  }
  const kind = await make(true)
  return [kind, (...frame) => ended || !paint ? false : paint(...frame), () => { ended = true; end() },
    (image, source) => {
      pictures.get(image)?.close()
      if (source) pictures.set(image, source)
      else pictures.delete(image)
      paint?.picture?.(image, source)
    }]
}

// Graphics that lived this long were taken away, and were not broken from the start.
const SETTLED_MS = 5000
const MAX_FROSTED = 8
const LETTERS_FORMAT = 'r8unorm', COLOURS_FORMAT = 'rgba8unorm'

// The pipelines, buffers and textures of `wgpu_linux.c`. Answers what paints a frame into both canvases.
async function painter(device, code, format, back, overlay, shaded) {
  const module = device.createShaderModule({ code })
  const both = GPUShaderStage.VERTEX | GPUShaderStage.FRAGMENT
  const frameLayout = device.createBindGroupLayout({ entries: [
    { binding: BINDING.uniforms, visibility: both, buffer: { type: 'uniform' } },
    ...[BINDING.quads, BINDING.glyphs, BINDING.clips, BINDING.strokes, BINDING.images, BINDING.triangles]
      .map(binding => ({ binding, visibility: both, buffer: { type: 'read-only-storage' } })),
    { binding: BINDING.atlas, visibility: GPUShaderStage.FRAGMENT, texture: {} },
    { binding: BINDING.atlasSamp, visibility: GPUShaderStage.FRAGMENT, sampler: {} },
  ] })
  const textureLayout = device.createBindGroupLayout({ entries: [
    { binding: 0, visibility: GPUShaderStage.FRAGMENT, texture: {} },
    { binding: 1, visibility: GPUShaderStage.FRAGMENT, sampler: {} },
  ] })
  const plain = device.createPipelineLayout({ bindGroupLayouts: [frameLayout] })
  const textured = device.createPipelineLayout({ bindGroupLayouts: [frameLayout, textureLayout] })
  const mix = (srcFactor, dstFactor) => ({ operation: 'add', srcFactor, dstFactor })
  const over = mix('one', 'one-minus-src-alpha')
  // The pairs of draws the shader names at its top: the first lays colour and clears alpha, the second adds alpha.
  const lay = { color: over, alpha: mix('zero', 'one-minus-src-alpha') }
  const addAlpha = { color: mix('zero', 'one'), alpha: mix('one', 'one') }
  const pipeline = (layout, vertex, fragment, blend = { color: over, alpha: over }) => device.createRenderPipelineAsync({
    layout,
    vertex: { module, entryPoint: vertex },
    // The target holds encoded sRGB, so blending works on encoded values as CSS does. What lays no colour never reads that, and
    // Chrome before 125 refuses a constant its shader leaves unread.
    fragment: { module, entryPoint: fragment, constants: blend && blend !== addAlpha ? { ui_blend_srgb: 1 } : {}, targets: [blend ? { format, blend } : { format }] },
  })
  const [quads, vibrancy, vibrancyAlpha, tris, strokes, letters, colours, images, blur, frost, frostAlpha] = await Promise.all([
    pipeline(plain, 'quad_vs', 'quad_fs'), pipeline(plain, 'quad_vs', 'vibrancy_fs', lay), pipeline(plain, 'quad_vs', 'vibrancy_alpha_fs', addAlpha),
    pipeline(plain, 'tri_vs', 'tri_fs'), pipeline(plain, 'stroke_vs', 'stroke_fs'),
    pipeline(plain, 'glyph_vs', 'glyph_fs'), pipeline(textured, 'glyph_vs', 'icon_fs'),
    pipeline(textured, 'image_vs', 'image_fs'), pipeline(textured, 'blur_vs', 'blur_fs', null),
    pipeline(textured, 'frost_vs', 'frost_fs', lay), pipeline(textured, 'frost_vs', 'frost_alpha_fs', addAlpha),
  ])

  const contextOf = canvas => {
    const gpu = canvas.getContext('webgpu')
    if (!gpu) throw Error('No WebGPU context')
    // A blur reads what is painted.
    gpu.configure({ device, format, alphaMode: 'premultiplied', usage: GPUTextureUsage.RENDER_ATTACHMENT | GPUTextureUsage.TEXTURE_BINDING })
    return gpu
  }
  const base = contextOf(back), above = overlay ? contextOf(overlay) : null
  const begin = (command, view, loadOp = 'clear') => command.beginRenderPass({ colorAttachments: [{ view, loadOp, clearValue: [0, 0, 0, 0], storeOp: 'store' }] })
  // A browser may offer WebGPU and yet have no way to show its canvas: it then drops the device at the first texture of one.
  // So that is asked before the page counts on it.
  device.pushErrorScope('validation')
  const trial = device.createCommandEncoder()
  begin(trial, base.getCurrentTexture().createView()).end()
  device.queue.submit([trial.finish()])
  const wrong = await Promise.race([device.lost, Promise.all([device.popErrorScope(), device.queue.onSubmittedWorkDone()]).then(([err]) => err)])
  if (wrong) throw Error('WebGPU cannot show a canvas here')

  const glyphs = new Glyphs()
  const texture = (w, h, form, usage) => device.createTexture({ size: [w, h], format: form, usage: GPUTextureUsage.TEXTURE_BINDING | usage })
  const nearest = device.createSampler(), linear = device.createSampler({ magFilter: 'linear', minFilter: 'linear' })
  const readBy = view => device.createBindGroup({ layout: textureLayout, entries: [{ binding: 0, resource: view }, { binding: 1, resource: linear }] })
  const lettersAtlas = texture(glyphs.letters.side, glyphs.letters.side, LETTERS_FORMAT, GPUTextureUsage.COPY_DST)
  const coloursAtlas = texture(glyphs.colours.side, glyphs.colours.side, COLOURS_FORMAT, GPUTextureUsage.COPY_DST)
  const coloursGroup = readBy(coloursAtlas.createView())
  const send = (shelf, to) => {
    if (shelf.to <= shelf.from) return
    const row = shelf.side * shelf.deep
    device.queue.writeTexture({ texture: to, origin: [0, shelf.from] }, shelf.bytes, { offset: shelf.from * row, bytesPerRow: row }, [shelf.side, shelf.to - shelf.from])
    shelf.from = shelf.side
    shelf.to = 0
  }

  // A buffer of the frame grows to twice its size when it must, and the group that names it is made again.
  let group = null
  const store = (stride, room, usage = GPUBufferUsage.STORAGE) => {
    const s = { stride, room: 0, buffer: null, staging: new Uint8Array(0) }
    s.fit = count => {
      if (count <= s.room) return
      while (room < count) room *= 2
      s.buffer?.destroy()
      s.buffer = device.createBuffer({ size: room * stride, usage: usage | GPUBufferUsage.COPY_DST })
      s.room = room
      group = null
    }
    s.fit(room)
    return s
  }
  const uniforms = store(STRIDE.uniforms, 1, GPUBufferUsage.UNIFORM)
  const stores = {
    quads: store(STRIDE.quad, 256), tris: store(STRIDE.tri, 16), images: store(STRIDE.image, 16),
    strokes: store(STRIDE.stroke, 64), glyphs: store(STRIDE.glyph, 2048), clips: store(STRIDE.clip, 256),
  }
  const upload = (to, bytes, size) => { if (size) device.queue.writeBuffer(to.buffer, 0, bytes.buffer, bytes.byteOffset, size) }
  // Sends `bytes` in the order they are drawn, and answers them so.
  const arrange = (to, bytes, order) => {
    const count = order.items.length, { stride } = to
    to.fit(count)
    if (!order.direct || count * stride !== bytes.byteLength) {
      if (to.staging.length < count * stride) to.staging = new Uint8Array(to.room * stride)
      order.items.forEach((from, i) => to.staging.set(bytes.subarray(from * stride, (from + 1) * stride), i * stride))
      bytes = to.staging
    }
    upload(to, bytes, count * stride)
    return viewOf(bytes, count, stride)
  }
  const bound = () => group ??= device.createBindGroup({ layout: frameLayout, entries: [
    [BINDING.uniforms, { buffer: uniforms.buffer }], [BINDING.quads, { buffer: stores.quads.buffer }], [BINDING.glyphs, { buffer: stores.glyphs.buffer }],
    [BINDING.clips, { buffer: stores.clips.buffer }], [BINDING.strokes, { buffer: stores.strokes.buffer }], [BINDING.images, { buffer: stores.images.buffer }],
    [BINDING.atlas, lettersAtlas.createView()], [BINDING.atlasSamp, nearest], [BINDING.triangles, { buffer: stores.tris.buffer }],
  ].map(([binding, resource]) => ({ binding, resource })) })

  // What the pictures of a frame name (`ImageInst.image`): a texture and its group each.
  const pictures = new Map()
  const blurred = [null, null]
  let frameIx = 0, overlayDirty = false
  const words = { bytes: null, data: null, floats: null, ints: null, count: 0, room(more) {
    const size = (this.count + more) * STRIDE.glyph, had = this.bytes
    if (had && size <= had.length) return
    let next = had?.length ?? 2048 * STRIDE.glyph
    while (next < size) next *= 2
    this.bytes = new Uint8Array(next)
    if (had) this.bytes.set(had)
    const { buffer } = this.bytes
    Object.assign(this, { data: new DataView(buffer), floats: new Float32Array(buffer), ints: new Uint32Array(buffer) })
  } }
  words.room(0)

  // Shapes the runs in the order they are drawn, each with its clip after the frame's own. Answers where each place's glyphs are.
  const shape = (frame, clipCount, scale) => {
    glyphs.begin()
    const order = orderedRuns(frame), first = new Uint32Array(PLACES + 1)
    const all = stores.clips
    all.fit(clipCount + order.items.length)
    if (all.staging.length < all.room * STRIDE.clip) all.staging = new Uint8Array(all.room * STRIDE.clip)
    if (clipCount) all.staging.set(frame.clips.subarray(0, clipCount * STRIDE.clip))
    const floats = new Float32Array(all.staging.buffer), ints = new Uint32Array(all.staging.buffer)
    words.count = 0
    let slot = clipCount, done = 0
    for (const at of order.used) {
      first.fill(words.count, done, at + 1)
      done = at + 1
      const [from, count] = span(order, at)
      for (let i = from; i < from + count; i++) {
        const run = frame.runs[order.items[i]], cut = runClip(run)
        if (!cut) continue
        const p = slot * STRIDE.clip / 4
        floats.set(cut.rect, p)
        floats.set(cut.radii ?? [0, 0, 0, 0], p + 4)
        // The soft edges of the box a run stands in are its clip's.
        const parent = run.slot * STRIDE.clip / 4 + 8
        for (let k = 0; k < 4; k++) ints[p + 8 + k] = run.slot < clipCount ? ints[parent + k] : 0
        glyphs.add(run, scale, cut.scrolled, slot++, words)
      }
    }
    first.fill(words.count, done)
    upload(all, all.staging, slot * STRIDE.clip)
    stores.glyphs.fit(words.count)
    upload(stores.glyphs, words.bytes, words.count * STRIDE.glyph)
    send(glyphs.letters, lettersAtlas)
    send(glyphs.colours, coloursAtlas)
    return { first, used: order.used }
  }

  // Calls `draw(kind, first, count)` for each stretch of `count` things from `first` on that are of one kind.
  const stretches = ([first, count], kindOf, draw) => {
    for (let i = first, end = first + count; i < end;) {
      const kind = kindOf(i)
      let j = i + 1
      while (j < end && kindOf(j) === kind) j++
      draw(kind, i, j - i)
      i = j
    }
  }

  // Blurs what `view` holds for the quads that frost it: one blur a frame, and the first of them says which (`blur_vs`).
  const blurOf = (command, view, quad, isPlain, w, h) => {
    const part = isPlain ? 1 : 2, [bw, bh] = [Math.max(Math.floor(w / part), 1), Math.max(Math.floor(h / part), 1)]
    for (let i = 0; i < 2; i++) {
      if (blurred[i]?.w === bw && blurred[i].h === bh) continue
      blurred[i]?.texture.destroy()
      const made = texture(bw, bh, format, GPUTextureUsage.RENDER_ATTACHMENT), its = made.createView()
      blurred[i] = { texture: made, view: its, group: readBy(its), w: bw, h: bh }
    }
    let from = readBy(view), n = 0
    for (let p = isPlain ? 0 : 2; p < (isPlain ? 2 : 8); p++, n++) {
      const pass = begin(command, blurred[n & 1].view)
      pass.setPipeline(blur)
      pass.setBindGroup(0, bound())
      pass.setBindGroup(1, from)
      pass.draw(3, 1, 3 * p, quad)
      pass.end()
      from = blurred[n & 1].group
    }
    return from
  }

  // What the app's shaders draw stands in one texture, and each of its boxes is a picture of it, after the frame's own. Answers which picture
  // is which quad's, by its place in the order drawn.
  let shadeTexture = null, shadeGroup = null
  const layShades = (quads, count, after, scale) => {
    const made = shaded(quads, count, scale)
    if (!made) return null
    const { canvas } = made
    if (made.fresh || !shadeTexture) {
      if (shadeTexture?.width !== canvas.width) {
        shadeTexture?.destroy()
        shadeTexture = texture(canvas.width, canvas.height, 'rgba8unorm-srgb', GPUTextureUsage.COPY_DST | GPUTextureUsage.RENDER_ATTACHMENT)
        shadeGroup = readBy(shadeTexture.createView())
      }
      device.queue.copyExternalImageToTexture({ source: canvas }, { texture: shadeTexture, premultipliedAlpha: false }, [canvas.width, Math.min(made.tall, canvas.height)])
    }
    const bytes = new Uint8Array(made.where.size * STRIDE.image), all = new DataView(bytes.buffer), cells = new Map()
    for (const [i, uv] of made.where) {
      const p = cells.size * STRIDE.image, from = i * STRIDE.quad
      bytes.set(new Uint8Array(quads.buffer, quads.byteOffset + from, 32), p)
      uv.forEach((at, k) => all.setFloat32(p + 32 + 4 * k, at, true))
      for (let k = 0; k < 8; k += 2) all.setUint16(p + 48 + k, quads.getUint16(from + QUAD.shadow + 6, true), true)
      all.setUint32(p + IMAGE.flags, quads.getUint32(from + QUAD.flags, true), true)
      cells.set(i, after + cells.size)
    }
    stores.images.fit(after + cells.size, after)
    device.queue.writeBuffer(stores.images.buffer, after * STRIDE.image, bytes)
    return cells
  }

  const paint = (frame, w, h, scale) => {
    const clipCount = validCount(frame.clips, frame.clipCount, STRIDE.clip)
    const numbers = new ArrayBuffer(STRIDE.uniforms)
    new Float32Array(numbers).set([w, h, scale])
    new Uint32Array(numbers)[3] = frameIx++ >>> 0
    upload(uniforms, new Uint8Array(numbers), STRIDE.uniforms)

    const order = { quads: orderedQuads(frame, clipCount) }
    const of = (bytes, given, stride, orderOf) => {
      const count = validCount(bytes, given, stride), data = viewOf(bytes, count, stride)
      return ordered(count, i => orderOf(data, i * stride))
    }
    // `meta` begins with a clip's slot; `flags` is where in it the layer and the band stand.
    const lined = (meta, flags) => (data, p) => {
      const slot = data.getUint32(p + meta, true)
      return slot === NO_CLIP || slot < clipCount ? placeOf(data.getUint32(p + meta + flags, true)) : -1
    }
    order.tris = of(frame.tris, frame.triCount, STRIDE.tri, lined(TRI.meta, 4))
    order.strokes = of(frame.strokes, frame.strokeCount, STRIDE.stroke, lined(STROKE.meta, 8))
    order.images = of(frame.images, frame.imageCount, STRIDE.image, (data, p) => {
      const flags = data.getUint32(p + IMAGE.flags, true)
      return instClipOk(flags, clipCount) ? placeOf(flags) : -1
    })
    const drawn = {}
    for (const kind of ['quads', 'tris', 'strokes', 'images']) drawn[kind] = arrange(stores[kind], frame[kind] ?? new Uint8Array(0), order[kind])
    order.glyphs = shape(frame, clipCount, scale)
    const cells = drawn.quads && layShades(drawn.quads, order.quads.items.length, order.images.items.length, scale)

    const layer = (pass, from) => {
      const draw = (pipe, first, count) => { pass.setPipeline(pipe); pass.draw(6, count, 0, first) }
      pass.setBindGroup(0, bound())
      for (const at of placesOf(Object.values(order), from, from + OVER)) {
        stretches(span(order.quads, at), i => {
          const kind = drawn.quads.getUint32(i * STRIDE.quad + QUAD.kind, true)
          return isShade(kind) ? 'shade' : kind === QUAD_KIND.vibrancy
        }, (hole, first, count) => {
          if (!hole) { draw(quads, first, count); return }
          if (hole === 'shade') {
            if (cells) pass.setBindGroup(1, shadeGroup)
            for (let i = first; i < first + count; i++) if (cells?.has(i)) draw(images, cells.get(i), 1)
            return
          }
          for (let i = first; i < first + count; i++) { draw(vibrancy, i, 1); draw(vibrancyAlpha, i, 1) }
        })
        const [tri, triCount] = span(order.tris, at)
        if (triCount) draw(tris, tri, triCount)
        stretches(span(order.images, at), i => drawn.images.getUint32(i * STRIDE.image + IMAGE.image, true), (image, first, count) => {
          if (!pictures.has(image)) return
          pass.setBindGroup(1, pictures.get(image).group)
          draw(images, first, count)
        })
        const [stroke, strokeCount] = span(order.strokes, at)
        if (strokeCount) draw(strokes, stroke, strokeCount)
        // What has colours of its own has an alpha below 0: the sign of its last half.
        stretches(span(order.glyphs, at), i => words.data.getInt16(i * STRIDE.glyph + 14, true) < 0, (coloured, first, count) => {
          if (coloured) pass.setBindGroup(1, coloursGroup)
          draw(coloured ? colours : letters, first, count)
        })
      }
    }

    const command = device.createCommandEncoder()
    const baseView = base.getCurrentTexture().createView()
    const ground = begin(command, baseView)
    layer(ground, 0)
    ground.end()
    const hasOver = ['quads', 'tris', 'strokes', 'images', 'glyphs'].some(kind => order[kind].first[PLACES] > order[kind].first[OVER])
    if (hasOver || overlayDirty) {
      const frosted = []
      for (let i = order.quads.first[OVER]; i < order.quads.first[PLACES] && frosted.length < MAX_FROSTED; i++) {
        if (frosts(drawn.quads, i * STRIDE.quad)) frosted.push(i)
      }
      const p = frosted[0] * STRIDE.quad
      const under = frosted.length
        ? blurOf(command, baseView, frosted[0], drawn.quads.getUint32(p + QUAD.kind, true) === QUAD_KIND.rect && decodeHalf(drawn.quads.getUint16(p + QUAD.border + 2, true)) > 0, w, h)
        : null
      const pass = above ? begin(command, above.getCurrentTexture().createView()) : begin(command, baseView, 'load')
      if (under) {
        pass.setBindGroup(0, bound())
        pass.setBindGroup(1, under)
        for (const i of frosted) for (const pipe of [frost, frostAlpha]) { pass.setPipeline(pipe); pass.draw(6, 1, 0, i) }
      }
      layer(pass, OVER)
      pass.end()
      overlayDirty = hasOver
    }
    device.queue.submit([command.finish()])
    return false
  }
  paint.picture = (image, source) => {
    pictures.get(image)?.texture.destroy()
    pictures.delete(image)
    if (!source) return
    const made = texture(source.width, source.height, 'rgba8unorm-srgb', GPUTextureUsage.COPY_DST | GPUTextureUsage.RENDER_ATTACHMENT)
    device.queue.copyExternalImageToTexture({ source }, { texture: made, premultipliedAlpha: false }, [source.width, source.height])
    pictures.set(image, { texture: made, group: readBy(made.createView()) })
  }
  paint.destroy = () => { for (const gpu of [base, above]) try { gpu?.unconfigure() } catch {} }
  return paint
}

// Whether an overlay quad frosts what the base layer drew under it (`quad_frosts` in wgpu_linux.c).
function frosts(data, p) {
  const half = at => decodeHalf(data.getUint16(p + at, true)), kind = data.getUint32(p + QUAD.kind, true)
  return (data.getUint32(p + QUAD.flags, true) & QUAD_FROST) !== 0 && kind !== QUAD_KIND.vibrancy
    && !(kind === QUAD_KIND.rect && half(QUAD.fill + 6) >= 0.996) && half(QUAD.border + 6) > 0.004
    && data.getFloat32(p + QUAD.rect + 8, true) >= 1 && data.getFloat32(p + QUAD.rect + 12, true) >= 1
}

// For a browser without WebGPU: the boxes with their edges and shadows, the pictures, the strokes and the words, on both canvases. No blur,
// no soft edge, no triangle.
export function paint2d(base, over, frame, width, height, scale, pictures = new Map(), shaded = () => null) {
  const clipCount = validCount(frame.clips, frame.clipCount, STRIDE.clip)
  nextWords()
  const quads = orderedQuads(frame, clipCount), runs = orderedRuns(frame)
  const data = viewOf(frame.quads, validCount(frame.quads, frame.count, STRIDE.quad), STRIDE.quad)
  const cells = data && shaded(data, data.byteLength / STRIDE.quad, scale)
  const shots = viewOf(frame.images, validCount(frame.images, frame.imageCount, STRIDE.image), STRIDE.image)
  const images = ordered(validCount(frame.images, frame.imageCount, STRIDE.image), i => {
    const flags = shots.getUint32(i * STRIDE.image + IMAGE.flags, true)
    return instClipOk(flags, clipCount) ? placeOf(flags) : -1
  })
  const pens = viewOf(frame.strokes, validCount(frame.strokes, frame.strokeCount, STRIDE.stroke), STRIDE.stroke)
  const strokes = ordered(validCount(frame.strokes, frame.strokeCount, STRIDE.stroke), i => placeOf(pens.getUint32(i * STRIDE.stroke + STROKE.meta + 8, true)))
  for (const ctx of over ? [base, over] : [base]) {
    ctx.setTransform(scale, 0, 0, scale, 0, 0)
    ctx.clearRect(0, 0, width, height)
  }
  for (const at of placesOf([quads, runs, images, strokes], 0, PLACES)) {
    const ctx = at >= OVER && over ? over : base
    const [quad, quadCount] = span(quads, at), [run, runCount] = span(runs, at), [shot, shotCount] = span(images, at), [pen, penCount] = span(strokes, at)
    for (let i = quad; i < quad + quadCount; i++) paintQuad(ctx, frame, data, quads.items[i] * STRIDE.quad, clipCount, scale, cells?.where.get(quads.items[i]), cells?.canvas)
    for (let i = shot; i < shot + shotCount; i++) paintImage(ctx, frame, shots, images.items[i] * STRIDE.image, clipCount, pictures)
    for (let i = pen; i < pen + penCount; i++) paintStroke(ctx, frame, pens, strokes.items[i] * STRIDE.stroke, clipCount)
    for (let i = run; i < run + runCount; i++) paintRun(ctx, frame.runs[runs.items[i]], scale)
  }
}

function paintImage(ctx, frame, data, p, clipCount, pictures) {
  const source = pictures.get(data.getUint32(p + IMAGE.image, true)), flags = data.getUint32(p + IMAGE.flags, true)
  const at = k => data.getFloat32(p + k, true), [x, y, w, h] = [0, 4, 8, 12].map(at)
  if (!source || !(w > 0 && h > 0)) return
  ctx.save()
  try {
    reset2dPaintState(ctx)
    if (flags & QUAD_CLIP_INDEX) {
      const c = readClipSlot(frame.clips, clipCount, flags >>> 16)
      clip(ctx, c.rect, c.radii)
    } else clip(ctx, [16, 20, 24, 28].map(at))
    ctx.globalAlpha = Math.min(1, finiteNonNeg(decodeHalf(data.getUint16(p + IMAGE.alpha, true))))
    const [u0, v0, u1, v1] = [32, 36, 40, 44].map(at)
    ctx.drawImage(source, u0 * source.width, v0 * source.height, (u1 - u0) * source.width, (v1 - v0) * source.height, x, y, w, h)
  } finally {
    ctx.restore()
  }
}

// Canvas expects straight sRGB; the GPU records contain premultiplied linear colour.
function inkAt(data, p) {
  const half = k => decodeHalf(data.getUint16(p + k, true)), a = half(6)
  if (!(a > 0) || !Number.isFinite(a)) return 'transparent'
  return `rgba(${linToSrgbByte(half(0) / a)},${linToSrgbByte(half(2) / a)},${linToSrgbByte(half(4) / a)},${Math.min(1, a)})`
}

// As `stroke_fs` has it: an arc or a curve, of which only what is between two parts of its length shows, and that in dashes.
function paintStroke(ctx, frame, data, p, clipCount) {
  const f32 = at => data.getFloat32(p + at, true), u32 = at => data.getUint32(p + at, true), half = at => decodeHalf(data.getUint16(p + at, true))
  const [ax, ay, bx, by, cx, cy, wide, length] = [0, 4, 8, 12, 16, 20, 24, 28].map(f32)
  if (![ax, ay, bx, by, cx, cy, wide, length].every(Number.isFinite) || !(wide > 0)) return
  const slot = u32(STROKE.meta), flags = u32(STROKE.meta + 8), from = Math.max(half(32), 0), to = Math.min(half(34), 1), period = half(38)
  if (!(to > from)) return
  ctx.save()
  try {
    reset2dPaintState(ctx)
    if (slot !== NO_CLIP) {
      const c = readClipSlot(frame.clips, clipCount, slot)
      clip(ctx, c.rect, c.radii)
    }
    ctx.strokeStyle = inkAt(data, p + 40)
    ctx.lineWidth = wide * 2
    ctx.lineCap = flags & 1 ? 'round' : 'butt'
    ctx.beginPath()
    if (u32(STROKE.meta + 12) === 2) {
      const sweep = by - bx
      if (cx > 0) ctx.arc(ax, ay, cx, bx + sweep * from, bx + sweep * to, sweep < 0)
    } else {
      ctx.moveTo(ax, ay)
      ctx.quadraticCurveTo(bx, by, cx, cy)
      if (from > 0 || to < 1) ctx.setLineDash([0, length * from, length * (to - from), length * 2])
    }
    if (flags & 16 && period > 0.01) {
      const on = period * (u32(STROKE.meta + 4) / 255)
      ctx.setLineDash([on, period - on])
    }
    ctx.stroke()
  } finally {
    ctx.restore()
  }
}

// `cell`: where in `drawn` what a shader makes of it stands, from 0 to 1.
function paintQuad(ctx, frame, data, p, clipCount, scale, cell, drawn) {
  const half = at => decodeHalf(data.getUint16(p + at, true)), f32 = at => data.getFloat32(p + at, true)
  const color = at => inkAt(data, p + at)
  const [x, y, w, h] = [0, 4, 8, 12].map(k => f32(QUAD.rect + k))
  if (![x, y, w, h].every(Number.isFinite) || !(w > 0 && h > 0)) return
  const kind = data.getUint32(p + QUAD.kind, true), flags = data.getUint32(p + QUAD.flags, true)
  if (isShade(kind) && !cell) return
  const radii = [0, 2, 4, 6].map(k => finiteNonNeg(half(QUAD.radii + k)))
  const border = finiteNonNeg(half(QUAD.border))
  // The box grown by `by` and moved down by `dy`. A corner that is square stays square.
  const box = (by, dy = 0) => {
    if (w + 2 * by > 0 && h + 2 * by > 0) ctx.roundRect(x - by, y - by + dy, w + 2 * by, h + 2 * by, radii.map(r => r > 0.01 ? Math.max(r + by, 0) : 0))
  }
  ctx.save()
  try {
    reset2dPaintState(ctx)
    if (flags & QUAD_CLIP_INDEX) {
      const c = readClipSlot(frame.clips, clipCount, flags >>> 16)
      clip(ctx, c.rect, c.radii)
    } else {
      clip(ctx, [0, 4, 8, 12].map(k => f32(QUAD.clip + k)))
    }
    if (cell) {
      ctx.globalAlpha = Math.min(1, finiteNonNeg(half(QUAD.shadow + 6)))
      const [u0, v0, u1, v1] = cell
      ctx.drawImage(drawn, u0 * drawn.width, v0 * drawn.height, (u1 - u0) * drawn.width, (v1 - v0) * drawn.height, x, y, w, h)
      return
    }
    if (kind === QUAD_KIND.layer) {
      // One CSS box-shadow layer: blur, dy, spread, inside. Under a solid box it runs a pixel in, so no seam shows.
      const [blur, dy, spread] = [finiteNonNeg(half(QUAD.shadow)), half(QUAD.shadow + 2), half(QUAD.shadow + 4)], inside = half(QUAD.shadow + 6) > 0.5
      const reach = blur * 2 + Math.abs(spread) + Math.abs(dy) + 2
      const around = () => ctx.rect(x - reach, y - reach, w + 2 * reach, h + 2 * reach)
      ctx.beginPath()
      if (inside) box(0)
      else { around(); box(border > 0.5 ? -1 / scale : 0) }
      ctx.clip('evenodd')
      ctx.beginPath()
      ctx.fillStyle = color(QUAD.fill)
      // A blurred layer is the shadow of a shape that stands far off the canvas.
      const away = blur > 0.01 ? w + 2 * reach + ctx.canvas.width / scale : 0
      if (away) {
        ctx.shadowColor = ctx.fillStyle
        ctx.fillStyle = '#000'
        ctx.shadowBlur = blur * scale
        ctx.shadowOffsetX = away * scale
        ctx.translate(-away, 0)
      }
      if (inside) { around(); box(-spread, dy) } else box(spread, dy)
      ctx.fill('evenodd')
      return
    }
    ctx.fillStyle = color(QUAD.fill)
    let edge = kind === QUAD_KIND.vibrancy || !(border > 0) ? null : color(QUAD.secondInk)
    if (kind === QUAD_KIND.gradient) {
      const g = half(QUAD.shadow) > 0.5 ? ctx.createLinearGradient(x, y, x, y + h) : ctx.createLinearGradient(x, y, x + w, y)
      const [from, to] = [half(QUAD.shadow + 4), half(QUAD.shadow + 6)]
      g.addColorStop(to > from ? Math.min(finiteNonNeg(from), 1) : 0, color(QUAD.fill))
      g.addColorStop(to > from ? Math.min(finiteNonNeg(to), 1) : 1, color(QUAD.secondInk))
      ctx.fillStyle = g
      const rim = Math.min(1, finiteNonNeg(half(QUAD.shadow + 2)))
      edge = border > 0 && rim > 0.001 ? `rgba(255,255,255,${rim})` : null
    }
    if (kind === QUAD_KIND.glow) {
      // Its light falls off as the shader's does, over the ellipse in the box.
      const ink = color(QUAD.fill), sigma = finiteNonNeg(half(QUAD.shadow)) > 0.01 ? half(QUAD.shadow) : 0.45
      const k = 0.5 / (sigma * sigma), edge = Math.exp(-k), g = ctx.createRadialGradient(0, 0, 0, 0, 0, 1)
      const alpha = Math.min(1, finiteNonNeg(half(QUAD.fill + 6)))
      for (let i = 0; i <= 12 && ink !== 'transparent'; i++) {
        const d2 = (i / 12) ** 2, fall = Math.max((Math.exp(-k * d2) - edge) / Math.max(1 - edge, 1e-5), 0) * (1 - d2)
        g.addColorStop(i / 12, ink.replace(/[^,]+\)$/, `${alpha * fall})`))
      }
      ctx.translate(x + w / 2, y + h / 2)
      ctx.scale(w / 2, h / 2)
      ctx.fillStyle = g
      ctx.fillRect(-1, -1, 2, 2)
      return
    }
    ctx.beginPath()
    box(0)
    if (kind === QUAD_KIND.vibrancy) {
      // A hole: what is under it goes, and its tint is laid there.
      const tint = ctx.fillStyle
      ctx.globalCompositeOperation = 'destination-out'
      ctx.fillStyle = '#000'
      ctx.fill()
      ctx.globalCompositeOperation = 'source-over'
      ctx.fillStyle = tint
    }
    const blur = finiteNonNeg(half(QUAD.shadow)), dark = Math.min(1, finiteNonNeg(half(QUAD.shadow + 6)))
    if (kind === QUAD_KIND.rect && blur > 0.01 && dark > 0.001) {
      ctx.save()
      ctx.shadowColor = `rgba(0,0,0,${dark})`
      ctx.shadowBlur = blur * scale
      ctx.shadowOffsetX = 0
      ctx.shadowOffsetY = (Number.isFinite(half(QUAD.shadow + 2)) ? half(QUAD.shadow + 2) : 0) * scale
      ctx.fill()
      ctx.restore()
    } else {
      ctx.fill()
    }
    if (edge) {
      // The line runs inside the box, but for the sides that have none.
      const off = kind === QUAD_KIND.rect && !(flags & QUAD_FROST) ? half(QUAD.border + 2) : 0
      const [l, t, r, b] = [1, 2, 4, 8].map(side => off & side ? -4 : border)
      ctx.clip()
      ctx.beginPath()
      ctx.rect(x, y, w, h)
      if (w - l - r > 0 && h - t - b > 0) ctx.roundRect(x + l, y + t, w - l - r, h - t - b, radii.map(c => Math.max(c - border, 0)))
      ctx.fillStyle = edge
      ctx.fill('evenodd')
    }
  } finally {
    ctx.restore()
  }
}

function paintRun(ctx, run, scale) {
  const cut = runClip(run)
  if (!cut) return
  const { bend, rgba, lit } = run, [sx, sy] = run.shift
  ctx.save()
  try {
    reset2dPaintState(ctx)
    clip(ctx, cut.rect, cut.radii)
    ctx.translate(sx, sy)
    if (bend) {
      ctx.translate(run.x, run.y)
      ctx.transform(1 + bend[0], bend[2], bend[1], 1 + bend[3], 0, 0)
      ctx.translate(-run.x, -run.y)
    }
    ctx.font = (FACES[run.face] ?? FACES[0]).replace('{s}', String(Math.max(run.size, 6)))
    // Blood measured the letters one by one (ui/webchat/measure.blood).
    ctx.fontKerning = 'none'
    ctx.textRendering = 'optimizeSpeed'
    ctx.textAlign = 'left'
    ctx.textBaseline = 'alphabetic'
    ctx.fillStyle = run.ink
    const left = run.x * scale, top = run.y * scale
    for (const line of placed(run, scale, cut.scrolled)) {
      const { pieces } = line, at = line.at.map(x => left + x), level = Math.round(top + line.y) / scale
      if (!lit[3] && !(run.meltAt > 0)) {
        // Only letters of our own fonts may be set by the browser in one go. It would turn words that read from the right round again, and
        // an emoji is wider at some sizes than it was measured: those go where they were placed.
        const words = pieces.join('')
        if (/^[\x00-\u017f]*$/.test(words)) { if (words) ctx.fillText(words, at[0] / scale, level) }
        else pieces.forEach((piece, i) => piece !== ' ' && ctx.fillText(piece, at[i] / scale, level))
        continue
      }
      // A light runs along it, or its end melts: letter by letter.
      pieces.forEach((piece, i) => {
        const x = at[i] / scale, wide = (i + 1 < at.length ? at[i + 1] / scale - x : ctx.measureText(piece).width)
        const k = lightAt(run, x + wide / 2 - run.x), ink = [0, 1, 2].map(c => Math.round(rgba[c] + (lit[c] - rgba[c]) * k))
        ctx.fillStyle = `rgba(${ink},${rgba[3] / 255 * leftAt(run, x + wide - run.x)})`
        ctx.fillText(piece, x, level)
      })
    }
  } finally {
    ctx.restore()
  }
}

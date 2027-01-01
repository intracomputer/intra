// The words of a frame: read from the wasm, set in lines, and put in the atlas the shader reads. The rules are those of
// `linux/text_linux.c`, with the browser's fonts in place of FreeType's.
import { STRIDE, RUN, CLIP, FACE, GLYPH, RUN_TRIM_CAP, RUN_BANDED, RUN_CLIP_INDEX, RUN_OVERLAY, NO_CLIP } from './abi.js'

const decoder = new TextDecoder('utf-8', { ignoreBOM: true })

export const FACES = {
  [FACE.regular]: '400 {s}px system-ui,sans-serif',
  [FACE.medium]: '500 {s}px system-ui,sans-serif',
  [FACE.semibold]: '600 {s}px system-ui,sans-serif',
  [FACE.bold]: '700 {s}px system-ui,sans-serif',
  [FACE.mono]: '400 {s}px ui-monospace,SFMono-Regular,Menlo,monospace',
  [FACE.light]: '300 {s}px system-ui,sans-serif',
  [FACE.tabularMono]: '400 {s}px ui-monospace,SFMono-Regular,Menlo,monospace',
}
const fontOf = (face, px) => (FACES[face] ?? FACES[0]).replace('{s}', String(px))

const finite = v => Number.isFinite(v) ? v : 0
const finiteNonNeg = v => Number.isFinite(v) && v > 0 ? v : 0
const clamp01 = v => Math.min(Math.max(v, 0), 1)

// Decodes an IEEE 754 binary16 word, preserving ±Infinity and NaN.
export function decodeHalf(word) {
  const sign = word & 0x8000 ? -1 : 1
  const exponent = (word >> 10) & 0x1f
  const frac = word & 0x03ff
  if (exponent === 0x1f) return frac ? NaN : sign * Infinity
  if (exponent === 0) return sign * frac * 2 ** -24
  return sign * (1024 + frac) * 2 ** (exponent - 25)
}

const wide = new Float32Array(1), bits = new Uint32Array(wide.buffer)
export function encodeHalf(value) {
  wide[0] = value
  const sign = bits[0] >>> 16 & 0x8000, size = bits[0] & 0x7fffffff
  if (size > 0x7f800000) return sign | 0x7e00
  if (size >= 0x477ff000) return sign | 0x7c00
  if (size < 0x38800000) return sign | Math.round(Math.abs(value) * 2 ** 24)
  const moved = size - (112 << 23)
  return sign | (moved + 0xfff + (moved >>> 13 & 1)) >>> 13
}

export const srgbToLinear = c => c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4

const NOTHING = () => ({ rect: [-1, -1, 0, 0], radii: null })

export function validCount(view, count, stride) {
  if (!ArrayBuffer.isView(view) || typeof count !== 'number' || !Number.isFinite(count) || count <= 0) return 0
  return Math.min(Math.floor(count), Math.floor(view.byteLength / stride))
}

export function sanitizeRadii(radii) {
  if (!radii) return null
  const all = [finiteNonNeg(radii[0]), finiteNonNeg(radii[1]), finiteNonNeg(radii[2]), finiteNonNeg(radii[3])]
  return all[0] > 0 || all[1] > 0 || all[2] > 0 || all[3] > 0 ? all : null
}

export function readClipSlot(clips, clipCount, slot) {
  if (!ArrayBuffer.isView(clips) || !Number.isInteger(slot) || slot < 0 || !(slot < clipCount) || (slot + 1) * STRIDE.clip > clips.byteLength) {
    return NOTHING()
  }
  const data = new DataView(clips.buffer, clips.byteOffset + slot * STRIDE.clip, STRIDE.clip)
  const four = at => [data.getFloat32(at, true), data.getFloat32(at + 4, true), data.getFloat32(at + 8, true), data.getFloat32(at + 12, true)]
  const rect = four(CLIP.rect), [x, y, w, h] = rect
  if (x === 0 && y === 0 && w === 0 && h === 0) return { rect, radii: null }
  if (!Number.isFinite(x) || !Number.isFinite(y) || !Number.isFinite(w) || !Number.isFinite(h) || !(w > 0 && h > 0)) return NOTHING()
  return { rect, radii: sanitizeRadii(four(CLIP.radii)) }
}

// The runs of the frame before, as they were in memory and as they were read. A screen that moves has the same ones a few points further on,
// one or two more at an edge: such a run is the same object again, put where it is now, with all that was made of it.
const NEAR = 64
export class Runs {
  constructor() { Object.assign(this, { raw: new Uint32Array(0), text: new Uint8Array(0), all: [] }) }
  read(buffer, r, nr, text, nt, clips = null, clipCount = 0) {
    if (!nr || !r) { this.all = []; return [] }
    const validClips = validCount(clips, clipCount, STRIDE.clip), size = STRIDE.run / 4
    const data = new DataView(buffer), bytes = new Uint8Array(buffer), raw = new Uint32Array(buffer, r, nr * size), words = new Uint8Array(buffer, text, nt)
    const had = this.all, was = this.raw, said = this.text, runs = [], slots = new Map()
    let next = 0
    for (let i = 0; i < nr; i++) {
      const p = r + i * STRIDE.run, at = i * size
      if (raw[at + RUN.byteOff / 4] + raw[at + RUN.byteLen / 4] > nt) throw Error('Invalid text range')
      const same = j => sameRun(raw, at, was, j * size) && sameWords(words, raw[at + RUN.byteOff / 4], said, was[j * size + RUN.byteOff / 4], raw[at + RUN.byteLen / 4])
      // It is the one after the last, or a few on; or, past rows that are others now, as far from the end as it was.
      let j = next
      const most = Math.min(had.length, next + NEAR)
      while (j < most && !same(j)) j++
      if (j >= most) { j = had.length - nr + i; if (!(j >= most && same(j))) j = -1 }
      if (j >= 0) next = j + 1
      const run = j >= 0 ? had[j] : readRun(data, bytes, p, text)
      // Many runs stand in one clip.
      const flags = bytes[p + RUN.align], banded = (flags & (RUN_BANDED | RUN_CLIP_INDEX)) === (RUN_BANDED | RUN_CLIP_INDEX)
      const slot = flags & RUN_CLIP_INDEX ? data.getUint32(p + RUN.clip, true) : NO_CLIP
      let cut
      if (!(flags & RUN_CLIP_INDEX)) cut = { rect: [0, 4, 8, 12].map(k => data.getFloat32(p + RUN.clip + k, true)), radii: null }
      else if (banded && slot === NO_CLIP) cut = { rect: [0, 0, 0, 0], radii: null }
      else {
        cut = slots.get(slot)
        if (!cut) slots.set(slot, cut = readClipSlot(clips, validClips, slot))
      }
      run.y = data.getFloat32(p + RUN.rect + 4, true)
      run.bounds = cut.rect
      run.radii = cut.radii
      run.slot = slot
      run.band = banded ? data.getUint32(p + RUN.clip + 4, true) & 0xff : 0
      runs.push(run)
    }
    this.all = runs
    if (was.length < raw.length) this.raw = new Uint32Array(raw.length * 2)
    this.raw.set(raw)
    if (said.length < nt) this.text = new Uint8Array(nt * 2)
    this.text.set(words)
    return runs
  }
}

/** The runs at `r`, each read anew. */
export const readRuns = (...at) => new Runs().read(...at)

// Two runs that differ in no more than where they stand from the top, their clip and where their words are kept.
function sameRun(a, i, b, j) {
  for (let k = 0; k < STRIDE.run / 4; k++) {
    if (a[i + k] !== b[j + k] && k !== RUN.rect / 4 + 1 && k !== RUN.byteOff / 4 && !(k >= RUN.clip / 4 && k < RUN.clip / 4 + 4)) return false
  }
  return true
}
function sameWords(a, i, b, j, length) {
  for (let k = 0; k < length; k++) if (a[i + k] !== b[j + k]) return false
  return true
}

function readRun(data, bytes, p, text) {
  const f32 = at => data.getFloat32(p + at, true), start = text + data.getUint32(p + RUN.byteOff, true)
  const red = bytes[p + RUN.rgba], green = bytes[p + RUN.rgba + 1], blue = bytes[p + RUN.rgba + 2], alpha = bytes[p + RUN.rgba + 3], flags = bytes[p + RUN.align]
  const bend = [f32(RUN.bend), f32(RUN.bend + 4), f32(RUN.bend + 8), f32(RUN.bend + 12)]
  return {
    x: f32(RUN.rect), y: 0, w: f32(RUN.rect + 8), h: f32(RUN.rect + 12), bounds: null, radii: null, slot: NO_CLIP, band: 0,
    shift: [finite(f32(RUN.shift)), finite(f32(RUN.shift + 4))],
    loose: clamp01(finite(decodeHalf(data.getUint16(p + RUN.loose, true)))),
    faint: clamp01(finite(decodeHalf(data.getUint16(p + RUN.faint, true)))),
    size: data.getUint16(p + RUN.sizeMilli, true) / 16,
    face: bytes[p + RUN.face],
    align: flags & 3,
    trim: (flags & RUN_TRIM_CAP) !== 0,
    overlay: (flags & RUN_OVERLAY) !== 0,
    linePt: f32(RUN.linePt),
    rgba: [red, green, blue, alpha],
    lit: [bytes[p + RUN.lit], bytes[p + RUN.lit + 1], bytes[p + RUN.lit + 2], bytes[p + RUN.lit + 3]],
    sheenAt: f32(RUN.sheenAt),
    sheenTail: f32(RUN.sheenTail),
    meltAt: f32(RUN.meltAt),
    bend: bend.every(Number.isFinite) && bend.some(v => v !== 0) ? bend : null,
    ink: `rgba(${red},${green},${blue},${alpha / 255})`,
    text: decoder.decode(bytes.subarray(start, start + data.getUint32(p + RUN.byteLen, true))),
    // What `placed` and `Glyphs` made of it.
    set: null, made: null,
  }
}

// How round a corner still is once its clip is cut `dx` and `dy` into it (`ui_clip_corner_eff` in ui_clips.h).
function cornerLeft(r, dx, dy) {
  if (!(r > 0.01) || dx >= r || dy >= r || (r - dx) ** 2 + (r - dy) ** 2 <= r * r) return 0
  return r - Math.max(dx, dy)
}

// The part of the page a run may paint: its own box where it is drawn, cut by its clip. Null for none.
export function runClip(run) {
  let { w, h, bend } = run
  let x = run.x + run.shift[0], y = run.y + run.shift[1]
  if (!Number.isFinite(x + y + w + h) || !(w > 1 && h > 1) || !(run.size > 0) || !run.text || run.rgba[3] === 0) return null
  if (bend) {
    const [a, b, c, d] = [1 + bend[0], bend[1], bend[2], 1 + bend[3]]
    const cx = x + (a * w + b * h) / 2, cy = y + (c * w + d * h) / 2
    ;[w, h] = [Math.abs(a) * w + Math.abs(b) * h, Math.abs(c) * w + Math.abs(d) * h]
    x = cx - w / 2
    y = cy - h / 2
  }
  const { bounds } = run, bx = bounds[0], by = bounds[1], bw = bounds[2], bh = bounds[3]
  const open = bx === 0 && by === 0 && bw === 0 && bh === 0
  // A field's line that scrolled in its own clip is drawn whole, and never cut short with an ellipsis.
  const scrolled = !open && run.shift[0] < 0 && bw > 0 && bh > 0 && bx >= run.x - 0.5 && bx + bw <= run.x + run.w + 0.5
  let radii = null
  if (!open) {
    if (!Number.isFinite(bx + by + bw + bh)) return null
    if (scrolled && !bend) w -= run.shift[0]
    const right = Math.min(x + w, bx + bw), bottom = Math.min(y + h, by + bh)
    x = Math.max(x, bx)
    y = Math.max(y, by)
    w = right - x
    h = bottom - y
    if (run.radii) {
      const l = x - bx, t = y - by, r = bx + bw - right, b = by + bh - bottom
      radii = [cornerLeft(run.radii[0], l, t), cornerLeft(run.radii[1], r, t), cornerLeft(run.radii[2], r, b), cornerLeft(run.radii[3], l, b)]
    }
  }
  return w > 0.5 && h > 0.5 ? { rect: [x, y, w, h], radii, scrolled } : null
}

// What is set by itself: one sign, or a word of a script whose letters join.
const JOINED = /[\u0590-\u08ff\u0900-\u0dff\u0e00-\u109f\u1780-\u18af\ufb1d-\ufdff\ufe70-\ufeff]+/u
const BETWEEN = new RegExp(`(${JOINED.source})`, 'u')
const signs = typeof Intl !== 'undefined' && Intl.Segmenter ? new Intl.Segmenter(undefined, { granularity: 'grapheme' }) : null
function split(text) {
  if (/^[\x00-\x7f]*$/.test(text)) return text.split('')
  const out = []
  for (const part of text.split(BETWEEN)) {
    if (JOINED.test(part)) out.push(part)
    else if (signs) for (const s of signs.segment(part)) out.push(s.segment)
    else out.push(...part)
  }
  return out
}

let ruler = null
const faces = new Map()
// A face for one pixel: its reach, its capitals' height, and the advance of each piece as it is asked for. Measured at
// 100 pixels, as `ui/webchat/web/boot.js` measures for the layout.
function measured(face) {
  const font = fontOf(face, 100)
  let m = faces.get(font)
  if (m) return m
  ruler ??= document.createElement('canvas').getContext('2d')
  ruler.font = font
  ruler.fontKerning = 'none'
  const line = ruler.measureText('Hg'), cap = ruler.measureText('H')
  m = { font, up: (line.fontBoundingBoxAscent ?? 80) / 100, down: (line.fontBoundingBoxDescent ?? 20) / 100, cap: (cap.actualBoundingBoxAscent ?? 0) / 100, wide: new Map() }
  faces.set(font, m)
  return m
}
function advance(m, piece) {
  let w = m.wide.get(piece)
  if (w === undefined) {
    ruler.font = m.font
    ruler.fontKerning = 'none'
    m.wide.set(piece, w = ruler.measureText(piece).width / 100)
  }
  return w
}

/** How wide `text` is in `face` for one point, set as `place` sets it. */
export function widthOf(face, text) {
  const m = measured(face)
  return split(text).reduce((n, piece) => n + advance(m, piece), 0)
}

const RIGHT = /[\u0590-\u08ff\ufb1d-\ufdff\ufe70-\ufeff]/, LETTER = /\p{L}/u, NUMBER = /\p{N}/u
/**
 * The pieces of one line from left to right: words of a script written from the right stand in that order (the Unicode bidirectional
 * algorithm for words, numbers and what is between them; a line begins on the side of its first word).
 */
export function visual(pieces) {
  if (!pieces.some(p => RIGHT.test(p))) return pieces
  const kinds = pieces.map(p => RIGHT.test(p) ? 'R' : LETTER.test(p) ? 'L' : NUMBER.test(p) ? 'N' : '')
  const base = kinds.find(k => k === 'R' || k === 'L') === 'R' ? 1 : 0
  const own = { R: 1, L: base * 2 }
  let strong = base ? 'R' : 'L'
  // A number goes from the left, inside the words of the side it is in.
  const levels = kinds.map(k => { if (k === 'R' || k === 'L') strong = k; return k === 'N' ? (strong === 'R' ? 2 : own.L) : own[k] })
  const side = i => kinds[i] === undefined ? (base ? 'R' : 'L') : kinds[i] === 'N' ? (levels[i] === 2 && (base || strong === 'R') ? 'R' : 'L') : kinds[i]
  for (let i = 0; i < pieces.length; i++) {
    if (kinds[i]) continue
    let end = i
    while (end < pieces.length && !kinds[end]) end++
    const [before, after] = [side(i - 1), side(end)]
    levels.fill(before === after ? own[before] : base, i, end)
    i = end - 1
  }
  const order = pieces.map((_, i) => i)
  for (let level = 2; level > 0; level--) {
    for (let i = 0; i < order.length; i++) {
      let end = i
      while (end < order.length && levels[order[end]] >= level) end++
      if (end > i) { order.splice(i, end - i, ...order.slice(i, end).reverse()); i = end }
    }
  }
  return order.map(i => pieces[i])
}

const MAX_LINES = 64
// A run's lines at rest, in device pixels: each its pieces, where each begins and the baseline. `emit_line` and
// `emit_wrapped` of text_linux.c.
export function place(run, scale, scrolled) {
  const m = measured(run.face), px = Math.max(run.size, 6) * scale
  const up = m.up * px, down = m.down * px, left = run.x * scale, room = run.w * scale
  const inset = w => run.align === 1 ? Math.max(room - w, 0) / 2 : run.align === 2 ? Math.max(room - w, 0) : 0
  const line = (pieces, wide, y) => {
    let x = left + inset(wide)
    pieces = visual(pieces)
    const at = pieces.map(p => { const here = x; x += advance(m, p) * px; return here })
    return { pieces, at, y }
  }
  const width = pieces => pieces.reduce((n, p) => n + advance(m, p) * px, 0)
  if (run.trim || run.h <= run.size * 2.2) {
    let pieces = split(run.text), wide = width(pieces)
    if (!scrolled && wide > (run.w + 1) * scale && run.w > 20) {
      const dots = advance(m, '…') * px
      let keep = 0
      wide = 0
      while (keep < pieces.length && wide + advance(m, pieces[keep]) * px <= room - dots) wide += advance(m, pieces[keep++]) * px
      pieces = [...pieces.slice(0, keep), '…']
      wide += dots
    }
    const tall = run.trim && m.cap > 0 ? m.cap * px : up - down
    return [line(pieces, wide, (run.y * scale + (run.h * scale + tall) / 2))]
  }
  const own = Number.isFinite(run.linePt) && run.linePt > 0 && run.linePt < 4096
  const pitch = own ? run.linePt * scale : up + down
  const below = own ? (pitch - up + down) / 2 - scale : down
  const bottom = (run.y + run.h) * scale
  let y = run.y * scale + (own ? (pitch + up - down) / 2 : pitch - down)
  const lines = []
  for (const words of run.text.split('\n')) {
    const all = split(words)
    let start = 0
    do {
      if (y + below > bottom + 0.5 || lines.length >= MAX_LINES) return lines
      let w = 0, i = start, gap = -1
      while (i < all.length) {
        const a = advance(m, all[i]) * px, space = all[i] === ' '
        // A space hangs over the edge. Half a pixel is the rounding of the box.
        if (space) gap = i
        if (w + a > room + 0.5 && i > start) { if (space) i++; break }
        w += a
        i++
      }
      let end = i, next = i
      if (gap > start && (i < all.length || gap === all.length - 1)) { end = gap; next = gap + 1 }
      const pieces = all.slice(start, end)
      lines.push(line(pieces, width(pieces), y))
      y += pitch
      start = next
    } while (start < all.length)
  }
  return lines
}

// The lines that are seen, kept for as long as they stand in one frame after another.
class Seen {
  constructor() { this.clear() }
  clear() { this.now = new Map(); this.last = new Map() }
  next() { this.last = this.now; this.now = new Map() }
  get(key) {
    let it = this.now.get(key)
    if (it === undefined && (it = this.last.get(key)) !== undefined) this.now.set(key, it)
    return it
  }
  set(key, it) { this.now.set(key, it); return it }
}

// All that says how a run's words are set, but for where: a list that moves sets none of its words again.
const setAs = (run, scale, scrolled) => `${run.face}|${run.size}|${run.w}|${run.h}|${run.align}|${run.trim}|${run.linePt}|${scale}|${scrolled}|${run.text}`
const lines = new Seen()
/** A frame begins: what the one before the last had set and the last had not is let go. */
export const nextWords = () => lines.next()
/** `place` from the run's own corner, set once: a run that is the same one still (`Runs`) has its lines, and the like of it finds them. */
export function placed(run, scale, scrolled) {
  if (run.set?.scale === scale && run.set.scrolled === scrolled) return run.set.lines
  const key = setAs(run, scale, scrolled)
  run.set = { scale, scrolled, lines: lines.get(key) ?? lines.set(key, place({ ...run, x: 0, y: 0 }, scale, scrolled)) }
  return run.set.lines
}

// How lit a letter is whose middle is at `mid`, and how much of one that ends at `end` has not melted: `light_glyphs` and
// `melt_glyphs`. In points from the run's left edge.
export function lightAt(run, mid) {
  if (!run.lit[3] || !Number.isFinite(run.sheenAt)) return 0
  const past = run.sheenAt - mid
  return Math.max(1 - Math.abs(past) / (past > 0 && run.sheenTail > 0 ? run.sheenTail : 14), 0)
}
export function leftAt(run, end) {
  return run.meltAt > 0 && Number.isFinite(run.meltAt) ? clamp01((run.meltAt - end) / 44) : 1
}

const LETTERS = 2048, COLOURS = 1024, BINS = 4, SHEET = 264

// One atlas: rows of shelves in the bytes of a square texture, and which of its rows are new.
class Shelves {
  constructor(side, deep) { Object.assign(this, { side, deep, bytes: new Uint8Array(side * side * deep) }); this.clear() }
  clear() { this.bytes.fill(0); this.x = this.y = 1; this.tall = 0; this.from = 0; this.to = this.side }
  take(w, h) {
    if (this.x + w + 1 >= this.side) { this.x = 1; this.y += this.tall + 1; this.tall = 0 }
    if (this.y + h + 1 >= this.side) return null
    const at = [this.x, this.y]
    this.x += w + 1
    this.tall = Math.max(this.tall, h)
    this.from = Math.min(this.from, at[1])
    this.to = Math.max(this.to, at[1] + h)
    return at
  }
}

// The words of a frame as glyph instances over two atlases: letters (one byte of coverage) and what has colours of its own
// (RGBA, encoded and premultiplied), as the browser's 2D canvas paints them.
export class Glyphs {
  constructor() {
    this.letters = new Shelves(LETTERS, 1)
    this.colours = new Shelves(COLOURS, 4)
    this.known = new Map()
    this.full = false
    // Which atlases they are: what was made with the ones before names other texels.
    this.turn = 0
    const sheet = document.createElement('canvas')
    sheet.width = sheet.height = SHEET
    this.pen = sheet.getContext('2d', { willReadFrequently: true })
  }

  // A glyph that did not fit starts both atlases over, but only between frames: what this one placed names their texels.
  begin() {
    nextWords()
    if (!this.full) return
    this.turn++
    this.letters.clear()
    this.colours.clear()
    this.known.clear()
    this.full = false
  }

  // Makes the letters of `lack` (key -> [piece, bin]), all of one font. They are drawn beside each other and read at once: a reading costs
  // about the same for one letter as for a line of them.
  cut(font, lack) {
    const { pen } = this, cells = []
    let x = 0, y = 0, tall = 0, wide = 0
    const clean = () => {
      pen.setTransform(1, 0, 0, 1, 0, 0)
      pen.clearRect(0, 0, SHEET, SHEET)
    }
    const read = () => {
      const { data } = pen.getImageData(0, 0, wide, y + tall)
      for (const cell of cells) this.keep(cell, data, wide)
      cells.length = x = y = tall = wide = 0
    }
    clean()
    pen.font = font
    pen.fontKerning = 'none'
    pen.textBaseline = 'alphabetic'
    pen.fillStyle = '#fff'
    for (const [key, [piece, bin]] of lack) {
      const m = pen.measureText(piece)
      const ox = Math.ceil(Math.max(m.actualBoundingBoxLeft, 0)) + 2, oy = Math.ceil(Math.max(m.actualBoundingBoxAscent, 0)) + 2
      const w = Math.min(ox + Math.ceil(Math.max(m.actualBoundingBoxRight, 0)) + 3, SHEET), h = Math.min(oy + Math.ceil(Math.max(m.actualBoundingBoxDescent, 0)) + 2, SHEET)
      if (x + w > SHEET) { y += tall; x = tall = 0 }
      if (y + h > SHEET) { read(); clean() }
      pen.fillText(piece, x + ox + bin / BINS, y + oy)
      cells.push({ key, x, y, w, h, ox, oy })
      x += w
      wide = Math.max(wide, x)
      tall = Math.max(tall, h)
    }
    read()
  }

  // Takes one letter from the sheet into its atlas.
  keep({ key, x: cx, y: cy, w, h, ox, oy }, data, wide) {
    let x0 = w, y0 = h, x1 = 0, y1 = 0, coloured = false
    for (let y = 0; y < h; y++) {
      for (let x = 0, i = ((cy + y) * wide + cx) * 4 + 3; x < w; x++, i += 4) {
        if (!data[i]) continue
        if (x < x0) x0 = x
        if (x >= x1) x1 = x + 1
        if (y < y0) y0 = y
        y1 = y + 1
        // White at half its alpha is still white, but for the rounding of what is nearly clear.
        if (data[i] > 64 && Math.min(data[i - 3], data[i - 2], data[i - 1]) < 240) coloured = true
      }
    }
    const glyph = { x: 0, y: 0, w: Math.max(x1 - x0, 0), h: Math.max(y1 - y0, 0), left: x0 - ox, top: y0 - oy, coloured }
    if (glyph.w > 0) {
      const shelf = coloured ? this.colours : this.letters, at = shelf.take(glyph.w, glyph.h)
      if (!at) { this.full = true; return }
      ;[glyph.x, glyph.y] = at
      for (let y = 0; y < glyph.h; y++) {
        for (let x = 0; x < glyph.w; x++) {
          const from = ((cy + y0 + y) * wide + cx + x0 + x) * 4, to = ((at[1] + y) * shelf.side + at[0] + x) * shelf.deep
          if (!coloured) shelf.bytes[to] = data[from + 3]
          else for (let c = 0; c < 4; c++) shelf.bytes[to + c] = c === 3 ? data[from + 3] : Math.round(data[from + c] * data[from + 3] / 255)
        }
      }
    }
    this.known.set(key, glyph)
  }

  // Adds a run's glyphs to `out` (`{ bytes, data, floats, ints, count, room(more) }`), cut by clip `slot`. What moved is only put elsewhere:
  // its glyphs are those of the last frame, but for where they stand and their clip.
  add(run, scale, scrolled, slot, out) {
    let { made } = run
    if (made?.of !== this || made.turn !== this.turn || made.scale !== scale || made.scrolled !== scrolled) {
      made = this.make(run, scale, placed(run, scale, scrolled))
      run.made = this.full ? null : Object.assign(made, { of: this, turn: this.turn, scale, scrolled })
    }
    const { count, bytes, at } = made
    if (!count) return
    out.room(count)
    out.bytes.set(bytes, out.count * STRIDE.glyph)
    const { floats, ints } = out, [sx, sy] = [run.shift[0] * scale, run.shift[1] * scale], loose = run.bend ? 0 : run.loose, top = run.y * scale
    const ox = run.x * scale + sx, oy = top + sy
    for (let i = 0, p = out.count * STRIDE.glyph / 4; i < count; i++, p += STRIDE.glyph / 4) {
      const y = top + at[4 * i + 2], level = Math.round(y)
      let gx = at[4 * i] + sx + loose * at[4 * i + 1], gy = level + at[4 * i + 3] + sy + loose * (y - level)
      if (run.bend) {
        const [dx, dy] = [gx - ox, gy - oy]
        gx += run.bend[0] * dx + run.bend[1] * dy
        gy += run.bend[2] * dx + run.bend[3] * dy
      }
      floats[p + GLYPH.pos / 4] = gx
      floats[p + GLYPH.pos / 4 + 1] = gy
      ints[p + GLYPH.clipIx / 4] = slot
    }
    out.count += count
  }

  // The glyphs of a run. `at` has four numbers of each: its left edge, what rounding took from it, its line's baseline from the run's top, and
  // its top edge from there.
  make(run, scale, lines) {
    const px = Math.max(run.size, 6) * scale, alpha = run.rgba[3] / 255, left = run.x * scale
    const ink = [0, 1, 2].map(c => srgbToLinear(run.rgba[c] / 255) * alpha), lit = [0, 1, 2].map(c => srgbToLinear(run.lit[c] / 255) * alpha)
    const room = lines.reduce((n, line) => n + line.pieces.length, 0)
    const bytes = new Uint8Array(room * STRIDE.glyph), data = new DataView(bytes.buffer), at = new Float64Array(4 * room)
    const font = fontOf(run.face, px), stand = [], lack = new Map()
    for (const { pieces, at: along, y } of lines) {
      for (let i = 0; i < pieces.length; i++) {
        if (pieces[i] === ' ') continue
        const x = left + along[i], whole = Math.floor(x), bin = Math.floor((x - whole) * BINS) & (BINS - 1), key = `${bin}${font}|${pieces[i]}`
        stand.push({ x, y, whole, bin, key })
        if (!this.known.has(key)) lack.set(key, [pieces[i], bin])
      }
    }
    if (lack.size) this.cut(font, lack)
    let count = 0
    for (const { x, y, whole, bin, key } of stand) {
      const g = this.known.get(key)
      if (!g || !g.w) continue
      const gx = whole + g.left
      const lightness = g.coloured ? 0 : lightAt(run, (gx + g.w / 2 - left) / scale), kept = leftAt(run, (gx + g.w - left) / scale)
      at.set([gx, x - whole - bin / BINS, y, g.top], 4 * count)
      const p = count++ * STRIDE.glyph
      const half = (to, v) => data.setUint16(p + to, encodeHalf(v), true)
      // An alpha below 0 asks for the texel's own colour.
      for (let c = 0; c < 3; c++) half(GLYPH.color + 2 * c, g.coloured ? 0 : (ink[c] + (lit[c] - ink[c]) * lightness) * kept)
      half(GLYPH.color + 6, g.coloured ? -alpha * (1 - run.faint) * kept : alpha * kept)
      const side = g.coloured ? COLOURS : LETTERS
      half(GLYPH.size, g.w)
      half(GLYPH.size + 2, g.h)
      half(GLYPH.uvPos, g.x / side)
      half(GLYPH.uvPos + 2, g.y / side)
      half(GLYPH.uvSize, g.w / side)
      half(GLYPH.uvSize + 2, g.h / side)
      for (let c = 0; c < 4; c++) half(GLYPH.bend + 2 * c, run.bend ? run.bend[c] : 0)
    }
    return { count, bytes: bytes.subarray(0, count * STRIDE.glyph), at }
  }
}

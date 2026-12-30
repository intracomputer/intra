// What this page gives the wasm before its first frame: the kit's fonts, how wide each letter is in them, and the
// made-up hub. All else is `ui.web`'s own host.
import { start } from './host.js'
import { FACES } from './text.js'

// The kit's font slots (ui/kit/theme.blood, `fonts`): slot, file, weight.
const KIT = [
  [16, 'HostGrotesk', 400], [17, 'HostGrotesk', 500], [18, 'HostGrotesk', 600],
  [19, 'CommitMono-400', 400], [20, 'CommitMono-500', 500], [21, 'Icons', 400], [22, 'Keys', 400],
  [23, 'Heads', 400], [24, 'Heads', 500], [25, 'Heads', 600], [26, 'Phosphor', 400],
]
// ui/webchat/measure.blood reads a table in this order.
const RANGES = [[0, 0x300], [0x2000, 0x2400]]
const LENGTH = 2 + RANGES.reduce((n, [from, to]) => n + to - from, 0)

async function fonts() {
  await Promise.all([...new Set(KIT.map(([, file]) => file))].map(async file => {
    const face = new FontFace(`kit-${file}`, `url(fonts/${file}.ttf)`, { weight: '100 900' })
    document.fonts.add(await face.load())
  }))
  for (const [slot, file, weight] of KIT) FACES[slot] = `${weight} {s}px "kit-${file}"`
}

function advances(face) {
  const ctx = document.createElement('canvas').getContext('2d')
  ctx.font = FACES[face].replace('{s}', '100')
  ctx.fontKerning = 'none'
  const table = new Float32Array(LENGTH)
  const line = ctx.measureText('Hg')
  table[0] = line.fontBoundingBoxAscent / 100
  table[1] = line.fontBoundingBoxDescent / 100
  let at = 2
  for (const [from, to] of RANGES) {
    for (let c = from; c < to; c++) table[at++] = c < 32 ? 0 : ctx.measureText(String.fromCodePoint(c)).width / 100
  }
  return table
}

// The made-up data's own day, so its threads are as recent as the story has them.
const CLOCK = '2026-12-15T10:05:00Z'

const ready = Promise.all([fonts(), fetch('hub.json').then(r => r.arrayBuffer())])

// `window.js` calls this once, with the open surface and a way to lend bytes to the wasm.
async function boot({ exports: wasm, handle, lend }) {
  const [, hub] = await ready
  for (const face of Object.keys(FACES).map(Number)) {
    const table = advances(face)
    lend(table, (ptr, length) => wasm.webchat_widths(handle, face, ptr, length / 4))
  }
  wasm.webchat_dark(handle, dark.matches)
  Object.assign(app, own(wasm, handle, lend))
  if (!lend(new Uint8Array(hub), (ptr, length) => wasm.webchat_open(handle, BigInt(Date.parse(CLOCK)), ptr, length))) {
    throw Error('The made-up hub did not load')
  }
}

// What the page and its application tell each other beside frames and presses (ui/webchat/main.blood, "The page's own").
const app = {}
const dark = matchMedia('(prefers-color-scheme: dark)')
const encode = new TextEncoder(), decode = new TextDecoder()

function own(wasm, handle, lend) {
  const AT = 40
  const words = wasm.blood_alloc(AT, 16) >>> 0
  // Bytes the wasm has for the page: it says how many, then fills as many.
  const take = read => {
    const size = read(words, 0)
    if (!size) return ''
    const at = wasm.blood_alloc(size, 16) >>> 0
    try {
      read(at, size)
      return decode.decode(new Uint8Array(wasm.memory.buffer, at, size))
    } finally { wasm.blood_free(at, size) }
  }
  let top = 0, foot = 0, pushed = 0, leaving = false
  // The browser's Back takes the top screen away: each has an entry of its own in the history.
  const follow = () => {
    if (leaving) return
    const depth = wasm.webchat_depth(handle)
    if (pushed > depth) { leaving = true; history.go(depth - pushed); return }
    while (pushed < depth) history.pushState({ screens: ++pushed }, '')
  }
  addEventListener('popstate', e => {
    const to = e.state?.screens ?? 0
    if (leaving) { leaving = false; pushed = to; follow(); return }
    for (; pushed > to; pushed--) wasm.webchat_back(handle)
    if (pushed < to) pushed = to
    app.step()
  })
  return {
    words: (x, y) => wasm.webchat_under(handle, x, y) === 1,
    drag: (x, y, dx, dy, pulls) => !!wasm.webchat_drag(handle, x, y, dx, dy, pulls ? 1 : 0),
    write: (op, anchor, caret, text) => lend(encode.encode(text), (ptr, length) => wasm.webchat_write(handle, op, anchor, caret, ptr, length)),
    written() {
      if (!wasm.webchat_written(handle, words, AT / 4)) return null
      const v = new Uint32Array(wasm.memory.buffer, words, AT / 4)
      const [rect, anchor, caret, hidden] = [[...v.subarray(2, 6)].map(n => n / 16), v[6], v[7], v[9] === 1]
      return { rect, anchor, caret, hidden, text: v[8] ? take((ptr, cap) => wasm.webchat_written_text(handle, ptr, cap)) : '' }
    },
    after() {
      follow()
      if (wasm.webchat_clip(handle, words, 0)) navigator.clipboard?.writeText(take((ptr, cap) => wasm.webchat_clip(handle, ptr, cap))).catch(() => {})
      if (wasm.webchat_pastes(handle) && !app.pasting) {
        app.pasting = true
        Promise.resolve(navigator.clipboard?.readText()).catch(() => '').then(text => {
          app.pasting = false
          lend(encode.encode(text ?? ''), (ptr, length) => wasm.webchat_paste(handle, ptr, length))
          app.step()
        })
      }
    },
    dark(on) { wasm.webchat_dark(handle, on ? 1 : 0); app.step() },
    insets(t, f) { if (t === top && f === foot) return; top = t; foot = f; wasm.webchat_insets(handle, t, f); app.step() },
  }
}

// The surface is what the keyboard leaves of the screen. Under it there is no home bar.
function fit() {
  const surface = document.getElementById('surface'), view = window.visualViewport
  const safe = getComputedStyle(document.getElementById('safe'))
  const typing = !!view && innerHeight - view.height > 100
  if (view) {
    surface.style.height = `${view.height}px`
    surface.style.transform = view.offsetTop ? `translateY(${view.offsetTop}px)` : ''
  }
  app.insets(parseFloat(safe.paddingTop) || 0, typing ? 0 : parseFloat(safe.paddingBottom) || 0)
}

start({ boot, app }).then(page => {
  app.step = page.step
  fit()
  for (const kind of ['resize', 'scroll']) window.visualViewport?.addEventListener(kind, fit)
  addEventListener('resize', fit)
  dark.addEventListener('change', e => app.dark(e.matches))
  document.documentElement.dataset.ready = '1'
}).catch(err => {
  const at = document.getElementById('error')
  at.hidden = false
  at.textContent = err.message
  console.error(err)
})

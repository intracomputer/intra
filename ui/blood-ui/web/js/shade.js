// The boxes a shader of the app draws (`ui.Shade`), for both painters: WebGL paints each into a cell of one canvas, which they lay in the box's
// place as a picture. The shaders are the app's own, put in the page's words as it is built: `shades.js`, by scripts/lib/page-shade.mjs.
import { QUAD, STRIDE } from './abi.js'
import { decodeHalf } from './text.js'

const BASE = 64
// How sharp they are at most: more would cost a phone more than it shows.
const SHARPEST = 2
// The canvas they stand in, and what it grows to when they need more. One larger than that is painted with fewer points.
const SIDE = 1024, MOST = 2048

export const isShade = kind => kind >= BASE

// `again` asks for a frame once a shader is ready, or what drew them is back.
export function shades(again) {
  let gl = null, ways = new Map(), cells = [], lost = false, side = SIDE
  const canvas = () => gl.canvas
  const begin = () => {
    const at = document.createElement('canvas')
    at.width = at.height = side
    gl = at.getContext('webgl2', { alpha: true, premultipliedAlpha: false, preserveDrawingBuffer: true, antialias: false, depth: false, powerPreference: 'low-power' })
    if (!gl) { lost = true; return }
    at.addEventListener('webglcontextlost', e => { e.preventDefault(); lost = true; ways = new Map(); cells = [] })
    at.addEventListener('webglcontextrestored', () => { lost = false; again() })
    gl.getExtension('KHR_parallel_shader_compile')
  }
  // The program of `slot`: null until it is ready, and for good where the browser can't make it.
  const way = slot => {
    if (ways.has(slot)) return ways.get(slot)
    ways.set(slot, null)
    const mine = ways
    make(slot).then(made => { if (mine === ways) { ways.set(slot, made); again() } }, err => { if (!lost) console.error(`The page can't draw shader ${slot}:`, err.message) })
    return null
  }
  const make = async slot => {
    const all = (await import('./shades.js')).default
    if (!all[slot]) throw Error('it has no form for a page')
    if (lost) throw Error('the graphics were taken away')
    const { code, lists } = all[slot], program = gl.createProgram()
    const add = (type, source) => { const s = gl.createShader(type); gl.shaderSource(s, source); gl.compileShader(s); gl.attachShader(program, s); return s }
    add(gl.VERTEX_SHADER, '#version 300 es\nvoid main() { gl_Position = vec4(gl_VertexID == 1 ? 3.0 : -1.0, gl_VertexID == 2 ? 3.0 : -1.0, 0.0, 1.0); }')
    const part = add(gl.FRAGMENT_SHADER, code)
    gl.linkProgram(program)
    // The browser makes it beside the page where it can: to ask for it before it is done would hold the page up.
    const beside = gl.getExtension('KHR_parallel_shader_compile')
    while (beside && !lost && !gl.getProgramParameter(program, beside.COMPLETION_STATUS_KHR)) await new Promise(done => setTimeout(done, 30))
    if (lost) throw Error('the graphics were taken away')
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) throw Error(gl.getShaderInfoLog(part) || gl.getProgramInfoLog(program))
    gl.useProgram(program)
    const long = Object.entries(lists).map(([name, all], i) => { gl.uniform1i(gl.getUniformLocation(program, `${name}_AT`), i); return listed(all) })
    return { program, long, at: Object.fromEntries(['values', 'size', 'corner', 'scale', 'time'].map(name => [name, gl.getUniformLocation(program, name)])) }
  }
  // A long list of whole numbers, 64 in a row.
  const listed = all => {
    const rows = Math.ceil(all.length / 64), data = new Uint32Array(rows * 64), texture = gl.createTexture()
    data.set(all)
    gl.bindTexture(gl.TEXTURE_2D, texture)
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.R32UI, 64, rows, 0, gl.RED_INTEGER, gl.UNSIGNED_INT, data)
    for (const is of [gl.TEXTURE_MIN_FILTER, gl.TEXTURE_MAG_FILTER]) gl.texParameteri(gl.TEXTURE_2D, is, gl.NEAREST)
    return texture
  }

  // Paints those of `quads` (a DataView of `count`) that changed since the last frame. Answers the canvas, whether anything in it did, and where
  // each stands in it, from 0 to 1, by its place among them.
  return function paint(quads, count, scale) {
    const where = new Map()
    let fresh = false, x = 0, y = 0, low = 0
    for (let i = 0, n = 0; i < count; i++) {
      const p = i * STRIDE.quad, kind = quads.getUint32(p + QUAD.kind, true)
      if (!isShade(kind)) continue
      if (!gl && !lost) begin()
      if (lost) break
      const [w, h] = [8, 12].map(k => quads.getFloat32(p + QUAD.rect + k, true)), sharp = Math.min(scale, SHARPEST, MOST / w, MOST / h)
      const [cw, ch] = [w, h].map(side => Math.ceil(side * sharp))
      const made = way(kind - BASE)
      if (!(cw > 0 && ch > 0)) continue
      if (!made) continue
      if (x + cw > side) { x = 0; y += low; low = 0 }
      if (cw > side || y + ch > side) {
        if (side === MOST) break
        gl.canvas.width = gl.canvas.height = side = MOST
        cells = []
        return paint(quads, count, scale)
      }
      const half = (from, to) => { const all = []; for (let k = from; k < to; k += 2) all.push(decodeHalf(quads.getUint16(p + k, true))); return all }
      const values = [QUAD.radii, QUAD.border, QUAD.fill, QUAD.secondInk].flatMap(from => half(from, from + 8))
      const [high, step, fps] = half(QUAD.shadow, QUAD.shadow + 6)
      const says = [kind, x, y, w, h, sharp, high, step, fps, ...values].join()
      if (cells[n] !== says) {
        gl.viewport(x, side - y - ch, cw, ch)
        gl.useProgram(made.program)
        made.long.forEach((texture, i) => { gl.activeTexture(gl.TEXTURE0 + i); gl.bindTexture(gl.TEXTURE_2D, texture) })
        gl.uniform4fv(made.at.values, values)
        gl.uniform2f(made.at.size, w, h)
        gl.uniform2f(made.at.corner, x, side - y)
        gl.uniform1f(made.at.scale, sharp)
        gl.uniform1f(made.at.time, fps > 0 ? (high * 256 + step) / fps : 0)
        gl.drawArrays(gl.TRIANGLES, 0, 3)
        cells[n] = says
        fresh = true
      }
      n++
      where.set(i, [x / side, y / side, (x + w * sharp) / side, (y + h * sharp) / side])
      x += cw
      low = Math.max(low, ch)
    }
    return where.size ? { canvas: canvas(), fresh, where, tall: y + low } : null
  }
}

// Ours, not upstream's: a finger on the surface. It scrolls what is under it one to one, coasts and stops at an end; a tap is a press only
// where it did not scroll; held still it is the right button on a row, and picks words in a text; from the left edge, or on a grip, it drags.
const SLOP = 8            // points a finger may wander and still tap
const HOLD_MS = 450
const EDGE = 16           // `EDGE_W` of ui/shell/phone.blood: from here a sideways move is a drag

// A list coasts as a page does in Chrome on Android, by Chromium's own rules (ui/events: mobile_scroller.cc, fling_booster.cc,
// velocity_tracker.cc). A point is Android's dp; a speed is points a second.
const HORIZON_MS = 100    // of the way before it let go, what tells the speed
const SEEN = 20           // and at most so many places of it
const STOOD_MS = 40       // a gap this long between two places: it stood there, and what came before tells nothing
const RESTED_MS = 80      // still this long before it let go: nothing coasts
const SLOWEST = 50, FASTEST = 8000
// A flick on a list that still coasts the same way goes on from it: both have to be fast, and the finger may not dawdle.
const ADDS = 350, KEEPS = 150, SOON_MS = 50
const RATE = Math.log(0.78) / Math.log(0.9), INFLEXION = 0.35
const FRICTION = 0.015 * 9.80665 * 39.37 * 160 * 0.84

// Android's spline: how far of its way a fling is at each hundredth of its time.
const SPLINE = Array.from({ length: 101 }, (_, i) => {
  if (i === 100) return 1
  let low = 0, high = 1
  for (let n = 0; n < 30; n++) {
    const s = (low + high) / 2
    if (3 * s * (1 - s) * ((1 - s) * 0.5 * INFLEXION + s * INFLEXION) + s ** 3 > i / 100) high = s; else low = s
  }
  return 3 * low * (1 - low) * ((1 - low) * 0.5 + low) + low ** 3
})

/** Where a fling that starts at `speed` is after `ms`: how far, how fast then, and whether it is there. */
export function fling(speed, ms) {
  const slows = Math.log(INFLEXION * speed / FRICTION)
  const whole = 1000 * Math.exp(slows / (RATE - 1)), far = FRICTION * Math.exp(RATE / (RATE - 1) * slows)
  const u = Math.max(ms, 0) / whole * 100, i = Math.floor(u)
  if (i >= 100) return { far, now: 0, done: true }
  const step = SPLINE[i + 1] - SPLINE[i], at = far * (SPLINE[i] + (u - i) * step)
  return { far: at, now: step * 100 * far / whole * 1000, done: far - at < 0.1 }
}

// The finger's speed along `axis` as it let go: a curve of second order through the places it was last at (least squares).
function speedOf(trail, axis) {
  const last = trail[trail.length - 1]
  let n = 0, t1 = 0, t2 = 0, t3 = 0, t4 = 0, p0 = 0, p1 = 0, p2 = 0, after = last.t
  for (let i = trail.length - 1; i >= 0 && n < SEEN; i--) {
    const one = trail[i]
    if (last.t - one.t > HORIZON_MS || after - one.t >= STOOD_MS) break
    after = one.t
    const t = (one.t - last.t) / 1000, p = one[axis] - last[axis]
    n++; t1 += t; t2 += t * t; t3 += t ** 3; t4 += t ** 4; p0 += p; p1 += t * p; p2 += t * t * p
  }
  const a = t2 * t4 - t3 * t3, b = t1 * t4 - t2 * t3, c = t1 * t3 - t2 * t2
  const whole = n * a - t1 * b + t2 * c
  if (n > 2 && Math.abs(whole) > 1e-18) return (-p0 * b + p1 * (n * t4 - t2 * t2) - p2 * (n * t3 - t1 * t2)) / whole
  const line = n * t2 - t1 * t1
  return line > 0 ? (n * p1 - t1 * p0) / line : 0
}

// `down`, `move`, `up`, `cancel` press the surface; `held` is the right button there. `drag(x, y, dx, dy, pulls)` scrolls and says whether
// anything moved. `next(step)` calls it before the next frame is drawn. `words(x, y)`: whether words that can be picked are there; `grip(x, y)`: whether what is there is drawn along.
export function bindTouch({ down, move, up, cancel, held, drag, next, words, grip }) {
  let finger = null, coast = null, holding = 0

  const still = () => {
    const was = coast
    coast = null
    return was
  }
  const release = () => { clearTimeout(holding); finger = null }

  // Whether the flick under way may still add to the coast it caught. `by`: how far it went since the place before.
  function adds(f, t, by) {
    const on = f.on
    if (!on) return
    if (t > on.until || by * on.from <= 0 || (on.seen !== null && t - on.seen >= 1 && Math.abs(by) * 1000 / (t - on.seen) < KEEPS)) f.on = null
    else { on.until = t + SOON_MS; on.seen = t }
  }

  function lets(f, t) {
    // It rested before it let go.
    if (t - f.trail[f.trail.length - 1].t >= RESTED_MS) return
    const axis = f.across ? 'x' : 'y'
    let v = Math.max(-FASTEST, Math.min(FASTEST, speedOf(f.trail, axis)))
    if (Math.abs(v) < SLOWEST) return
    const on = f.on
    if (on && t <= on.until && on.across === f.across && v * on.from > 0 && Math.abs(v) >= ADDS && Math.abs(on.now) >= ADDS) v += on.from
    const sign = Math.sign(v), by = (points, pulls) => drag(f.x0, f.y0, f.across ? -points : 0, f.across ? 0 : -points, pulls)
    const mine = coast = { across: f.across, from: v, now: v }
    let went = 0
    // Where it is follows from the time since it let go alone, so a late frame lands where an early one would have.
    const step = at => {
      if (coast !== mine) return
      const to = fling(Math.abs(v), at - t)
      mine.now = sign * to.now
      if (Math.abs(to.far - went) >= 0.1) {
        if (!by(sign * (to.far - went), false)) {
          // What is left of its speed runs into the end, and springs back.
          coast = null
          if (!f.across) by(mine.now * 0.03, true)
          return
        }
        went = to.far
      }
      if (to.done) coast = null
      else next(step)
    }
    next(step)
  }

  function rests() {
    const f = finger
    if (!f || f.what !== 'rests') return
    if (words(f.x, f.y)) {
      // The second press of two takes the word, and what follows goes on from it.
      f.what = 'picks'
      down(f.x, f.y); up(f.x, f.y); down(f.x, f.y)
    } else {
      f.what = 'done'
      held(f.x, f.y)
    }
    navigator.vibrate?.(8)
  }

  return {
    get busy() { return finger !== null },
    down(id, x, y, t) {
      if (finger) { if (finger.what === 'drags' || finger.what === 'picks') cancel(); release(); return }
      const caught = still()
      const on = caught && { ...caught, until: t + SOON_MS, seen: null }
      finger = { id, x0: x, y0: y, x, y, what: caught ? 'caught' : 'rests', across: false, trail: [{ t, x, y }], on }
      if (!caught) holding = setTimeout(rests, HOLD_MS)
    },
    // `between`: the places the finger was at since the last call, which the browser hands on in one go.
    move(id, x, y, t, between = []) {
      const f = finger
      if (!f || f.id !== id) return
      if (f.what === 'picks' || f.what === 'drags') { f.x = x; f.y = y; move(x, y); return }
      if (f.what === 'done') return
      f.trail.push(...between, { t, x, y })
      if (f.trail.length > 64) f.trail.splice(0, f.trail.length - 64)
      if (f.what === 'rests' || f.what === 'caught') {
        const [ax, ay] = [Math.abs(x - f.x0), Math.abs(y - f.y0)]
        if (Math.max(ax, ay) <= SLOP) return
        clearTimeout(holding)
        f.across = ax > ay
        if ((f.across && f.x0 < EDGE && x > f.x0) || grip(f.x0, f.y0)) { f.what = 'drags'; f.x = x; f.y = y; down(f.x0, f.y0); move(x, y); return }
        f.what = 'scrolls'
        // The way it wandered before it counted is not made up for: that would be a jump. The rest of this move is.
        f.x = f.across ? f.x0 + Math.sign(x - f.x0) * SLOP : x
        f.y = f.across ? y : f.y0 + Math.sign(y - f.y0) * SLOP
      }
      const [dx, dy] = [x - f.x, y - f.y]
      f.x = x; f.y = y
      // Each place by its own time: a slow frame hands on several at once, and the last alone would look like a finger that dawdled.
      const axis = f.across ? 'x' : 'y'
      let before = axis === 'x' ? f.x - dx : f.y - dy
      for (const one of [...between, { t, x, y }]) {
        const by = one[axis] - before
        if (!by || Math.abs(one[axis] - f[axis + '0']) <= SLOP) continue
        adds(f, one.t, by)
        before = one[axis]
      }
      drag(f.x0, f.y0, f.across ? -dx : 0, f.across ? 0 : -dy, true)
    },
    up(id, x, y, t) {
      const f = finger
      if (!f || f.id !== id) return
      release()
      if (f.what === 'rests') { down(x, y); up(x, y) }
      else if (f.what === 'drags') up(x, y)
      else if (f.what === 'picks') { up(x, y); held(x, y) }
      else if (f.what === 'scrolls') lets(f, t)
    },
    cancel(id) {
      const f = finger
      if (!f || f.id !== id) return
      release()
      if (f.what === 'drags' || f.what === 'picks') cancel()
    },
    stop() { still(); release() },
  }
}

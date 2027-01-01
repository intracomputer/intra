// Ours, not upstream's: a finger on the surface. It scrolls what is under it one to one, coasts and stops at an end; a tap is a press only
// where it did not scroll; held still it is the right button on a row, and picks words in a text; from the left edge, or on a grip, it drags.
const SLOP = 8            // points a finger may wander and still tap
const HOLD_MS = 450
const EDGE = 16           // `EDGE_W` of ui/shell/phone.blood: from here a sideways move is a drag
const KEEPS = 0.998       // of the speed after each millisecond, as iOS has it
const SLOWEST = 0.03      // points a millisecond: slower is still
const LOOKS_BACK_MS = 100 // how much of the way before it let go tells the speed

// `down`, `move`, `up`, `cancel` press the surface; `held` is the right button there. `drag(x, y, dx, dy, pulls)` scrolls and says whether
// anything moved. `next(step)` calls it before the next frame is drawn. `words(x, y)`: whether words that can be picked are there; `grip(x, y)`: whether what is there is drawn along.
export function bindTouch({ down, move, up, cancel, held, drag, next, words, grip }) {
  let finger = null, coast = null, holding = 0

  const still = () => {
    const was = coast !== null
    coast = null
    return was
  }
  const release = () => { clearTimeout(holding); finger = null }

  function fling(f, now) {
    const to = f.trail[f.trail.length - 1]
    // It rested before it let go.
    if (now - to.t > LOOKS_BACK_MS) return
    // Between two places it was told at, never the last against itself: a slow phone tells them further apart than this looks back.
    const from = f.trail.find((p, i) => to.t - p.t <= LOOKS_BACK_MS || i === f.trail.length - 2)
    const ms = to.t - from.t
    if (ms <= 0) return
    let vx = f.across ? (to.x - from.x) / ms : 0, vy = f.across ? 0 : (to.y - from.y) / ms
    let last = now
    const step = at => {
      if (coast !== step) return
      coast = null
      const dt = Math.min(Math.max(at - last, 1), 64)
      last = at
      const kept = KEEPS ** dt
      // The way it goes while it slows down, whatever the frame's length.
      const way = (1 - kept) / -Math.log(KEEPS)
      const moved = drag(f.x0, f.y0, -vx * way, -vy * way, false)
      vx *= kept; vy *= kept
      if (!moved) {
        // What is left of its speed runs into the end, and springs back.
        if (vy) drag(f.x0, f.y0, 0, -vy * 30, true)
        return
      }
      if (Math.hypot(vx, vy) > SLOWEST) next(coast = step)
    }
    if (Math.hypot(vx, vy) > SLOWEST) next(coast = step)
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
      finger = { id, x0: x, y0: y, x, y, what: caught ? 'caught' : 'rests', across: false, trail: [{ t, x, y }] }
      if (!caught) holding = setTimeout(rests, HOLD_MS)
    },
    move(id, x, y, t) {
      const f = finger
      if (!f || f.id !== id) return
      const [dx, dy] = [x - f.x, y - f.y]
      if (f.what === 'picks' || f.what === 'drags') { f.x = x; f.y = y; move(x, y); return }
      if (f.what === 'rests' || f.what === 'caught') {
        const [ax, ay] = [Math.abs(x - f.x0), Math.abs(y - f.y0)]
        if (Math.max(ax, ay) < SLOP) return
        clearTimeout(holding)
        f.across = ax > ay
        if ((f.across && f.x0 < EDGE && x > f.x0) || grip(f.x0, f.y0)) { f.what = 'drags'; f.x = x; f.y = y; down(f.x0, f.y0); move(x, y); return }
        // The way it wandered before it counted is not made up for: that would be a jump.
        f.what = 'scrolls'; f.x = x; f.y = y; f.trail.push({ t, x, y })
        return
      }
      if (f.what !== 'scrolls') return
      f.x = x; f.y = y
      f.trail.push({ t, x, y })
      if (f.trail.length > 32) f.trail.shift()
      drag(f.x0, f.y0, f.across ? -dx : 0, f.across ? 0 : -dy, true)
    },
    up(id, x, y, t) {
      const f = finger
      if (!f || f.id !== id) return
      release()
      if (f.what === 'rests') { down(x, y); up(x, y) }
      else if (f.what === 'drags') up(x, y)
      else if (f.what === 'picks') { up(x, y); held(x, y) }
      else if (f.what === 'scrolls') fling(f, t)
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

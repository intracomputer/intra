// DOM selection is UTF-16, Blood uses UTF-8. Keep native clipboard, drag
// selection, autocorrect and preedit. Only the committed range mutates Blood.
import { EDIT_OP } from './abi.js'

const encode = new TextEncoder()
const decode = new TextDecoder('utf-8', { ignoreBOM: true })
const segmenter = typeof Intl !== 'undefined' && typeof Intl.Segmenter === 'function'
  ? new Intl.Segmenter('und', { granularity: 'grapheme' })
  : null
const bytesTo = (s, n) => encode.encode(s.slice(0, n)).length
const unitsTo = (s, n) => decode.decode(encode.encode(s).subarray(0, n)).length

function graphemes(s) {
  return [...segmenter.segment(s)].map(x => x.segment)
}

// Computes a UTF-8 byte splice `[startByte, endByte) -> replacement` aligned to
// whole grapheme clusters so Blood's boundary snapping never truncates a shared base
// scalar or emoji. Falls back to full-string replacement without `Intl.Segmenter`.
function diffGraphemes(prev, next) {
  if (!segmenter) return [0, encode.encode(prev).length, next]
  const prevG = graphemes(prev)
  const nextG = graphemes(next)
  const minLen = Math.min(prevG.length, nextG.length)
  let start = 0
  while (start < minLen && prevG[start] === nextG[start]) start++
  let suffix = 0
  const maxSuffix = minLen - start
  while (suffix < maxSuffix && prevG[prevG.length - 1 - suffix] === nextG[nextG.length - 1 - suffix]) suffix++
  const left = prevG.length - suffix
  const right = nextG.length - suffix
  const startByte = encode.encode(prevG.slice(0, start).join('')).length
  const endByte = encode.encode(prevG.slice(0, left).join('')).length
  return [startByte, endByte, nextG.slice(start, right).join('')]
}

// No browser calls an `oncompositionstart` that is set on an element: it has to be listened for.
const hearComposition = b => {
  for (const kind of ['compositionstart', 'compositionend']) b.addEventListener?.(kind, e => b[`on${kind}`]?.(e))
}

export function bindEditor(b, id, commit, onCompositionSettled = null) {
  let composing = false, canceledComposition = false, reparenting = false, current = '', anchor = 0, caret = 0, rev = 0n
  let pendingSync = null
  hearComposition(b)
  b.autocomplete = 'off'
  b.spellcheck = false
  b.isComposing = () => composing
  b.setReparenting = v => { reparenting = !!v }
  const cancelComposition = (notify = true) => {
    if (!composing) return
    composing = false
    canceledComposition = true
    if (pendingSync) flushPending(false)
    else if (b.value !== current) b.value = current
    if (notify) onCompositionSettled?.()
  }
  b.cancelComposition = cancelComposition
  const range = () => {
    const a = bytesTo(current, b.selectionStart), z = bytesTo(current, b.selectionEnd)
    return b.selectionDirection === 'backward' ? [z, a] : [a, z]
  }
  const edit = (op, text = '') => commit(id, op, ...range(), text, rev)
  const isCompInput = e => !!e && (e.isComposing === true ||
    e.inputType === 'insertCompositionText' || e.inputType === 'deleteCompositionText' ||
    e.inputType === 'insertFromComposition' || e.inputType === 'deleteByComposition')
  const applySync = (value, focused, nextRev, nextAnchor, nextCaret, updateSelection = true) => {
    current = value
    if (b.value !== current) b.value = current
    rev = nextRev
    if (!focused) return
    anchor = nextAnchor
    caret = nextCaret
    if (!updateSelection || b.readOnly) return
    const a = unitsTo(current, anchor), z = unitsTo(current, caret)
    if (b.selectionStart !== Math.min(a, z) || b.selectionEnd !== Math.max(a, z) ||
        (a !== z && (b.selectionDirection === 'backward') !== (a > z))) {
      b.setSelectionRange(Math.min(a, z), Math.max(a, z), a > z ? 'backward' : 'forward')
    }
  }
  const flushPending = (updateSelection = true) => {
    if (!pendingSync) return
    const snap = pendingSync
    pendingSync = null
    applySync(snap.value, snap.focused, snap.rev, snap.anchor, snap.caret, updateSelection)
  }
  const select = () => {
    if (b.readOnly || composing || reparenting || document.activeElement !== b || current !== b.value) return
    const [a, z] = range()
    if (a !== anchor || z !== caret) commit(id, EDIT_OP.select, a, z, '', rev)
  }
  b.onselect = b.onselectionchange = select
  b.onkeydown = e => {
    if (b.readOnly || e.isComposing || composing || e.altKey || !(e.metaKey || e.ctrlKey)) return
    const key = e.key.toLowerCase()
    if (key === 'z' || key === 'y') {
      canceledComposition = false
      e.preventDefault()
      edit(key === 'y' || e.shiftKey ? EDIT_OP.redo : EDIT_OP.undo)
    }
  }
  b.onbeforeinput = e => {
    if (b.readOnly || composing || e.isComposing) return
    if (!isCompInput(e)) canceledComposition = false
    if (!e.cancelable) return
    const op = {
      insertText: EDIT_OP.type,
      deleteContentBackward: EDIT_OP.backspace,
      deleteContentForward: EDIT_OP.forwardDelete,
      deleteByCut: EDIT_OP.cut,
      historyUndo: EDIT_OP.undo,
      historyRedo: EDIT_OP.redo,
    }[e.inputType]
    if (op === undefined || (op === EDIT_OP.type && !e.data)) return
    e.preventDefault()
    edit(op, e.data ?? '')
  }
  b.onpaste = e => {
    if (b.readOnly || composing || !e.clipboardData) return
    canceledComposition = false
    e.preventDefault()
    edit(EDIT_OP.paste, e.clipboardData.getData('text/plain'))
  }
  // Native edits that cannot be cancelled (including IME) arrive as a full value.
  // Diff whole grapheme clusters against the revision `current` was last synced from.
  const reconcile = (fromComposition = false) => {
    if (composing) return
    if (b.readOnly || canceledComposition) {
      if (fromComposition) canceledComposition = false
      if (pendingSync) flushPending(false)
      else if (b.value !== current) b.value = current
      return
    }
    if (b.value === current) {
      flushPending(true)
      return
    }
    const [startByte, endByte, replacement] = diffGraphemes(current, b.value)
    const op = replacement.length === 0 ? EDIT_OP.cut : (fromComposition ? EDIT_OP.commit : EDIT_OP.paste)
    pendingSync = null
    commit(id, op, startByte, endByte, replacement, rev)
  }
  const finishComposition = () => {
    if (composing) return
    try { reconcile(true) } finally { onCompositionSettled?.() }
  }
  b.oninput = e => {
    if (reparenting) return
    if (canceledComposition && !b.readOnly && e && e.isComposing === false && !isCompInput(e)) {
      canceledComposition = false
    }
    reconcile(false)
  }
  b.oncompositionstart = () => {
    if (b.readOnly) return
    canceledComposition = false
    composing = true
  }
  b.oncompositionend = () => {
    composing = false
    if (reparenting) queueMicrotask(finishComposition)
    else finishComposition()
  }
  b.onblur = () => {
    if (reparenting) return
    canceledComposition = false
    if (!composing) return
    composing = false
    if (pendingSync) flushPending(false)
    else if (b.value !== current) b.value = current
    onCompositionSettled?.()
  }
  const sync = (c, frame) => {
    const focused = frame.focus === id
    const nextRev = focused ? (frame.focusRev ?? 0n) : (pendingSync ? pendingSync.rev : rev)
    const nextAnchor = focused ? frame.selection[0] : (pendingSync ? pendingSync.anchor : anchor)
    const nextCaret = focused ? frame.selection[1] : (pendingSync ? pendingSync.caret : caret)
    if (composing) {
      if (b.readOnly) {
        cancelComposition(false)
      } else {
        pendingSync = { value: c.value, focused, rev: nextRev, anchor: nextAnchor, caret: nextCaret }
        return
      }
    }
    pendingSync = null
    applySync(c.value, focused, nextRev, nextAnchor, nextCaret, true)
  }
  sync.rev = () => rev
  return sync
}

// Ours, not upstream's: the one real field that stands, unseen, where a part that paints its own text is, for as long as that has the focus.
// It is what opens a phone's keyboard, and it has the keyboard's corrections, input methods, dictation and paste. What changes in it is
// written into the part, letter by letter while an input method composes too, for the part shows it and this does not.
// A raw part, a shell, holds no words: each letter goes to it as it comes, and what the keyboard corrects is erased there and typed again.
// `write(op, anchor, caret, text)` writes; `enter()` presses Return in a raw part; `key(e)` says whether a key is the part's, and then it is not the field's.
// Stands in the empty field of a raw part: a phone's keyboard says nothing of an erase in a field with nothing in it.
const HELD = '\u200b'

export function bindWritten(area, write, key, enter) {
  let raw = false
  const typed = () => {
    const had = graphemes(current), now = graphemes(area.value)
    let same = 0
    while (same < had.length && same < now.length && had[same] === now[same]) same++
    for (let i = same; i < had.length; i++) write(EDIT_OP.backspace, 0, 0, '')
    now.slice(same).join('').replaceAll(HELD, '').split('\n').forEach((line, i) => {
      if (i) enter()
      if (line) write(EDIT_OP.type, 0, 0, line)
    })
    current = area.value
    if (!composing) hold()
  }
  const hold = () => { area.value = current = HELD; area.setSelectionRange(1, 1) }
  let composing = false, writing = false, current = '', from = 0, to = 0, isPrivate = false
  hearComposition(area)
  const changed = () => {
    if (raw) { if (area.value !== current) typed(); else if (!composing && current !== HELD) hold(); return }
    if (area.value === current) return
    const [a, z, text] = diffGraphemes(current, area.value)
    current = area.value
    writing = true
    try { write(EDIT_OP.type, a, z, text) } finally { writing = false }
    if (isPrivate) { area.value = ''; current = '' }
  }
  area.oncompositionstart = () => { composing = true }
  area.oncompositionend = () => { composing = false; changed() }
  area.oninput = changed
  area.onbeforeinput = e => {
    const op = { historyUndo: EDIT_OP.undo, historyRedo: EDIT_OP.redo }[e.inputType]
    // Nothing is in a field whose words are not told, so there is nothing to erase in it.
    const erases = isPrivate ? { deleteContentBackward: EDIT_OP.backspace, deleteContentForward: EDIT_OP.forwardDelete }[e.inputType] : undefined
    if (op === undefined && erases === undefined) return
    e.preventDefault()
    write(op ?? erases, from, to, '')
  }
  area.onkeydown = e => {
    if (e.isComposing || composing) return
    if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === 'z') { e.preventDefault(); write(e.shiftKey ? EDIT_OP.redo : EDIT_OP.undo, from, to, ''); return }
    if (key(e)) e.preventDefault()
  }
  const selected = () => {
    if (isPrivate || raw || document.activeElement !== area || area.value !== current) return
    const back = area.selectionDirection === 'backward'
    const a = bytesTo(current, back ? area.selectionEnd : area.selectionStart), z = bytesTo(current, back ? area.selectionStart : area.selectionEnd)
    if (a === from && z === to) return
    from = a; to = z
    write(EDIT_OP.select, a, z, '')
  }
  document.addEventListener('selectionchange', selected)
  return {
    // The part's words and selection now. The field is the one that owns them: what the part only heard from it is never written back, for
    // to touch a field makes its keyboard start over. It takes only what the part changed by itself: words that were sent, a caret put by a finger.
    sync({ text, anchor, caret, hidden, raw: isRaw = false }) {
      isPrivate = hidden
      if (raw !== isRaw) {
        raw = isRaw
        area.setAttribute('autocapitalize', raw ? 'off' : 'sentences')
        area.setAttribute('autocorrect', raw ? 'off' : 'on')
        area.spellcheck = !raw
        if (raw) { composing = false; hold() }
      }
      if (raw) return
      const heard = text === current && (writing || (from === anchor && to === caret))
      from = anchor; to = caret
      if (heard) return
      current = text
      if (area.value !== text) area.value = text
      const [start, end] = [unitsTo(text, Math.min(anchor, caret)), unitsTo(text, Math.max(anchor, caret))]
      if (area.selectionStart !== start || area.selectionEnd !== end) area.setSelectionRange(start, end, anchor > caret ? 'backward' : 'forward')
    },
    get composing() { return composing },
    destroy() { document.removeEventListener('selectionchange', selected); area.remove() },
  }
}

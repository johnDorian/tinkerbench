// CodeMirror pieces of the code pane: line decorations (selection, commented lines, agent changes,
// errors), the line-number gutter, and the comment threads and composer mounted as block widgets.
import { StateEffect, StateField, Annotation } from '@codemirror/state'
import { Decoration, EditorView, GutterMarker, WidgetType, gutter } from '@codemirror/view'
import { mount, unmount } from 'svelte'
import CommentThread from './CommentThread.svelte'
import Composer from './Composer.svelte'

/** Marks the transaction as coming from outside the editor (an agent save, a revert, a preview). */
export const External = Annotation.define()

/** info: {marks: Set(lines with errors), sel: {start, end}|null, open: [comments], ctx} */
export const setInfo = StateEffect.define()
/** {added: [lines], delAt: [lines]} in the new document; starts the fade */
export const markChanges = StateEffect.define()
export const clearChanges = StateEffect.define()

const noSet = new Set()
const empty = { info: { marks: noSet, sel: null, open: [], ctx: null }, commented: noSet, changed: noSet, delAt: noSet, lines: Decoration.none, blocks: Decoration.none }

// Builds the decorations for a document: one line decoration per highlighted line, and one block
// widget per comment (after its last line) plus the composer (after the selection).
function build(info, changed, delAt, doc) {
  const n = doc.lines
  const commented = new Set()
  const threads = new Map()
  for (const c of info.open) {
    const at = Math.min(c.end_line || c.line, n)
    for (let l = c.line; l <= at; l++) commented.add(l)
    if (!threads.has(at)) threads.set(at, [])
    threads.get(at).push(c)
  }
  const s = info.sel
  const lines = []
  for (let i = 1; i <= n; i++) {
    let cls = ''
    if (s && i >= s.start && i <= s.end) cls += ' cm-sel'
    if (commented.has(i)) cls += ' cm-commented'
    if (changed.has(i)) cls += ' cm-chg'
    if (delAt.has(i)) cls += ' cm-del-above'
    if (cls) lines.push(Decoration.line({ class: cls.trim() }).range(doc.line(i).from))
  }
  const blocks = []
  for (const [at, list] of threads) {
    for (const c of list) blocks.push(Decoration.widget({ widget: new ThreadWidget(c, info.ctx), block: true, side: 1 }).range(doc.line(at).to))
  }
  if (s) blocks.push(Decoration.widget({ widget: new ComposerWidget(s, info.ctx), block: true, side: 2 }).range(doc.line(Math.min(s.end, n)).to))
  return { commented, lines: Decoration.set(lines, true), blocks: Decoration.set(blocks, true) }
}

export const scadState = StateField.define({
  create: () => ({ ...empty }),
  update(v, tr) {
    let { info, changed, delAt, commented, lines, blocks } = v
    let rebuild = false
    if (tr.docChanged) {
      lines = lines.map(tr.changes)
      blocks = blocks.map(tr.changes)
      // the user's own edits end the marks of the agent's change
      if (!tr.annotation(External) && (changed.size || delAt.size)) {
        changed = noSet
        delAt = noSet
        rebuild = true
      }
    }
    for (const e of tr.effects) {
      if (e.is(setInfo)) {
        info = e.value
        rebuild = true
      } else if (e.is(markChanges)) {
        changed = new Set(e.value.added)
        delAt = new Set(e.value.delAt)
        rebuild = true
      } else if (e.is(clearChanges) && (changed.size || delAt.size)) {
        changed = noSet
        delAt = noSet
        rebuild = true
      }
    }
    if (rebuild) ({ commented, lines, blocks } = build(info, changed, delAt, tr.state.doc))
    return { info, changed, delAt, commented, lines, blocks }
  },
  provide: (f) => [EditorView.decorations.from(f, (v) => v.lines), EditorView.decorations.from(f, (v) => v.blocks)],
})

class LineNo extends GutterMarker {
  constructor(n, flags) {
    super()
    this.n = n
    this.flags = flags
  }
  eq(o) {
    return o.n === this.n && o.flags === this.flags
  }
  toDOM() {
    const el = document.createElement('span')
    el.className = 'ln' + this.flags
    el.textContent = String(this.n)
    return el
  }
}

function flagsFor(st, n) {
  let f = ''
  if (st.info.marks.has(n)) f += ' err'
  if (st.commented.has(n)) f += ' commented'
  if (st.changed.has(n)) f += ' chg'
  if (st.delAt.has(n)) f += ' del'
  if (st.info.sel && n >= st.info.sel.start && n <= st.info.sel.end) f += ' sel'
  return f
}

/** Line numbers as the comment handle: onclick(lineNumber, mouseEvent). */
export function lineNumbers(onclick) {
  return gutter({
    class: 'cm-lnum',
    lineMarker(view, line) {
      return new LineNo(view.state.doc.lineAt(line.from).number, flagsFor(view.state.field(scadState), view.state.doc.lineAt(line.from).number))
    },
    lineMarkerChange: (u) => u.transactions.some((tr) => tr.effects.some((e) => e.is(setInfo) || e.is(markChanges) || e.is(clearChanges))),
    initialSpacer: () => new LineNo(88888, ''),
    domEventHandlers: {
      click(view, line, e) {
        onclick(view.state.doc.lineAt(line.from).number, e)
        return true
      },
    },
  })
}

// Mounted Svelte components are unmounted after the editor's update (not inside it).
function unmountLater(el) {
  const inst = el.__svelte
  if (inst) queueMicrotask(() => unmount(inst))
}

class ThreadWidget extends WidgetType {
  constructor(c, ctx) {
    super()
    this.c = c
    this.ctx = ctx
    this.key = JSON.stringify(c)
  }
  eq(o) {
    return o.key === this.key
  }
  toDOM() {
    const el = document.createElement('div')
    el.className = 'cm-block-widget'
    el.__svelte = mount(CommentThread, {
      target: el,
      props: { comment: this.c, on: this.ctx.on, onshow: this.ctx.onshow ?? undefined },
    })
    return el
  }
  destroy(el) {
    unmountLater(el)
  }
  ignoreEvent() {
    return true
  }
}

class ComposerWidget extends WidgetType {
  constructor(sel, ctx) {
    super()
    this.start = sel.start
    this.end = sel.end
    this.ctx = ctx
  }
  eq(o) {
    return o.start === this.start && o.end === this.end
  }
  toDOM() {
    const el = document.createElement('div')
    el.className = 'cm-block-widget'
    const c = this.ctx
    el.__svelte = mount(Composer, {
      target: el,
      props: {
        start: this.start,
        end: this.end,
        get body() { return c.cs.body },
        get suggesting() { return c.cs.suggesting },
        get suggestion() { return c.cs.suggestion },
        get posting() { return c.cs.posting },
        onchange: (patch) => Object.assign(c.cs, patch),
        onpost: () => c.post(),
        oncancel: () => c.cancel(),
      },
    })
    return el
  }
  destroy(el) {
    unmountLater(el)
  }
  ignoreEvent() {
    return true
  }
}

// OpenSCAD for CodeMirror: a small stream tokenizer (there is no ready-made mode) and its colours.
// The colours are the theme variables of app.css, so the code reads well in the light and dark look.
import { StreamLanguage, HighlightStyle } from '@codemirror/language'
import { tags as t } from '@lezer/highlight'

const keywords = new Set(['module', 'function', 'include', 'use', 'if', 'else', 'for', 'let', 'each', 'assert', 'echo', 'intersection_for'])
const atoms = new Set(['true', 'false', 'undef'])
const builtins = new Set((
  // modules
  'cube sphere cylinder polyhedron square circle polygon text linear_extrude rotate_extrude ' +
  'translate rotate scale mirror multmatrix color offset resize minkowski hull union difference ' +
  'intersection render projection surface import import_stl children ' +
  // functions
  'abs sign sin cos asin acos tan atan atan2 floor round ceil ln log pow sqrt exp rands min max norm ' +
  'cross concat lookup str chr ord search version version_num parent_module is_undef is_list is_num ' +
  'is_bool is_string is_function len'
).split(' '))

function blockComment(stream, state) {
  while (!stream.eol()) {
    if (stream.match('*/')) {
      state.block = false
      break
    }
    stream.next()
  }
  return 'comment'
}

const scad = {
  startState: () => ({ block: false, after: null }), // after: 'def' (module/function), 'include' (use/include)
  copyState: (s) => ({ ...s }),
  token(stream, state) {
    if (state.block) return blockComment(stream, state)
    if (stream.eatSpace()) return null
    if (stream.match('//')) {
      stream.skipToEnd()
      return 'comment'
    }
    if (stream.match('/*')) {
      state.block = true
      return blockComment(stream, state)
    }
    const ch = stream.peek()
    if (ch === '"') {
      stream.next()
      let esc = false
      while (!stream.eol()) {
        const c = stream.next()
        if (esc) esc = false
        else if (c === '\\') esc = true
        else if (c === '"') break
      }
      return 'string'
    }
    if (state.after === 'include' && ch === '<' && stream.match(/^<[^>]*>/)) {
      state.after = null
      return 'meta'
    }
    if (stream.match(/^(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?/)) return 'number'
    if (stream.match(/^\$[A-Za-z_]\w*/)) return 'special'
    if (stream.match(/^[A-Za-z_]\w*/)) {
      const word = stream.current()
      const after = state.after
      state.after = null
      if (after === 'def') return 'definition'
      if (word === 'module' || word === 'function') {
        state.after = 'def'
        return 'keyword'
      }
      if (word === 'include' || word === 'use') {
        state.after = 'include'
        return 'keyword'
      }
      if (keywords.has(word)) return 'keyword'
      if (atoms.has(word)) return 'atom'
      if (builtins.has(word)) return 'builtin'
      return 'variableName'
    }
    stream.next()
    state.after = null
    return null
  },
  languageData: { commentTokens: { line: '//', block: { open: '/*', close: '*/' } } },
  tokenTable: {
    keyword: t.keyword,
    builtin: t.standard(t.variableName),
    special: t.special(t.variableName),
    definition: t.definition(t.function(t.variableName)),
    variableName: t.variableName,
    number: t.number,
    atom: t.atom,
    string: t.string,
    comment: t.comment,
    meta: t.meta,
  },
}

export const openscadLanguage = StreamLanguage.define(scad)

export const openscadHighlight = HighlightStyle.define([
  { tag: t.keyword, color: 'var(--c-keyword)' },
  { tag: [t.number, t.atom], color: 'var(--c-number)' },
  { tag: t.string, color: 'var(--c-string)' },
  { tag: t.comment, color: 'var(--c-comment)', fontStyle: 'italic' },
  { tag: t.standard(t.variableName), color: 'var(--c-builtin)' },
  { tag: t.special(t.variableName), color: 'var(--c-meta)' },
  { tag: t.definition(t.function(t.variableName)), color: 'var(--c-title)' },
  { tag: t.meta, color: 'var(--c-meta)' },
])

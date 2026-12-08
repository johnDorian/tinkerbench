// Line diff for the code pane: turns a change made outside the editor (the agent's save) into
// minimal editor changes, so scroll position and selection survive it.

/**
 * Hunks between two texts: old lines [a, b) are replaced by new lines [c, d) (0-based, half-open).
 * Trims the common head and tail, then runs an LCS over the middle; very large middles
 * become one hunk instead of a huge table.
 */
export function lineHunks(oldText, newText) {
  if (oldText === newText) return []
  const A = oldText.split('\n')
  const B = newText.split('\n')
  let p = 0
  while (p < A.length && p < B.length && A[p] === B[p]) p++
  let sa = A.length
  let sb = B.length
  while (sa > p && sb > p && A[sa - 1] === B[sb - 1]) {
    sa--
    sb--
  }
  const n = sa - p
  const m = sb - p
  if (n === 0 && m === 0) return []
  if (n === 0 || m === 0 || n * m > 4e6) return [{ a: p, b: sa, c: p, d: sb }]

  // L[i][j]: LCS length of A[p+i..] and B[p+j..]
  const w = m + 1
  const L = new Uint32Array((n + 1) * w)
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      L[i * w + j] = A[p + i] === B[p + j] ? L[(i + 1) * w + j + 1] + 1 : Math.max(L[(i + 1) * w + j], L[i * w + j + 1])
    }
  }

  const hunks = []
  let cur = null
  let i = 0
  let j = 0
  while (i < n || j < m) {
    if (i < n && j < m && A[p + i] === B[p + j]) {
      if (cur) hunks.push(cur)
      cur = null
      i++
      j++
      continue
    }
    if (!cur) cur = { a: p + i, b: p + i, c: p + j, d: p + j }
    if (j < m && (i >= n || L[i * w + j + 1] >= L[(i + 1) * w + j])) {
      j++
      cur.d = p + j
    } else {
      i++
      cur.b = p + i
    }
  }
  if (cur) hunks.push(cur)
  return hunks
}

/** The editor change for one hunk. doc is the text before the change; B the new text's lines. */
export function hunkChange(doc, B, h) {
  const n = doc.lines
  const ins = B.slice(h.c, h.d).join('\n')
  if (h.a < h.b) {
    if (h.c < h.d) return { from: doc.line(h.a + 1).from, to: doc.line(h.b).to, insert: ins }
    // pure deletion: take the lines and their line break
    if (h.b < n) return { from: doc.line(h.a + 1).from, to: doc.line(h.b + 1).from, insert: '' }
    return { from: h.a > 0 ? doc.line(h.a).to : 0, to: doc.length, insert: '' }
  }
  // pure insertion before old line a
  if (h.a < n) return { from: doc.line(h.a + 1).from, to: doc.line(h.a + 1).from, insert: ins + '\n' }
  return { from: doc.length, to: doc.length, insert: '\n' + ins }
}

/** Marks in the new text: changed or added lines (1-based) and the lines below removed ones. */
export function hunkMarks(hunks, B) {
  const added = []
  const delAt = []
  for (const h of hunks) {
    for (let k = h.c + 1; k <= h.d; k++) added.push(k)
    if (h.c === h.d) delAt.push(Math.min(h.c + 1, B.length))
  }
  return { added, delAt }
}

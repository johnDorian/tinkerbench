<script>
  // Source view: file tabs, a CodeMirror editor (read-only until "Edit") with line numbers, error
  // and comment marks, the agent's changes shown in place, a diff against the previous version,
  // and a read-only preview of an old version.
  import { untrack } from 'svelte'
  import { EditorState, Compartment, Transaction } from '@codemirror/state'
  import { EditorView, keymap, drawSelection } from '@codemirror/view'
  import { defaultKeymap, history, historyKeymap, indentMore, indentLess, indentWithTab } from '@codemirror/commands'
  import { search, searchKeymap } from '@codemirror/search'
  import { syntaxHighlighting, bracketMatching, indentUnit } from '@codemirror/language'
  import { unifiedMergeView } from '@codemirror/merge'
  import { api, ago } from './api.js'
  import { openscadLanguage, openscadHighlight } from './openscad-lang.js'
  import { scadState, setInfo, markChanges, clearChanges, External, lineNumbers } from './editor.js'
  import { lineHunks, hunkChange, hunkMarks } from './linediff.js'

  /**
   * project: the project's name (a switch of project resets the editor); files: [{name, content}];
   * selected: file name (bindable); marks: {file: Set(lines)} of errors; changed: Set of files the
   * agent just changed (tab highlight); onsave(file, content). preview: {label, content} shows an old
   * version read-only instead of the selected file. comments: all comments of the project; on: comment
   * actions {add, reply, resolve, apply, remove}. focus: {file, line, n} scrolls to that line (n changes
   * on every request). follow: scroll to the first change the agent makes. onshow(comment): shows an
   * anchored comment in the 3D view (passed on to the threads).
   */
  let {
    project = '', files = [], selected = $bindable(), marks = {}, changed = new Set(), preview = null,
    comments = [], on = {}, focus = null, follow = true, dirty = $bindable(false), onshow = null, onsave, onclosepreview, onrestore,
  } = $props()

  let editing = $state(false)
  let conflict = $state(false) // unsaved edits and the file changed underneath them
  let saving = $state(false)
  let showDiff = $state(false)
  let diff = $state(null) // {file, n, base, label} the previous version of the file, n null if none
  let diffError = $state('')
  let sel = $state(null) // selected lines {start, end}
  let anchor = 0
  // comment composer state, kept here so it survives the composer being re-created
  const cs = $state({ body: '', suggesting: false, suggestion: '', posting: false })

  const current = $derived(files.find((f) => f.name === selected) ?? files[0])
  const errLines = $derived(preview ? new Set() : marks[current?.name] ?? new Set())
  // Open comments of this file (grouped under their last line by the editor).
  const open = $derived(preview ? [] : comments.filter((c) => c.file === current?.name && !c.resolved))
  const openIn = (file) => comments.filter((c) => c.file === file && !c.resolved).length

  // What the editor holds and what it was last in sync with (non-reactive: the editor is the source).
  let view = null
  let host = $state()
  const compEdit = new Compartment()
  const compLang = new Compartment()
  const compDiff = new Compartment()
  let key = '' // project and file the document shows
  let shownPreview = null // preview text shown in the document, or null
  let stash = null // unsaved edits put away while a preview is shown
  let docText = '' // the document's text
  let base = '' // the server text the document was last in sync with
  let fadeTimer = 0
  const scrollMemo = new Map()

  // Callbacks for the widgets (mounted into the editor); read at mount time.
  const ctx = {
    get on() { return on },
    get onshow() { return onshow },
    cs,
    post: () => postComment(),
    cancel: () => cancelComment(),
  }

  // ---- editor setup ----
  function editExt(on) {
    return [
      EditorState.readOnly.of(!on),
      EditorView.editable.of(on),
      on ? keymap.of([...historyKeymap, indentWithTab]) : [],
    ]
  }

  function createView(parent) {
    return new EditorView({
      parent,
      state: EditorState.create({
        doc: '',
        extensions: [
          scadState,
          lineNumbers(onLineClick),
          history(),
          drawSelection(),
          bracketMatching(),
          search({ top: true }),
          syntaxHighlighting(openscadHighlight),
          EditorState.tabSize.of(4),
          indentUnit.of('    '),
          EditorView.lineWrapping,
          compLang.of([]),
          compEdit.of(editExt(false)),
          compDiff.of([]),
          keymap.of([{ key: 'Mod-s', preventDefault: true, run: () => (save(), true) }, ...defaultKeymap, ...searchKeymap]),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) {
              docText = u.state.doc.toString()
              refreshDirty()
            }
          }),
        ],
      }),
    })
  }

  function refreshDirty() {
    dirty = !!current && editing && shownPreview === null && docText !== base
    conflict = dirty && base !== (current?.content ?? '')
  }

  // Replaces the whole document (file switch, preview, discard). Not an undo step.
  function setText(text) {
    const len = view.state.doc.length
    view.dispatch({
      changes: { from: 0, to: len, insert: text },
      effects: clearChanges.of(null),
      annotations: [External.of(true), Transaction.addToHistory.of(false)],
    })
    docText = text
  }

  // The agent's text arrives: only the lines that differ are touched, and they are marked.
  function applyExternal(text) {
    const B = text.split('\n')
    const hunks = lineHunks(docText, text)
    const doc = view.state.doc
    const changes = hunks.map((h) => hunkChange(doc, B, h))
    const marksNew = hunkMarks(hunks, B)
    view.dispatch({
      changes,
      effects: markChanges.of(marksNew),
      annotations: [External.of(true), Transaction.addToHistory.of(false)],
    })
    docText = text
    clearTimeout(fadeTimer)
    fadeTimer = setTimeout(() => view?.dispatch({ effects: clearChanges.of(null) }), 8000)
    const first = Math.min(...marksNew.added, ...marksNew.delAt)
    if (follow && Number.isFinite(first)) scrollToLine(first)
  }

  function setLang(name) {
    view.dispatch({ effects: compLang.reconfigure(name.endsWith('.scad') ? openscadLanguage : []) })
  }

  function scrollToLine(n) {
    if (!view) return
    const doc = view.state.doc
    const line = doc.line(Math.min(Math.max(n, 1), doc.lines))
    view.dispatch({ effects: EditorView.scrollIntoView(line.from, { y: 'center' }) })
  }

  // Brings the document in line with the files, the preview and the editing state.
  function reconcile(f, pv, p) {
    if (!view || !f) return
    const pvText = pv?.content ?? null
    const k = `${p}\n${f.name}`
    if (k !== key) {
      if (key) scrollMemo.set(key, view.scrollDOM.scrollTop)
      key = k
      stash = null
      shownPreview = pvText
      base = f.content
      editing = false
      setLang(f.name)
      setText(pvText ?? f.content)
      requestAnimationFrame(() => view && (view.scrollDOM.scrollTop = scrollMemo.get(k) ?? 0))
      refreshDirty()
      return
    }
    if (pvText !== shownPreview) {
      if (pvText !== null) {
        if (shownPreview === null && editing && docText !== base) stash = docText
        shownPreview = pvText
        setText(pvText)
      } else {
        shownPreview = null
        if (stash !== null) {
          setText(stash)
          stash = null
        } else {
          setText(f.content)
          base = f.content
        }
      }
      refreshDirty()
      return
    }
    if (shownPreview !== null) return
    const content = f.content
    if (docText !== content && docText === base) applyExternal(content)
    // else: unsaved edits of the person stay; the banner says the file changed underneath them
    if (docText === content) base = content
    refreshDirty()
  }

  // ---- editing ----
  function startEdit() {
    if (!current || preview) return
    editing = true
    refreshDirty()
  }

  // Leaves the editor; unsaved edits are discarded (after a confirm).
  function stopEditing() {
    if (dirty && !confirm('Discard unsaved changes?')) return
    editing = false
    if (view && docText !== current.content) setText(current.content)
    base = current.content
    refreshDirty()
  }

  async function save() {
    if (!current || !dirty || saving) return
    const name = current.name
    const text = docText
    saving = true
    try {
      const res = await onsave(name, text)
      // guard() in App resolves to undefined when the save failed
      if (res !== undefined) base = text
      refreshDirty()
    } finally {
      saving = false
    }
  }

  // ---- diff against the previous version ----
  let diffToken = 0
  async function loadDiff() {
    const token = ++diffToken
    const name = current?.name
    const proj = project
    diffError = ''
    try {
      const vs = ((await api.history(proj)) ?? []).filter((v) => v.file === name && !v.deleted)
      const prev = vs.length > 1 ? vs[vs.length - 2] : null
      const res = prev ? await api.version(proj, prev.n) : null
      if (token !== diffToken) return
      diff = prev
        ? { file: name, n: prev.n, base: res.content, label: `${prev.source || '?'} · ${ago(prev.time)}` }
        : { file: name, n: null, base: null, label: '' }
    } catch (e) {
      if (token === diffToken) diffError = e.message
    }
  }

  async function revert() {
    if (!diff?.n) return
    try {
      await api.restore(project, diff.n)
      showDiff = false
    } catch (e) {
      diffError = e.message
    }
  }

  // ---- line selection and the comment composer ----
  function onLineClick(n, e) {
    if (preview) return
    if (e.shiftKey && sel) {
      sel = { start: Math.min(anchor, n), end: Math.max(anchor, n) }
    } else {
      anchor = n
      sel = { start: n, end: n }
      cs.body = ''
      cs.suggesting = false
    }
    cs.suggestion = docText.split('\n').slice(sel.start - 1, sel.end).join('\n')
  }

  function cancelComment() {
    sel = null
    cs.body = ''
    cs.suggesting = false
  }

  async function postComment() {
    if (!sel || !current || (!cs.body.trim() && !cs.suggesting)) return
    const range = { file: current.name, line: sel.start, end_line: sel.end }
    cs.posting = true
    try {
      const ok = await on.add({ ...range, body: cs.body, suggestion: cs.suggesting ? cs.suggestion : undefined })
      if (ok) cancelComment()
    } finally {
      cs.posting = false
    }
  }

  // ---- effects ----
  // Mount the editor, then bring it in line with the current file.
  $effect(() => {
    if (!host) return
    const v = untrack(() => createView(host))
    view = v
    untrack(() => {
      reconcile(current, preview, project)
      applyInfo(infoOf(errLines, preview, sel, open))
    })
    return () => {
      clearTimeout(fadeTimer)
      v.destroy()
      view = null
      key = ''
    }
  })

  $effect(() => {
    const f = current
    const pv = preview
    const p = project
    untrack(() => reconcile(f, pv, p))
  })

  $effect(() => {
    const e = editing && !preview
    untrack(() => view?.dispatch({ effects: compEdit.reconfigure(editExt(e)) }))
  })

  // Line highlights, error marks, comment threads and the composer.
  $effect(() => {
    const info = infoOf(errLines, preview, sel, open)
    untrack(() => applyInfo(info))
  })

  function infoOf(marks, pv, s, comments) {
    return { marks, sel: pv || !s ? null : { start: s.start, end: s.end }, open: comments }
  }

  function applyInfo(info) {
    if (!view) return
    view.dispatch({ effects: setInfo.of({ ...info, ctx }) })
  }

  // The diff: the previous version of the file, shown as a unified merge against the document.
  $effect(() => {
    void current?.content
    void preview
    void showDiff
    untrack(() => {
      if (showDiff && current && !preview) loadDiff()
      else diff = null
    })
  })

  $effect(() => {
    const d = showDiff && !preview && diff && current && diff.file === current.name && diff.base !== null ? diff : null
    const ext = d ? unifiedMergeView({ original: d.base, mergeControls: false, highlightChanges: true, gutter: true, syntaxHighlightDeletions: true }) : []
    untrack(() => view?.dispatch({ effects: compDiff.reconfigure(ext) }))
  })

  // Jump to a line the person asked for (comment, part or feature).
  $effect(() => {
    const f = focus
    if (!f) return
    void f.n
    untrack(() => {
      if (!f.file || f.file === current?.name) scrollToLine(f.line)
    })
  })

  function select(name) {
    if (name === selected) return
    if (dirty && !confirm('Discard unsaved changes?')) return
    selected = name
  }
</script>

<div class="pane">
  <div class="tabs">
    {#each files as f (f.name)}
      <button class="tab" class:active={f.name === current?.name} class:changed={changed.has(f.name)} onclick={() => select(f.name)}>
        {f.name}
        {#if marks[f.name]?.size}<span class="dot" title="has errors"></span>{/if}
        {#if openIn(f.name)}<span class="count" title="open comments">{openIn(f.name)}</span>{/if}
      </button>
    {/each}
    <span class="spacer"></span>
    {#if !preview && current}
      {#if editing}
        <button onclick={save} disabled={!dirty || saving} class="primary">{saving ? 'Saving…' : 'Save & render'}</button>
        <button onclick={stopEditing}>Close editor</button>
      {:else}
        <button onclick={startEdit}>Edit</button>
      {/if}
      <button aria-pressed={showDiff} onclick={() => (showDiff = !showDiff)} title="Show what changed in this file last">Diff</button>
    {/if}
  </div>

  {#if preview}
    <div class="banner">
      <span>{preview.label}</span>
      <span class="spacer"></span>
      <button class="primary" onclick={onrestore}>Restore this version</button>
      <button onclick={onclosepreview}>Back to current</button>
    </div>
  {/if}

  {#if showDiff && !preview && current}
    <div class="banner diffbar">
      {#if diffError}
        <span class="err">{diffError}</span>
      {:else if diff?.file !== current.name}
        <span class="muted">Loading…</span>
      {:else if diff.n}
        <span>Changes since version #{diff.n} ({diff.label})</span>
      {:else}
        <span class="muted">No earlier version of this file to compare with.</span>
      {/if}
      <span class="spacer"></span>
      <button onclick={revert} disabled={diff?.file !== current.name || !diff?.n} title="Restore the previous version of this file">Revert</button>
    </div>
  {/if}

  {#if conflict}
    <div class="banner warn">The file was changed by someone else while you were editing. Saving will overwrite it.</div>
  {/if}

  <div class="code-host" bind:this={host}></div>
</div>

<style>
  .pane { display: flex; flex-direction: column; min-height: 0; height: 100%; }
  .tabs {
    display: flex; gap: 2px; align-items: center; padding: 6px 8px; border-bottom: 1px solid var(--line);
    overflow-x: auto; flex-shrink: 0;
  }
  .tab {
    border: 0; background: none; color: var(--muted); padding: 4px 10px; border-radius: 6px;
    font: 13px var(--mono); cursor: pointer; display: flex; align-items: center; gap: 6px; white-space: nowrap;
  }
  .tab.active { background: var(--accent-soft); color: var(--text); }
  .tab.changed { animation: flash 1.5s ease-out; }
  @keyframes flash { from { background: var(--flash); } }
  .dot { width: 7px; height: 7px; border-radius: 50%; background: var(--err); }
  .count {
    font: 11px var(--sans); background: var(--accent); color: var(--on-accent); border-radius: 999px; padding: 0 6px;
  }
  .banner {
    display: flex; gap: 8px; align-items: center; padding: 6px 10px; font-size: 13px;
    background: var(--accent-soft); border-bottom: 1px solid var(--line); flex-shrink: 0;
  }
  .banner.warn { background: var(--warn-soft); border-top: 1px solid var(--line); }
  .banner .err { color: var(--err); }
  .muted { color: var(--muted); }
  .spacer { flex: 1; }

  .code-host { flex: 1; min-height: 0; display: flex; }
  .code-host :global(.cm-editor) { flex: 1; min-width: 0; background: var(--card); color: var(--text); outline: none; }
  .code-host :global(.cm-scroller) { font: 13px/1.55 var(--mono); }
  .code-host :global(.cm-content) { padding: 10px 0; caret-color: var(--text); }
  .code-host :global(.cm-cursor) { border-left-color: var(--text); }
  .code-host :global(.cm-selectionBackground),
  .code-host :global(.cm-focused .cm-selectionBackground) { background: var(--flash) !important; }
  .code-host :global(.cm-line) { padding: 0 14px; }
  .code-host :global(.cm-matchingBracket) { background: var(--accent-soft); color: var(--text) !important; outline: none; }
  .code-host :global(.cm-line.cm-sel) { background: var(--accent-soft); }
  .code-host :global(.cm-line.cm-commented) { box-shadow: inset 3px 0 var(--accent); }
  .code-host :global(.cm-line.cm-del-above) { box-shadow: inset 0 2px 0 var(--err); }
  .code-host :global(.cm-line.cm-chg) { animation: -global-chg-fade 8s ease-out forwards; }
  @keyframes -global-chg-fade { from { background: var(--flash); } to { background: transparent; } }
  .code-host :global(.cm-gutters) { background: var(--card); color: var(--faint); border-right: 1px solid var(--line); font: 13px/1.55 var(--mono); }
  .code-host :global(.cm-content) { font: inherit; }
  .code-host :global(.cm-gutterElement) { padding: 0 8px 0 0; }
  .code-host :global(.ln) {
    display: block; min-width: 3em; text-align: right; color: var(--faint); cursor: pointer; user-select: none;
  }
  .code-host :global(.ln:hover) { color: var(--accent); background: var(--accent-soft); }
  .code-host :global(.ln.err) { color: #fff; background: var(--err); }
  .code-host :global(.ln.commented) { box-shadow: inset 3px 0 var(--accent); }
  .code-host :global(.ln.sel) { color: var(--text); }
  .code-host :global(.ln.chg) { color: var(--accent); font-weight: 600; }
  .code-host :global(.ln.del) { box-shadow: inset 0 2px 0 var(--err); }
  .code-host :global(.cm-block-widget) { font: 13px/1.45 var(--sans); white-space: normal; color: var(--text); }
  .code-host :global(.cm-panels) { background: var(--bg); color: var(--text); border-color: var(--line); font: 13px var(--sans); }
  .code-host :global(.cm-textfield) { font: 13px var(--sans); background: var(--card); color: var(--text); border: 1px solid var(--line); border-radius: 6px; }
  .code-host :global(.cm-button) { font: 13px var(--sans); background: var(--card); color: var(--text); border: 1px solid var(--line); border-radius: 6px; }
  .code-host :global(.cm-search button[name="close"]) { color: var(--muted); }
  /* diff: the merge view's own colours, tuned to the look */
  .code-host :global(.cm-deletedChunk) { background: var(--err-soft); }
  .code-host :global(.cm-changedLine) { background: var(--ok-soft); }
  .code-host :global(.cm-insertedLine) { background: var(--ok-soft); }
  .code-host :global(.cm-deletedText) { background: var(--err-soft); }
  .code-host :global(.cm-changedText) { background: var(--ok-soft); }
</style>

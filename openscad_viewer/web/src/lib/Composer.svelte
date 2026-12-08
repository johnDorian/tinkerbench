<script>
  // The comment composer under the selected lines. Mounted into the editor by lib/editor.js; the
  // text lives in the code pane (body, suggesting, suggestion, posting) so it survives re-renders.
  import { onMount } from 'svelte'

  let { start, end, body = '', suggesting = false, suggestion = '', posting = false, onchange, onpost, oncancel } = $props()
  let el

  // Focus after the editor's update (focusing inside it would re-enter CodeMirror).
  onMount(() => setTimeout(() => el?.focus(), 0))

  function keydown(e) {
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') onpost()
    if (e.key === 'Escape') oncancel()
  }
</script>

<div class="composer">
  <div class="muted">Comment on {end > start ? `lines ${start}–${end}` : `line ${start}`}</div>
  <textarea bind:this={el} value={body} oninput={(e) => onchange({ body: e.currentTarget.value })} onkeydown={keydown} rows="2"
    placeholder="What should change here? (Ctrl+Enter to post, Esc to cancel)"></textarea>
  <label class="muted"><input type="checkbox" checked={suggesting} onchange={(e) => onchange({ suggesting: e.currentTarget.checked })}> Suggest replacement code</label>
  {#if suggesting}
    <textarea class="mono" value={suggestion} oninput={(e) => onchange({ suggestion: e.currentTarget.value })} onkeydown={keydown}
      rows={Math.min(Math.max(suggestion.split('\n').length, 2), 14)} spellcheck="false"></textarea>
  {/if}
  <div class="actions">
    <button class="primary" disabled={posting || (!body.trim() && !suggesting)} onclick={onpost}>Comment</button>
    <button onclick={oncancel}>Cancel</button>
  </div>
</div>

<style>
  .composer {
    margin: 4px 10px 6px 3.6em; padding: 8px 10px; border: 1px solid var(--accent); border-radius: 6px;
    background: var(--bg); display: flex; flex-direction: column; gap: 6px; font: 13px var(--sans);
  }
  .composer textarea {
    width: 100%; font: 13px var(--sans); background: var(--card); color: var(--text);
    border: 1px solid var(--line); border-radius: 6px; padding: 6px; resize: vertical;
  }
  .composer textarea.mono { font: 12px/1.45 var(--mono); tab-size: 4; }
  .composer label { display: flex; gap: 6px; align-items: center; }
  .composer .actions { display: flex; gap: 6px; }
  .muted { color: var(--muted); font-size: 12px; }
</style>

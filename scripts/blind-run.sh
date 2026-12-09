#!/usr/bin/env bash
# Blind re-run of an example in examples/: one agent (the builder) gets only the example's
# prompt and the workbenches, a second agent (the reporter) writes the example's README for
# what came out, asking the builder about its decisions. The write-up and its files then replace
# the example's folder (git keeps the previous one).
#
#   task blind:run                                   # examples/esp32-temperature-sensor
#   EXAMPLE=<folder> task blind:run
#
# Environment (all optional):
#   EXAMPLE      folder in examples/ whose "## The prompt" is used (default esp32-temperature-sensor)
#   PROMPT       prompt to use instead of the example's
#   FOLLOWUP     second prompt in the builder's session ("" skips it; default: slice the case)
#   RUN_DIR      where the run goes; must be outside the repo (default ~/tinkerbench-blind/<example>-<time>)
#   MODEL        model for both agents (default: Claude Code's default)
#   BUILDER_WEB  1 (default) lets the builder search the web for parts; 0 turns that off.
#                Once the repo is public the web can lead the builder to the example itself.
#   UPDATE_EXAMPLE 1 (default) replaces examples/<EXAMPLE>/ with the run's report; 0 leaves it alone.
#
# The builder runs in an empty folder outside the repo, so it sees no CLAUDE.md, no examples
# and no memory, and the workbenches run on an empty data folder (DEMO_DATA). It has the
# workbench MCP servers and skills and no file or shell tools. The workbenches are left running
# on the run's data so the UIs can be inspected; `task demo:up` brings back ./data.
set -euo pipefail

REPO=$(cd "$(dirname "$0")/.." && pwd)
EXAMPLE=${EXAMPLE:-esp32-temperature-sensor}
EX_DIR=$REPO/examples/$EXAMPLE
RUN=${RUN_DIR:-$HOME/tinkerbench-blind/$EXAMPLE-$(date +%Y%m%d-%H%M%S)}
FOLLOWUP=${FOLLOWUP-Now slice the case in OrcaSlicer so it is ready to print: PETG, 0.20mm Standard, with a brim and supports.}
BUILDER_WEB=${BUILDER_WEB:-1}
UPDATE_EXAMPLE=${UPDATE_EXAMPLE:-1}

die() { echo "blind-run: $*" >&2; exit 1; }
for c in claude docker curl jq; do command -v "$c" >/dev/null || die "$c is not installed"; done
[ -f "$EX_DIR/README.md" ] || die "no README.md in $EX_DIR"
mkdir -p "$RUN"
RUN=$(cd "$RUN" && pwd)
case "$RUN/" in "$REPO"/*) die "RUN_DIR must be outside the repo, or CLAUDE.md and the examples leak in";; esac
[ -z "$(ls -A "$RUN")" ] || die "$RUN is not empty"

if [ -z "${PROMPT:-}" ]; then
  PROMPT=$(awk '/^## The prompt/{f=1;next} f&&/^## /{exit} f&&/^> /{sub(/^> /,"");print;q=1;next} q{exit}' "$EX_DIR/README.md")
fi
[ -n "$PROMPT" ] || die "no prompt found under '## The prompt' in $EX_DIR/README.md; set PROMPT"

MODEL_ARGS=()
[ -n "${MODEL:-}" ] && MODEL_ARGS=(--model "$MODEL")

mkdir -p "$RUN/builder/.claude/skills" "$RUN/report" "$RUN/data"
for d in "$REPO"/skills/*/; do ln -s "$d" "$RUN/builder/.claude/skills/$(basename "$d")"; done
cat > "$RUN/mcp.json" <<'EOF'
{
  "mcpServers": {
    "demo-openscad":   { "type": "http", "url": "http://localhost:8020/mcp" },
    "demo-fritzing":   { "type": "http", "url": "http://localhost:8030/mcp" },
    "demo-orcaslicer": { "type": "http", "url": "http://localhost:8050/mcp" }
  }
}
EOF
printf '%s\n' "$PROMPT" > "$RUN/prompt.txt"
[ -n "$FOLLOWUP" ] && printf '%s\n' "$FOLLOWUP" > "$RUN/followup.txt"

# Read-only workbench tools: the reporter's own checks and the builder's answers to it.
READ_TOOLS="mcp__demo-fritzing__get_wiring mcp__demo-fritzing__describe_sketch mcp__demo-fritzing__get_enclosure
mcp__demo-fritzing__get_project mcp__demo-fritzing__get_part mcp__demo-fritzing__list_projects mcp__demo-fritzing__read_file
mcp__demo-fritzing__check_circuit mcp__demo-fritzing__check_layout mcp__demo-fritzing__snapshot mcp__demo-fritzing__list_versions
mcp__demo-fritzing__diff_versions mcp__demo-fritzing__get_version
mcp__demo-openscad__get_project mcp__demo-openscad__list_projects mcp__demo-openscad__read_file mcp__demo-openscad__list_parts
mcp__demo-openscad__list_comments mcp__demo-openscad__list_images mcp__demo-openscad__list_versions mcp__demo-openscad__get_version
mcp__demo-openscad__snapshot mcp__demo-openscad__lookup_module
mcp__demo-orcaslicer__get_plate mcp__demo-orcaslicer__list_plates mcp__demo-orcaslicer__list_models
mcp__demo-orcaslicer__get_profile mcp__demo-orcaslicer__list_profiles mcp__demo-orcaslicer__printer_status"
READ_TOOLS=$(echo $READ_TOOLS)   # one line

# Shows the tool calls of a stream-json run as they happen.
progress() { jq -r --unbuffered 'select(.type=="assistant") | .message.content[]? | select(.type=="tool_use") | "  · \(.name | sub("^mcp__demo-"; ""))"' 2>/dev/null || true; }

echo "== run folder: $RUN"
echo "== starting the workbenches on an empty data folder"
(cd "$REPO" && DEMO_DATA="$RUN/data" docker compose up -d --build)
for port in 8020 8030 8050; do
  for _ in $(seq 120); do curl -sf "http://localhost:$port/healthz" >/dev/null && break; sleep 1; done
  curl -sf "http://localhost:$port/healthz" >/dev/null || die "workbench on :$port did not come up"
done
echo "   watch: http://localhost:8030 (Fritzing)  http://localhost:8020 (OpenSCAD)  http://localhost:8050 (OrcaSlicer)"

# --- builder -----------------------------------------------------------------------------
BUILDER_SID=$(cat /proc/sys/kernel/random/uuid)
echo "$BUILDER_SID" > "$RUN/builder.session"
# Headless: a question would end the run unanswered (the slicer skill asks for filament and profile).
UNATTENDED="This run is unattended: nobody will answer questions until it ends. Where you would ask the person, pick a sensible default, say which and why, and carry on."
BUILDER_ALLOW="mcp__demo-fritzing mcp__demo-openscad mcp__demo-orcaslicer Skill"
[ "$BUILDER_WEB" = 1 ] && BUILDER_ALLOW="$BUILDER_ALLOW WebSearch WebFetch"
builder() {  # builder <first|resume> <prompt>
  local sess=(--session-id "$BUILDER_SID")
  [ "$1" = resume ] && sess=(--resume "$BUILDER_SID")
  (cd "$RUN/builder" && claude -p "$2" "${sess[@]}" "${MODEL_ARGS[@]}" \
    --mcp-config "$RUN/mcp.json" --strict-mcp-config \
    --append-system-prompt "$UNATTENDED" \
    --permission-mode dontAsk --allowedTools $BUILDER_ALLOW \
    --disallowedTools Bash Read Write Edit Glob Grep NotebookEdit Agent \
    --output-format stream-json --verbose) | tee -a "$RUN/builder.jsonl" | progress
}
echo "== builder: the example's prompt"
builder first "$PROMPT"
if [ -n "$FOLLOWUP" ]; then
  echo "== builder: follow-up"
  builder resume "$FOLLOWUP"
fi
jq -r 'select(.type=="result") | "---\n\(.result // "(no result)")\n\n(turns: \(.num_turns), cost: $\(.total_cost_usd // 0 | . * 100 | round / 100))\n"' \
  "$RUN/builder.jsonl" > "$RUN/builder-summary.md"

# The reporter asks the builder through this, in the builder's own session, read-only.
cat > "$RUN/ask-builder.sh" <<EOF
#!/usr/bin/env bash
# Asks the builder agent a question in its own session. It can look at the workbenches but not change them.
cd "$RUN/builder" && exec claude -p "\$*" --resume $BUILDER_SID ${MODEL_ARGS[*]} \\
  --mcp-config "$RUN/mcp.json" --strict-mcp-config \\
  --permission-mode dontAsk --allowedTools $READ_TOOLS \\
  --disallowedTools Bash Read Write Edit Glob Grep NotebookEdit Agent WebSearch WebFetch
EOF
chmod +x "$RUN/ask-builder.sh"

# --- collect what the workbenches hold ----------------------------------------------------
echo "== collecting files from the workbenches"
R=$RUN/report
# The first project of each workbench gets the example's file names; any further ones keep their project prefix.
n=0
for p in $(ls "$RUN/data/fritzing/projects" 2>/dev/null); do
  n=$((n+1)); pre=$p-; [ $n = 1 ] && pre=
  curl -sf "http://localhost:8030/api/projects/$p/download.fzz" -o "$R/$p.fzz" || true
  curl -sf "http://localhost:8030/api/projects/$p/wiring.md" -o "$R/${pre}wiring.md" || true
  curl -sf "http://localhost:8030/api/projects/$p/snapshot.png?view=schematic&w=1600" -o "$R/${pre}fritzing-schematic.png" || true
  if [ -f "$RUN/data/fritzing/projects/$p/enclosure.json" ]; then cp "$RUN/data/fritzing/projects/$p/enclosure.json" "$R/${pre}enclosure.json"; fi
done
n=0
for p in $(ls "$RUN/data/openscad/projects" 2>/dev/null); do
  n=$((n+1)); pre=$p-; [ $n = 1 ] && pre=
  for f in "$RUN/data/openscad/projects/$p"/*.scad; do
    [ -f "$f" ] || continue
    b=$(basename "$f"); [ "$b" = main.scad ] && b=case.scad
    cp "$f" "$R/$pre$b"
  done
  curl -sf "http://localhost:8020/api/projects/$p/model.stl" -o "$R/${pre}case.stl" || true
done
curl -sf http://localhost:8050/api/plates > "$RUN/plates.json" || true
for id in $(jq -r '.[]?.id // empty' "$RUN/plates.json" 2>/dev/null); do
  curl -sf "http://localhost:8050/api/plates/$id" > "$RUN/plate-$id.json" || true
  curl -sf "http://localhost:8050/api/plates/$id/slice" > "$RUN/slice-$id.json" || true
done
# Screenshots of the three UIs, named like the example's (needs Node 22+ and Chromium; CHROMIUM picks the binary).
FZ=$(ls "$RUN/data/fritzing/projects" 2>/dev/null | head -1)
SC=$(ls "$RUN/data/openscad/projects" 2>/dev/null | head -1)
PL=$(jq -r '.[0].id // empty' "$RUN/plates.json" 2>/dev/null || true)
SHOTS=()
[ -n "$FZ" ] && SHOTS+=("$R/fritzing-workbench.png@http://localhost:8030/#/$FZ")
[ -n "$SC" ] && SHOTS+=("$R/openscad-workbench.png@http://localhost:8020/#/$SC")
[ -n "$PL" ] && SHOTS+=("$R/orcaslicer-plate.png@http://localhost:8050/#/$PL@Preview")
if [ ${#SHOTS[@]} -gt 0 ] && command -v node >/dev/null; then
  node "$REPO/scripts/screenshots.mjs" "${SHOTS[@]}" || echo "   (some screenshots failed)"
fi
FILES=$(cd "$R" && ls -1)

# --- reporter ------------------------------------------------------------------------------
reporter() {  # reporter <prompt>
  (cd "$R" && claude -p "$1" "${MODEL_ARGS[@]}" \
    --mcp-config "$RUN/mcp.json" --strict-mcp-config \
    --permission-mode dontAsk \
    --allowedTools "Read(/$RUN/**)" "Write(/$R/**)" "Edit(/$R/**)" "Bash($RUN/ask-builder.sh:*)" $READ_TOOLS \
    --disallowedTools Glob Grep WebSearch WebFetch Agent \
    --output-format stream-json --verbose) | tee -a "$RUN/reporter.jsonl" | progress
}

echo "== reporter: README.md"
reporter "$(cat <<EOF
You write up a project that another agent (the builder) just did with the tinkerbench workbenches
(Fritzing for the circuit, OpenSCAD for the case, OrcaSlicer for slicing), all from one prompt.
Write README.md in the current folder ($R) for someone who wants to build it.

The builder's prompt:
> $PROMPT
${FOLLOWUP:+Follow-up prompt: > $FOLLOWUP}

Sources:
- Files collected from the workbenches, in this folder: $(echo $FILES)
- $RUN/builder-summary.md: the builder's final answers.
- $RUN/plates.json, $RUN/plate-*.json, $RUN/slice-*.json: the slicer plate and slice result, if any.
- The workbench MCP tools (read-only): check facts yourself (get_wiring, get_enclosure, list_parts, get_plate, ...).
- $RUN/ask-builder.sh "<question>": asks the builder in its own session. Run it as exactly that, a
  single command with the full path (no cd, no ./, nothing chained with ; or &&), or it is refused. Use it for every decision you
  can't read from the files: why this part, why this number of cells, what it assumed, what it could not
  check, which parts it imported and from where. Ask several focused questions, one at a time.

README.md, in this order:
- A title and a disclaimer that this was done in one go by an agent and was not built, measured or printed.
- "## The prompt": the prompt quoted verbatim, and how the builder read anything ambiguous in it.
- "## Files": a table of the files in this folder and what each is.
- "## Circuit (Fritzing workbench)": screenshots, the key design decisions with their reasoning
  (power, pins, parts), what to do before powering up, and what the checks reported.
- "## Case (OpenSCAD workbench)": screenshot, size, features, how it prints, the printability checks,
  how the case was built from the circuit, and a table of what to measure before printing.
- "## Slice (OrcaSlicer workbench)": presets, overrides and the result (time, filament, layers), if sliced.
- "## Not done".
Only state what the files, the tools or the builder's answers back up; say so where something is unknown.
Link the files with relative links and keep the file names as they are. The folder becomes
examples/$EXAMPLE/ in the tinkerbench repo, so link repo files from there (../../scripts/blind-run.sh,
../../openscad_viewer/internal/render/library/workbench.scad). Say near the top that this is a blind run
made with \`task blind:run\` (link the script): the builder started from empty workbenches with no access to
the repo or an earlier example. Say that case.scad was main.scad in the workbench, and that outside the
workbench workbench.scad (linked above) must sit next to it.
EOF
)"

# What the builder used, as a "## Cost" section before "## Not done" (or at the end).
if [ -s "$R/README.md" ] && COST=$("$REPO/scripts/run-cost.sh" "$RUN"); then
  COST="$COST" python3 - "$R/README.md" <<'PY'
import os, sys
p = sys.argv[1]; s = open(p).read(); c = os.environ["COST"].rstrip() + "\n\n"
s = s.replace("## Not done", c + "## Not done", 1) if "## Not done" in s else s.rstrip() + "\n\n" + c
open(p, "w").write(s)
PY
fi

if [ "$UPDATE_EXAMPLE" = 1 ] && [ -s "$R/README.md" ]; then
  echo "== replacing examples/$EXAMPLE with the run's report"
  find "$EX_DIR" -mindepth 1 -delete
  cp -r "$R"/. "$EX_DIR"/
  (cd "$REPO" && git status --short -- "examples/$EXAMPLE")
  echo "   check it with: git status examples/$EXAMPLE; to undo: git restore examples/$EXAMPLE && git clean -fd examples/$EXAMPLE"
else
  echo "== examples/$EXAMPLE left as it was"
fi

echo
echo "== done. Report: $R/README.md"
echo "   transcripts: $RUN/builder.jsonl, $RUN/reporter.jsonl; more questions: $RUN/ask-builder.sh \"...\""
echo "   the workbenches still run on this run's data; 'task demo:up' goes back to ./data"
echo "   (the run's data/ belongs to root, as the containers wrote it: remove it with sudo)"

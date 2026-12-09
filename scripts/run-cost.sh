#!/usr/bin/env bash
# Prints a "## Cost" markdown section for a blind run: what the builder agent used to design the
# circuit and the case (the example's prompt) and to slice it (the follow-up), from the result
# lines Claude Code writes at the end of each call in builder.jsonl.
#
#   scripts/run-cost.sh <run folder>            # e.g. ~/tinkerbench-blind/esp32-temperature-sensor-<time>
#
# total_cost_usd is what Claude Code reports at API prices, and it adds up over a resumed session,
# so the cost of each call is the difference to the one before.
set -euo pipefail
RUN=${1:?usage: run-cost.sh <run folder>}
LOG=$RUN/builder.jsonl
[ -s "$LOG" ] || { echo "run-cost: no $LOG" >&2; exit 1; }

jq -rs '
  def k: if . >= 1000000 then "\(. / 100000 | round / 10) M" elif . >= 1000 then "\(. / 1000 | round) k" else tostring end;
  def mins: (. / 60000) | if . < 1 then "<1 min" else "\(round) min" end;
  def usd: (. * 100 | round) as $c | "$\($c / 100 | floor).\($c % 100 | tostring | if length < 2 then "0" + . else . end)";
  [.[] | select(.type == "result")] as $r
  | if ($r | length) == 0 then error("no finished calls in builder.jsonl") else . end
  | [range(0; $r | length) as $i | $r[$i]
      | { step: (if $i == 0 then "Circuit and case (the prompt)" elif $i == 1 then "Slicing (the follow-up)" else "Follow-up \($i)" end),
          turns: .num_turns, ms: .duration_ms,
          input: (.usage.input_tokens + .usage.cache_creation_input_tokens + .usage.cache_read_input_tokens),
          cached: .usage.cache_read_input_tokens, output: .usage.output_tokens,
          cost: (.total_cost_usd - (if $i == 0 then 0 else $r[$i - 1].total_cost_usd end)) }] as $rows
  | ($r | last | .modelUsage // {} | keys | join(", ")) as $models
  | "## Cost\n",
    "What the builder agent used, as Claude Code reported it (API prices; on a subscription plan this is usage, not a bill). Models: \($models).\n",
    "| Step | Turns | Time | Tokens in (of which cached) | Tokens out | Cost |",
    "|---|---|---|---|---|---|",
    ($rows[] | "| \(.step) | \(.turns) | \(.ms | mins) | \(.input | k) (\(.cached | k)) | \(.output | k) | \(.cost | usd) |"),
    "| **Total** | \($rows | map(.turns) | add) | \($rows | map(.ms) | add | mins) | \($rows | map(.input) | add | k) (\($rows | map(.cached) | add | k)) | \($rows | map(.output) | add | k) | **\($r | last | .total_cost_usd | usd)** |",
    "",
    "Writing this README (a second agent asking the builder about its decisions) is not included."
' "$LOG"

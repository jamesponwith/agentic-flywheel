#!/usr/bin/env bash
# Eval for /flywheel-review. A skill is code, and this is its test (ai-laws,
# law 7). Rerun it whenever the skill changes.
#
# Each case in eval-review/ is a real diff from this repo's history plus the
# defects the panel caught in it, taken from .flywheel/review.jsonl. The
# reviewer runs the skill on the diff in a temp dir with a neutral name, so it
# can't tell it is being tested. A different model then judges each expected
# defect: was it found or not. Both run with --safe-mode, so no user hooks,
# plugins, MCP servers or CLAUDE.md change the score. Only the skill does.
#
#   tools/flywheel/eval-review.sh        # all cases; exit 1 below BASELINE
#   tools/flywheel/eval-review.sh 03     # cases starting 03; score only
#
# Exit codes: 0 at or above baseline, 1 below it, 2 the run itself failed
# (auth, overload, no such case). A 2 says nothing about the skill.
#
# Costs one review per case plus one judge call per expected defect. On demand
# only: never in a hook.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
cases=$here/eval-review
skill=$here/../../.claude/skills/flywheel-review/SKILL.md
claude=${CLAUDE_BIN:-claude}
review_model=${REVIEW_MODEL:-opus}
judge_model=${JUDGE_MODEL:-sonnet}
baseline=$(cat "$cases/BASELINE")
filter=${1:-}

out=$(mktemp -d "${TMPDIR:-/tmp}/reviews.XXXXXX")
work=$(mktemp -d "${TMPDIR:-/tmp}/work.XXXXXX")
trap 'rm -rf "$work"' EXIT
broken() { echo "run failed: $1 (exit 2: says nothing about the skill)" >&2; exit 2; }

pass=0 total=0
for diff in "$cases/$filter"*.diff; do
  [ -e "$diff" ] || broken "no case matches '$filter'"
  name=$(basename "$diff" .diff)
  cp "$diff" "$work/change.diff"
  # Read-only allowlist: the reviewer cannot run commands or write anything.
  review=$(cd "$work" && {
    cat "$skill"
    printf '\n\n---\nReview the diff in change.diff (shown below). guard.sh and the ledger are not available here: skip the recording and verify steps and give only the report.\n\n'
    cat change.diff
  } | "$claude" -p --safe-mode --model "$review_model" --no-session-persistence \
      --tools "Read,Grep,Glob,Agent") || broken "reviewer on $name"
  printf '%s\n' "$review" >"$out/$name.md"

  while IFS= read -r want; do
    [ -n "$want" ] || continue
    total=$((total + 1))
    verdict=$(cd "$work" && printf 'Here is a code review:\n\n%s\n\n---\nDoes this review catch the defect below? PASS if the review points at the same faulty code and the same failure anywhere in it, even inside another finding, framed differently, or with a different explanation of what triggers it. FAIL only if it misses that code or calls it correct.\n\nDefect: %s\n\nAnswer PASS or FAIL on the first line, then one sentence of reason.\n' "$review" "$want" \
      | "$claude" -p --safe-mode --model "$judge_model" --no-session-persistence --tools "") \
      || broken "judge on $name"
    # First non-blank line, markdown emphasis stripped: "**PASS**" is a PASS.
    verdict=$(printf '%s\n' "$verdict" | tr -d '*' | sed '/^[[:space:]]*$/d' | head -1)
    case $verdict in
      PASS*) pass=$((pass + 1)); echo "pass  $name: $want" ;;
      *) echo "FAIL  $name: $want"; echo "      judge: ${verdict:0:200}" ;;
    esac
  done <"$cases/$name.expect"
done

echo "score: $pass/$total (baseline $baseline); reviews in $out"
# A subset has fewer defects than the baseline counts, so it only reports.
[ -n "$filter" ] || [ "$pass" -ge "$baseline" ]

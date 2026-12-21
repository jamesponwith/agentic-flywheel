#!/usr/bin/env bash
# Eval for /flywheel-review. A skill is code, and this is its test (ai-laws,
# law 7). Rerun it whenever the skill changes.
#
# Each case in eval-review/ is a real diff from this repo's history plus the
# defects the panel caught in it, taken from .flywheel/review.jsonl. The
# reviewer runs the skill on the diff in a temp dir with a neutral name, so it
# can't tell it is being tested. A different model then judges each expected
# defect: was it found or not. Exits 1 if the score falls below BASELINE.
#
#   tools/flywheel/eval-review.sh            # all cases
#   tools/flywheel/eval-review.sh 03         # cases whose name starts with 03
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

out=$(mktemp -d "${TMPDIR:-/tmp}/reviews.XXXXXX")
pass=0 total=0
for diff in "$cases/${1:-}"*.diff; do
  name=$(basename "$diff" .diff)
  work=$(mktemp -d "${TMPDIR:-/tmp}/work.XXXXXX")
  cp "$diff" "$work/change.diff"
  # Read-only reviewer: no shell or writes, so it cannot touch a real ledger.
  review=$(cd "$work" && {
    cat "$skill"
    printf '\n\n---\nReview the diff in change.diff (shown below). guard.sh and the ledger are not available here: skip the recording and verify steps and give only the report.\n\n'
    cat change.diff
  } | "$claude" -p --model "$review_model" --no-session-persistence \
      --disallowedTools Bash Edit Write NotebookEdit WebFetch WebSearch)
  rm -rf "$work"
  printf '%s\n' "$review" >"$out/$name.md"

  while IFS= read -r want; do
    [ -n "$want" ] || continue
    total=$((total + 1))
    # The judge also runs in a neutral dir: no project CLAUDE.md or hooks.
    verdict=$(cd "$out" && printf 'Here is a code review:\n\n%s\n\n---\nDoes this review catch the defect below? PASS if the review points at the same faulty code and the same failure anywhere in it, even inside another finding, framed differently, or with a different explanation of what triggers it. FAIL only if it misses that code or calls it correct.\n\nDefect: %s\n\nAnswer PASS or FAIL on the first line, then one sentence of reason.\n' "$review" "$want" \
      | "$claude" -p --model "$judge_model" --no-session-persistence --tools "" | head -1)
    case $verdict in
      PASS*) pass=$((pass + 1)); echo "pass  $name: $want" ;;
      *) echo "FAIL  $name: $want"; echo "      judge: ${verdict:0:200}" ;;
    esac
  done <"$cases/$name.expect"
done

echo "score: $pass/$total (baseline $baseline); reviews in $out"
[ "$pass" -ge "$baseline" ]

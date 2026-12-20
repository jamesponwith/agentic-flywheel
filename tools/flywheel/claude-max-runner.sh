#!/usr/bin/env bash
# Run the published Claude Code CLI with the user's first-party subscription.
# The OpenCode Go key is held by llm-resiliency-router and never enters Claude.
set -euo pipefail

if [ "${1:-}" != "-p" ] || [ -z "${2:-}" ]; then
  printf '%s\n' 'expected -p prompt arguments' >&2
  exit 64
fi
prompt=$2
unset OPENCODE_API_KEY OPENAI_API_KEY ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN ANTHROPIC_BASE_URL
unset GITHUB_TOKEN GH_TOKEN FLYWHEEL_BLACKBIRD_TOKEN

allowed="Read Edit Write Glob Grep Bash(pwd *) Bash(ls *) Bash(bd *) Bash(git status *) Bash(git diff *) Bash(git log *) Bash(git rev-parse *) Bash(git branch *) Bash(git worktree *) Bash(git show *) Bash(git add *) Bash(git commit *) Bash(gofmt *) Bash(go test *) Bash(go vet *) Bash(go build *) Bash(lefthook run *) Bash(tools/flywheel/guard.sh check *) Bash(tools/flywheel/guard.sh log *) Bash(tools/flywheel/guard.sh finding *) Bash(tools/flywheel/guard.sh status *)"
denied="Bash(git push *) Bash(git tag *) Bash(git reset --hard *) Bash(git clean *) Bash(git merge *) Bash(git checkout *) Bash(gh *) Bash(./deploy.sh *) Bash(tools/flywheel/guard.sh stop *) Bash(tools/flywheel/guard.sh resume *) Bash(env *) Bash(printenv *) Bash(security *)"

exec claude --model opus -p "$prompt" --output-format json --max-turns 300 \
  --permission-mode dontAsk --permission-prompts none \
  --allowed-tools "$allowed" --disallowed-tools "$denied"

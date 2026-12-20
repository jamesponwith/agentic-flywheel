#!/usr/bin/env bash
# OpenCode Go through the local router. The router process owns OPENCODE_API_KEY;
# this runner deliberately removes it before OpenCode and its tools start.
set -euo pipefail

model="${1:-}"
prompt="${2:-}"
case "$model" in
  kimi-k2.7-code | glm-5.3-flash | grok-4.7) ;;
  *) printf 'unsupported fleet model: %s\n' "$model" >&2; exit 64 ;;
esac
[ -n "$prompt" ] || { printf '%s\n' 'fleet prompt is required' >&2; exit 64; }
[ -n "${FLYWHEEL_RUN_ID:-}" ] || { printf '%s\n' 'FLYWHEEL_RUN_ID is required' >&2; exit 64; }

unset OPENCODE_API_KEY OPENAI_API_KEY ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN CLAUDE_CODE_OAUTH_TOKEN
unset GITHUB_TOKEN GH_TOKEN FLYWHEEL_BLACKBIRD_TOKEN

workspace="${FLYWHEEL_WORKSPACE:-$HOME/Workspace}"
router_base="${FLEET_ROUTER_BASE_URL:-http://127.0.0.1:8484/v1}"
router_config="$workspace/agentic-flywheel/tools/flywheel/opencode-router.jsonc"
if [ ! -r "$router_config" ]; then
  router_config="$PWD/tools/flywheel/opencode-router.jsonc"
  if [ ! -r "$router_config" ]; then
    printf 'fleet OpenCode config not found: %s (set FLYWHEEL_WORKSPACE)\n' "$router_config" >&2
    exit 66
  fi
fi
if ! curl -fsS --max-time 3 "${router_base%/v1}/healthz" >/dev/null; then
  printf 'fleet router unavailable at %s\n' "${router_base%/v1}" >&2
  exit 69
fi
fallback_url="${FLEET_OLLAMA_URL:-http://127.0.0.1:11434}"
if ! curl -fsS --max-time 2 "${fallback_url}/api/tags" >/dev/null 2>&1; then
  printf 'fleet notice: Ollama fallback is cold at %s; subscriptions stay primary\n' "$fallback_url" >&2
  if [ "${FLEET_REQUIRE_FALLBACK:-}" = 1 ]; then
    exit 69
  fi
fi

# Inline config loads last, so parent/project settings cannot redirect this
# runner around the router or weaken its local-only permissions.
unset OPENCODE_CONFIG OPENCODE_CONFIG_DIR OPENCODE_CONFIG_CONTENT
export OPENCODE_CONFIG_CONTENT="$(< "$router_config")"

exec opencode run --pure --model "fleet-router/$model" --format json "$prompt"

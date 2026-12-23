#!/usr/bin/env bash
# Claude Code PreToolUse guard: an AI agent never merges into main.
# The repository owner merges every pull request themselves in GitHub.
# Blocks (exit 2) any tool call that would merge a pull request, turn on
# auto-merge, call the merges API, or push to main/master directly.
input="$(cat)"
pattern='pulls/[0-9]+/merge|pulls/[0-9]+/ccr/auto_merge|repos/[^ ]+/merges|gh +pr +merge|merge_pull_request|enable_auto_merge|git +push[^|;&]*[ :+](refs/heads/)?(main|master)([ "'"'"']|$)|git +push[^|;&]* --(force|mirror)[^|;&]*(main|master)'
if printf '%s' "$input" | grep -Eiq -- "$pattern"; then
  echo "Blocked: AI agents never merge pull requests or push to main in this repository. Only the owner merges, in GitHub. Push to your own branch and ask the owner to review and merge." >&2
  exit 2
fi
exit 0

#!/usr/bin/env bash
# Posts the brief from PROGRESS.md to the pinned "FarmExc Build — Daily 10:00 Progress Log" issue.
set -euo pipefail

TITLE="FarmExc Build — Daily 10:00 Progress Log"
OLD_TITLE="FarmExc Build — Daily 13:00 Progress Log"

if [[ "${MANUAL:-false}" != "true" ]]; then
  offset=$(TZ=Asia/Jerusalem date +%z)   # +0200 winter, +0300 summer
  case "$offset/${SCHEDULE:-}" in
    "+0200/0 8 * * *"|"+0300/0 7 * * *") ;;
    *) echo "Schedule '${SCHEDULE:-}' is not the 10:00 Israel slot at offset $offset; the other run posts."; exit 0 ;;
  esac
fi

brief=$(sed -n '/<!-- brief:start -->/,/<!-- brief:end -->/p' PROGRESS.md | sed '1d;$d')
commits=$(git log --since="24 hours ago" --oneline | wc -l | tr -d ' ')
date_il=$(TZ=Asia/Jerusalem date '+%A %-d %B %Y')

body=$(printf '**%s — 10:00 report**\n\n%s\n\n_Commits in the last 24 hours: %s_\n' "$date_il" "$brief" "$commits")

find_issue() {
  gh issue list --state open --search "\"$1\" in:title" --json number,title \
    --jq ".[] | select(.title == \"$1\") | .number" | head -1
}

issue=$(find_issue "$TITLE")
if [[ -z "$issue" ]]; then
  issue=$(find_issue "$OLD_TITLE")
  if [[ -n "$issue" ]]; then
    gh issue edit "$issue" --title "$TITLE" --body "Daily build reports are posted here as comments at 10:00 Israel time."
  fi
fi
if [[ -z "$issue" ]]; then
  url=$(gh issue create --title "$TITLE" --body "Daily build reports are posted here as comments at 10:00 Israel time.")
  issue=${url##*/}
  gh issue pin "$issue" || echo "Could not pin issue $issue"
fi
gh issue comment "$issue" --body "$body"
echo "Posted to issue #$issue"

#!/usr/bin/env bash
# Posts the brief from PROGRESS.md to the pinned "FarmExc Build — Daily 13:00 Progress Log" issue.
set -euo pipefail

TITLE="FarmExc Build — Daily 13:00 Progress Log"
hour=$(TZ=Asia/Jerusalem date +%H)
if [[ "${MANUAL:-false}" != "true" && "$hour" != "13" ]]; then
  echo "It is ${hour}:00 in Israel; the other scheduled run will post."
  exit 0
fi

brief=$(sed -n '/<!-- brief:start -->/,/<!-- brief:end -->/p' PROGRESS.md | sed '1d;$d')
commits=$(git log --since="24 hours ago" --oneline | wc -l | tr -d ' ')
date_il=$(TZ=Asia/Jerusalem date '+%A %-d %B %Y')

body=$(printf '**%s — 13:00 report**\n\n%s\n\n_Commits in the last 24 hours: %s_\n' "$date_il" "$brief" "$commits")

issue=$(gh issue list --state open --search "\"$TITLE\" in:title" --json number,title \
  --jq ".[] | select(.title == \"$TITLE\") | .number" | head -1)
if [[ -z "$issue" ]]; then
  url=$(gh issue create --title "$TITLE" --body "Daily build reports are posted here as comments at 13:00 Israel time.")
  issue=${url##*/}
  gh issue pin "$issue" || echo "Could not pin issue $issue"
fi
gh issue comment "$issue" --body "$body"
echo "Posted to issue #$issue"

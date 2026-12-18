#!/usr/bin/env bash
# fuzz-smoke.sh [fuzztime]: run every Fuzz* target in the repo for a short, bounded time.
#
# `go test -fuzz` accepts exactly ONE package and ONE target per invocation, so this lists the targets
# (`go test -list`) and runs them one by one. Targets behind a build tag (integration) are not listed.
# A crashing input is written to <pkg>/testdata/fuzz/<Target>/ by the go tool: commit it as a regression
# seed in the PR that fixes the bug (it then runs on every plain `go test`).
#
# Usage: scripts/fuzz-smoke.sh            # 10s per target (PR gate)
#        scripts/fuzz-smoke.sh 5m         # nightly
set -euo pipefail

FUZZTIME="${1:-10s}"
GO="${GO:-go}"

targets="$("$GO" test -list '^Fuzz' ./... | awk '
  /^Fuzz[A-Za-z0-9_]*$/ { names[++n] = $0; next }
  /^ok[ \t]/            { for (i = 1; i <= n; i++) print $2 " " names[i]; n = 0; next }
  /^\?[ \t]/            { n = 0 }
')"

if [[ -z "$targets" ]]; then
  echo "fuzz-smoke: no Fuzz* targets found (fleet rule: every service has at least one)" >&2
  exit 1
fi

failed=0
count=0
while read -r pkg name; do
  count=$((count + 1))
  echo "==> fuzz $pkg $name ($FUZZTIME)"
  if ! "$GO" test "$pkg" -run '^$' -fuzz "^${name}\$" -fuzztime "$FUZZTIME"; then
    echo "::error::fuzz target $name in $pkg failed; the crashing input is under testdata/fuzz/$name/" >&2
    failed=1
  fi
done <<< "$targets"

echo "fuzz-smoke: $count target(s), $([[ $failed -eq 0 ]] && echo ok || echo FAILED)"
exit "$failed"

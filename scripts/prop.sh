#!/usr/bin/env bash
# prop.sh [checks]: run the rapid property tests at a higher check count.
#
# rapid registers its `-rapid.checks` flag only in test binaries that import it, so
# `go test ./... -rapid.checks=N` fails ("flag provided but not defined") in every package
# that does not. List the packages whose tests import pgregory.net/rapid and run just those.
set -euo pipefail

CHECKS="${1:-1000}"
GO="${GO:-go}"

pkgs="$("$GO" list -f '{{.ImportPath}} {{join .TestImports " "}} {{join .XTestImports " "}}' ./... \
  | awk '/pgregory.net\/rapid/ { print $1 }')"

if [[ -z "$pkgs" ]]; then
  echo "prop: no package imports pgregory.net/rapid in its tests (fleet rule: every service has at least one property test)" >&2
  exit 1
fi

# shellcheck disable=SC2086
"$GO" test $pkgs -run 'Prop' -rapid.checks="$CHECKS" -count=1

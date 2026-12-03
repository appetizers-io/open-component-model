#!/usr/bin/env bash
# F5: the OCM v1 compatibility conformance suite still calls "ocm get cv ... --detail full",
# a flag that 17bd44c removed. Builds the CLI of the current checkout and runs the suite.
# Needs OCM_V1_BIN (the pinned v1 CLI, see conformance/scenarios/compatibility/install.sh).
# Exit 0 = suite passes, 1 = reproduced (unknown flag --detail), 2 = inconclusive.
set -uo pipefail
root=$(git rev-parse --show-toplevel)
: "${OCM_V1_BIN:?set OCM_V1_BIN to the OCM v1 CLI (task conformance/scenarios/compatibility:install)}"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
(cd "$root/bindings/go" && go build -o "$tmp/ocm" ./cli) || exit 2
out=$(cd "$root/bindings/go" && GOPATH="$(go env GOPATH)" GOMODCACHE="$(go env GOMODCACHE)" GOCACHE="$(go env GOCACHE)" HOME="$tmp" OCM_V1_BIN="$OCM_V1_BIN" OCM_V2_BIN="$tmp/ocm" \
  go test "$root"/conformance/scenarios/compatibility/tests/conformance/*_test.go -count=1 -v 2>&1)
echo "$out" | grep -E '^(--- |ok|FAIL)|unknown flag'
if echo "$out" | grep -q 'unknown flag: --detail'; then exit 1; fi
echo "$out" | grep -q '^ok' && exit 0
exit 2

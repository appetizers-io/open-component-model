# Shared setup: build the ocm CLI from this checkout once and give each script a temp dir.
# Exit contract for every repro: 0 = correct behaviour, 1 = finding reproduced, other = inconclusive.
set -uo pipefail
ROOT=$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)
OCM=${OCM:-$ROOT/bindings/go/cli/tmp/bin/ocm}
[ -x "$OCM" ] || (cd "$ROOT" && task bindings/go/cli:build >/dev/null) || exit 2
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT; cd "$TMP"

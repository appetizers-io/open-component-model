#!/usr/bin/env bash
# Runs the TOI evidence for PR #4467 against OCM v1 (open-component-model/ocm), the
# implementation ADR 0034 ports. Uses v1's mock driver, so no container runtime is needed.
# Usage: run-v1.sh <path to an open-component-model/ocm checkout, tested at 6b29eb9d6>
set -euo pipefail
v1="${1:?path to open-component-model/ocm checkout}"
here="$(cd "$(dirname "$0")" && pwd)"
target="$v1/api/ocm/tools/toi/install/review_pr4467_test.go"
cp "$here/v1_toi_review_pr4467_test.go" "$target"
trap 'rm -f "$target"' EXIT
cd "$v1"
go test -v ./api/ocm/tools/toi/install/ -count=1 -run . -ginkgo.focus "review PR 4467" -ginkgo.v -ginkgo.no-color

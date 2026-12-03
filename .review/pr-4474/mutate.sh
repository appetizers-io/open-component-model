#!/usr/bin/env bash
# Mutation checks on the PR head (3cd5ce2): break one decision point at a time, keep the
# package compiling, and record which tests catch it (PR unit tests, PR CLI integration
# test, the proposed v1 conformance test against a CLI built from the mutant).
set -u
S=$(cd "$(dirname "$0")" && pwd)
P=/Users/mbruns/dev/sap/open-component-model
E=$P/.claude/worktrees/ocm-review/pr-4474/evidence
V1=$P/conformance/scenarios/compatibility/tmp/ocmv1/v0.55.0/ocm
M=$S/mut
git -C "$P" worktree remove --force "$M" >/dev/null 2>&1
git -C "$P" worktree add --detach "$M" 3cd5ce20062d74bcab60a554913749aae5785ce4 >/dev/null 2>&1 || exit 2
cp "$E/conformance/scenarios/compatibility/tests/conformance/ocmv1_signed_helm_copy_integration_test.go" "$M/conformance/scenarios/compatibility/tests/conformance/"

mutate() { # id file old new
  python3 -I - "$M/bindings/go/$2" "$3" "$4" <<'EOF'
import sys
p, old, new = sys.argv[1:4]
s = open(p).read()
assert s.count(old) == 1, f"pattern count {s.count(old)} in {p}"
open(p, "w").write(s.replace(old, new))
EOF
}
report() {
  local id=$1; local go=$M/bindings/go
  ( cd "$go" && go build ./transfer/... ./cli/... ) >/dev/null 2>&1 || { echo "$id: BUILD FAILED (mutation invalid)"; git -C "$M" checkout -q -- bindings/go; return; }
  unit=$(cd "$go" && go test -count=1 ./transfer/internal/ ./transfer/v1alpha1/... 2>&1 | grep -E '^--- FAIL' | sed 's/--- FAIL: //; s/ (.*//' | sort -u | tr '\n' ' ')
  integ=$(cd "$go" && go test -count=1 -run 'Test_Integration_Transfer_HelmChart_SignedCopyVerifies' ./cli/integration/ 2>&1 | grep -E '^--- FAIL' | sed 's/--- FAIL: //; s/ (.*//' | tr '\n' ' ')
  (cd "$go" && go build -o "$S/bin/ocm-mut" ./cli) >/dev/null 2>&1
  conf=$(cd "$go" && OCM_V1_BIN=$V1 OCM_V2_BIN=$S/bin/ocm-mut go test -count=1 -run 'Test_Integration_OCMv1SignedHelmChartCopy' "$M"/conformance/scenarios/compatibility/tests/conformance/*_test.go 2>&1 | grep -E '^--- FAIL' | sed 's/--- FAIL: //; s/ (.*//' | tr '\n' ' ')
  echo "$id"
  echo "   unit:        ${unit:-none failed}"
  echo "   cli integ:   ${integ:-none failed}"
  echo "   conformance: ${conf:-none failed}"
  git -C "$M" checkout -q -- bindings/go
}

mutate M3 transfer/internal/helm.go '"mediaType": registry.ChartLayerMediaType,' '"mediaType": registry.ChartLayerMediaType[:0] + "application/gzip",'
report "M3 media type override back to application/gzip"

mutate M4 transfer/internal/oci_uploader.go 'if isHTTPHelmChart(acc) {' 'if false && isHTTPHelmChart(acc) {'
report "M4 OCI uploader accepts HTTP charts again (explicit match)"

mutate M5 transfer/v1alpha1/spec/oci_uploader.go '  && (resource.access.isType(["OCIImage", "relativeOciReference"])
    || (resource.access.isType("Helm")
      && has(resource.access.helmRepository)
      && resource.access.helmRepository.startsWith("oci://"))' '  && (resource.access.isType(["OCIImage", "relativeOciReference", "Helm"])'
report "M5 default OCI uploader match selects every Helm chart again"

git -C "$P" worktree remove --force "$M"

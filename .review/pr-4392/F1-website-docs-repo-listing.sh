#!/usr/bin/env bash
# PR 4392 / F1: two website guides still document the pre-PR repository listing output.
#
# Expected: the commands shown in
#   website/content/docs/guides/pack/add-sboms.md:201
#     ocm get cv ./transport-archive/ -o yaml | grep -A6 artifact-references
#   website/content/docs/getting-started/create-component-version.md:377
#     ocm get cv ./transport-archive   (documented output has VERSION and PROVIDER columns)
# produce the output the guides show.
# Actual on the PR head: --detail now defaults to names for a repository
# reference, so -o yaml prints only "- component: <name>" (the grep finds
# nothing) and the table has a single COMPONENT column.
#
# Contract: exit 0 = docs match behaviour, exit 1 = reproduced, other = setup problem.
#   REPO_ROOT=/path/to/checkout bash .review/pr-4392/F1-website-docs-repo-listing.sh
set -euo pipefail

REPO_ROOT="${REPO_ROOT:-$(git rev-parse --show-toplevel)}"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
setup_fail() { echo "SETUP FAILED: $*" >&2; exit 2; }

(cd "$REPO_ROOT/bindings/go/cli" && CGO_ENABLED=0 go build -o "$WORK/ocm" .) || setup_fail "cli build"
OCM="$WORK/ocm"

cd "$WORK"
cat > constructor.yaml <<'YAML'
components:
- name: github.com/acme.org/helloworld
  version: 1.0.0
  provider:
    name: acme.org
  labels:
  - name: ocm.software/artifact-references
    signing: true
    value:
    - identity:
        name: ocm-cli
  resources:
  - name: text
    version: 1.0.0
    type: plainText
    input:
      type: UTF8/v1
      text: hello
YAML
"$OCM" add cv --repository ./transport-archive --constructor constructor.yaml >/dev/null 2>&1 || setup_fail "add cv"

fail=0

# add-sboms.md:201
yaml_out="$("$OCM" get cv ./transport-archive/ -o yaml 2>/dev/null)"
grep_out="$(printf '%s\n' "$yaml_out" | grep -A6 artifact-references || true)"
echo "--- ocm get cv ./transport-archive/ -o yaml | grep -A6 artifact-references"
echo "${grep_out:-<empty>}"
if [[ -z "$grep_out" ]]; then
  echo "REPRODUCED (add-sboms.md:201): grep finds no artifact-references label; -o yaml printed:"
  printf '%s\n' "$yaml_out"
  fail=1
fi

# create-component-version.md:377
table_out="$("$OCM" get cv ./transport-archive 2>/dev/null)"
echo "--- ocm get cv ./transport-archive"
echo "$table_out"
if ! grep -qi 'VERSION' <<<"$table_out" || ! grep -qi 'PROVIDER' <<<"$table_out"; then
  echo "REPRODUCED (create-component-version.md:377): documented VERSION/PROVIDER columns are missing"
  fail=1
fi

if [[ $fail -ne 0 ]]; then exit 1; fi
echo "OK: documented commands produce the documented output"

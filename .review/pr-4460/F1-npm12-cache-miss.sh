#!/usr/bin/env bash
# PR 4460 / F1: on a cache miss, website-npm-ci fails under the npm version website/package.json declares.
#
# website/package.json pins packageManager npm@12.x. npm 12 blocks dependency install scripts that are
# not listed in allowScripts, so hugo-extended's postinstall does not run during `npm ci` and
# node_modules/hugo-extended/bin/hugo is never created. The composite action's cache-miss branch then
# runs `cp website/node_modules/hugo-extended/bin/hugo ~/.cache/hugo-extended/hugo` and fails.
# On the merge base the install step is a plain `npm ci`, which succeeds, and hugo-extended's CLI
# wrapper downloads the binary on first use ("Hugo is missing, reinstalling now...").
#
# Expected: the dependency-install step succeeds on a cold cache with the declared npm version.
# Actual on 99b41f1c0e: "Place Hugo binary" fails with cp: ... No such file or directory.
#
# Contract (verify.sh): exit 0 = behaves correctly, exit 1 = finding reproduced, anything else =
# setup problem (inconclusive). Needs node, npx (registry access) and yq. Run from any checkout:
#   REPO_ROOT=/path/to/checkout bash .review/pr-4460/F1-npm12-cache-miss.sh
set -euo pipefail

REPO_ROOT="${REPO_ROOT:-$(git rev-parse --show-toplevel)}"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
setup_fail() { echo "SETUP FAILED: $*" >&2; exit 2; }
command -v yq >/dev/null || setup_fail "yq not found"

# --- fixture: copy only what `npm ci` in website/ needs; HOME is a fresh dir = cold Actions cache ---
mkdir -p "$WORK/website/scripts" "$WORK/home"
cp "$REPO_ROOT/website/package.json" "$REPO_ROOT/website/package-lock.json" "$WORK/website/"
cp "$REPO_ROOT/website/scripts/link-dart-sass.js" "$WORK/website/scripts/"
pm="$(node -p "require('$REPO_ROOT/website/package.json').packageManager")" || setup_fail "packageManager"
[[ "$pm" == npm@* ]] || setup_fail "unexpected packageManager $pm"
npm_v="${pm#npm@}"; npm_v="${npm_v%%+*}"
echo "declared package manager: npm $npm_v"
npx -y "npm@$npm_v" --version >/dev/null || setup_fail "cannot fetch npm $npm_v"

action="$REPO_ROOT/.github/actions/website-npm-ci/action.yml"
set +e
if [[ -f "$action" ]]; then
  echo "head flow: steps of $action with cache-hit=''"
  ( cd "$WORK/website" && HOME="$WORK/home" HUGO_SKIP_DOWNLOAD='' npx -y "npm@$npm_v" ci --no-audit --no-fund ) 2>&1 | tail -6
  rc=${PIPESTATUS[0]}
  if [[ $rc -eq 0 ]]; then
    place="$(yq -r '.runs.steps[] | select(.name == "Place Hugo binary") | .run' "$action")"
    [[ -n "$place" && "$place" != null ]] || { set -e; setup_fail "Place Hugo binary step not found"; }
    ( cd "$WORK" && HOME="$WORK/home" CACHE_HIT='' bash -e -o pipefail -c "$place" ) 2>&1
    rc=$?
  fi
else
  echo "base flow: plain npm ci in website/"
  ( cd "$WORK/website" && HOME="$WORK/home" npx -y "npm@$npm_v" ci --no-audit --no-fund ) 2>&1 | tail -6
  rc=${PIPESTATUS[0]}
fi
set -e

# --- assert the CORRECT behaviour: installing website deps on a cold cache succeeds -----------
if [[ $rc -ne 0 ]]; then
  echo "REPRODUCED: dependency install step failed with exit $rc on a cold cache (npm $npm_v)"; exit 1
fi
echo "OK: dependency install step succeeds on a cold cache (npm $npm_v)"

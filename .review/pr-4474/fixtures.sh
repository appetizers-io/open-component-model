#!/usr/bin/env bash
# Pre-PR v2 fixtures for PR #4474: CVs created and transferred by the base CLI (e2a8dab).
# v1 fixtures (v1-src, v1-copy) are created separately with OCM v1 v0.55.0.
set -u
S=$(cd "$(dirname "$0")" && pwd); F=$S/fx; B=$S/bin/ocm-base; H=$S/bin/ocm-head
C=(--config "$F/v2cfg.yaml" --loglevel error)
R=ocm.software/pr4474-v2:1.0.0; RO=ocm.software/pr4474-v2oci:1.0.0
cd "$F"
rm -rf v2b-src v2h-src pp-copy pp-copy-resigned pp-v1copy
step() { echo "## $*"; "$@" >"$F/last.log" 2>&1; rc=$?; [ $rc -ne 0 ] && grep -E 'Error' "$F/last.log" | head -2; echo "   rc=$rc"; }

# v2 CV made before the PR, signed (HTTP + oci:// helm access)
step "$B" add cv --repository "ctf::$F/v2b-src" --constructor v2.yaml "${C[@]}"
step "$B" sign cv "ctf::$F/v2b-src//$R" "${C[@]}"
step "$B" sign cv "ctf::$F/v2b-src//$RO" "${C[@]}"
step "$B" verify cv "ctf::$F/v2b-src//$R" "${C[@]}"
# the same constructor with the head CLI (left unsigned: the unsigned-CV fixture)
step "$H" add cv --repository "ctf::$F/v2h-src" --constructor v2.yaml "${C[@]}"

# pre-PR --copy-resources output: chart converted to OCI, signature broken ...
step "$B" transfer cv "ctf::$F/v2b-src//$R" "ctf::$F/pp-copy" --copy-resources "${C[@]}"
step "$B" verify cv "ctf::$F/pp-copy//$R" "${C[@]}"
# ... and re-signed afterwards, as the v1/v2 differences page told users to do
cp -R pp-copy pp-copy-resigned
step "$B" sign cv "ctf::$F/pp-copy-resigned//$R" --force "${C[@]}"
step "$B" verify cv "ctf::$F/pp-copy-resigned//$R" "${C[@]}"

# pre-PR --copy-resources --upload-as ociArtifact into a registry, then re-signed
T=http://127.0.0.1:5077/pp-ociart-$$
echo "$T" > pp-ociart.ref
step "$B" transfer cv "ctf::$F/v2b-src//$R" "$T" --copy-resources --upload-as ociArtifact "${C[@]}"
step "$B" sign cv "$T//$R" --force "${C[@]}"
step "$B" verify cv "$T//$R" "${C[@]}"

# the issue's scenario on base: v1-signed CV copied by pre-PR v2 (signature already broken)
step "$B" transfer cv "ctf::$F/v1-src//ocm.software/pr4474-v1:1.0.0" "ctf::$F/pp-v1copy" --copy-resources "${C[@]}"
step "$B" verify cv "ctf::$F/pp-v1copy//ocm.software/pr4474-v1:1.0.0" "${C[@]}"

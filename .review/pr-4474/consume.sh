#!/usr/bin/env bash
# What does a user get when downloading the copied chart? Checked with `helm show chart`.
set -u
S=$(cd "$(dirname "$0")" && pwd); F=$S/fx; C=(--config "$F/v2cfg.yaml" --loglevel error)
cv=ocm.software/pr4474-v2:1.0.0
for bin in base head; do
  OCM=$S/bin/ocm-$bin; T=$S/consume-$bin; rm -rf "$T"; mkdir -p "$T"
  "$OCM" transfer cv "ctf::$F/v2b-src//$cv" "ctf::$T/copy" --copy-resources "${C[@]}" >/dev/null 2>&1
  for mode in default disable helmT; do
    case $mode in default) a=();; disable) a=(--extraction-policy disable);; helmT) a=(--transformer helm);; esac
    o="$T/out-$mode"
    if "$OCM" download resource "ctf::$T/copy//$cv" --identity name=mychart --output "$o" ${a[@]+"${a[@]}"} "${C[@]}" >"$T/dl.log" 2>&1; then
      [ -d "$o" ] && f=$(ls "$o"/*.tgz | head -1) || f=$o
      what=$(file -b "$f" | cut -c1-30)
      helm show chart "$f" >/dev/null 2>"$T/helm.err" && h="helm OK" || h="helm FAIL: $(head -1 "$T/helm.err" | cut -c1-80)"
      echo "[$bin] download $mode -> $(basename "$f"): $what | $h"
    else
      echo "[$bin] download $mode -> ERROR: $(grep -m1 Error "$T/dl.log" | cut -c1-120)"
    fi
  done
done

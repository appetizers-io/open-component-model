#!/usr/bin/env bash
# PR #4474 compatibility matrix: every source CV kind x transfer mode, run with one CLI binary.
# usage: matrix.sh <head|base>
set -u
S=$(cd "$(dirname "$0")" && pwd); F=$S/fx; BIN=$1; OCM=$S/bin/ocm-$BIN
C=(--config "$F/v2cfg.yaml" --loglevel error)
REG=http://127.0.0.1:5077
ORIG=c68fb36429431f1bf40e539e52d93e49d41b7ab9a6eaceba43e103ca7043bfcb
CFGOCI=$F/cfg-oci.yaml
printf 'type: generic.config.ocm.software/v1\nconfigurations:\n- type: oci.uploader.transfer.config.ocm.software/v1alpha1\n' > "$CFGOCI"
W=$S/m-$BIN; rm -rf "$W"; mkdir -p "$W"
N=$$

sources=(
  "v1-src|ctf::$F/v1-src|ocm.software/pr4474-v1:1.0.0"
  "v1-copy|ctf::$F/v1-copy|ocm.software/pr4474-v1:1.0.0"
  "v2b-src|ctf::$F/v2b-src|ocm.software/pr4474-v2:1.0.0"
  "v2b-oci|ctf::$F/v2b-src|ocm.software/pr4474-v2oci:1.0.0"
  "v2-unsigned|ctf::$F/v2h-src|ocm.software/pr4474-v2:1.0.0"
  "pp-copy-resigned|ctf::$F/pp-copy-resigned|ocm.software/pr4474-v2:1.0.0"
  "pp-ociart-resigned|$(cat "$F/pp-ociart.ref")|ocm.software/pr4474-v2:1.0.0"
)

summary() { "$OCM" get cv "$1//$2" -o json "${C[@]}" 2>/dev/null | python3 -I "$S/summary.py"; }
rc() { "$@" >"$W/last.log" 2>&1; echo $?; }
signed() { "$OCM" get cv "$1//$2" -o json "${C[@]}" 2>/dev/null | python3 -I -c 'import json,sys;print(len(json.load(sys.stdin)[0].get("signatures") or []))' 2>/dev/null; }
verify() { [ "$(signed "$1" "$2")" = "0" ] && { echo "unsigned"; return; }; [ "$(rc "$OCM" verify cv "$1//$2" "${C[@]}")" = 0 ] && echo "OK" || echo "FAIL($(grep -o 'digest mismatch\|[a-z ]*failed[^:]*' "$W/last.log" | head -1))"; }
dl() { # download mychart plain and with the helm transformer
  local o="$W/dl-$RANDOM" plain helm
  if [ "$(rc "$OCM" download resource "$1//$2" --identity name=mychart --output "$o" --extraction-policy disable "${C[@]}")" = 0 ]; then
    if [ -f "$o" ]; then h=$(shasum -a 256 "$o" | cut -d' ' -f1); [ "$h" = "$ORIG" ] && plain="tgz==orig" || plain="other(${h:0:8},$(file -b "$o" | cut -c1-20))"; else plain="dir"; fi
  else plain="ERR"; fi
  [ "$(rc "$OCM" download resource "$1//$2" --identity name=mychart --output "$o-h" --transformer helm "${C[@]}")" = 0 ] && helm="ok($(ls "$o-h" 2>/dev/null | tr '\n' ' '))" || helm="ERR"
  echo "dl=$plain helmT=$helm"
}

for s in "${sources[@]}"; do
  IFS='|' read -r name repo cv <<<"$s"
  echo "=== [$BIN] source $name : $(summary "$repo" "$cv") verify=$(verify "$repo" "$cv")"
  for mode in byref copy-ctf copy-oci cfg-oci; do
    case $mode in
      byref)    tgt="ctf::$W/$name-$mode"; args=() ;;
      copy-ctf) tgt="ctf::$W/$name-$mode"; args=(--copy-resources) ;;
      copy-oci) tgt="$REG/m$N-$BIN-$name-$mode"; args=(--copy-resources --upload-as ociArtifact) ;;
      cfg-oci)  tgt="$REG/m$N-$BIN-$name-$mode"; args=(--config "$CFGOCI") ;;
    esac
    t=$(rc "$OCM" transfer cv "$repo//$cv" "$tgt" ${args[@]+"${args[@]}"} "${C[@]}")
    if [ "$t" != 0 ]; then echo "  $mode: TRANSFER FAILED: $(grep -m1 Error "$W/last.log" | cut -c1-220)"; continue; fi
    line="  $mode: verify=$(verify "$tgt" "$cv") | $(summary "$tgt" "$cv")"
    [ "$mode" = copy-ctf ] && line="$line | $(dl "$tgt" "$cv")"
    echo "$line"
    if [ "$mode" = copy-ctf ]; then # second hop of the copy into a registry
      t2="$REG/m$N-$BIN-$name-hop2"
      t=$(rc "$OCM" transfer cv "$tgt//$cv" "$t2" --copy-resources "${C[@]}")
      [ "$t" = 0 ] && echo "  hop2(ctf->oci --copy-resources): verify=$(verify "$t2" "$cv") | $(summary "$t2" "$cv") | $(dl "$t2" "$cv")" || echo "  hop2: TRANSFER FAILED: $(grep -m1 Error "$W/last.log" | cut -c1-220)"
    fi
  done
done

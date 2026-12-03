#!/usr/bin/env bash
# OCM v1-made, v1-signed CV with an oci:// helm access (v1 records genericBlobDigest/v1 of the tgz)
set -u
S=$(cd "$(dirname "$0")" && pwd); F=$S/fx; V1=$1
C=(--config "$F/v2cfg-tls.yaml" --loglevel error); cv=ocm.software/pr4474-v1oci:1.0.0; REG=https://127.0.0.1:5443
sum() { "$OCM" get cv "$1//$cv" -o json "${C[@]}" 2>/dev/null | python3 -I "$S/summary.py"; }
dig() { "$OCM" get cv "$1//$cv" -o json "${C[@]}" 2>/dev/null | python3 -I -c 'import json,sys;d=json.load(sys.stdin)[0]["component"]["resources"][0].get("digest") or {};print(d.get("normalisationAlgorithm"),(d.get("value") or "")[:12])'; }
ver() { "$OCM" verify cv "$1//$cv" "${C[@]}" > "$S/v1oci-v.log" 2>&1 && echo OK || echo "FAIL($(grep -m1 -o 'digest mismatch' "$S/v1oci-v.log"))"; }
for b in base head fix; do
  OCM=$S/bin/ocm-$b; W=$S/v1oci-$b; rm -rf "$W"; mkdir -p "$W"; N=$RANDOM
  echo "=== [$b] source: $(sum "ctf::$F/v1oci-src") digest=$(dig "ctf::$F/v1oci-src") verify=$(ver "ctf::$F/v1oci-src")"
  for mode in byref copy-ctf copy-oci; do
    case $mode in
      byref) tgt="ctf::$W/$mode"; a=();;
      copy-ctf) tgt="ctf::$W/$mode"; a=(--copy-resources);;
      copy-oci) tgt="$REG/v1oci-$b-$N"; a=(--copy-resources --upload-as ociArtifact);;
    esac
    if "$OCM" transfer cv "ctf::$F/v1oci-src//$cv" "$tgt" ${a[@]+"${a[@]}"} "${C[@]}" > "$S/v1oci-t.log" 2>&1; then
      echo "  $mode: verify=$(ver "$tgt") | $(sum "$tgt") digest=$(dig "$tgt")"
    else
      echo "  $mode: TRANSFER FAILED: $(grep -m1 -o 'Error: .*' "$S/v1oci-t.log" | cut -c1-260)"
    fi
  done
done
# prior art: OCM v1 copying the same CV by value
rm -rf "$S/v1oci-v1copy"
"$V1" --config "$F/v1cfg-tls.yaml" transfer cv --copy-resources "$F/v1oci-src//$cv" "ctf+directory::$S/v1oci-v1copy" > "$S/v1oci-v1.log" 2>&1 && echo "=== [v1] --copy-resources OK" || echo "=== [v1] copy FAILED: $(tail -1 "$S/v1oci-v1.log")"
"$V1" --config "$F/v1cfg-tls.yaml" verify cv --signature default --public-key "$F/pub.pem" "$S/v1oci-v1copy//$cv" 2>&1 | tail -1
"$V1" --config "$F/v1cfg-tls.yaml" get cv "$S/v1oci-v1copy//$cv" -o yaml 2>/dev/null | sed -n '/^  resources:/,/^    name:/p'

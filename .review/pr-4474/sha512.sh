#!/usr/bin/env bash
# v1 CV whose helm resource digest is genericBlobDigest/v1 with SHA-512 (v1: add --skip-digest-generation, sign --hash SHA-512)
S=$1; F=$S/fx; V1=$2; cv=ocm.software/pr4474-v1nodigest:1.0.0; C=(--config "$F/v2cfg.yaml" --loglevel error)
"$S/bin/ocm-head" verify cv "ctf::$F/v1sha512//$cv" "${C[@]}" >/dev/null 2>&1 && echo "source: v2 verify OK" || echo "source: v2 verify FAIL"
for b in head base; do
  T=$S/sha512-$b-$RANDOM
  "$S/bin/ocm-$b" transfer cv "ctf::$F/v1sha512//$cv" "ctf::$T" --copy-resources "${C[@]}" > "$S/sha512-$b.log" 2>&1; rc=$?
  echo "[$b] transfer --copy-resources exit=$rc"
  [ $rc -ne 0 ] && grep -m1 -o 'failed adding local resource.*' "$S/sha512-$b.log" | cut -c1-400
  if [ $rc -eq 0 ]; then "$S/bin/ocm-$b" verify cv "ctf::$T//$cv" "${C[@]}" > "$S/sha512-v.log" 2>&1 && echo "[$b] verify OK" || echo "[$b] verify FAIL: $(grep -m1 -o 'digest mismatch.*' "$S/sha512-v.log" | cut -c1-120)"; fi
done
"$V1" --config "$F/v1cfg.yaml" transfer cv --copy-resources "$F/v1sha512//$cv" "ctf+directory::$S/sha512-v1copy-$RANDOM" > "$S/sha512-v1.log" 2>&1 && echo "[v1] transfer --copy-resources OK" || echo "[v1] transfer FAIL: $(tail -1 "$S/sha512-v1.log")"

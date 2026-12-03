#!/usr/bin/env bash
# Resolve the copied chart the way the controller's toOCI() does and pull it with helm
# (Flux's HelmChart/OCIRepository pulls an OCI manifest the same way).
set -u
S=$(cd "$(dirname "$0")" && pwd); F=$S/fx; cv=ocm.software/pr4474-v2:1.0.0
cat=$(curl -s 'http://127.0.0.1:5077/v2/_catalog?n=1000')
for b in base head; do for m in hop2 copy-oci; do
  T=$(python3 -I -c "import json,sys;print([r for r in json.loads(sys.argv[1])['repositories'] if r.endswith('-$b-v2b-src-$m/component-descriptors/ocm.software/pr4474-v2')][0])" "$cat")
  base_path=${T%/component-descriptors/*}
  read -r typ val < <("$S/bin/ocm-$b" get cv "http://127.0.0.1:5077/$base_path//$cv" -o json --config "$F/v2cfg.yaml" --loglevel error | python3 -I -c 'import json,sys;a=json.load(sys.stdin)[0]["component"]["resources"][0]["access"];print(a.get("type"),a.get("localReference") or a.get("imageReference"))')
  if [ "$typ" = "ociArtifact/v1" ]; then ref=${val#http://}; else ref="127.0.0.1:5077/$T@$val"; fi
  mt=$(curl -s -o /dev/null -w '%{http_code} %{content_type}' -H 'Accept: application/vnd.oci.image.manifest.v1+json' "http://127.0.0.1:5077/v2/${ref%@*}/manifests/${ref#*@}")
  out=$(helm show chart "oci://$ref" --plain-http 2>&1 | grep -E '^(name|version|Error)' | tr '\n' ' ')
  echo "[$b $m] access=$typ"
  echo "    toOCI ref: oci://$ref"
  echo "    registry manifest GET: $mt"
  echo "    helm show chart: $out"
done; done

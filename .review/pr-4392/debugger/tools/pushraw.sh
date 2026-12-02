#!/usr/bin/env bash
# pushraw.sh <host:port> <repo> <tag>: push a minimal non-OCM OCI image (empty config, no layers)
set -euo pipefail
h=$1 r=$2 t=$3 A=(-s -u ocmuser:ocmpass)
cfg='{}'; d="sha256:$(printf '%s' "$cfg" | shasum -a 256 | cut -d' ' -f1)"
loc=$(curl "${A[@]}" -D - -o /dev/null -X POST "http://$h/v2/$r/blobs/uploads/" | awk -F': ' 'tolower($1)=="location"{print $2}' | tr -d '\r')
case "$loc" in http*) ;; *) loc="http://$h$loc";; esac
sep='?'; [[ "$loc" == *\?* ]] && sep='&'
curl "${A[@]}" -f -o /dev/null -X PUT -H 'Content-Type: application/octet-stream' --data-binary "$cfg" "$loc${sep}digest=$d"
m=$(printf '{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"%s","size":2},"layers":[]}' "$d")
curl "${A[@]}" -f -o /dev/null -X PUT -H 'Content-Type: application/vnd.oci.image.manifest.v1+json' --data-binary "$m" "http://$h/v2/$r/manifests/$t"

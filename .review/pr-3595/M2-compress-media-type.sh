#!/usr/bin/env bash
# ADR 0034 decision 3: with compress: true the resource "carries a +gzip media type and the download
# path writes the compressed stream as-is". Checks both halves against the CLI.
source "$(dirname "$0")/common.sh"
head -c 1048576 /dev/zero > disk.raw; head -c 1048577 /dev/zero > disk2.raw
cat > cc.yaml <<'YAML'
components:
  - name: acme.org/vm/x
    version: 1.0.0
    provider: {name: acme.org}
    resources:
      - name: declared
        type: VirtualMachineImage
        version: 1.0.0
        input: {type: File, path: ./disk.raw, mediaType: application/vnd.ocm.software.vm.disk.raw.v1, compress: true}
      - name: declaredgz
        type: VirtualMachineImage
        version: 1.0.0
        input: {type: File, path: ./disk2.raw, mediaType: application/vnd.ocm.software.vm.disk.raw.v1+gzip, compress: true}
YAML
"$OCM" add cv --repository ./ctf --constructor cc.yaml >/dev/null 2>&1 || exit 2
mt=$("$OCM" get cv ./ctf//acme.org/vm/x:1.0.0 -o yaml 2>/dev/null | awk '/mediaType:/{m=$2} /name: declared$/{print m}')
"$OCM" download resource ./ctf//acme.org/vm/x:1.0.0 --identity name=declared --output declared >/dev/null 2>&1 || exit 2
"$OCM" download resource ./ctf//acme.org/vm/x:1.0.0 --identity name=declaredgz --output declaredgz >/dev/null 2>&1 || exit 2
echo "declared mediaType in descriptor: $mt"
echo "declared   default download: $(file -b declared | cut -c1-30)"
echo "declaredgz default download: $(file -b declaredgz | cut -c1-30)"
rc=0
[[ "$mt" == *+gzip ]] || { echo "REPRODUCED: gzip bytes recorded under the uncompressed raw media type"; rc=1; }
file -b declaredgz | grep -q gzip || { echo "REPRODUCED: with a +gzip media type the default download decompresses"; rc=1; }
exit $rc

#!/usr/bin/env bash
# ADR 0034 decision 9 says the chunking trigger is "a per-registry setting owned by ADR-0031".
# ADR-0031 says the initial config has one global value with no host overrides.
set -uo pipefail
ROOT=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
a34=$(grep -n "per-registry setting owned by ADR-0031" "$ROOT/docs/adr/0034_vm_image_packaging.md")
a31=$(grep -n "one global value and no host overrides" "$ROOT/docs/adr/0031_oci_local_blob_chunking.md") || exit 2
[ -z "$a34" ] && { echo "OK: decision 9 no longer claims a per-registry trigger"; exit 0; }
echo "0034:$a34"; echo "0031:$a31"; echo "REPRODUCED: decision 9 contradicts ADR-0031"; exit 1

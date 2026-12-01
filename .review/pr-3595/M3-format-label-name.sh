#!/usr/bin/env bash
# ADR 0034 decision 5 defines label software.ocm.vm/format. The OCM spec requires label names to start with a
# DNS domain owned by the provider; OCM-defined labels use the reserved ocm.software prefix
# (e.g. odg.ocm.software/binary-scan-policy). software.ocm.vm is not under ocm.software.
set -uo pipefail
ROOT=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
SPEC_REV=86162aaef2305b70bf522100f24fc9ecd98f4dea
rule=$(curl -fsSL "https://raw.githubusercontent.com/open-component-model/ocm-spec/$SPEC_REV/doc/01-model/07-extensions.md" | grep -E "reserved \`ocm.software\` DNS prefix|DNS domain owned by the providing organization") || exit 2
echo "spec@$SPEC_REV:"; echo "$rule"
names=$(grep -o 'software\.ocm\.vm/format' "$ROOT/docs/adr/0034_vm_image_packaging.md" | sort -u)
[ -z "$names" ] && { echo "OK: label renamed"; exit 0; }
echo "ADR uses: $names (domain software.ocm.vm, not under ocm.software)"; echo "REPRODUCED"; exit 1

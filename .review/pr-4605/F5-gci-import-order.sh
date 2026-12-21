#!/usr/bin/env bash
set -euo pipefail
ROOT="${REPO_ROOT:-$(pwd)}"

files=(
  "bindings/go/oci/transformer/add_component_version.go"
  "bindings/go/oci/transformer/get_component_version.go"
  "bindings/go/oci/transformer/get_local_resource.go"
)

bad=0
for f in "${files[@]}"; do
  if [[ -f "$ROOT/$f" ]] && grep -q '"go.opentelemetry.io/otel/attribute"' "$ROOT/$f"; then
    # gci requires a blank line separating third-party imports from ocm.software local-module imports
    if awk '/"go.opentelemetry.io\/otel\/attribute"/{getline; if ($0 ~ /"ocm\.software\//) exit 1}' "$ROOT/$f"; then
      :
    else
      echo "gci violation: missing blank line between third-party and ocm.software import in $f"
      bad=1
    fi
  fi
done

if [[ $bad -ne 0 ]]; then
  exit 1
fi
exit 0

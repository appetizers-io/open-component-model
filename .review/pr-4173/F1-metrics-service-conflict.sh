#!/usr/bin/env bash
# PR #4173 F1: the guide tells users to create the metrics Service by hand.
# Fails (exit 1) when the chart in TREE already renders a Service with the same
# name, or when the ServiceMonitor scrapes a port name the guide's Service lacks.
# Usage: F1-metrics-service-conflict.sh <repo tree>
# Exit: 0 = guide matches chart, 1 = reproduced, 2 = inconclusive.
set -uo pipefail
TREE=${1:?repo tree}
DOC="$TREE/website/content/docs/guides/deploy/configure-controller-for-production.md"
CHART="$TREE/bindings/go/kubernetes/controller/chart"
NS=ocm-k8s-toolkit-system
REL=ocm-k8s-toolkit
command -v helm >/dev/null || { echo "helm missing"; exit 2; }
[ -f "$DOC" ] || { echo "doc missing: $DOC"; exit 2; }

TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
# The guide's Service block: the yaml fence that contains "kind: Service".
awk '/^```yaml/{buf="";inb=1;next} /^```/{if(inb && buf ~ /kind: Service\n/){printf "%s", buf; exit} inb=0;next} inb{buf=buf $0 "\n"}' "$DOC" \
  | sed "s/<release namespace>/$NS/; s/<release name>/$REL/" > "$TMP/doc-service.yaml"
DOC_NAME=$(awk '/^metadata:/{m=1} m&&/^  name:/{print $2; exit}' "$TMP/doc-service.yaml")
DOC_PORT=$(awk '/ports:/{p=1} p&&/- name:/{print $3; exit}' "$TMP/doc-service.yaml")
[ -n "$DOC_NAME" ] && [ -n "$DOC_PORT" ] || { echo "could not parse guide Service"; exit 2; }

helm template "$REL" "$CHART" -n "$NS" \
  --set manager.metricsServer.bindAddress=:8443 --set manager.metricsServer.secure=true \
  --set prometheus.enable=true > "$TMP/render.yaml" 2>"$TMP/err" || { cat "$TMP/err"; exit 2; }

CHART_SVCS=$(awk '/^kind: Service$/{k=1} /^---/{k=0} k&&/^    name:|^  name:/{print $2; k=0}' "$TMP/render.yaml")
SM_PORT=$(awk '/^kind: ServiceMonitor$/{k=1} k&&/^      port:|^    - path:/{if($1=="port:"){print $2; exit}}' "$TMP/render.yaml")
SM_PORT=${SM_PORT:-$(awk '/^kind: ServiceMonitor$/{k=1} k&&$1=="port:"{print $2; exit}' "$TMP/render.yaml")}

echo "guide Service name:        $DOC_NAME"
echo "guide Service port name:   $DOC_PORT"
echo "chart-rendered Services:   ${CHART_SVCS:-<none>}"
echo "ServiceMonitor endpoint port: $SM_PORT"

rc=0
if grep -qx "$DOC_NAME" <<<"$CHART_SVCS"; then
  echo "REPRODUCED: chart already renders Service $DOC_NAME; creating it by hand first makes helm install fail (ownership metadata)."
  rc=1
fi
if [ "$DOC_PORT" != "$SM_PORT" ]; then
  echo "REPRODUCED: ServiceMonitor scrapes port '$SM_PORT', guide's Service names its port '$DOC_PORT'."
  rc=1
fi
[ $rc -eq 0 ] && echo "OK: guide's manual Service matches the chart."
exit $rc

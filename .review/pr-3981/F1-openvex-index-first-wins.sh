#!/usr/bin/env bash
# PR #3981 F1: two per-architecture OpenVEX attestations on one image index.
# Models pipeline.yml publish_cli/publish_controller at af34b81034: actions/attest
# pushes each architecture's OpenVEX document as a Sigstore-bundle referrer of the
# INDEX digest and of that architecture's platform manifest, annotated with
# dev.sigstore.bundle.predicateType. The amd64 document says not_affected,
# the arm64 document says affected (govulncheck verdicts differ per build
# configuration, which is why the PR splits them).
# Correct behaviour: `trivy image --vex oci --platform linux/<arch>` applies the
# document for <arch>: amd64 suppresses the finding, arm64 reports it.
# Exit 0 = correct, 1 = reproduced (both platforms get the same verdict), other = inconclusive.
set -euo pipefail
#
# Needs go, jq, curl, oras and trivy (>= 0.73, vulnerability DB already downloaded:
# `trivy image --download-db-only`). Builds a throwaway OCI registry (distribution v3)
# and crane into a temp dir when they are not on PATH; nothing leaves 127.0.0.1.
# Run: .review/pr-3981/F1-openvex-index-first-wins.sh          (PR layout)
#      MODE=merged .review/pr-3981/F1-openvex-index-first-wins.sh   (proposed fix)
#      ORDER="arm64 amd64" ...                                  (control: attach order)
work=$(mktemp -d); trap 'kill ${REG_PID:-0} 2>/dev/null || true; rm -rf "$work"' EXIT
trap 'echo "inconclusive: setup step failed (line $LINENO)"; exit 2' ERR
export DOCKER_CONFIG="$work/docker"; mkdir -p "$DOCKER_CONFIG"
mkdir -p "$work/bin"; export PATH="$work/bin:$PATH"
command -v registry >/dev/null || GOBIN="$work/bin" GOFLAGS=-mod=mod go install github.com/distribution/distribution/v3/cmd/registry@v3.0.0
command -v crane >/dev/null || GOBIN="$work/bin" go install github.com/google/go-containerregistry/cmd/crane@v0.20.6
# Fixture: a binary whose main module is the OCM module (the product govulncheck.yml
# names) and that links golang.org/x/text v0.3.5 (CVE-2021-38561 / GO-2021-0113).
mkdir -p "$work/app"
cat > "$work/app/go.mod" <<'GOMOD'
module ocm.software/open-component-model/bindings/go

go 1.24

require golang.org/x/text v0.3.5
GOMOD
cat > "$work/app/main.go" <<'GOSRC'
package main

import (
	"fmt"
	"os"

	"golang.org/x/text/language"
)

func main() { fmt.Println(language.Parse(os.Args[len(os.Args)-1])) }
GOSRC
(cd "$work/app" && GOFLAGS=-mod=mod go mod tidy >/dev/null 2>&1
 for a in amd64 arm64; do
   mkdir -p "$work/root-$a" && CGO_ENABLED=0 GOOS=linux GOARCH=$a go build -trimpath -o "$work/root-$a/ocm" .
   tar -C "$work/root-$a" -cf "$work/layer-$a.tar" ocm
 done)
PORT=${PORT:-55123}; REG="127.0.0.1:$PORT"
cat > "$work/config.yml" <<CFG
version: 0.1
storage: {filesystem: {rootdirectory: $work/storage}, delete: {enabled: true}}
http: {addr: $REG}
log: {level: error}
CFG
registry serve "$work/config.yml" >"$work/registry.log" 2>&1 & REG_PID=$!
for _ in $(seq 50); do curl -fs "http://$REG/v2/" >/dev/null && break; sleep 0.2; done

REPO="$REG/ocm/cli"
for a in amd64 arm64; do
  crane append --insecure -f "$work/layer-$a.tar" -t "$REPO:$a" >/dev/null 2>&1
  crane mutate --insecure "$REPO:$a" --set-platform "linux/$a" --entrypoint /ocm -t "$REPO:$a" >/dev/null 2>&1
done
crane index append --insecure -m "$REPO:amd64" -m "$REPO:arm64" -t "$REPO:v1" >/dev/null 2>&1
INDEX=$(crane digest --insecure "$REPO:v1")
echo "index $INDEX"
child() { crane manifest --insecure "$REPO@$INDEX" | jq -er --arg a "$1" 'first(.manifests[] | select(.platform.os=="linux" and .platform.architecture==$a) | .digest)'; }
CHILD_amd64=$(child amd64); CHILD_arm64=$(child arm64)

vex() { # $1 arch, $2 status
  jq -n --arg arch "$1" --arg status "$2" '{
    "@context":"https://openvex.dev/ns/v0.2.0",
    "@id":("https://github.com/open-component-model/open-component-model/actions/runs/1/vex/linux/"+$arch),
    author:"open-component-model/open-component-model", timestamp:"2026-12-01T00:00:00Z", version:1,
    statements:[{vulnerability:{name:"GO-2021-0113",aliases:["CVE-2021-38561","GHSA-ppp9-7jff-5vj2"]},
      products:[{"@id":"pkg:golang/ocm.software/open-component-model/bindings/go",
                 subcomponents:[{"@id":"pkg:golang/golang.org/x/text@v0.3.5"}]}],
      status:$status} + (if $status=="not_affected" then {justification:"vulnerable_code_not_in_execute_path"} else {} end)]}'
}
bundle() { # $1 vex file -> sigstore bundle with DSSE envelope (unsigned, as Trivy does not verify)
  jq -n --arg digest "${INDEX#sha256:}" --slurpfile p "$1" '{
    _type:"https://in-toto.io/Statement/v1",
    subject:[{name:"ocm/cli",digest:{sha256:$digest}}],
    predicateType:"https://openvex.dev/ns/v0.2.0", predicate:$p[0]}' > "$1.stmt"
  jq -n --arg payload "$(base64 < "$1.stmt" | tr -d '\n')" '{
    mediaType:"application/vnd.dev.sigstore.bundle.v0.3+json",
    verificationMaterial:{},
    dsseEnvelope:{payload:$payload,payloadType:"application/vnd.in-toto+json",signatures:[{sig:"AA=="}]}}'
}
vex amd64 not_affected > "$work/amd64.openvex.json"
vex arm64 affected     > "$work/arm64.openvex.json"
# MODE=pr: one attestation per architecture on the index, in pipeline.yml's step order.
# MODE=merged (proposed fix): one document for the index; a statement is not_affected
# only if every architecture's document says so, otherwise affected.
MODE=${MODE:-pr}
if [[ $MODE == merged ]]; then
  jq -s '. as $docs | $docs[0] + {"@id":"https://github.com/open-component-model/open-component-model/actions/runs/1/vex/linux",
    statements:[$docs[0].statements[0] + {status:(if all($docs[].statements[0].status; . == "not_affected") then "not_affected" else "affected" end)}
      | if .status == "affected" then del(.justification) else . end]}' \
    "$work/amd64.openvex.json" "$work/arm64.openvex.json" > "$work/index.openvex.json"
  ORDER=index
  # the merged document replaces the per-architecture ones on the index only
else
  ORDER=${ORDER:-"amd64 arm64"}
fi
attach() { # $1 subject digest, $2 document name
  bundle "$work/$2.openvex.json" > "$work/$2.bundle.json"
  (cd "$work" && oras attach --plain-http --disable-path-validation \
     --artifact-type application/vnd.dev.sigstore.bundle.v0.3+json \
     --annotation dev.sigstore.bundle.content=dsse-envelope \
     --annotation dev.sigstore.bundle.predicateType=https://openvex.dev/ns/v0.2.0 \
     "$REPO@$1" "$2.bundle.json:application/vnd.dev.sigstore.bundle.v0.3+json" >/dev/null)
}
for a in $ORDER; do attach "$INDEX" "$a"; done
for a in amd64 arm64; do c=CHILD_$a; attach "${!c}" "$a"; done
echo "referrers of the index (registry order):"
{ curl -fs "http://$REG/v2/ocm/cli/referrers/$INDEX" || curl -fs -H 'Accept: application/vnd.oci.image.index.v1+json' "http://$REG/v2/ocm/cli/manifests/sha256-${INDEX#sha256:}"; } | jq -r '.manifests[] | "  \(.digest) \(.annotations["dev.sigstore.bundle.predicateType"])"'

rc=0
for a in amd64 arm64; do
  c=CHILD_$a
  for vexopt in none oci pinned; do
    args=(); ref="$REPO:v1"
    [[ $vexopt != none ]] && args=(--vex oci)
    [[ $vexopt == pinned ]] && ref="$REPO@${!c}"
    trivy image -q ${TRIVY_CACHE:+--cache-dir "$TRIVY_CACHE"} --skip-db-update --skip-java-db-update \
      --db-repository none --insecure --image-src remote --platform "linux/$a" \
      --scanners vuln --pkg-types library --format json ${args[@]+"${args[@]}"} \
      "$ref" > "$work/$a-$vexopt.json" 2>"$work/$a-$vexopt.log" || { cat "$work/$a-$vexopt.log"; exit 2; }
  done
  base=$(jq '[.Results[]?.Vulnerabilities[]? | select(.VulnerabilityID=="CVE-2021-38561")] | length' "$work/$a-none.json")
  got=$(jq '[.Results[]?.Vulnerabilities[]? | select(.VulnerabilityID=="CVE-2021-38561")] | length' "$work/$a-oci.json")
  ids=$(jq -r '[.Results[]?.Vulnerabilities[]? | select(.PkgName=="golang.org/x/text") | .VulnerabilityID] | join(",")' "$work/$a-none.json")
  [[ $base -gt 0 ]] || { echo "inconclusive: no CVE-2021-38561 finding without VEX on $a"; exit 2; }
  pinned=$(jq '[.Results[]?.Vulnerabilities[]? | select(.VulnerabilityID=="CVE-2021-38561")] | length' "$work/$a-pinned.json")
  own=$(jq -r '.statements[0].status' "$work/$a.openvex.json")
  echo "linux/$a: own OpenVEX says $own; CVE-2021-38561 without VEX=$base | tag + --platform + --vex oci=$got | platform digest + --vex oci=$pinned"
  # Control: pinned to the platform manifest, the platform's own document applies.
  want_pinned=$base; [[ $own == not_affected ]] && want_pinned=0
  [[ $pinned == "$want_pinned" ]] || { echo "inconclusive: pinned control gave $pinned, want $want_pinned"; exit 2; }
  # Unsafe outcome: the finding is suppressed although this platform's own document says affected.
  if [[ $own == affected && $got == 0 ]]; then rc=1; fi
done
[[ $rc == 0 ]] && echo "CORRECT: no platform lost a finding its own OpenVEX document marks affected" || echo "REPRODUCED: linux/arm64 was scanned with the linux/amd64 not_affected verdict and the finding disappeared"
exit $rc

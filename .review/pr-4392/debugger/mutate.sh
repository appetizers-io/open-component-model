#!/usr/bin/env bash
# mutate.sh: apply one mutation at a time to the head worktree, run the owning unit tests and a real-flow CLI assertion, restore.
set -u
S=$(cd "$(dirname "$0")" && pwd)
H=$HOME/dev/sap/open-component-model/.claude/worktrees/ocm-review/pr-4392/head/bindings/go
cd "$H"
ocm() { "$S/ocm-mut" --config "$S/ocmconfig.yaml" "$@" 2>&1; }
# id | file | perl substitution | unit test pkg | real-flow check (must print OK when behaviour is correct)
mut() {
  local id=$1 file=$2 expr=$3 pkg=$4 check=$5
  local before; before=$(shasum "$file" | cut -d' ' -f1)
  perl -0pi -e "$expr" "$file"
  if [ "$(shasum "$file" | cut -d' ' -f1)" = "$before" ]; then echo "$id: MUTATION DID NOT APPLY"; return; fi
  local unit real
  if go build -o "$S/ocm-mut" ./cli 2>/dev/null; then
    unit=$(go test -count=1 "$pkg" 2>&1 | grep -E '^(ok|FAIL|--- FAIL)' | grep -E 'FAIL' | head -3 | tr '\n' ' ')
    [ -z "$unit" ] && unit="unit: all pass (NOT caught)" || unit="unit caught: $unit"
    (cd "$S" && eval "$check") >/dev/null 2>&1 && real="real flow: still OK (NOT caught)" || real="real flow caught"
  else unit="BUILD FAILED"; real="-"; fi
  git checkout -- "$file"
  echo "$id: $unit | $real | restored=$([ "$(shasum "$file" | cut -d' ' -f1)" = "$before" ] && echo yes || echo NO)"
}
R=127.0.0.1:5055
mut M1-fetchErrJoin cli/cmd/get/component-version/cmd.go 's/errors\.Join\(fetchErrs\[cv\.name\]\.\.\.\)/errors.Join()/' ./cli/cmd/get/component-version/ \
  "ocm get cv $R/broken --detail full | grep '^Error:' | grep -q 'failed to decode descriptor'"
mut M2-noEarlyStop oci/docker/lister.go 's/return errBlockComplete/return nil/' ./oci/docker/ \
  "echo split > catproxy.mode; : > catproxy.mode.log; ocm get cv 127.0.0.1:5057 >/dev/null; ! grep -q page=1 catproxy.mode.log"
mut M3-ignoreSubPath oci/docker/lister.go 's/if sub := strings\.Trim\(subPath, "\/"\); sub != ""/if sub := strings.Trim(subPath, "\/"); false \&\& sub != ""/' ./oci/docker/ \
  "ocm get cv $R/clean | grep -q demo/c && ! ocm get cv $R/clean | grep -q junk"
mut M4-noFailClosed cli/cmd/transfer/component-version/cmd.go 's/if len\(unreadable\) > 0 \{/if false \&\& len(unreadable) > 0 {/' ./cli/cmd/transfer/component-version/ \
  "! ocm transfer cv $R ./out-m4 --dry-run"
mut M5-noRequireVersions cli/cmd/get/component-version/listing.go 's/RequireVersions:  true,/RequireVersions:  false,/' ./cli/cmd/get/component-version/ \
  "ocm get cv $R --detail versions | grep -q 'skipped 2 of 6'"
mut M6-no404Mapping oci/docker/distribution.go 's/errResp\.StatusCode == http\.StatusNotFound/errResp.StatusCode == http.StatusTeapot/' ./oci/docker/ \
  "echo 404 > catproxy.mode; ocm get cv 127.0.0.1:5057 | grep -q 'does not support the distribution catalog'"
mut M7-noNonContig oci/docker/lister.go 's/earlyStop = false/earlyStop = true/' ./oci/docker/ \
  "echo interleave2 > catproxy.mode; ocm get cv 127.0.0.1:5057 | grep -q demo/c"
mut M8-noScanLimit oci/docker/lister.go 's/if state == beforeBlock && pages >= limit \{/if false \&\& state == beforeBlock \&\& pages >= limit {/' ./oci/docker/ \
  "echo ignorelast > catproxy.mode; timeout 20 $S/ocm-mut --config $S/ocmconfig.yaml get cv 127.0.0.1:5057 2>&1 | grep -q 'scan limit'"
mut M9-noHint oci/compref/hint.go 's/if strings\.Contains\(segments\[i\], "\."\) \{/if strings.Contains(segments[i], "#") {/' ./oci/compref/ "ocm get cv $R/ocm.software/demo/a | grep -q 'did you mean'"
git status --short

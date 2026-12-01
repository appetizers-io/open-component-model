#!/usr/bin/env bash
# PR #3981 F2: publish-components.yml now passes --component-version-conflict-policy
# "$CONFLICT_POLICY", default abort-and-fail. The input description and the thread
# reply call abort-and-fail "the CLI's own default"; the CLI default is replace.
# Models a re-run of publish_components_rc for an RC version that is already in the
# repository (e.g. the job failed after `add component-version`, before signing).
# Correct (= main's behaviour, no flag passed): the re-run succeeds.
# Exit 0 = correct, 1 = reproduced, other = inconclusive.
set -uo pipefail
# Run from the repo root: .review/pr-3981/F2-rc-republish-conflict-policy.sh
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
OCM="$work/ocm"; (cd "$root/bindings/go" && go build -o "$OCM" ./cli) || { echo "inconclusive: CLI build failed"; exit 2; }
cd "$work"
cat > cc.yaml <<'CC'
components:
  - name: ocm.software/review-pr3981
    version: 0.0.1-rc.1
    provider: {name: ocm.software}
    resources:
      - name: note
        type: plainText
        input: {type: utf8, text: hello}
CC
add() { "$OCM" add component-version --repository "$work/ctf" --constructor cc.yaml "$@" >"$work/out.log" 2>&1; }
add || { echo "inconclusive: first add failed"; cat out.log; exit 2; }
add; main_rc=$?            # main: no flag -> CLI default
add --component-version-conflict-policy abort-and-fail; pr_rc=$?   # PR's RC default
grep -m1 -i 'deprecat' out.log | sed 's/^/  notice: /'
"$OCM" add component-version --help | grep -A2 -- '--component-version-conflict-policy' | sed 's/^/  help: /'
echo "re-run without flag (main): exit $main_rc; re-run with PR's RC default abort-and-fail: exit $pr_rc"
[[ $main_rc == 0 ]] || { echo "inconclusive: control re-run failed"; exit 2; }
[[ $pr_rc == 0 ]] && { echo "CORRECT"; exit 0; }
echo "REPRODUCED: the RC publish re-run fails on the existing version; main replaced it"; exit 1

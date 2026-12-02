#!/usr/bin/env bash
# dlv/run.sh <scenario-id> <ocm args...>: run the head debug binary under dlv with all breakpoints; summarise hits per label
set -u
cd "$(dirname "$0")/.."
id=$1; shift
init=dlv/init-$id.txt
cp dlv/bps-num.txt "$init"
for i in $(seq 1 800); do echo continue >> "$init"; done
echo exit >> "$init"
HOME=$PWD/home ./bin/dlv exec ./ocm-head-dbg --init "$init" --allow-non-terminal-interactive=true --log=false -- --config "${CFG:-ocmconfig.yaml}" "$@" > dlv/out-$id.log 2>&1 < /dev/null
echo "== $id: ocm $*"
grep -E 'has exited with status' dlv/out-$id.log | head -1 | sed 's/.*Process/   Process/'
grep -c 'Command failed: location' dlv/out-$id.log | sed 's/^/   unresolved breakpoints: /'
python3 -I dlv/summary.py dlv/labels.tsv dlv/out-$id.log

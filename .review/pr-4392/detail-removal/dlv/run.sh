#!/usr/bin/env bash
# dlv/run.sh <id> <ocm args...>: run the head debug CLI under dlv; print each breakpoint hit (label from labels.tsv) with its printed values
cd "$(dirname "$0")/.."
id=$1; shift
init=dlv/init-$id.txt; cp dlv/bps-num.txt $init; for i in $(seq 1 60); do echo continue >> $init; done; echo exit >> $init
HOME=$PWD/home ~/go/bin/dlv exec ./bin/ocm-head-dbg --init $init --allow-non-terminal-interactive=true --log=false -- --config fx/ocmconfig.yaml "$@" > dlv/out-$id.log 2>&1 < /dev/null
echo "== $id: ocm $*"
echo "   failed dlv commands: $(grep -c 'Command failed' dlv/out-$id.log)"
python3 -I - dlv/labels.tsv dlv/out-$id.log <<'PY'
import sys,re
lab={l.split('\t')[0]:l.split('\t')[1] for l in open(sys.argv[1]) if l.strip()}
cur=None
for l in open(sys.argv[2]):
    m=re.match(r'> \[Breakpoint (\d+)\]',l)
    if m: cur=lab.get(m.group(1),m.group(1)); print('   HIT',cur); continue
    m=re.match(r'\t(\S.*?): (.*)',l)
    if cur and m: print('      ',m.group(1),'=',m.group(2)[:220]); continue
    if 'has exited with status' in l: print('  ',l.split('Process')[1].strip()); break
PY

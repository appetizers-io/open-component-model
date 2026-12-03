#!/usr/bin/env bash
# matrix.sh: run the same ocm commands with the main (base) and PR head CLIs
cd "$(dirname "$0")"
R=127.0.0.1:5055
run() { for v in base head; do echo "----- [$v] ocm $*"; HOME=$PWD/home ./bin/ocm-$v --config fx/ocmconfig.yaml "$@" 2>&1 | grep -v -E 'level=(DEBUG|INFO)|plain HTTP' | cut -c1-260 | head -${N:-12}; echo "exit=${PIPESTATUS[0]}"; done; echo; }
run get cv ./fx/ctf//ocm.software/demo/a                 # M1 one component, no -o
run get cv ./fx/ctf//ocm.software/demo/a -o table        # M2 explicit table
run get cv ./fx/ctf                                      # M3 CTF repository, no -o
run get cv ./fx/ctf//ocm.software/demo/a:1.0.0           # M4 pinned
run get component ./fx/ctf//ocm.software/demo/a:1.0.0    # M5 'component' alias
run get comp ./fx/ctf                                    # M6 'comp' alias on repo
run get cv ./fx/ctf//ocm.software/demo/a --latest -o table   # M7
run get cv ./fx/ctf//ocm.software/demo/nope              # M8 missing component, table path
run get cv ./fx/ctf//ocm.software/demo/a --constraint '>9.0.0'   # M9 constraint excludes all
run get cv $R                                            # M10 registry with junk
run get cv $R --constraint '>9.0.0'                      # M11 F3 scenario
run get cv $R/clean -o json                              # M12
run get components $R                                    # M13
run get components $R//ocm.software/demo/a               # M14 comp ref rejected
run get components $R/ocm.software/demo/a                # M15 missing // hint
run get cv $R/ocm.software/demo/a                        # M16 missing // hint on cv
N=20 run transfer cv $R/clean ./out-$RANDOM              # M17 transfer repo source

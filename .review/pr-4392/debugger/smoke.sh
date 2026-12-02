#!/usr/bin/env bash
cd "$(dirname "$0")"
B=${B:-./ocm-head}; C=(--config ocmconfig.yaml)
run() { echo "===== $*"; "$B" "${C[@]}" "$@" 2>&1 | grep -v -E 'level=(DEBUG|INFO)|direct credentials|plain HTTP is enabled' | cut -c1-400 | head -${N:-14}; echo "exit=${PIPESTATUS[0]}"; }
R=127.0.0.1:5055
run get cv $R                                   # S1 names
run get cv $R --detail versions                 # S2 versions
run get cv $R --latest -o json                  # S3 versions implied
N=20 run get cv $R --detail full                # S4 full tree
N=8 run get cv $R --recursive=-1 -o json        # S5 full recursive
run get cv $R//ocm.software/demo/a --detail versions   # S6 component versions
N=4 run get cv $R/big                           # S7 names across 2 catalog pages
run get cv $R/big --latest                      # S8 versions, all unreadable (listing phase)
run get cv $R/allbad --detail full              # S9 full, all descriptor fetches fail (new commit)
run get cv $R/nothing                           # S10 empty subpath
run get cv $R --constraint '>9.0.0'             # S11 constraint excludes all
run get cv 127.0.0.1:5056                       # S12 registry with catalog.maxentries=2
run get cv http://$R                            # S13 deprecated scheme prefix
N=30 run transfer cv $R/clean ./out-clean       # S14 transfer repository source (clean)
run transfer cv $R ./out-root                   # S15 transfer repository source with unreadable comps

#!/usr/bin/env bash
# Run the head CLI under dlv for each scenario; breakpoints on every branch the PR changed
# plus the local blob store's digest check. Prints hit breakpoints and the values that decide them.
set -u
S=$(cd "$(dirname "$0")" && pwd); F=$S/fx; G=/Users/mbruns/dev/sap/open-component-model/.claude/worktrees/ocm-review/pr-4474/head/bindings/go
DLV=~/go/bin/dlv; OCM=$S/bin/ocm-head; CFG=$F/v2cfg.yaml; REG=127.0.0.1:5077
mkdir -p "$S/dlv"

# common breakpoints; each `continue` is followed by prints that only make sense at some of them,
# so every stop prints a fixed probe set guarded by the breakpoint name.
cat > "$S/dlv/bps.txt" <<EOF
break bpDispatch $G/transfer/internal/graph.go:449
break bpLocalBlobPath $G/transfer/internal/graph.go:421
break bpHTTPDigestGuard $G/transfer/internal/helm.go:59
break bpProcessHelmOCI $G/transfer/internal/helm.go:94
break bpOCIUploaderHTTP $G/transfer/internal/oci_uploader.go:81
break bpUploaderSelected $G/transfer/internal/graph.go:346
break bpUnmatched $G/transfer/internal/graph.go:384
break bpStoreVerify $G/oci/internal/pack/pack.go:307
break bpStoreComplete $G/oci/internal/pack/pack.go:501
EOF

run() { # name, args...
  local name=$1; shift
  { cat "$S/dlv/bps.txt"
    for _ in $(seq 1 14); do
      echo "continue"
      echo "print resource.Name"
      echo "print acc.HelmRepository"
      echo "print resource.Digest"
      echo "print selected"
      echo "print byValue"
      echo "print layer.Digest"
      echo "print layer.MediaType"
      echo "print desc.Digest"
    done
    echo "exit"; } > "$S/dlv/$name.cmds"
  (cd "$S/dlv" && "$DLV" exec "$OCM" --allow-non-terminal-interactive=true --init "$S/dlv/$name.cmds" -- "$@" --config "$CFG" --loglevel error > "$S/dlv/$name.raw" 2>&1)
  # keep breakpoint hits and the values printed at each, drop source listings and dlv noise
  sed 's/\x1b\[[0-9;]*[mAK]//g' "$S/dlv/$name.raw" | awk '
    /^> \[bp/ { split($0,a,"]"); bp=substr(a[1],4); print "HIT " bp; next }
    /could not find symbol|has exited|not allowed|unknown|^Breakpoint|^Type|^ +[0-9]+:|^=>|^\s*$/ { if ($0 ~ /has exited/ && !done) { print "EXIT " $0; done=1 }; next }
    /^(".*"|\*.*|[{}]|\t.*|true|false|\(.*)/ { if (bp!="") print "    " $0 }' | grep -v '^    \t*$' | awk '!(prev==$0 && /^    /){print} {prev=$0}' > "$S/dlv/$name.txt"
  echo "===== $name"; cat "$S/dlv/$name.txt"
}

run d1-v1-signed-http-copy  transfer cv "ctf::$F/v1-src//ocm.software/pr4474-v1:1.0.0" "ctf::$S/dlv/t1" --copy-resources
run d2-v1-nodigest-http-copy transfer cv "ctf::$F/v1nd-src//ocm.software/pr4474-v1nodigest:1.0.0" "ctf::$S/dlv/t2" --copy-resources
run d3-preprcopy-resigned-copy transfer cv "ctf::$F/pp-copy-resigned//ocm.software/pr4474-v2:1.0.0" "ctf::$S/dlv/t3" --copy-resources
run d4-v2-oci-chart-copy transfer cv "ctf::$F/v2b-src//ocm.software/pr4474-v2oci:1.0.0" "ctf::$S/dlv/t4" --copy-resources
run d5-unsigned-ocionly-config transfer cv "ctf::$F/v2h-src//ocm.software/pr4474-v2:1.0.0" "http://$REG/dlv5-$$" --config "$F/cfg-oci.yaml"
printf 'type: generic.config.ocm.software/v1\nconfigurations:\n- type: oci.uploader.transfer.config.ocm.software/v1alpha1\n  match: resource.access.isType("Helm")\n' > "$F/cfg-oci-helm.yaml"
run d6-explicit-oci-match-http transfer cv "ctf::$F/v2h-src//ocm.software/pr4474-v2:1.0.0" "http://$REG/dlv6-$$" --config "$F/cfg-oci-helm.yaml"

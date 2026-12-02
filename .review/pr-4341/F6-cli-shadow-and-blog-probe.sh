#!/usr/bin/env bash
# PR 4341 probe (head 0e260aa): which credential does the ocm CLI send, and which
# shadowing/duplicate warnings does it print, for the shadow-warning edge case and the
# examples in the new blog post?
# Usage: OCM=<binary> FIXTURE=<name> RUNS=N bash F6-shadow-warning-probe.sh
# Starts a Basic-auth registry stub on 127.0.0.1 only. No external network.
set -euo pipefail
WORK="$(mktemp -d)"; STUB_PID=""
cleanup() { [[ -n "$STUB_PID" ]] && { kill "$STUB_PID" 2>/dev/null || true; wait "$STUB_PID" 2>/dev/null || true; }; rm -rf "$WORK"; }
trap cleanup EXIT
cat > "$WORK/stub.py" <<'PY'
import base64, sys
from http.server import BaseHTTPRequestHandler, HTTPServer
port_file, log_file = sys.argv[1], sys.argv[2]
class H(BaseHTTPRequestHandler):
    def _a(self):
        auth = self.headers.get("Authorization", "")
        if auth.startswith("Basic "):
            open(log_file, "a").write(base64.b64decode(auth[6:]).decode() + "\n")
            body = b'{"errors":[{"code":"NAME_UNKNOWN","message":"stub"}]}'; self.send_response(404)
        else:
            body = b'{"errors":[{"code":"UNAUTHORIZED","message":"stub"}]}'; self.send_response(401)
            self.send_header("WWW-Authenticate", 'Basic realm="review"')
        self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(body))); self.end_headers()
        if self.command != "HEAD": self.wfile.write(body)
    do_GET = do_HEAD = do_POST = do_PUT = _a
    def log_message(self, *a): pass
s = HTTPServer(("127.0.0.1", 0), H)
open(port_file, "w").write(str(s.server_address[1])); s.serve_forever()
PY
: > "$WORK/users.log"
python3 -I "$WORK/stub.py" "$WORK/port" "$WORK/users.log" & STUB_PID=$!
for _ in $(seq 50); do [[ -s "$WORK/port" ]] && break; sleep 0.1; done
PORT="$(cat "$WORK/port")"
# entry <credType> <path or ''> <key=value>...
entry() {
  local ctype="$1" path="$2"; shift 2
  printf '      - identities:\n          - type: OCIRegistry\n            hostname: 127.0.0.1\n            port: "%s"\n' "$PORT"
  [[ -n "$path" ]] && printf '            path: "%s"\n' "$path"
  printf '        credentials:\n          - type: %s\n' "$ctype"
  if [[ "$ctype" == Credentials/v1 ]]; then
    printf '            properties:\n'; for kv in "$@"; do printf '              %s: %s\n' "${kv%%=*}" "${kv#*=}"; done
  else
    for kv in "$@"; do printf '            %s: %s\n' "${kv%%=*}" "${kv#*=}"; done
  fi
}
header() { printf 'type: generic.config.ocm.software/v1\nconfigurations:\n  - type: http.config.ocm.software/v1alpha1\n    hosts:\n      "127.0.0.1:%s":\n        plainHTTP: true\n' "$PORT"; }
creds() { printf '  - type: credentials.config.ocm.software\n    consumers:\n'; }
C=Credentials/v1
REPO=my-org/repo
ARGS=()
mkdir -p "$WORK/home" "$WORK/proj"
case "$FIXTURE" in
  single-then-deep) # my-org/* before my-org/**; my-org/** is the only entry that matches nested repos
    REPO=my-org/team/repo
    { header; creds; entry $C 'my-org/*' username=single-user password=pw; entry $C 'my-org/**' username=deep-user password=pw; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  blog-catchall) # blog: hostname-only before my-org/*
    { header; creds; entry $C '' username=catchall-user password=pw; entry $C 'my-org/*' username=org-user password=pw; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  blog-nested) # blog: my-org/*/* before my-org/team/*
    REPO=my-org/team/repo
    { header; creds; entry $C 'my-org/*/*' username=org-user password=pw; entry $C 'my-org/team/*' username=team-user password=pw; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  pathprefix-short-first) # v1-style entries: shorter pathprefix before longer (v1 picked the longest prefix regardless of order)
    REPO=my-org/team/repo
    { header; creds
      printf '      - identities:\n          - type: OCIRegistry\n            hostname: 127.0.0.1\n            port: "%s"\n            pathprefix: my-org\n        credentials:\n          - type: Credentials/v1\n            properties:\n              username: org-user\n              password: pw\n' "$PORT"
      printf '      - identities:\n          - type: OCIRegistry\n            hostname: 127.0.0.1\n            port: "%s"\n            pathprefix: my-org/team\n        credentials:\n          - type: Credentials/v1\n            properties:\n              username: team-user\n              password: pw\n' "$PORT"
    } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  brace-short-first) # the same entries in the converted path form the docs recommend for v1 migration
    REPO=my-org/team/repo
    { header; creds; entry $C '{my-org,my-org/**}' username=org-user password=pw; entry $C '{my-org/team,my-org/team/**}' username=team-user password=pw; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  deep-short-first) # plain any-depth globs: my-org/** before my-org/team/**
    REPO=my-org/team/repo
    { header; creds; entry $C 'my-org/**' username=org-user password=pw; entry $C 'my-org/team/**' username=team-user password=pw; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  brace-long-first) # control: the longer converted prefix first
    REPO=my-org/team/repo
    { header; creds; entry $C '{my-org/team,my-org/team/**}' username=team-user password=pw; entry $C '{my-org,my-org/**}' username=org-user password=pw; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  brace-team-only) # control: only the longer converted prefix
    REPO=my-org/team/repo
    { header; creds; entry $C '{my-org/team,my-org/team/**}' username=team-user password=pw; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  blog-exact) # blog: hostname-only entry (no port) before the same host with an explicit port; real request carries a repo path
    { header; creds
      printf '      - identities:\n          - type: OCIRegistry\n            hostname: 127.0.0.1\n        credentials:\n          - type: Credentials/v1\n            properties:\n              username: broad\n              password: pw\n'
      entry $C '' username=specific password=pw; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  blog-exact-reversed) # control: port entry first
    { header; creds
      entry $C '' username=specific password=pw
      printf '      - identities:\n          - type: OCIRegistry\n            hostname: 127.0.0.1\n        credentials:\n          - type: Credentials/v1\n            properties:\n              username: broad\n              password: pw\n'; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  blog-partial) # blog: global $HOME/.ocmconfig loads first, $PWD/.ocmconfig loads later with only a password
    REPO=any/repo
    { header; creds; entry $C '' username=my-user password=old-token; } > "$WORK/home/.ocmconfig"
    { printf 'type: generic.config.ocm.software/v1\nconfigurations:\n'; creds; entry $C '' password=new-token; } > "$WORK/proj/.ocmconfig" ;;
  blog-typed) # blog: Credentials/v1 first, OCICredentials/v1 for the same identity second
    { header; creds; entry $C '' username=untyped-user password=pw; entry OCICredentials/v1 '' username=typed-user password=pw; } > "$WORK/cfg"
    ARGS=(--config "$WORK/cfg") ;;
  *) echo "unknown fixture" >&2; exit 2 ;;
esac
REF="127.0.0.1:$PORT/$REPO//ocm.software/review:1.0.0"
for _ in $(seq "${RUNS:-10}"); do
  (cd "$WORK/proj" && env -u OCM_CONFIG -u XDG_CONFIG_HOME HOME="$WORK/home" "$OCM" get componentversion "$REF" ${ARGS[@]+"${ARGS[@]}"} >"$WORK/last.out" 2>&1) || true
done
echo "fixture=$FIXTURE repo=$REPO bin=$(basename "$OCM")"
echo "credentials sent (user:password, count):"; sort "$WORK/users.log" | uniq -c | sed 's/^/  /'
[[ -n "${SHOW:-}" ]] && { echo "--- last output:"; cat "$WORK/last.out"; cat "${ARGS[1]:-/dev/null}"; }
echo "warnings in last run:"; grep -iE 'shadow|configured more than once' "$WORK/last.out" | sed 's/^/  /' || echo "  (none)"

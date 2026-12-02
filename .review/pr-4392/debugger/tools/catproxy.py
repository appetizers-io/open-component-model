# catproxy.py <listen-port> <upstream-port>: forwards everything to the upstream registry except GET /v2/_catalog,
# whose behaviour is chosen by the file ./catproxy.mode: 404 | unsupported | ignorelast | split | interleave
import http.server, urllib.request, urllib.parse, json, sys, os
LISTEN, UP = int(sys.argv[1]), int(sys.argv[2])
MODEFILE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "catproxy.mode")
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def send_json(self, code, body, link=None):
        b = json.dumps(body).encode(); self.send_response(code)
        self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(b)))
        if link: self.send_header("Link", link)
        self.end_headers(); self.wfile.write(b)
    def catalog(self):
        mode = open(MODEFILE).read().strip()
        open(MODEFILE + ".log", "a").write(self.path + "\n")
        q = urllib.parse.parse_qs(urllib.parse.urlparse(self.path).query)
        page = int(q.get("page", ["0"])[0])
        if mode == "404": return self.send_json(404, {"errors": [{"code": "NOT_FOUND", "message": "not found"}]})
        if mode == "unsupported": return self.send_json(405, {"errors": [{"code": "UNSUPPORTED", "message": "catalog disabled"}]})
        if mode == "ignorelast":  # ignores last, never reaches the component-descriptors block
            return self.send_json(200, {"repositories": [f"aaa/r-{page:03d}-{i:03d}" for i in range(100)]},
                                  link=f'</v2/_catalog?n=100&page={page+1}>; rel="next"')
        if mode == "interleave":  # one page, block interrupted by a non-match
            return self.send_json(200, {"repositories": ["component-descriptors/ocm.software/demo/a", "zzz/other", "component-descriptors/ocm.software/demo/b"]})
        if mode == "interleave2":  # non-contiguity seen on page 1, another match on page 2
            if page == 0:
                return self.send_json(200, {"repositories": ["component-descriptors/ocm.software/demo/a", "zzz/other", "component-descriptors/ocm.software/demo/b"]},
                                      link='</v2/_catalog?n=100&page=1>; rel="next"')
            return self.send_json(200, {"repositories": ["component-descriptors/ocm.software/demo/c"]})
        if mode == "split":  # block ends on page 1, another match on page 2
            if page == 0:
                return self.send_json(200, {"repositories": ["component-descriptors/ocm.software/demo/a", "zzz/other"]},
                                      link='</v2/_catalog?n=100&page=1>; rel="next"')
            return self.send_json(200, {"repositories": ["component-descriptors/ocm.software/demo/b"]})
    def fwd(self):
        if self.command == "GET" and self.path.startswith("/v2/_catalog"): return self.catalog()
        n = int(self.headers.get("Content-Length") or 0); data = self.rfile.read(n) if n else None
        req = urllib.request.Request(f"http://127.0.0.1:{UP}{self.path}", data=data, method=self.command,
                                     headers={k: v for k, v in self.headers.items() if k.lower() not in ("host", "content-length")})
        try: r = urllib.request.urlopen(req)
        except urllib.error.HTTPError as e: r = e
        body = r.read(); self.send_response(r.status if hasattr(r, "status") else r.code)
        for k, v in r.headers.items():
            if k.lower() not in ("transfer-encoding", "content-length", "connection"): self.send_header(k, v)
        self.send_header("Content-Length", str(len(body))); self.end_headers(); self.wfile.write(body)
    do_GET = do_HEAD = do_POST = do_PUT = do_PATCH = do_DELETE = fwd
http.server.ThreadingHTTPServer(("127.0.0.1", LISTEN), H).serve_forever()

import json, sys
MT = {"application/vnd.cncf.helm.chart.content.v1.tar+gzip": "chart.tgz",
      "application/vnd.oci.image.manifest.v1+json": "oci-manifest",
      "application/vnd.oci.image.manifest.v1+tar+gzip": "oci-artset"}
try:
    d = json.load(sys.stdin)[0]
except Exception:
    print("<unreadable>"); sys.exit()
out = []
for r in d["component"]["resources"]:
    a = r["access"]; mt = MT.get(a.get("mediaType", ""), a.get("mediaType", ""))
    n = (r.get("digest") or {}).get("normalisationAlgorithm", "-").replace("DigestV1", "").replace("/v1", "")
    out.append(r["name"] + "=" + a.get("type", "?") + (f"[{mt}]" if mt else "") + "{" + n + "}" + ("" if r.get("relation") == "local" else "(ext)"))
print(" ".join(out))

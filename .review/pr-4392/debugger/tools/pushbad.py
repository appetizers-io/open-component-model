# pushbad.py <host:port> <repo> <component> <version>: push an OCM-shaped manifest whose descriptor uses an unknown schema
import sys, json, hashlib, base64, urllib.request
host, repo, comp, ver = sys.argv[1:5]
auth = "Basic " + base64.b64encode(b"ocmuser:ocmpass").decode()
def req(method, url, data=None, headers=None):
    h = {"Authorization": auth}; h.update(headers or {})
    r = urllib.request.Request(url, data=data, method=method, headers=h)
    return urllib.request.urlopen(r)
def blob(content):
    d = "sha256:" + hashlib.sha256(content).hexdigest()
    loc = req("POST", f"http://{host}/v2/{repo}/blobs/uploads/").headers["Location"]
    if not loc.startswith("http"): loc = f"http://{host}{loc}"
    loc += ("&" if "?" in loc else "?") + "digest=" + d
    req("PUT", loc, content, {"Content-Type": "application/octet-stream"})
    return d, len(content)
desc = (sys.argv[5] if len(sys.argv) > 5 else json.dumps({"meta": {"schemaVersion": "v9"}, "component": {"name": comp, "version": ver, "provider": "acme"}})).encode()
ld, ls = blob(desc)
lmt = "application/vnd.ocm.software.component-descriptor.v2+json"
cfg = json.dumps({"componentDescriptorLayer": {"mediaType": lmt, "digest": ld, "size": ls}}).encode()
cd, cs = blob(cfg)
m = {"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
     "artifactType": "application/vnd.ocm.software.component-descriptor.v2",
     "config": {"mediaType": "application/vnd.ocm.software.component.config.v1+json", "digest": cd, "size": cs},
     "layers": [{"mediaType": lmt, "digest": ld, "size": ls}],
     "annotations": {"software.ocm.componentversion": f"{comp}:{ver}", "software.ocm.creator": "review"}}
req("PUT", f"http://{host}/v2/{repo}/manifests/{ver}", json.dumps(m).encode(), {"Content-Type": "application/vnd.oci.image.manifest.v1+json"})
print("pushed", repo, ver)

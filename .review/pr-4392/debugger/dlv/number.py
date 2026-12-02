# number.py <pr-head>/bindings/go: turn dlv/bps.txt (named breakpoints with short paths) into
# dlv/bps-num.txt (numbered breakpoints with absolute paths, which dlv accepts) and dlv/labels.tsv.
import sys, re
H = sys.argv[1].rstrip("/")
pre = {"get/component-version/": "cli/cmd/get/component-version/", "componentlister/": "cli/internal/componentlister/",
       "builtin/oci/": "cli/internal/plugin/builtin/oci/", "oci/docker/": "oci/docker/",
       "transfer/component-version/": "cli/cmd/transfer/component-version/", "repository/ocm/": "cli/internal/repository/ocm/"}
ids, out, labels = {}, [], []
for line in open("dlv/bps.txt"):
    line = line.rstrip("\n")
    m = re.match(r"break (\S+) (\S+)$", line)
    if m:
        name, loc = m.groups()
        for k, v in pre.items():
            if loc.startswith(k):
                loc = H + "/" + v + loc[len(k):]
                break
        ids[name] = len(ids) + 1
        out.append(f"break {loc}")
        labels.append(f"{ids[name]}\t{name}\t{loc.replace(H + '/', '')}")
        continue
    m = re.match(r"on (\S+) (.*)$", line)
    if m:
        out.append(f"on {ids[m.group(1)]} {m.group(2)}")
        continue
    out.append(line)
open("dlv/bps-num.txt", "w").write("\n".join(out) + "\n")
open("dlv/labels.tsv", "w").write("\n".join(labels) + "\n")
print(len(ids), "breakpoints")

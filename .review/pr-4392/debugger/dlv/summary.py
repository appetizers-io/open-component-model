import sys, re, collections
labels = {}
for l in open(sys.argv[1]):
    i, name, loc = l.rstrip("\n").split("\t"); labels[loc.rsplit("/", 1)[-1] if False else loc] = name
bylocsuffix = {loc: name for loc, name in labels.items()}
hits = collections.OrderedDict(); vals = collections.defaultdict(list); cur = None
for line in open(sys.argv[2], errors="replace"):
    m = re.match(r"^> (?:\[[^\]]*\] )?\S+ (\S+):(\d+) \(hits", line)
    if m:
        f, n = m.groups(); cur = None
        for loc, name in bylocsuffix.items():
            lf, ln = loc.rsplit(":", 1)
            if f.endswith(lf) and n == ln: cur = name; break
        if cur: hits[cur] = hits.get(cur, 0) + 1
        continue
    if cur and line.startswith("\t") and ":" in line:
        v = line.strip()
        if len(vals[cur]) < 6 and v not in vals[cur]: vals[cur].append(v[:220])
for name, n in hits.items():
    print(f"   {n:3d}x {name}")
    for v in vals[name]: print(f"          {v}")

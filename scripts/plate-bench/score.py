# Score OCR variants against hand labels propagated through groups.
# usage: score.py <crops dir> <labels.txt> <reads-*.jsonl>...
import sys, json, collections
D, L = sys.argv[1], sys.argv[2]
toD = dict(zip('ODQUILTJZASGB', '0000111124568'))
toL = {'0':'D','8':'B','2':'Z','5':'S','6':'G','4':'A','1':'T','7':'T','O':'D','Q':'D','I':'T','J':'T','W':'V','R':'K'}
def fix(s):
    if not 7 <= len(s) <= 9: return s
    b = list(s)
    for i in range(len(b)):
        if i < 2 or i >= 4: b[i] = toD.get(b[i], b[i])
        elif i == 2: b[i] = toL.get(b[i], b[i])
    if len(b) <= 8: b[3] = toD.get(b[3], b[3])
    return ''.join(b)
def lev(a, b):
    p = list(range(len(b)+1))
    for i, ca in enumerate(a, 1):
        c = [i]
        for j, cb in enumerate(b, 1): c.append(min(p[j]+1, c[j-1]+1, p[j-1]+(ca != cb)))
        p = c
    return p[-1]
lab = {}
for l in open(L):
    f = l.split()
    if len(f) >= 2 and f[0][0] == 'G': lab[int(f[0][1:])] = f[1]
groups = json.load(open(f'{D}/groups.json'))
crop2lab = {}
for g in groups:
    t = lab.get(g['id'])
    if t and t not in '?x':
        for c in g['crops']: crop2lab[c] = (t, g['id'])
print(f"labelled groups {sum(1 for g in groups if lab.get(g['id'],'?') not in '?x')}, plates {len(set(v[0] for v in crop2lab.values()))}, crops {len(crop2lab)}")
# detector recall: labelled groups seen by each detector
det = collections.Counter(); dcrops = collections.Counter()
for g in groups:
    if lab.get(g['id'], '?') in '?x': continue
    ds = {c.rsplit('_', 1)[1][:-4] for c in g['crops']}
    for d in ds: det[d] += 1
    for c in g['crops']: dcrops[c.rsplit('_', 1)[1][:-4]] += 1
print('groups found per detector', dict(det), 'crops', dict(dcrops))
for rf in sys.argv[3:]:
    rows = [json.loads(l) for l in open(rf)]
    for detname in ['t-384', 's-608']:
        st = collections.defaultdict(lambda: [0, 0, 0, 0])  # n, exact, <=1, per-group votes
        gv = collections.defaultdict(lambda: collections.defaultdict(collections.Counter))
        for r in rows:
            if r['file'] not in crop2lab or r['det'] != detname: continue
            want, gid = crop2lab[r['file']]
            for k, v in r['reads'].items():
                got = fix(v['text']); s = st[k]; s[0] += 1
                s[1] += got == want; s[2] += lev(got, want) <= 1
                gv[k][gid][got] += min(v['probs']) if v['probs'] else 0
        print(f'== {rf.split("/")[-1]} det {detname}')
        for k, s in st.items():
            gexact = sum(1 for gid, c in gv[k].items() if c.most_common(1)[0][0] == dict((g, t) for t, g in crop2lab.values())[gid])
            print(f'  {k:12s} crops {s[0]:4d} exact {s[1]/s[0]:.1%} <=1 {s[2]/s[0]:.1%}  group-vote exact {gexact}/{len(gv[k])} = {gexact/len(gv[k]):.1%}')
